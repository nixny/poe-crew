//go:build darwin && cgo

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"poecrew/app/core"
)

// Every key the app lets the player choose has a Mac key code, except F21–F24 (a Mac has none).
func TestMacKeyCodes(t *testing.T) {
	var keys []string
	for c := 'A'; c <= 'Z'; c++ {
		keys = append(keys, string(c))
	}
	for c := '0'; c <= '9'; c++ {
		keys = append(keys, string(c))
	}
	for n := 1; n <= 20; n++ {
		keys = append(keys, "F"+strconv.Itoa(n))
	}
	seen := map[int]string{}
	for _, k := range keys {
		code, ok := macKeyCodes[k]
		if !ok {
			t.Errorf("no key code for %s", k)
			continue
		}
		if other, dup := seen[code]; dup {
			t.Errorf("%s and %s share the key code %#x", k, other, code)
		}
		seen[code] = k
	}
	if _, _, ok := macKey(hotkey{Shift: true, Key: "F21"}); ok {
		t.Error("F21 taken on a Mac")
	}
}

// A link somebody else wrote may open a page in the browser and nothing else.
func TestMacIsWeb(t *testing.T) {
	for u, want := range map[string]bool{
		"https://poe.ninja/poe2/builds": true, "http://example.org": true, "HTTPS://EXAMPLE.ORG/a": true,
		"smb://server/share": false, "file:///Applications/Calculator.app": false, "javascript:alert(1)": false,
		"discord://-/invite/x": false, "x-apple.systempreferences:": false, "https:": false, "//example.org": false, "": false,
	} {
		if got := macIsWeb(u); got != want {
			t.Errorf("%q: %v", u, got)
		}
	}
}

// What the build script puts into the linker's options is refused when it could start another option.
func TestMacBuildRefuses(t *testing.T) {
	for name, c := range map[string]struct{ version, webhook, support string }{
		"version": {"2.0 -X main.x=y", "", ""},
		"webhook": {"2.0.0", "https://example.org/a -X main.x=y", ""},
		"support": {"2.0.0", "https://example.org/a", "https://example.org/\"b"},
	} {
		cmd := exec.Command("bash", "../mac/build.sh", c.version, t.TempDir())
		cmd.Env = append(os.Environ(), "POECREW_REPORT_WEBHOOK="+c.webhook, "POECREW_SUPPORT_URL="+c.support, "PATH=/usr/bin:/bin")
		if c.webhook == "" {
			cmd.Env = append(cmd.Env, "POECREW_REPORT_WEBHOOK=https://example.org/a")
		}
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "refused:") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestMacKeyDefaults(t *testing.T) {
	for name, s := range defaultHotkeys() {
		k, err := parseHotkey(s)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		code, mods, ok := macKey(k)
		want := macCmd | macOption
		if name == "item" || name == "glance" { // many letters with ⌥⌘ belong to drawing programs
			want = macControl | macOption
		} else if name == "craft" { // the simplest: it is Crew's only while the game is in front
			want = macOption
		}
		if !ok || mods != want {
			t.Errorf("%s = %s: code %#x mods %#x ok %v", name, s, code, mods, ok)
		}
	}
	if _, mods, _ := macKey(hotkey{Ctrl: true, Shift: true, Key: "K"}); mods != macControl|macShift {
		t.Errorf("Ctrl+Shift: mods %#x", mods)
	}
}

func TestAppBundle(t *testing.T) {
	if b := appBundle("/Applications/Crew.app/Contents/MacOS/poecrew"); b != "/Applications/Crew.app" {
		t.Errorf("bundle = %q", b)
	}
	if b := appBundle("/tmp/build/poecrew"); b != "" {
		t.Errorf("a program outside a bundle gave %q", b)
	}
}

// The uninstall never touches the home folder or the root, whatever data folder it is given.
func TestMacUninstallRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{"/", home, home + "/"} {
		if err := macUninstall(d, "/tmp/build/poecrew"); err == nil {
			t.Errorf("%q was accepted", d)
		}
	}
}

// An empty data folder means: leave the folder alone; a program outside a bundle is left alone too.
func TestMacUninstallNothing(t *testing.T) {
	if err := macUninstall("", "/tmp/build/poecrew"); err != nil {
		t.Fatal(err)
	}
}

