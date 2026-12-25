package core

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// GameRunning tells whether Path of Exile runs on the Mac: any process whose name contains "PathOfExile" or
// "Path of Exile" (Steam and the standalone client). ok is false if the process list could not be read.
// Adapted from the 1.x companion (companion/sys_darwin.go).
func GameRunning() (running, ok bool) {
	pids, ok := gameProcs()
	return len(pids) > 0, ok
}

// gameProcs returns the process IDs of the running game; ok is false if ps could not be run.
func gameProcs() (pids []string, ok bool) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,comm=").Output()
	if err != nil {
		return nil, false
	}
	for _, l := range strings.Split(string(out), "\n") {
		pid, path, found := strings.Cut(strings.TrimSpace(l), " ")
		if found && isGameName(filepath.Base(strings.TrimSpace(path))) {
			pids = append(pids, pid)
		}
	}
	return pids, true
}

func isGameName(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "pathofexile") || strings.Contains(low, "path of exile")
}
