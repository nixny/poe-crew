package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"poecrew/app/core"
)

// Playing solo, the Discord name and picture the app knows go to its own solo server (wish from the Mac test).
func TestSoloGetsDiscordNameAndPicture(t *testing.T) {
	var mu sync.Mutex
	got := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.URL.Path] = b
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	a := testApp(t)
	pic := []byte("\x89PNG\r\n\x1a\nfake picture")
	_, _, blobs := a.p2pPaths()
	sum, err := blobs.Put(pic)
	if err != nil {
		t.Fatal(err)
	}
	a.solo = &core.SoloServer{URL: srv.URL}
	a.set.Server, a.set.Token, a.set.DiscordName, a.set.DiscordPic = srv.URL, "tok", "nixny", sum
	a.soloDiscord()

	mu.Lock()
	defer mu.Unlock()
	if !bytes.Contains(got["/api/v2/me"], []byte(`"nixny"`)) {
		t.Fatalf("name not sent: %q", got["/api/v2/me"])
	}
	if !bytes.Equal(got["/api/v2/me/avatar"], pic) {
		t.Fatalf("picture not sent: %q", got["/api/v2/me/avatar"])
	}
}
