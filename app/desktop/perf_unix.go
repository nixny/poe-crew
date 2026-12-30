//go:build !windows && !(darwin && cgo)

package main

// The app's processes where the system has no better way: one look at the system's process list. That is Linux (for
// development) and a Mac build without the Mac's own parts; the Mac app itself asks the system directly and knows
// its web views' helper processes (perf_darwin.go).

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// perfChild prepares a window process for the measuring before it starts. Nothing to do here.
func perfChild(cmd *exec.Cmd) {}

// appProcs lists this program, its window processes and what works for them.
func appProcs() ([]procInfo, error) {
	ps := exec.Command("/bin/ps", "-axo", "pid=,ppid=,rss=,time=,command=")
	out, err := ps.Output()
	if err != nil {
		return nil, err
	}
	all := parsePS(string(out))
	for i, p := range all { // ps lists itself, a child of this program for this one moment
		if ps.Process != nil && p.pid == ps.Process.Pid {
			all = append(all[:i], all[i+1:]...)
			break
		}
	}
	return groupProcs(os.Getpid(), all), nil
}

type psLine struct {
	pid, ppid int
	rss       uint64 // KiB
	cpu       time.Duration
	cmd       string
}

func parsePS(out string) []psLine {
	var all []psLine
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 5 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		rss, e3 := strconv.ParseUint(f[2], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		all = append(all, psLine{pid, ppid, rss, psTime(f[3]), strings.Join(f[4:], " ")})
	}
	return all
}

// psTime reads ps's processor time: "0:01.23" on a Mac (minutes, seconds, hundredths), "00:00:01" or "1-02:03:04"
// on Linux (days, hours, minutes, seconds).
func psTime(s string) time.Duration {
	days := 0
	if d, rest, ok := strings.Cut(s, "-"); ok {
		days, _ = strconv.Atoi(d)
		s = rest
	}
	var secs float64
	for _, part := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0
		}
		secs = secs*60 + v
	}
	return time.Duration((float64(days)*86400 + secs) * float64(time.Second))
}

// groupProcs sorts the processes into the app's parts: this program with what else it started (the solo server), and
// each window process (a child started with "-webwin <kind>") with everything below it.
func groupProcs(self int, all []psLine) []procInfo {
	group := map[int]string{self: "main"}
	for _, p := range all {
		if p.ppid != self {
			continue
		}
		switch {
		case strings.Contains(p.cmd, " -webwin app "):
			group[p.pid] = "window"
		case strings.Contains(p.cmd, " -webwin overlay "), strings.Contains(p.cmd, " -webwin "+planKind+" "), strings.Contains(p.cmd, " -webwin "+cardKind+" "):
			group[p.pid] = "overlay"
		case strings.Contains(p.cmd, " -webwin dash "):
			group[p.pid] = "dash"
		case strings.Contains(p.cmd, " -webwin tool-"): // the tools' windows count to the app's own
			group[p.pid] = "window"
		default:
			group[p.pid] = "main"
		}
	}
	for changed := true; changed; { // what a window's process started, and what that started
		changed = false
		for _, p := range all {
			if g, ok := group[p.ppid]; ok && g != "main" && group[p.pid] == "" {
				group[p.pid] = g
				changed = true
			}
		}
	}
	var out []procInfo
	for _, p := range all {
		if g := group[p.pid]; g != "" {
			out = append(out, procInfo{PID: p.pid, Group: g, CPU: p.cpu, RAM: p.rss << 10})
		}
	}
	return out
}
