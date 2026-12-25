package server

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// After an update every browser must get the new dashboard files at once: each file has an ETag from its content
// and a repeat with that ETag answers 304.
func TestStaticETag(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/", "/app.js", "/crew.css", "/lang/de.json"} {
		res, err := http.Get(ts.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		tag := res.Header.Get("ETag")
		if res.StatusCode != 200 || tag == "" || res.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: status %d, etag %q, cache %q", path, res.StatusCode, tag, res.Header.Get("Cache-Control"))
		}
		req, _ := http.NewRequest("GET", ts.ts.URL+path, nil)
		req.Header.Set("If-None-Match", tag)
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotModified {
			t.Fatalf("%s: repeat gave %d, want 304", path, res.StatusCode)
		}
	}
}

// TestPagesAllowOnlyTheTrailerPlayer: the dashboard may embed YouTube's player and nothing else from outside, and no
// other site may embed the dashboard. The app shows the same pages (StaticHandler).
func TestPagesAllowOnlyTheTrailerPlayer(t *testing.T) {
	w := httptest.NewRecorder()
	StaticHandler().ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	got := map[string]string{}
	for _, d := range strings.Split(w.Header().Get("Content-Security-Policy"), ";") {
		name, from, _ := strings.Cut(strings.TrimSpace(d), " ")
		got[name] = from
	}
	want := map[string]string{
		"default-src":     "'self'",
		"img-src":         "'self' https://cdn.discordapp.com data:",
		"media-src":       "'self'",
		"frame-src":       "https://www.youtube-nocookie.com",
		"frame-ancestors": "'none'",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("content security policy: %v", got)
	}
}
