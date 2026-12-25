package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"poecrew/app/core"
)

// A file uploaded after the app fetched the crew's list plays at once: mediaSum asks for the list again when it does
// not know a file, but not at every card for a file that is gone (found by the Mac session, 24.12.: a new song
// played only up to five minutes later).
func TestNewServerFilePlaysAtOnce(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	h := sha256.Sum256(gif)
	sum := hex.EncodeToString(h[:])
	var lists atomic.Int32
	var listed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/crew/media":
			lists.Add(1)
			items := []core.MediaItem{}
			if listed.Load() {
				items = append(items, core.MediaItem{ID: "1", Kind: "gif", Slot: "gif_good", Name: "new", URL: "/media/c/" + sum + ".gif"})
			}
			json.NewEncoder(w).Encode(map[string]any{"media": items})
		case strings.HasPrefix(r.URL.Path, "/media/c/"):
			w.Write(gif)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := testApp(t)
	a.set.Server, a.set.Token = srv.URL, "t"
	a.refreshServerSounds(a.client()) // the list before the upload
	if got := lists.Load(); got != 1 {
		t.Fatalf("list fetched %d times, want 1", got)
	}
	listed.Store(true) // the creator uploads the file
	if got := a.mediaSum(sum); got != sum {
		t.Fatalf("the new file is not ready: %q", got)
	}
	if got := lists.Load(); got != 2 {
		t.Fatalf("list fetched %d times, want 2 (once more for the unknown file)", got)
	}
	// Known now: no further list. A file that is gone asks again only after soundMissWait.
	gone := strings.Repeat("ab", 32)
	if a.mediaSum(sum) != sum || a.mediaSum(gone) != "" || a.mediaSum(gone) != "" {
		t.Fatal("a known file must stay ready, a gone one must stay away")
	}
	if got := lists.Load(); got != 2 {
		t.Fatalf("list fetched %d times, want still 2 within the wait", got)
	}
}