// Uninstalling takes along what an update left next to the app and what macOS keeps for it in the library, and nothing
// that only looks similar.
func TestMacUninstallLeavesNothing(t *testing.T) {
	const id = "io.github.nixny.poecrew.gotest" // not the app's own: "defaults" works on the real preferences
	home := t.TempDir()
	put := func(p ...string) string {
		f := filepath.Join(append([]string{home}, p...)...)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	gone := []string{
		put("Library", "WebKit", id, "WebsiteData", "x"), put("Library", "Caches", id, "WebKit", "x"),
		put("Library", "HTTPStorages", id, "x"), put("Library", "HTTPStorages", id+".binarycookies"),
		put("Library", "HTTPStorages", id+".binarycookies_tmp_1.dat"), put("Library", "Preferences", id+".plist"),
	}
	stay := []string{put("Library", "WebKit", id+"2", "x"), put("Library", "Preferences", id+".other.plist"), put("Library", "Caches", "x")}
	if out, err := macSweep(999999, home, id).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	exe := put("Applications", "Crew.app", "Contents", "MacOS", "poecrew")
	gone = append(gone, put("Applications", "Crew.app.prev", "Contents", "x"), put("Applications", "Crew.app.bad", "x"))
	stay = append(stay, put("Applications", "Other.app", "x"))
	var trashed []string
	defer func() { toTrash = macTrash }()
	toTrash = func(p string) error { trashed = append(trashed, filepath.Base(p)); return nil }
	if err := macUninstall("", exe); err != nil { // no data folder of its own: the real library is not touched either
		t.Fatal(err)
	}
	if len(trashed) != 1 || trashed[0] != "Crew.app" {
		t.Errorf("to the Trash: %q", trashed)
	}
	for _, f := range gone {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("still there: %s", f)
		}
	}
	for _, f := range stay {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("gone too: %s", f)
		}
	}
}

// An app that macOS runs from a read-only copy (downloaded, started where it was unpacked): what goes to the Trash is the
// bundle it comes from. If that is not possible the data goes all the same, no error is given (the app has to end), and
// a message says what is left once it has.
func TestMacUninstallFromCopy(t *testing.T) {
	defer func(s [2]string) {
		toTrash, originalOf, libraryID, macSay = macTrash, macOriginal, macBundleID, s
	}(macSay)
	libraryID = "io.github.nixny.poecrew.gotest"
	const exe = "/private/var/folders/x/T/AppTranslocation/1-2/d/Crew.app/Contents/MacOS/poecrew"
	const from = "/Users/x/Downloads/Crew 2.app"
	for _, c := range []struct {
		name, from string
		no         string // what cannot go to the Trash
		data, fail bool
		want       string
	}{
		{"the bundle it comes from", from, "", true, false, from + " data"},
		{"macOS does not let the app", from, from, true, false, "data"},
		{"unknown where it comes from", "", "", true, false, "data"},
		{"the data stays", from, "data", true, true, from},
		{"settings elsewhere, nothing gone", from, from, false, true, ""},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		data := ""
		if c.data {
			data = filepath.Join(home, "PoE Crew")
			os.Mkdir(data, 0o755)
		}
		macSay = [2]string{"/usr/bin/true", "/usr/bin/true"}
		originalOf = func(string) string { return c.from }
		var trashed []string
		toTrash = func(p string) error {
			if p == data {
				p = "data"
			}
			if p == c.no {
				return errors.New("not allowed")
			}
			trashed = append(trashed, p)
			return nil
		}
		if err := macUninstall(data, exe); (err != nil) != c.fail {
			t.Errorf("%s: error %v", c.name, err)
		}
		if got := strings.Join(trashed, " "); got != c.want {
			t.Errorf("%s: to the Trash %q, want %q", c.name, got, c.want)
		}
	}
}

