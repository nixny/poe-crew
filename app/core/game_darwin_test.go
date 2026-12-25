package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsGameNameMac(t *testing.T) {
	for _, n := range []string{"PathOfExile", "PathOfExile_x64", "Path of Exile 2", "PathOfExileSteam"} {
		if !isGameName(n) {
			t.Errorf("%q not taken for the game", n)
		}
	}
	for _, n := range []string{"poecrew", "Steam", "Path", "exile"} {
		if isGameName(n) {
			t.Errorf("%q taken for the game", n)
		}
	}
}

// The standalone client writes ~/Library/Caches/com.GGG.<name>/Logs/Client.txt: found through gameDirs although
// the folder is spelled "Logs".
func TestGameDirsMacCaches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	logs := filepath.Join(home, "Library", "Caches", "com.GGG.PathOfExile2", "Logs")
	os.MkdirAll(logs, 0o700)
	f := filepath.Join(logs, "Client.txt")
	os.WriteFile(f, []byte(`2026/12/21 20:00:00 123 abc [DEBUG Client 1] Generating level 1 area "G1_1" with seed 1`+"\n"), 0o600)
	found := false // a running game's own log may be newer, so look in the candidates rather than at the pick
	for _, c := range gameDirsToLogs(gameDirs()) {
		found = found || sameFile(c, f)
	}
	if !found {
		t.Fatalf("%s not among the candidates %v", f, gameDirsToLogs(gameDirs()))
	}
	if !looksPoE2(f) {
		t.Fatal("the test log should look like PoE 2")
	}
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}
