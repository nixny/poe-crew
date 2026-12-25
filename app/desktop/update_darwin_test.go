//go:build darwin && cgo

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"poecrew/app/core"
)

// macTestKey stands in for the project's release key in these tests; macSign signs with it the way
// `minisign -S -l -t <comment>` does.
var macTestKey = func() ed25519.PrivateKey {
	pub, sk, _ := ed25519.GenerateKey(rand.Reader)
	core.ProjectPublicKey = base64.StdEncoding.EncodeToString(append([]byte("Edpoecrew1"), pub...))
	return sk
}

func macSign(sk ed25519.PrivateKey, data []byte, comment string) string {
	sig := ed25519.Sign(sk, data)
	global := ed25519.Sign(sk, append(append([]byte(nil), sig...), comment...))
	return "untrusted comment: signature\n" + base64.StdEncoding.EncodeToString(append([]byte("Edpoecrew1"), sig...)) +
		"\ntrusted comment: " + comment + "\n" + base64.StdEncoding.EncodeToString(global) + "\n"
}

// fakeBundle builds a small signed app bundle with the given bundle id and returns its path.
func fakeBundle(t *testing.T, dir, id, marker string) string {
	t.Helper()
	app := filepath.Join(dir, "Crew.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>` + id + `</string>
	<key>CFBundleExecutable</key><string>poecrew</string>
	<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "poecrew"), []byte("#!/bin/sh\necho "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Skipf("codesign not usable here: %v: %s", err, out)
	}
	return app
}

// stage zips a bundle into the staging folder as the download would leave it.
func stage(t *testing.T, app, staging, version string) {
	t.Helper()
	os.MkdirAll(staging, 0o755)
	zip := filepath.Join(staging, macUpdateAsset+".new")
	if out, err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
		t.Fatalf("zip: %v: %s", err, out)
	}
	os.WriteFile(zip+".version", []byte(version+"\n"), 0o600)
	if stageKey == nil {
		old := core.ProjectPublicKey
		stageKey = macTestKey()
		t.Cleanup(func() { core.ProjectPublicKey, stageKey = old, nil })
	}
	data, _ := os.ReadFile(zip)
	os.WriteFile(zip+".minisig", []byte(macSign(stageKey, data, "poecrew "+version+" "+macUpdateAsset)), 0o600)
}

var stageKey ed25519.PrivateKey

func program(t *testing.T, app string) string {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "poecrew"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMacApplyStaged(t *testing.T) {
	root := t.TempDir()
	installed := fakeBundle(t, filepath.Join(root, "Applications"), macBundleID, "old")
	staging := filepath.Join(root, "updates")

	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0"); v != "" || err != nil {
		t.Fatalf("nothing staged: %q, %v", v, err)
	}

	stage(t, fakeBundle(t, filepath.Join(root, "build"), macBundleID, "new"), staging, "2.0.1")
	v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0")
	if err != nil || v != "2.0.1" {
		t.Fatalf("apply: %q, %v", v, err)
	}
	if !strings.Contains(program(t, installed), "new") {
		t.Fatal("the new bundle is not in place")
	}
	if !strings.Contains(program(t, installed+".prev"), "old") {
		t.Fatal("the old bundle is not kept as .prev")
	}
	for _, f := range []string{installed + ".new", filepath.Join(staging, macUpdateAsset+".new"), filepath.Join(staging, macUpdateAsset+".new.version")} {
		if _, err := os.Stat(f); err == nil {
			t.Fatalf("%s left behind", f)
		}
	}

	// A second update replaces the older .prev (a folder, not a file).
	stage(t, fakeBundle(t, filepath.Join(root, "build2"), macBundleID, "newer"), staging, "2.0.2")
	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0"); err != nil || v != "2.0.2" {
		t.Fatalf("second apply: %q, %v", v, err)
	}
	if !strings.Contains(program(t, installed+".prev"), "new") {
		t.Fatal(".prev should now hold the previous version")
	}
}

func TestMacApplyStagedRefuses(t *testing.T) {
	root := t.TempDir()
	installed := fakeBundle(t, filepath.Join(root, "Applications"), macBundleID, "old")
	staging := filepath.Join(root, "updates")

	stage(t, fakeBundle(t, filepath.Join(root, "other"), "com.example.other", "evil"), staging, "9.9.9")
	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0"); err == nil || v != "" {
		t.Fatalf("a foreign bundle was installed: %q, %v", v, err)
	}
	// A tampered bundle (changed after signing) is refused too.
	app := fakeBundle(t, filepath.Join(root, "tampered"), macBundleID, "new")
	os.WriteFile(filepath.Join(app, "Contents", "MacOS", "poecrew"), []byte("#!/bin/sh\necho changed\n"), 0o755)
	stage(t, app, staging, "9.9.9")
	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0"); err == nil || v != "" {
		t.Fatalf("a tampered bundle was installed: %q, %v", v, err)
	}
	// A good bundle without the project's signature, or one that is not newer than the running app, is refused before
	// it is unpacked (review 24.12.: the bundle check says "whole", not "ours").
	app = fakeBundle(t, filepath.Join(root, "unsigned"), macBundleID, "new")
	stage(t, app, staging, "2.0.1")
	os.Remove(filepath.Join(staging, macUpdateAsset+".new.minisig"))
	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.0"); err == nil || v != "" {
		t.Fatalf("an unsigned bundle was installed: %q, %v", v, err)
	}
	stage(t, app, staging, "2.0.1")
	if v, err := macApplyStaged(installed, staging, macUpdateAsset, "2.0.5"); err == nil || v != "" {
		t.Fatalf("an older bundle was installed over a newer app: %q, %v", v, err)
	}
	if !strings.Contains(program(t, installed), "old") {
		t.Fatal("the installed bundle was touched")
	}
	if _, err := os.Stat(filepath.Join(staging, macUpdateAsset+".new")); err == nil {
		t.Fatal("a refused update stays staged and would fail at every start")
	}
	if _, err := os.Stat(installed + ".new"); err == nil {
		t.Fatal("the unpack folder is left behind")
	}
}
