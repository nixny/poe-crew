package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestSoloEndToEnd builds the real server and runs it the way the app does in solo mode.
func TestSoloEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the server")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "poecrew-server")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/poecrew-server")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	t.Setenv("POECREW_SOLO_BINARY", bin)
	cmdline, err := SoloCommand()
	if err != nil || len(cmdline) != 1 || cmdline[0] != bin {
		t.Fatalf("command: %q %v", cmdline, err)
	}
	srv, err := StartSolo(cmdline, filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	c := NewClient(srv.URL, "", "2.0.0")
	if _, err := srv.Login(c, "Solo Sam"); err != nil {
		t.Fatalf("login: %v", err)
	}
	me, err := c.Me()
	if err != nil || me.Crew == nil || me.Crew.Role != "creator" || me.Name != "Solo Sam" {
		t.Fatalf("me: %+v %v", me, err)
	}
	if _, _, err := c.SendEvents("e1", []SeqEvent{{Seq: 1, LogEvent: LogEvent{Kind: "session_start"}}}); err != nil {
		t.Fatalf("events: %v", err)
	}
	// Closing the app's end of the pipe stops the server.
	srv.Stop()
	if _, err := c.Me(); err == nil {
		t.Fatal("server still answers after stop")
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "state.json")); err != nil {
		t.Fatalf("data not saved: %v", err)
	}
}
