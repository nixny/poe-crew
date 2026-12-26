package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLicenses: the file in the programs names everything by others that is inside them now.
func TestLicenses(t *testing.T) {
	root := filepath.Join("..", "..")
	want, err := licenses(root)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(root, outFile))
	if !bytes.Equal(got, want) {
		t.Errorf("%s is out of date. Write it anew: go run ./tools/licenses", outFile)
	}
	// what a list of modules alone would miss
	for _, s := range []string{"\n" + goItself + "\n", "\ntailscale.com\n", "/webviewloader/sdk\n", "Microsoft Corporation", "/zstd/internal/xxhash\n"} {
		if !strings.Contains(string(want), s) {
			t.Errorf("missing: %q", s)
		}
	}
}
