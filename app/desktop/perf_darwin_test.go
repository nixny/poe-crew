//go:build darwin && cgo

package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestParsePIDs(t *testing.T) {
	for in, want := range map[string]int{"12 34 56 78": 4, "12 34 0 78": 3, "12 0 0 0": 1, "": 0, "0 1 2 3": 0, "12 x": 0, "12 -4": 0} {
		if got := parsePIDs(in); len(got) != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestWindowAnswersWhenAsked(t *testing.T) {
	r, w := io.Pipe()
	go answerPerf(strings.NewReader("\n\n"), w, func() [3]int { return [3]int{7, 0, 9} })
	b := make([]byte, 64)
	n, _ := r.Read(b)
	if ids := parsePIDs(string(b[:n])); len(ids) != 3 || ids[0] != os.Getpid() || ids[1] != 7 || ids[2] != 9 {
		t.Fatalf("%q", b[:n])
	}
}

// A child counts to its window's part, one that is no window to the program itself; one that ended is gone.
func TestAppProcsOnAMac(t *testing.T) {
	win, other := exec.Command("/bin/cat"), exec.Command("/bin/sleep", "20")
	perfChild(win) // cat sends the empty question back: no answer, so the look must not wait for it for long
	if win.Start() != nil || other.Start() != nil {
		t.Skip("no processes here")
	}
	perfNote(win.Process.Pid, "overlay")
	t0 := time.Now()
	procs, err := appProcs()
	if err != nil || time.Since(t0) > time.Second {
		t.Fatal(err, time.Since(t0))
	}
	groups := map[int]string{}
	for _, p := range procs {
		groups[p.PID] = p.Group
		if p.RAM == 0 {
			t.Errorf("no memory for %d", p.PID)
		}
	}
	if groups[os.Getpid()] != "main" || groups[win.Process.Pid] != "overlay" || groups[other.Process.Pid] != "main" {
		t.Fatal(groups)
	}
	for _, c := range []*exec.Cmd{win, other} {
		c.Process.Kill()
		c.Wait()
	}
	if procs, _ = appProcs(); len(procs) == 0 || procs[0].PID != os.Getpid() {
		t.Fatal(procs)
	}
	for _, p := range procs {
		if p.PID == win.Process.Pid || p.PID == other.Process.Pid {
			t.Fatal("still there:", p)
		}
	}
	for i := 0; i < 100; i++ { // its line is closed as well
		winLinksMu.Lock()
		n := len(winLinks)
		winLinksMu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the line to the window stays")
}

func TestProcUsageCounts(t *testing.T) {
	cpu := func() time.Duration {
		procs, _ := appProcs()
		return procs[0].CPU
	}
	a, t0 := cpu(), time.Now()
	for time.Since(t0) < 200*time.Millisecond { // busy
	}
	if d := cpu() - a; d < 100*time.Millisecond || d > 2*time.Second {
		t.Fatalf("200 ms of work count as %v", d)
	}
}
