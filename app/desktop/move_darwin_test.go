//go:build darwin && cgo

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// moveCase is a player's Mac in a temporary folder: the bundle macOS runs ("AppTranslocation", version 2.0.0), the
// unpacked one it comes from and the folder for apps. Nothing real is started or thrown away.
type moveCase struct {
	running, from, apps string
	trashed, started    []string
}

func newMoveCase(t *testing.T) *moveCase {
	t.Helper()
	d := t.TempDir()
	mk := func(p ...string) string {
		dir := filepath.Join(append([]string{d}, p...)...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	c := &moveCase{apps: mk("Applications")}
	c.running = versionBundle(t, mk("AppTranslocation", "1-2", "d"), macBundleID, "2.0.0")
	c.from = versionBundle(t, mk("Downloads"), macBundleID, "2.0.0")
	dirs, start, orig, wait, loose := macAppDirs, startMoved, originalOf, trashMovedWait, macLooseDirs
	t.Cleanup(func() {
		macAppDirs, startMoved, originalOf, trashMovedWait, toTrash, macLooseDirs = dirs, start, orig, wait, macTrash, loose
	})
	macLooseDirs = func() map[string]string { return map[string]string{"downloads": filepath.Join(d, "Downloads")} }
	macAppDirs = func() []string { return []string{c.apps} }
	startMoved = func(b string, args []string) error { c.started = append(c.started, b); return nil }
	originalOf = func(string) string { return c.from }
	toTrash = func(p string) error { c.trashed = append(c.trashed, p); return os.RemoveAll(p) }
	return c
}

// versionBundle is fakeBundle with a version in it, which is also its program's text.
func versionBundle(t *testing.T, dir, id, version string) string {
	t.Helper()
	app := fakeBundle(t, dir, id, version)
	plist := filepath.Join(app, "Contents", "Info.plist")
	if out, err := exec.Command("/usr/bin/plutil", "-insert", "CFBundleShortVersionString", "-string", version, plist).CombinedOutput(); err != nil {
		t.Fatalf("plutil: %v: %s", err, out)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v: %s", err, out)
	}
	return app
}

func listDir(t *testing.T, dir string) string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return strings.Join(n, " ")
}

func TestMacMove(t *testing.T) {
	c := newMoveCase(t)
	// Downloaded: every file carries the mark that makes macOS run a copy.
	if out, err := exec.Command("/usr/bin/xattr", "-r", "-w", "com.apple.quarantine", "0083;0;Safari;", c.running).CombinedOutput(); err != nil {
		t.Fatalf("xattr: %v: %s", err, out)
	}
	if err := macMoveBundle(c.running, "2.0.0"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(c.apps, "Crew.app")
	if got := listDir(t, c.apps); got != "Crew.app" {
		t.Errorf("in the folder for apps: %s", got)
	}
	if out, _ := exec.Command("/usr/bin/xattr", "-r", target).CombinedOutput(); strings.Contains(string(out), "quarantine") {
		t.Errorf("still marked as downloaded:\n%s", out)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", target).CombinedOutput(); err != nil {
		t.Errorf("signature: %v: %s", err, out)
	}
	if len(c.trashed) != 1 || c.trashed[0] != c.from {
		t.Errorf("to the Trash: %q", c.trashed)
	}
	if len(c.started) != 1 || c.started[0] != target {
		t.Errorf("started: %q", c.started)
	}
	if _, err := os.Stat(c.running); err != nil {
		t.Error("the running copy was touched")
	}
}

// What lies in the folder for apps already.
func TestMacMoveOverAnother(t *testing.T) {
	for _, x := range []struct {
		name, id, version string
		want              error
	}{
		{"older", macBundleID, "2.0.0-test.4", nil},
		{"same", macBundleID, "2.0.0", nil},
		{"newer", macBundleID, "2.0.1", errMoveExists},
		{"another app of that name", "com.example.crew", "1.0.0", errMoveExists},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := newMoveCase(t)
			target := versionBundle(t, c.apps, x.id, x.version)
			err := macMoveBundle(c.running, "2.0.0")
			if !errors.Is(err, x.want) {
				t.Fatalf("error %v, want %v", err, x.want)
			}
			if x.want != nil {
				if program(t, target) != "#!/bin/sh\necho "+x.version+"\n" || listDir(t, c.apps) != "Crew.app" || len(c.trashed)+len(c.started) != 0 {
					t.Errorf("changed all the same: %s, Trash %q, started %q", listDir(t, c.apps), c.trashed, c.started)
				}
				return
			}
			if program(t, target) != "#!/bin/sh\necho 2.0.0\n" || program(t, target+".prev") != "#!/bin/sh\necho "+x.version+"\n" {
				t.Error("not replaced, or the old one is not kept")
			}
			if len(c.started) != 1 || len(c.trashed) != 1 {
				t.Errorf("started %q, Trash %q", c.started, c.trashed)
			}
		})
	}
}

