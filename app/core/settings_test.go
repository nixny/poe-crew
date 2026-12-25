package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestDamagedSettings: a damaged settings file does not stop the app; it is set aside and defaults are used.
// A byte order mark (as some editors write it) is not damage.
func TestDamagedSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("\xef\xbb\xbf{\"server\":\"https://x.example\"}"), 0o600)
	if s, err := LoadSettings(p); err != nil || s.Server != "https://x.example" {
		t.Fatalf("with BOM: %+v %v", s, err)
	}
	os.WriteFile(p, []byte(`{"server": "kaputt`), 0o600)
	s, err := LoadSettings(p)
	if !errors.Is(err, ErrSettingsBroken) || s == nil || !s.Overlay {
		t.Fatalf("damaged: %+v %v", s, err)
	}
	if _, err := os.Stat(p + ".broken"); err != nil {
		t.Fatal("damaged file was not kept")
	}
}
