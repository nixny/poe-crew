//go:build darwin && cgo

package main

// The app's processes on a Mac, for the page "Performance" (perf.go). No process list is read: the app knows its
// children, and macOS gives each process's processor time and memory without special rights, in microseconds. Asked
// every two seconds, "ps" alone would cost more than the app itself does at rest.
//
// A window's page is drawn by three helpers of the system's web view (WebContent, GPU, Networking). They are not
// children of the window's process, and macOS names only the app as responsible for them, not the window. The window
// itself knows which they are (crewHelpers in mac_darwin.go), so the app asks it, over the window process's
// standard input and output: a line out, "<pid> <helper> <helper> <helper>" back. While the page is closed nobody
// asks and nothing runs.

/*
#include <libproc.h>
#include <mach/mach_time.h>
#include <string.h>

// procUsage gives a process's processor time (ns) and its memory as Activity Monitor shows it. 0 = no such process.
static int procUsage(int pid, unsigned long long *cpu, unsigned long long *ram) {
	struct rusage_info_v2 u;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V2, (rusage_info_t *)&u) != 0) return 0;
	static mach_timebase_info_data_t tb;
	if (!tb.denom) mach_timebase_info(&tb);
	*cpu = (u.ri_user_time + u.ri_system_time) * tb.numer / tb.denom;
	*ram = u.ri_phys_footprint;
	return 1;
}

static int procChildren(int pid, int *out, int max) {
	int n = proc_listpids(PROC_PPID_ONLY, pid, out, max * (int)sizeof(int));
	return n > 0 ? n / (int)sizeof(int) : 0;
}

// isWebHelper: still one of the web view's helpers, not another program that got the number since.
static int isWebHelper(int pid) {
	char b[PROC_PIDPATHINFO_MAXSIZE] = {0};
	return proc_pidpath(pid, b, sizeof b) > 0 && strstr(b, "/com.apple.WebKit.") != NULL;
}
*/
import "C"

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// winLink is the line to one window process.
type winLink struct {
	ask     io.Writer
	waiting bool  // asked, no answer yet: a window that hangs is not asked again
	pid     int   // the window's process, 0 until it answered
	helpers []int // what the web view runs for it
}

var (
	winLinksMu sync.Mutex
	winLinks   []*winLink
)

// perfChild connects a window process before it is started.
func perfChild(cmd *exec.Cmd) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	l := &winLink{ask: in}
	winLinksMu.Lock()
	winLinks = append(winLinks, l)
	winLinksMu.Unlock()
	go func() {
		for sc := bufio.NewScanner(out); sc.Scan(); {
			if ids := parsePIDs(sc.Text()); len(ids) > 0 {
				winLinksMu.Lock()
				l.pid, l.helpers, l.waiting = ids[0], ids[1:], false
				winLinksMu.Unlock()
			}
		}
		winLinksMu.Lock() // the window is gone (or did not start)
		winLinks = slices.DeleteFunc(winLinks, func(x *winLink) bool { return x == l })
		winLinksMu.Unlock()
	}()
}

// parsePIDs reads "<pid> <helper> …"; a helper that is not running is a 0 and left out.
func parsePIDs(s string) (ids []int) {
	for i, f := range strings.Fields(s) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || i == 0 && n == 0 {
			return nil
		}
		if n > 0 {
			ids = append(ids, n)
		}
	}
	return ids
}

// answerPerf is the window's side: each line asked gets this process and its web view's helpers. It ends with the
// app, or at once where nobody can ask.
func answerPerf(in io.Reader, out io.Writer, helpers func() [3]int) {
	for sc := bufio.NewScanner(in); sc.Scan(); {
		h := helpers()
		if _, err := fmt.Fprintln(out, os.Getpid(), h[0], h[1], h[2]); err != nil {
			return
		}
	}
}

// askWindows asks every window for its helpers and waits a moment: an answer takes a millisecond or two.
func askWindows() map[int][]int {
	winLinksMu.Lock()
	for _, l := range winLinks {
		if !l.waiting {
			l.waiting = true
			io.WriteString(l.ask, "\n")
		}
	}
	winLinksMu.Unlock()
	for i := 0; ; i++ {
		open, m := false, map[int][]int{}
		winLinksMu.Lock()
		for _, l := range winLinks {
			open = open || l.waiting
			if l.pid != 0 {
				m[l.pid] = l.helpers // of a window that does not answer now: what it said last
			}
		}
		winLinksMu.Unlock()
		if !open || i == 100 {
			return m
		}
		time.Sleep(time.Millisecond)
	}
}

// appProcs lists this program with what it started (the solo server), its window processes and their helpers.
func appProcs() ([]procInfo, error) {
	helpers := askWindows()
	var out []procInfo
	add := func(pid int, group string) {
		var cpu, ram C.ulonglong
		if C.procUsage(C.int(pid), &cpu, &ram) != 0 {
			out = append(out, procInfo{PID: pid, Group: group, CPU: time.Duration(cpu), RAM: uint64(ram)})
		}
	}
	self := os.Getpid()
	add(self, "main")
	var kids [256]C.int
	n := int(C.procChildren(C.int(self), &kids[0], C.int(len(kids))))
	perfKindsMu.Lock()
	defer perfKindsMu.Unlock()
	for _, k := range kids[:min(n, len(kids))] {
		pid := int(k)
		group := map[string]string{"app": "window", "overlay": "overlay", "dash": "dash",
			"tool-prices": "window", "tool-item": "window", "tool-builds": "window", "tool-craft": "window", planKind: "overlay", cardKind: "overlay"}[perfKinds[pid]]
		if group == "" {
			group = "main"
		}
		add(pid, group)
		for _, h := range helpers[pid] {
			if C.isWebHelper(C.int(h)) != 0 {
				add(h, group)
			}
		}
	}
	return out, nil
}
