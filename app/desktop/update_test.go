package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"poecrew/app/core"
)

// TestUpdateHooks: a platform that sets its own update hooks (the Mac app bundle) gets them used for installing,
// for the start guard and for the restart, and the app page offers self-update there.
func TestUpdateHooks(t *testing.T) {
	a := testApp(t)
	target := filepath.Join(t.TempDir(), "Crew.app")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	oldAsset, oldTarget, oldApply, oldRestart := updateAsset, updateTarget, applyStaged, restartSelf
	t.Cleanup(func() {
		updateAsset, updateTarget, applyStaged, restartSelf = oldAsset, oldTarget, oldApply, oldRestart
	})
	var applied string
	updateAsset = func() string { return "poecrew-app-mac.zip" }
	updateTarget = func() (string, error) { return target, nil }
	applyStaged = func(tgt, dir, asset, running string) (string, error) { // nothing waiting
		applied = tgt
		if asset != "poecrew-app-mac.zip" || running != a.version {
			t.Fatalf("applyStaged asked for %q over version %q", asset, running)
		}
		return "", nil
	}
	restartSelf = func() error { t.Fatal("restart without an update"); return nil }

	if assetName() != "poecrew-app-mac.zip" {
		t.Fatalf("asset %q", assetName())
	}
	if g := a.guard(); g.Exe != target {
		t.Fatalf("guard watches %q, want the bundle", g.Exe)
	}
	a.updateAtStart()
	if applied != target {
		t.Fatalf("applyStaged got %q", applied)
	}
	a.guard().Started()
}

// A version that did not start on this computer and was taken back is not fetched and installed again; and a version
// that already waits is not downloaded a second time (review 24.12.).
func TestUpdateSkipsWhatFailedAndWhatWaits(t *testing.T) {
	a := testApp(t)
	target := filepath.Join(t.TempDir(), "app.exe")
	os.WriteFile(target, []byte("broken"), 0o755)
	os.WriteFile(target+".prev", []byte("good"), 0o755)
	oldAsset, oldTarget, oldApply, oldRestart := updateAsset, updateTarget, applyStaged, restartSelf
	t.Cleanup(func() {
		updateAsset, updateTarget, applyStaged, restartSelf = oldAsset, oldTarget, oldApply, oldRestart
	})
	restarts := 0
	updateAsset = func() string { return "poecrew-app-windows-amd64.exe" }
	updateTarget = func() (string, error) { return target, nil }
	applyStaged = func(tgt, dir, asset, running string) (string, error) { return "", nil }
	restartSelf = func() error { restarts++; return errors.New("test: stay") }
	a.set.JustUpdated = "2.0.9"
	os.MkdirAll(a.stagingDir(), 0o700) // there since the download
	a.updateAtStart()
	a.updateAtStart()
	if restarts != 0 {
		t.Fatal("went back too early")
	}
	a.updateAtStart() // the third start in a row that never got going
	if restarts != 1 || a.set.SkipUpdate != "2.0.9" || a.set.JustUpdated != "" {
		t.Fatalf("after going back: %d restarts, skip %q, just updated %q", restarts, a.set.SkipUpdate, a.set.JustUpdated)
	}
	if b, _ := os.ReadFile(target); string(b) != "good" {
		t.Fatalf("the program is %q", b)
	}

	// What waits already is not fetched again: no request goes out (the client would fail the test).
	dir := a.stagingDir()
	os.MkdirAll(dir, 0o700)
	p := core.StagedPath(dir, "poecrew-app-windows-amd64.exe")
	os.WriteFile(p, []byte("x"), 0o755)
	os.WriteFile(p+".version", []byte("2.1.0"), 0o600)
	hc := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("downloaded again what already waits")
		return nil, errors.New("no")
	})}
	a.download(hc, &core.Update{Version: "2.1.0", FileName: "poecrew-app-windows-amd64.exe"})
	if a.updateReady != "2.1.0" || a.updateBusy {
		t.Fatalf("ready %q, busy %v", a.updateReady, a.updateBusy)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
