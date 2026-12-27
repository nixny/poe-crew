package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"poecrew/media"
)

// Every standard file is in the app, is the one the list names, and passes what the crew's own files have to pass.
func TestStdFiles(t *testing.T) {
	entries, err := webFS.ReadDir("web/std")
	if err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for _, e := range entries {
		left[e.Name()] = true
	}
	for _, it := range media.StdIn(nil) {
		b, err := webFS.ReadFile("web/std/" + it.File())
		if err != nil {
			t.Error(err)
			continue
		}
		delete(left, it.File())
		if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != it.Sum {
			t.Errorf("%s is another file than the list says", it.File())
		}
		ext, _, code := media.Check(it.Kind, bytes.Clone(b), media.Default)
		if code != "" || it.File() != it.ID+"."+ext {
			t.Errorf("%s: %q, a %s", it.File(), code, ext)
		}
	}
	for name := range left {
		t.Errorf("%s is in no list", name)
	}
}
