package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"poecrew/report"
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

// A log that has grown too big is put aside, not deleted: the crash that made the player start the app again is at its
// end, and a report brings it.
func TestBigLogIsKeptOnce(t *testing.T) {
	a := testApp(t)
	p := filepath.Join(filepath.Dir(a.settingsPath), "app.log")
	os.WriteFile(p, append(make([]byte, 1<<20), "\npanic: the last line\n"...), 0o600)
	out := log.Writer()
	logToFile(p)
	log.SetOutput(out)
	debug.SetCrashOutput(nil, debug.CrashOptions{})
	if b, _ := os.ReadFile(p + ".old"); !strings.HasSuffix(string(b), "panic: the last line\n") {
		t.Fatal("the old log is gone")
	}
	if st, err := os.Stat(p); err != nil || st.Size() != 0 {
		t.Fatalf("the new log: %v, %v", st, err)
	}
	if !strings.Contains(a.appLog(report.NewNames(nil, nil)), "panic: the last line") {
		t.Fatal("a report leaves out what the app said last")
	}
}
