package main

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"poecrew/app/core"
)

// The download puts itself in place once: a newer one replaces what is there and keeps it as .prev, the same or an
// older one leaves it alone, one that does not run is replaced. What updates left beside the download goes with it.
func TestPlaceProgram(t *testing.T) {
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	for _, c := range []struct {
		name, there, thereVersion, want, prev string
	}{
		{"first time", "", "", "2.0.1", ""},
		{"older there", "old", "2.0.0", "2.0.1", "old"},
		{"same there", "same", "2.0.1", "same", ""},
		{"newer there", "new", "2.1.0", "new", ""},
		{"broken there", "broken", "", "2.0.1", "broken"},
	} {
		dir := t.TempDir()
		from, target := filepath.Join(dir, "Downloads", "poecrew(1).exe"), filepath.Join(dir, "Programs", "PoE Crew", "PoE Crew.exe")
		os.MkdirAll(filepath.Dir(from), 0o755)
		os.WriteFile(from, []byte("2.0.1"), 0o755)
		os.WriteFile(from+".prev", []byte("2.0.0"), 0o755)
		if c.there != "" {
			os.MkdirAll(filepath.Dir(target), 0o755)
			os.WriteFile(target, []byte(c.there), 0o755)
		}
		err := placeProgram(from, target, "2.0.1", func(string) (string, error) {
			if c.thereVersion == "" {
				return "", errors.New("does not run")
			}
			return c.thereVersion, nil
		})
		if err != nil || read(target) != c.want || read(target+".prev") != c.prev {
			t.Errorf("%s: %v, there is %q, before it %q", c.name, err, read(target), read(target+".prev"))
		}
		if read(from) != "2.0.1" {
			t.Errorf("%s: the download itself is the player's to delete", c.name)
		}
		if _, err := os.Stat(from + ".prev"); (err == nil) != (c.want != "2.0.1") {
			t.Errorf("%s: the update's rest beside the download: %v", c.name, err)
		}
	}
}

// Only a player's start installs: not a build of one's own, and not one with settings of its own.
func TestInstallsItself(t *testing.T) {
	usual, err := core.SettingsPath()
	if err != nil {
		t.Skip(err)
	}
	for _, c := range []struct {
		version, path string
		want          bool
	}{{"2.0.1", usual, true}, {"2.1.0-test.3", usual, true}, {"2.0.0-dev", usual, false}, {"2.0.1", filepath.Join(t.TempDir(), "settings.json"), false}} {
		if got := installsItself(c.version, c.path); got != c.want {
			t.Errorf("%s: %v", c.version, got)
		}
	}
}

// Both messages go once the player has seen them.
func TestInstallMessages(t *testing.T) {
	a := testApp(t)
	a.set.InstalledFrom = `C:\Users\x\Downloads\poecrew-app-windows-amd64.exe`
	n := a.changes.Load()
	a.askUninstall()
	st := a.handleState(nil, nil).(map[string]any)
	if st["installed_from"] != a.set.InstalledFrom || st["uninstall_asked"] != true || a.changes.Load() == n {
		t.Fatalf("shown: %v, %v", st["installed_from"], st["uninstall_asked"])
	}
	a.handleInstallSeen(httptest.NewRecorder(), postJSON("/api/install/seen", "{}"))
	a.handleUninstallAsked(httptest.NewRecorder(), postJSON("/api/uninstall/asked", "{}"))
	if st = a.handleState(nil, nil).(map[string]any); st["installed_from"] != "" || st["uninstall_asked"] != false {
		t.Fatalf("still shown: %v, %v", st["installed_from"], st["uninstall_asked"])
	}
}
