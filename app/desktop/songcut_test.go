package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"poecrew/app/core"
	"poecrew/media"
)

// The page hands a chosen song to the app: the app names the first crew's times for a download it knows, and the
// piece it cuts passes the check every upload goes through (media.Check), though the whole file would not.
func TestSongProbeAndCut(t *testing.T) {
	b, err := os.ReadFile("../core/testdata/stereo44.mp3")
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	a.secret = "s3"
	call := func(h http.Handler, path string, body []byte, secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		r.Header.Set("X-PoeCrew-UI", secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	probe, cut := a.api(a.handleSongProbe), a.raw(a.handleSongCut)

	if w := call(probe, "/api/media/probe?name=x.mp3", b, "wrong"); w.Code != http.StatusForbidden {
		t.Errorf("without the window's secret: %d", w.Code)
	}
	var got struct {
		MP3     bool
		Seconds float64
		Known   *core.SongCut
	}
	// By the file's name.
	w := call(probe, "/api/media/probe?name=AC+DC+Highway+to+Hell+Official+Video.mp3", b, "s3")
	if json.Unmarshal(w.Body.Bytes(), &got); !got.MP3 || got.Seconds < 3.8 || got.Known == nil || got.Known.Title != "AC/DC – Highway to Hell" || len(got.Known.Clips) != 1 {
		t.Errorf("a known name: %s", w.Body)
	}
	// An unknown file: its length, no times. (The test file's own title is not a song of the list.)
	got.Known = nil
	w = call(probe, "/api/media/probe?name=holiday.mp3", b, "s3")
	if json.Unmarshal(w.Body.Bytes(), &got); !got.MP3 || got.Known != nil {
		t.Errorf("an unknown name: %s", w.Body)
	}
	// No MP3: said so, nothing else.
	w = call(probe, "/api/media/probe?name=x.mp3", []byte("OggS and so on"), "s3")
	if json.Unmarshal(w.Body.Bytes(), &got); got.MP3 {
		t.Errorf("no MP3: %s", w.Body)
	}

	// The piece: an MP3 of the asked length that the upload check takes as a song.
	w = call(cut, "/api/media/cut?from=1&to=3&fade=1", b, "s3")
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("cut: %d %s", w.Code, w.Body)
	}
	ext, secs, code := media.Check("song", w.Body.Bytes(), media.Default)
	if ext != "mp3" || code != "" || secs < 1.9 || secs > 2.4 {
		t.Errorf("the piece at the upload check: %q %.3f %q", ext, secs, code)
	}
	// With a limit of three seconds the whole file is too long, the piece fits.
	short := media.Default
	short.SongSeconds = 3
	if _, _, code := media.Check("song", b, short); code != "media.too_long" {
		t.Errorf("the whole file with a limit of 3 s: %q", code)
	}
	if _, _, code := media.Check("song", w.Body.Bytes(), short); code != "" {
		t.Errorf("the piece with a limit of 3 s: %q", code)
	}
	for path, want := range map[string]string{
		"/api/media/cut?from=3&to=1":   "media.cut_times",
		"/api/media/cut?from=x&to=1":   "media.cut_times",
		"/api/media/cut?from=50&to=60": "media.cut_times",
		"/api/media/cut?from=-1&to=2":  "media.cut_times",
	} {
		w := call(cut, path, b, "s3")
		var e struct{ Error string }
		if json.Unmarshal(w.Body.Bytes(), &e); w.Code != 400 || e.Error != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := call(cut, "/api/media/cut?from=0&to=2", []byte("no sound"), "s3"); w.Code != 400 {
		t.Errorf("cutting what is no MP3: %d", w.Code)
	}
}
