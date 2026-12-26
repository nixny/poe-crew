//go:build darwin && cgo

package main

// Self-update of the Mac app: the release file is a zip of the whole app bundle (Crew.app). The download and its
// minisign check run as on Windows (update.go); here the bundle is unpacked next to the installed one, checked, and
// swapped in at the next start. The old bundle stays as "Crew.app.prev", which StartGuard puts back if the new one
// does not start.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"poecrew/app/core"
)

const (
	macUpdateAsset = "poecrew-app-mac.zip"
	macBundleID    = "io.github.nixny.poecrew"
)

func init() {
	updateAsset = func() string {
		// Only Apple silicon is built (release.yml), and only an installed bundle can be replaced.
		if runtime.GOARCH != "arm64" {
			return ""
		}
		if _, err := macUpdateTarget(); err != nil {
			return ""
		}
		return macUpdateAsset
	}
	updateTarget = macUpdateTarget
	exe, err := os.Executable()
	if err == nil { // both stay so while the app runs
		passing, loose := inPassing(appBundle(exe)), macLoose(appBundle(exe))
		appCopy = func() bool { return passing }
		appLoose = func() string { return loose }
	}
	applyStaged = macApplyStaged
	restartSelf = macRestartSelf
}

// macUpdateTarget is the running app bundle (…/Crew.app).
func macUpdateTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	b := appBundle(exe)
	if b == "" {
		return "", errors.New("not started from an app bundle")
	}
	if inPassing(b) {
		// macOS runs a downloaded app from a read-only copy until it is moved, e.g. to Applications.
		return "", errors.New("the app runs from a temporary place; move Crew to Applications")
	}
	return b, nil
}

// macApplyStaged installs a downloaded bundle zip (stagingDir/poecrew-app-mac.zip.new) over target and returns its
// version, or "" if none is waiting. The zip is checked once more before (core.Staged: the project's signature, and
// newer than the running version); the bundle check below only says that it is whole, not whose it is.
func macApplyStaged(target, stagingDir, asset, running string) (string, error) {
	data, ver, err := core.Staged(stagingDir, asset, running)
	if err != nil || data == nil {
		return "", err
	}
	done := func() { core.ClearStaged(stagingDir, asset) }

	// Unpack next to the installed bundle, so the swap below is a rename in one folder. What is unpacked are the
	// bytes that were just checked.
	unpack := target + ".new"
	os.RemoveAll(unpack)
	defer os.RemoveAll(unpack)
	if err := os.Mkdir(unpack, 0o755); err != nil {
		return "", err
	}
	staged := filepath.Join(unpack, "update.zip")
	if err := os.WriteFile(staged, data, 0o600); err != nil {
		return "", err
	}
	out, err := exec.Command("/usr/bin/ditto", "-x", "-k", staged, unpack).CombinedOutput()
	os.Remove(staged)
	if err != nil {
		done() // a broken zip would fail at every start
		return "", fmt.Errorf("unpack: %v: %s", err, strings.TrimSpace(string(out)))
	}
	fresh, err := macCheckBundle(unpack)
	if err != nil {
		done()
		return "", err
	}

	prev := target + ".prev"
	os.RemoveAll(prev)
	if err := os.Rename(target, prev); err != nil {
		return "", err
	}
	if err := os.Rename(fresh, target); err != nil {
		os.Rename(prev, target) // put the old one back
		return "", err
	}
	done()
	return ver, nil
}

// macCheckBundle finds the one app bundle in dir and checks that it is ours and intact (bundle id, program file,
// signature).
func macCheckBundle(dir string) (string, error) {
	apps, _ := filepath.Glob(filepath.Join(dir, "*.app"))
	if len(apps) != 1 {
		return "", fmt.Errorf("the update holds %d app bundles, want 1", len(apps))
	}
	app := apps[0]
	if id := macPlist(app, "CFBundleIdentifier"); id != macBundleID {
		return "", fmt.Errorf("the update is not the Crew app (bundle id %q)", id)
	}
	if fi, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "poecrew")); err != nil || fi.Mode()&0o111 == 0 {
		return "", errors.New("the update has no program file")
	}
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", app).CombinedOutput(); err != nil {
		return "", fmt.Errorf("signature: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return app, nil
}

func macRestartSelf() error {
	bundle, err := macUpdateTarget()
	if err != nil {
		return err
	}
	return macStartWhenGone(bundle, os.Args[1:])
}

// macStartWhenGone starts the bundle once this process has ended: the new app would otherwise find the app lock still
// held, hand over to this one and quit.
func macStartWhenGone(bundle string, args []string) error {
	args = append([]string{"-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; b="$2"; shift 2; exec /usr/bin/open -n "$b" --args "$@"`,
		"restart", strconv.Itoa(os.Getpid()), bundle}, args...)
	cmd := exec.Command("/bin/sh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // not ended with this process group
	return cmd.Start()
}
