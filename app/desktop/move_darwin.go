//go:build darwin && cgo

package main

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"poecrew/app/core"
)

func init() { moveApp = macMoveApp }

// Variables for the tests: nothing of theirs in the real folders, and no app started.
var (
	macAppDirs = func() []string {
		home, _ := os.UserHomeDir()
		return []string{"/Applications", filepath.Join(home, "Applications")}
	}
	macLooseDirs = func() map[string]string {
		home, _ := os.UserHomeDir()
		return map[string]string{"downloads": filepath.Join(home, "Downloads"), "desktop": filepath.Join(home, "Desktop")}
	}
	startMoved     = macStartWhenGone
	trashMovedWait = 30 * time.Second
	unpackedID     = func(bundle string) string { return macPlist(bundle, "CFBundleIdentifier") }
)

// inPassing tells whether the bundle is somewhere it cannot stay: macOS runs a read-only copy of it (isCopy), or it was
// started right from the disk image (.dmg).
func inPassing(bundle string) bool { return bundle != "" && (isCopy(bundle) || onReadOnly(bundle)) }

func onReadOnly(path string) bool {
	var st unix.Statfs_t
	return unix.Statfs(path, &st) == nil && st.Flags&unix.MNT_RDONLY != 0
}

// macLoose names the folder if the bundle lies in one that people tidy up ("" = it does not). Nobody is told to move an
// app from any other place, they may have put it there on purpose.
func macLoose(bundle string) string {
	if inPassing(bundle) {
		return ""
	}
	for name, dir := range macLooseDirs() {
		if strings.HasPrefix(bundle, dir+"/") {
			return name
		}
	}
	return ""
}

func macMoveApp(version string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return macMoveBundle(appBundle(exe), version)
}

// macMoveBundle copies the running bundle to "Applications", takes the unpacked one away and has the new one started.
//
// It copies what is running, not the file it comes from: macOS has checked exactly this and the player has let it run,
// and reading it needs no question about the "Downloads" folder. The new copy loses the mark of a downloaded file
// (quarantine), like an update the app installs itself: with it macOS would run it from a read-only copy again.
//
// A Crew of the same or an older version that is there already is replaced as by an update, the old one stays next to it
// as "Crew.app.prev" (core.StartGuard). Another app of that name, or a newer Crew, is not touched.
func macMoveBundle(running, version string) error {
	from := "" // where the player put it
	switch {
	case isCopy(running):
		from = originalOf(running)
	case macLoose(running) != "":
		from = running
	case !inPassing(running):
		return fmt.Errorf("%w: it does not lie in a temporary place", errMoveFailed)
	}
	dir := macAppDir()
	if dir == "" {
		return fmt.Errorf("%w: no folder for apps that can be written to", errMoveFailed)
	}
	target := filepath.Join(dir, "Crew.app")
	_, thereErr := os.Lstat(target)
	if thereErr == nil {
		if id := macPlist(target, "CFBundleIdentifier"); id != macBundleID {
			return fmt.Errorf("%w (bundle id %q)", errMoveExists, id)
		}
		if v := macPlist(target, "CFBundleShortVersionString"); core.VersionNewer(v, version) {
			return fmt.Errorf("%w: a newer Crew, %s", errMoveExists, v)
		}
	}

	fresh := target + ".new"
	os.RemoveAll(fresh)
	defer os.RemoveAll(fresh)
	if err := os.Mkdir(fresh, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second) // macOS may ask about "Downloads" here too
	defer cancel()
	if out, err := exec.CommandContext(ctx, "/usr/bin/ditto", running, filepath.Join(fresh, "Crew.app")).CombinedOutput(); err != nil {
		return fmt.Errorf("copy: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if err := unquarantine(fresh); err != nil {
		return fmt.Errorf("copy: %w", err)
	}
	app, err := macCheckBundle(fresh)
	if err != nil {
		return err
	}

	prev := target + ".prev"
	if thereErr == nil {
		os.RemoveAll(prev)
		if err := os.Rename(target, prev); err != nil {
			return err
		}
	}
	if err := os.Rename(app, target); err != nil {
		if thereErr == nil {
			os.Rename(prev, target)
		}
		return err
	}
	args := slices.DeleteFunc(slices.Clone(os.Args[1:]), func(s string) bool { return s == "-tray" || s == "--tray" }) // its window opens
	if err := startMoved(target, args); err != nil {
		return err
	}
	if from != "" {
		macTrashMoved(from, target)
	}
	return nil
}

// unquarantine takes the mark of a downloaded file off everything in dir (ditto keeps it, --noqtn or not).
func unquarantine(dir string) error {
	return filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := unix.Lremovexattr(p, "com.apple.quarantine"); err != nil && err != unix.ENOATTR {
			return fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		return nil
	})
}

// macTrashMoved takes away the unpacked bundle, so nobody starts the old one again. macOS may ask before an app touches
// "Downloads", even to read, and lets it wait for the answer: nothing outside the time limit may look at the file. A
// "no", or no answer for a while, leaves it there, and the app has moved all the same.
func macTrashMoved(from, target string) {
	done := make(chan error, 1)
	readID, trash := unpackedID, toTrash // it may run on after the time limit, when a test has put them back
	go func() {
		fi, err := os.Lstat(from)
		if err != nil {
			done <- err
			return
		}
		if now, err := os.Lstat(target); err == nil && os.SameFile(fi, now) { // unpacked right in "Applications", replaced already
			done <- nil
			return
		}
		if id := readID(from); id != macBundleID {
			done <- fmt.Errorf("it cannot be read or is another app (bundle id %q)", id)
			return
		}
		err = trash(from)
		if err == nil {
			macRemoveOld(from)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			log.Printf("move: the unpacked app stays: %v", err)
		}
	case <-time.After(trashMovedWait):
		log.Printf("move: the unpacked app stays, macOS got no answer")
	}
}

// macAppDir is the folder for apps: "Applications", or the player's own one in their home folder where they may not
// write to the common one (no administrator).
func macAppDir() string {
	for i, d := range macAppDirs() {
		if i > 0 {
			os.Mkdir(d, 0o700)
		}
		if dirExists(d) && unix.Access(d, unix.W_OK) == nil {
			return d
		}
	}
	return ""
}

// macPlist reads one value of a bundle's Info.plist, "" if it is not there.
func macPlist(bundle, key string) string {
	out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
