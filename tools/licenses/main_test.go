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
	for _, s := range []string{"\n" + goItself + "\n", "\ntailscale.com\n", "/webviewloader/sdk\n", "Microsoft Corporation", "/zstd/internal/xxhash\n", "github.com/repoe-fork/poe2 "} {
		if !strings.Contains(string(want), s) {
			t.Errorf("missing: %q", s)
		}
	}
	// the dashboard's page of licences cuts the file at these lines: names, then their text (server/web/app.js)
	parts := strings.Split(string(want), "\n"+strings.Repeat("=", 80)+"\n")
	if len(parts) < 2 || parts[0] != head {
		t.Fatalf("%d parts, the first one: %q", len(parts), parts[0])
	}
	line := "\n" + strings.Repeat("-", 80) + "\n"
	for _, part := range parts[1:] {
		names, text, ok := strings.Cut(part, line+"\n")
		if !ok || names == "" || strings.Contains(names, "\n\n") || strings.TrimSpace(text) == "" || strings.Contains(text, line) {
			t.Errorf("not names, line, text: %.200q", part)
		}
	}
	// the list is only right for programs built like this
	for _, f := range []string{"app/mac/build.sh", "app/windows/build.sh", "docker/Dockerfile", ".github/workflows/release.yml", ".github/workflows/install-test.yml"} {
		b, err := os.ReadFile(filepath.Join(root, f))
		if n := strings.Count(string(b), "go build "); err != nil || n == 0 || n != strings.Count(string(b), "go build -tags "+buildTags+" ") {
			t.Errorf("%s: %d times go build, not each with -tags %s (%v)", f, n, buildTags, err)
		}
	}
}
