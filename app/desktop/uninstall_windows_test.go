package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Uninstalling takes along what an update left next to the program, waits for a file that is still open, and leaves
// everything else alone.
func TestRemoveLater(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Games & more (x)")
	home := filepath.Join(root, "PoE Crew program") // the app's own folder goes when it is empty
	put := func(p ...string) string {
		f := filepath.Join(append([]string{root}, p...)...)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	exe := put("PoE Crew program", "crew-uninstall-test.exe") // no running program has this name (taskkill)
	data := filepath.Join(root, "PoE Crew")
	gone := []string{exe, put("PoE Crew program", "crew-uninstall-test.exe.prev"), put("PoE Crew program", "crew-uninstall-test.exe.bad"),
		put("PoE Crew program", "crew-uninstall-test.exe.new"), home,
		put("PoE Crew", "settings.json"), data}
	stay := []string{put("crew-uninstall-test.exe.txt"), put("other.exe.prev"), put("PoE Crew 2", "x")}
	open, err := os.Open(put("PoE Crew", "webview2", "lock")) // Go opens without sharing deletion
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	was, _ := os.Getwd()
	os.Chdir(home) // as from the start menu: the app works in its own folder
	err = removeLater(data, exe, true)
	os.Chdir(was)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(7 * time.Second)
	if _, err := os.Stat(data); err != nil {
		t.Fatal("the open file did not hold the folder: the test shows nothing")
	}
	open.Close()
	left := gone
	for end := time.Now().Add(20 * time.Second); len(left) > 0 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		left = nil
		for _, f := range gone {
			if _, err := os.Stat(f); err == nil {
				left = append(left, f)
			}
		}
	}
	if len(left) > 0 {
		t.Errorf("still there: %q", left)
	}
	for _, f := range stay {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("gone too: %s", f)
		}
	}
}
