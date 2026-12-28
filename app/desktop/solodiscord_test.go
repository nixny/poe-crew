package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

// Discord's name and picture go to the solo server once for each sign-in. At every start of the app they used to
// replace the picture the player had chosen in the profile, and a week after a change the name.
func TestSoloKeepsTheOwnPictureAfterDiscord(t *testing.T) {
	var asked atomic.Int32
	var refuse atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if refuse.Load() && r.URL.Path == "/api/v2/me" { // the name was changed less than a week ago
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"name.too_soon"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	a := testApp(t)
	_, _, blobs := a.p2pPaths()
	sum, err := blobs.Put([]byte("\x89PNG\r\n\x1a\nfake picture"))
	if err != nil {
		t.Fatal(err)
	}
	a.solo = &core.SoloServer{URL: srv.URL}
	a.set.Server, a.set.Token, a.set.DiscordName, a.set.DiscordPic = "http://127.0.0.1:1", "tok", "nixny", sum
	start := func(what string, want int32) {
		t.Helper()
		asked.Store(0)
		a.soloDiscord()
		if got := asked.Load(); got != want {
			t.Fatalf("%s: the solo server was asked %d times, want %d", what, got, want)
		}
	}
	start("not reachable", 0)
	a.set.Server = srv.URL
	start("the first start that reaches it", 2)
	start("the start after it", 0)

	_, ch := fakeDiscord(t)
	redirect, state := startDiscord(t, a, ch)
	refuse.Store(true)
	asked.Store(0)
	callback(t, redirect, url.Values{"code": {"good"}, "state": {state}})
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.mu.Lock()
		given := a.set.SoloDiscord
		a.mu.Unlock()
		if given {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a new sign-in was not handed over")
		}
	}
	if got := asked.Load(); got != 2 {
		t.Fatalf("a new sign-in: the solo server was asked %d times, want 2", got)
	}
	start("after a name the server refused", 0)
}