func TestMacMoveEdges(t *testing.T) {
	t.Run("unpacked right in the folder for apps", func(t *testing.T) {
		c := newMoveCase(t)
		c.from = versionBundle(t, c.apps, macBundleID, "2.0.0")
		if err := macMoveBundle(c.running, "2.0.0"); err != nil {
			t.Fatal(err)
		}
		if len(c.trashed) != 0 || listDir(t, c.apps) != "Crew.app Crew.app.prev" {
			t.Errorf("Trash %q, folder %s", c.trashed, listDir(t, c.apps))
		}
	})
	t.Run("the unpacked one cannot go", func(t *testing.T) {
		c := newMoveCase(t)
		toTrash = func(string) error { return errors.New("not allowed") }
		if err := macMoveBundle(c.running, "2.0.0"); err != nil || len(c.started) != 1 {
			t.Errorf("error %v, started %q", err, c.started)
		}
	})
	t.Run("no answer to the question about Downloads", func(t *testing.T) {
		c := newMoveCase(t)
		trashMovedWait = 50 * time.Millisecond
		hang := make(chan struct{})
		defer close(hang)
		toTrash = func(string) error { <-hang; return nil }
		if err := macMoveBundle(c.running, "2.0.0"); err != nil || len(c.started) != 1 {
			t.Errorf("error %v, started %q", err, c.started)
		}
	})
	t.Run("no answer, and macOS asks already when the file is read", func(t *testing.T) {
		c := newMoveCase(t)
		trashMovedWait = 50 * time.Millisecond
		hang, read := make(chan struct{}), unpackedID
		defer func() { close(hang); unpackedID = read }()
		unpackedID = func(string) string { <-hang; return "" }
		done := make(chan error, 1)
		go func() { done <- macMoveBundle(c.running, "2.0.0") }()
		select {
		case err := <-done:
			if err != nil || len(c.started) != 1 || len(c.trashed) != 0 {
				t.Errorf("error %v, started %q, Trash %q", err, c.started, c.trashed)
			}
		case <-time.After(10 * time.Second):
			t.Error("waits for the answer without an end")
		}
	})
	t.Run("the unpacked one is another app by now", func(t *testing.T) {
		c := newMoveCase(t)
		os.RemoveAll(c.from)
		c.from = versionBundle(t, filepath.Dir(c.from), "com.example.crew", "1.0.0")
		if err := macMoveBundle(c.running, "2.0.0"); err != nil || len(c.trashed) != 0 || len(c.started) != 1 {
			t.Errorf("error %v, Trash %q, started %q", err, c.trashed, c.started)
		}
	})
	t.Run("unknown where it comes from", func(t *testing.T) {
		c := newMoveCase(t)
		c.from = ""
		if err := macMoveBundle(c.running, "2.0.0"); err != nil || len(c.trashed) != 0 || len(c.started) != 1 {
			t.Errorf("error %v, Trash %q, started %q", err, c.trashed, c.started)
		}
	})
	t.Run("not in a temporary place", func(t *testing.T) {
		c := newMoveCase(t)
		macLooseDirs = func() map[string]string { return nil }
		if err := macMoveBundle(c.from, "2.0.0"); !errors.Is(err, errMoveFailed) || listDir(t, c.apps) != "" {
			t.Errorf("error %v, folder %q", err, listDir(t, c.apps))
		}
	})
	t.Run("a damaged copy", func(t *testing.T) {
		c := newMoveCase(t)
		old := versionBundle(t, c.apps, macBundleID, "2.0.0-test.4")
		os.WriteFile(filepath.Join(c.running, "Contents", "MacOS", "poecrew"), []byte("x"), 0o755)
		if err := macMoveBundle(c.running, "2.0.0"); err == nil || listDir(t, c.apps) != "Crew.app" || !strings.Contains(program(t, old), "test.4") || len(c.started)+len(c.trashed) != 0 {
			t.Errorf("error %v, folder %s, Trash %q, started %q", err, listDir(t, c.apps), c.trashed, c.started)
		}
	})
	t.Run("no administrator", func(t *testing.T) {
		c := newMoveCase(t)
		os.Chmod(c.apps, 0o555)
		defer os.Chmod(c.apps, 0o755)
		own := filepath.Join(t.TempDir(), "Applications") // not there yet
		macAppDirs = func() []string { return []string{c.apps, own} }
		if err := macMoveBundle(c.running, "2.0.0"); err != nil || listDir(t, own) != "Crew.app" {
			t.Errorf("error %v", err)
		}
	})
}

