package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// The shortcut is a real one and names the program, also with a space and a letter of another language in its path.
func TestWriteShortcut(t *testing.T) {
	dir := t.TempDir()
	exe, lnk := filepath.Join(dir, "Spiele & mehr ü", "PoE Crew.exe"), filepath.Join(dir, "menu", "Crew.lnk")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("x"), 0o755)
	for range 2 { // a second time over the first
		if err := writeShortcut(lnk, exe); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(lnk)
	var want []byte
	for _, c := range windows.StringToUTF16("PoE Crew.exe")[:12] {
		want = append(want, byte(c), byte(c>>8))
	}
	if err != nil || len(b) < 76 || b[0] != 0x4C || !bytes.Contains(b, want) {
		t.Fatalf("%v: %d bytes", err, len(b))
	}
}
