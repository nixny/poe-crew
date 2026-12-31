package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPickGameLog(t *testing.T) {
	dir := t.TempDir()
	mk := func(game, content string, age time.Duration) string {
		p := filepath.Join(dir, game, "logs", "Client.txt")
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(content), 0o600)
		ts := time.Now().Add(-age)
		os.Chtimes(p, ts, ts)
		return p
	}
	poe1 := mk("Path of Exile", `Generating level 1 area "1_1_1" with seed 1`+"\n", 0)
	old := mk("Old PoE2", `Generating level 1 area "G1_1" with seed 1`+"\n", time.Hour)
	cur := mk("Path of Exile 2", `Generating level 77 area "C_G2_3" with seed 9`+"\n", time.Minute)
	got := PickGameLog(gameDirsToLogs([]string{
		filepath.Dir(filepath.Dir(poe1)), filepath.Dir(filepath.Dir(old)), filepath.Dir(filepath.Dir(cur)), filepath.Join(dir, "missing"),
	}))
	if got != cur {
		t.Fatalf("picked %q, want %q", got, cur)
	}
	maps := mk("steam/Path of Exile 2", `Generating level 80 area "MapPit" with seed 1`+"\n"+`Generating level 70 area "HideoutCanal" with seed 1`+"\n", 0)
	if got := PickGameLog([]string{poe1, old, cur, maps}); got != maps {
		t.Fatalf("endgame only: picked %q, want %q", got, maps)
	}
	if FindGameLog(old) != old {
		t.Fatal("user setting ignored")
	}
}