// Dragged from the disk image to "Downloads" in the Finder: macOS runs it right there, and it can move just the same.
func TestMacMoveFromDownloads(t *testing.T) {
	c := newMoveCase(t)
	originalOf = func(string) string { t.Error("asked macOS for the original of an app that is no copy"); return "" }
	os.Mkdir(c.from+".prev", 0o755) // left by an update
	os.WriteFile(filepath.Join(filepath.Dir(c.from), "notes.txt"), nil, 0o644)
	if err := macMoveBundle(c.from, "2.0.0"); err != nil {
		t.Fatal(err)
	}
	if listDir(t, c.apps) != "Crew.app" || len(c.started) != 1 || len(c.trashed) != 1 || c.trashed[0] != c.from {
		t.Errorf("folder %s, started %q, Trash %q", listDir(t, c.apps), c.started, c.trashed)
	}
	if got := listDir(t, filepath.Dir(c.from)); got != "notes.txt" {
		t.Errorf("left in Downloads: %s", got)
	}
}

func TestMacLoose(t *testing.T) {
	t.Setenv("HOME", "/Users/x")
	for p, want := range map[string]string{
		"/Users/x/Downloads/Crew.app": "downloads", "/Users/x/Downloads/a/Crew 2.app": "downloads", "/Users/x/Desktop/Crew.app": "desktop",
		"/Users/x/Downloads2/Crew.app": "", "/Users/x/Applications/Crew.app": "", "/Applications/Crew.app": "", "/Users/x/Games/Crew.app": "", "": "",
		"/private/var/folders/x/T/AppTranslocation/1-2/d/Crew.app": "",
	} {
		if got := macLoose(p); got != want {
			t.Errorf("macLoose(%q) = %q, want %q", p, got, want)
		}
	}
}

// Only one app per settings, wherever the second bundle lies; the first is asked to show its window.
func TestMacSingleInstance(t *testing.T) {
	if s := os.Getenv("POECREW_TEST_INSTANCE"); s != "" { // the second app, a process of its own
		if singleInstance(s) {
			os.Exit(3)
		}
		os.Exit(0)
	}
	s := filepath.Join(t.TempDir(), "settings.json")
	if !singleInstance(s) {
		t.Fatal("the first app does not start")
	}
	defer func() { instanceLock.Close(); instanceLock = nil }()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestMacSingleInstance$")
	cmd.Env = append(os.Environ(), "POECREW_TEST_INSTANCE="+s)
	if err := cmd.Run(); err != nil {
		t.Errorf("a second app starts next to the first: %v", err)
	}
	select {
	case <-showReq:
	case <-time.After(3 * time.Second):
		t.Error("the first app was not asked to show its window")
	}
}

// The disk image is a place an app cannot stay in either.
func TestMacInPassing(t *testing.T) {
	d := t.TempDir()
	for p, want := range map[string]bool{
		"": false, d: false, "/Applications": false,
		"/private/var/folders/x/T/AppTranslocation/1-2/d/Crew.app": true,
		"/System/Library": true, // a volume nobody can write to
	} {
		if got := inPassing(p); got != want {
			t.Errorf("inPassing(%q) = %v", p, got)
		}
	}
}
