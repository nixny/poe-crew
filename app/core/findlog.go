package core

// Finding Path of Exile 2's log file (Client.txt). Adapted from the 1.x companion, which handles Steam libraries on
// other drives and the standalone client. The candidate folders come from findlog_windows.go; this part only picks
// the right file: it must exist, be a PoE 2 log (its folder's name, or PoE 2 area IDs such as "G1_1" or "C_G2_3"), and among
// several the most recently written one wins (the one the game currently uses).

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var rePoE2Area = regexp.MustCompile(`area "(G\d+_|C_G\d+_|P\d+_)`)

// gameDirsToLogs turns game folders into the log files they may contain.
func gameDirsToLogs(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		for _, f := range []string{filepath.Join(d, "logs", "Client.txt"), filepath.Join(d, "logs", "LatestClient.txt")} {
			k := strings.ToLower(f)
			if !seen[k] {
				seen[k] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// PickGameLog returns the newest existing file among candidates that looks like a PoE 2 log, or "".
func PickGameLog(candidates []string) string {
	best, bestTime := "", time.Time{}
	for _, p := range candidates {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || !looksPoE2(p) {
			continue
		}
		if st.ModTime().After(bestTime) {
			best, bestTime = p, st.ModTime()
		}
	}
	return best
}

// looksPoE2 tells whether p is a PoE 2 log. The game's own folder says so by its name. Only elsewhere are the last 2 MB
// searched for PoE 2 area IDs, which a PoE 1 log never has: who plays in the endgame has nothing but maps and hideouts
// there, whose names do not tell the two games apart, and the log was "missing" with the game running (31.12.).
func looksPoE2(p string) bool {
	if strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(p))), "Path of Exile 2") {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	f.Seek(max(st.Size()-2<<20, 0), io.SeekStart)
	b, _ := io.ReadAll(io.LimitReader(f, 2<<20))
	return rePoE2Area.Match(b)
}

// FindGameLog returns the game's log file: the one set by the user if it exists, else the best candidate.
func FindGameLog(userPath string) string {
	if userPath != "" {
		if st, err := os.Stat(userPath); err == nil && !st.IsDir() {
			return userPath
		}
	}
	return PickGameLog(gameDirsToLogs(gameDirs()))
}
