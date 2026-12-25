package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// gameDirs returns the folders on the Mac whose "logs" subfolder may hold the game's Client.txt, the one the running
// game has open first. macOS file names ignore case by default, so the ".../Logs" of the standalone client is found
// as ".../logs" too. Adapted from the 1.x companion (companion/sys_darwin.go).
func gameDirs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(logsDir string) {
		d := filepath.Dir(logsDir)
		if k := strings.ToLower(d); !seen[k] {
			seen[k] = true
			out = append(out, d)
		}
	}
	for _, f := range openGameLogs() {
		add(filepath.Dir(f))
	}
	home, _ := os.UserHomeDir()
	for _, pat := range []string{
		filepath.Join(home, "Library", "Caches", "com.GGG.*", "Logs"),
		filepath.Join(home, "Library", "Application Support", "*Path of Exile*", "logs"),
		filepath.Join(home, "Library", "Application Support", "Steam", "steamapps", "common", "Path of Exile 2", "logs"),
		filepath.Join(home, "Library", "Application Support", "Steam", "steamapps", "common", "Path of Exile 2", "*.app", "Contents", "*", "logs"),
		"/Applications/Path of Exile 2*.app/Contents/*/logs",
		filepath.Join(home, "Applications", "Path of Exile 2*.app", "Contents", "*", "logs"),
	} {
		dirs, _ := filepath.Glob(pat)
		for _, d := range dirs {
			add(d)
		}
	}
	return out
}

// openGameLogs returns the log files the running game has open: the surest way, wherever it is installed.
func openGameLogs() []string {
	pids, _ := gameProcs()
	if len(pids) == 0 {
		return nil
	}
	out, _ := exec.Command("/usr/sbin/lsof", "-n", "-P", "-Fn", "-p", strings.Join(pids, ",")).Output()
	var res []string
	for _, l := range strings.Split(string(out), "\n") {
		if f, ok := strings.CutPrefix(l, "n"); ok {
			if b := strings.ToLower(filepath.Base(f)); b == "client.txt" || b == "latestclient.txt" {
				res = append(res, f)
			}
		}
	}
	return res
}
