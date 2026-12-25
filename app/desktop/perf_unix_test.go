//go:build !windows && !(darwin && cgo)

package main

import (
	"testing"
	"time"
)

// ps's processor time, as a Mac and as Linux write it.
func TestPsTime(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"0:01.23": 1230 * time.Millisecond, "12:34.50": 12*time.Minute + 34500*time.Millisecond,
		"00:00:07": 7 * time.Second, "1-02:03:04": 26*time.Hour + 3*time.Minute + 4*time.Second, "x": 0,
	} {
		if got := psTime(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// The app's parts from the process list: this program with its solo server, and each window process with what it
// started. Other programs' processes are left out, and so is a web view's helper that is nobody's child.
func TestGroupProcs(t *testing.T) {
	out := `  100     1  40000   0:02.00 /Applications/Crew.app/Contents/MacOS/poecrew
  110   100  30000   0:01.00 /Applications/Crew.app/Contents/MacOS/poecrew -webwin app -url http://127.0.0.1:1/ -settings x
  120   100  20000   0:03.00 /Applications/Crew.app/Contents/MacOS/poecrew -webwin overlay -url http://127.0.0.1:1/overlay.html -settings x
  121   120  10000   0:00.50 helper of the overlay
  122   121   5000   0:00.10 helper of the helper
  130   100  25000   0:00.70 /Applications/Crew.app/Contents/MacOS/poecrew --server
  300     1  90000   0:09.00 /System/Library/Frameworks/WebKit.framework/XPCServices/com.apple.WebKit.WebContent.xpc/Contents/MacOS/com.apple.WebKit.WebContent
  400     1  50000   1:00.00 /Applications/Safari.app/Contents/MacOS/Safari
  410   400  50000   1:00.00 some child of another program -webwin app 
`
	got := map[int]string{}
	var ram uint64
	for _, p := range groupProcs(100, parsePS(out)) {
		got[p.PID] = p.Group
		if p.Group == "overlay" {
			ram += p.RAM
		}
	}
	want := map[int]string{100: "main", 130: "main", 110: "window", 120: "overlay", 121: "overlay", 122: "overlay"}
	if len(got) != len(want) {
		t.Fatalf("processes: %v, want %v", got, want)
	}
	for pid, g := range want {
		if got[pid] != g {
			t.Errorf("process %d is %q, want %q", pid, got[pid], g)
		}
	}
	if ram != (20000+10000+5000)<<10 {
		t.Errorf("the overlay's memory: %d", ram)
	}
}