// The message about a bundle that stays: shown in the Finder if it is known where it is, then said in the player's
// language, and only once the app has ended.
func TestMacSayLeft(t *testing.T) {
	defer func(s [2]string) { macSay = s }(macSay)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	for i, n := range []string{"open", "osascript"} {
		macSay[i] = filepath.Join(dir, n)
		os.WriteFile(macSay[i], []byte("#!/bin/sh\nfor a; do printf '%s|' \""+n+":$a\" >> '"+out+"'; done\n"), 0o755)
	}
	for _, c := range []struct {
		bundle     string
		de         bool
		has, hasnt string
	}{
		{"/Users/x/Down loads/Crew.app", true, "open:-R|open:/Users/x/Down loads/Crew.app|osascript:-e|", "Meist"},
		{"", true, "Meist liegt sie unter „Downloads“.", "open:"},
		{"/Users/x/Crew.app", false, "The Finder shows it to you.", "Finder zeigt"},
		{"", false, "It is usually in “Downloads”.", "open:"},
		{"/System/Library/CoreServices/Finder.app", true, "lösch die DMG", "Papierkorb"}, // a volume nobody can write to, like a disk image
		{"/System/Library/CoreServices/Finder.app", false, "delete the .dmg file", "Trash"},
	} {
		os.Remove(out)
		if b, err := macSayLeft(999999, c.bundle, c.de).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		b, _ := os.ReadFile(out)
		if s := string(b); !strings.Contains(s, c.has) || strings.Contains(s, c.hasnt) {
			t.Errorf("%q %v: %s", c.bundle, c.de, s)
		}
	}

	alive := exec.Command("/bin/sleep", "0.6")
	alive.Start()
	os.Remove(out)
	cmd := macSayLeft(alive.Process.Pid, "", false)
	cmd.Start()
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(out); err == nil {
		t.Error("said while the app still runs")
	}
	alive.Wait()
	cmd.Wait()
	if _, err := os.Stat(out); err != nil {
		t.Error("not said after the app ended")
	}
}

// At login the app starts from where it is, never from the copy macOS made of it.
func TestAutostartProgram(t *testing.T) {
	defer func() { originalOf = macOriginal }()
	for _, c := range [][3]string{
		{"/Applications/Crew.app/Contents/MacOS/poecrew", "", "/Applications/Crew.app/Contents/MacOS/poecrew"},
		{"/private/var/T/AppTranslocation/1-2/d/Crew.app/Contents/MacOS/poecrew", "/Users/x/Downloads/Crew 2.app", "/Users/x/Downloads/Crew 2.app/Contents/MacOS/poecrew"},
		{"/private/var/T/AppTranslocation/1-2/d/Crew.app/Contents/MacOS/poecrew", "", ""},
	} {
		originalOf = func(string) string { return c[1] }
		if got, err := autostartProgram(c[0]); got != c[2] || (err != nil) != (c[2] == "") {
			t.Errorf("%s: %q, %v", c[0], got, err)
		}
	}
}

