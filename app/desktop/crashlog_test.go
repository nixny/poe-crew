package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A crash is in the log: the Windows app has no console, so nobody could ever say why it was gone. The crash happens in
// a process of its own, the test program started again.
func TestCrashGoesToTheLog(t *testing.T) {
	if p := os.Getenv("ZZ_CRASH_LOG"); p != "" {
		logToFile(p)
		go panic("on purpose, for the log")
		time.Sleep(time.Minute)
		return
	}
	p := filepath.Join(t.TempDir(), "app.log")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashGoesToTheLog$")
	cmd.Env = append(os.Environ(), "ZZ_CRASH_LOG="+p)
	if err := cmd.Run(); err == nil {
		t.Fatal("the other process did not crash")
	}
	b, _ := os.ReadFile(p)
	if s := string(b); !strings.Contains(s, "panic: on purpose, for the log") || !strings.Contains(s, "crashlog_test.go") {
		t.Fatalf("the log does not say what crashed and where: %q", s)
	}
}