// An app that was moved takes its autostart along; an entry with other settings and one that is not there stay so.
func TestFollowAutostart(t *testing.T) {
	const was, is, set = "/Users/a/Downloads/Crew.app/Contents/MacOS/poecrew", "/Applications/Crew.app/Contents/MacOS/poecrew", "/Users/a&b/PoE Crew/settings.json"
	for _, c := range []struct{ name, before, want string }{
		{"moved", launchAgent(was, set), launchAgent(is, set)},
		{"still there", launchAgent(is, set), launchAgent(is, set)},
		{"other settings", launchAgent(was, "/x/settings.json"), launchAgent(was, "/x/settings.json")},
		{"switched off", "", ""},
	} {
		t.Setenv("HOME", t.TempDir())
		if c.before != "" {
			os.MkdirAll(filepath.Dir(launchAgentPath()), 0o755)
			os.WriteFile(launchAgentPath(), []byte(c.before), 0o644)
		}
		followAutostart(is, set)
		if got, _ := os.ReadFile(launchAgentPath()); string(got) != c.want {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}

// The system's function is there, and names a bundle that is no copy as its own original.
func TestMacOriginal(t *testing.T) {
	b, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b = filepath.Join(b, "Crew ü.app")
	os.Mkdir(b, 0o755)
	got := macOriginal(b)
	want, _ := os.Stat(b)
	if is, err := os.Stat(got); err != nil || !os.SameFile(is, want) { // the system may spell an umlaut in another way
		t.Errorf("%q, want %q", got, b)
	}
}

// The LaunchAgent is a valid property list with the program, -tray and the settings, special characters escaped.
func TestLaunchAgent(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/agent.plist"
	os.WriteFile(p, []byte(launchAgent("/Applications/Crew.app/Contents/MacOS/poecrew", "/Users/a&b/PoE Crew/settings.json")), 0o600)
	out, err := exec.Command("/usr/bin/plutil", "-lint", p).CombinedOutput()
	if err != nil {
		t.Fatalf("plutil: %v %s", err, out)
	}
	b, _ := os.ReadFile(p)
	for _, want := range []string{"<string>-tray</string>", "a&amp;b/PoE Crew/settings.json", "<key>RunAtLoad</key><true/>"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q", want)
		}
	}
}

// A window ends with its app, also when the app ended before the window looked for it.
func TestExitWithParent(t *testing.T) {
	for name, app := range map[string]string{ // the shell stands for the app: it starts the window and ends
		"while it runs": `"$0" -test.run='^TestExitWithParentChild$' >/dev/null 2>&1 & echo $!; sleep 2`,
		"at its start":  `ORPHAN=1 "$0" -test.run='^TestExitWithParentChild$' >/dev/null 2>&1 & echo $!`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ready := filepath.Join(t.TempDir(), "ready")
			cmd := exec.Command("/bin/sh", "-c", app, os.Args[0])
			cmd.Env = append(os.Environ(), "EXIT_WITH_PARENT="+ready)
			out, err := cmd.Output()
			pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
			if err != nil || pid < 2 {
				t.Fatalf("no window: %q %v", out, err)
			}
			for end := time.Now().Add(20 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(end) {
					syscall.Kill(pid, syscall.SIGKILL)
					t.Fatal("the window is still there without its app")
				}
			}
			if _, err := os.Stat(ready); err != nil {
				t.Fatal("the window ended before it looked for its app")
			}
		})
	}
}

func TestExitWithParentChild(t *testing.T) {
	ready := os.Getenv("EXIT_WITH_PARENT")
	if ready == "" {
		t.Skip("only as the window of TestExitWithParent")
	}
	for os.Getenv("ORPHAN") != "" && os.Getppid() != 1 {
		time.Sleep(10 * time.Millisecond)
	}
	os.WriteFile(ready, nil, 0o600)
	exitWithParent()
}

// Logging out sends SIGTERM: the app then writes its settings and ends cleanly. If quitting hangs, a second SIGTERM
// ends it. Both need a process of their own, which is this test binary again (TestEndOnTermChild).
func TestEndOnTerm(t *testing.T) {
	for _, mode := range []string{"clean", "hangs"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestEndOnTermChild$")
			cmd.Env = append(os.Environ(), "POECREW_TEST_TERM="+mode, "POECREW_TEST_DIR="+dir)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			t.Cleanup(func() { cmd.Process.Kill() })
			for i := 0; ; i++ {
				if _, err := os.Stat(dir + "/ready"); err == nil {
					break
				}
				if i > 200 {
					t.Fatal("the other process did not start")
				}
				time.Sleep(50 * time.Millisecond)
			}
			cmd.Process.Signal(syscall.SIGTERM)
			if mode == "hangs" {
				select {
				case err := <-done:
					t.Fatalf("ended although quitting hangs: %v", err)
				case <-time.After(500 * time.Millisecond):
				}
				cmd.Process.Signal(syscall.SIGTERM)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("did not end cleanly: %v", err)
				}
			case <-time.After(termWait - time.Second):
				t.Fatal("still running")
			}
			if _, err := os.Stat(dir + "/settings.json"); mode == "clean" && err != nil {
				t.Errorf("settings not written: %v", err)
			}
		})
	}
}

func TestEndOnTermChild(t *testing.T) {
	mode, dir := os.Getenv("POECREW_TEST_TERM"), os.Getenv("POECREW_TEST_DIR")
	if mode == "" {
		t.Skip("only as the other process of TestEndOnTerm")
	}
	a := &app{settingsPath: dir + "/settings.json", set: &core.Settings{Lang: "de"}, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	if mode == "hangs" {
		a.mu.Lock()
	}
	a.endOnTerm()
	os.WriteFile(dir+"/ready", nil, 0o600)
	time.Sleep(20 * time.Second)
	os.Exit(3)
}
