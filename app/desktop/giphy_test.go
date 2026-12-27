package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A stand-in for Giphy's API: it knows one key, answers a search with two results and counts what it is asked.
func fakeGiphy(t *testing.T, key string) (asked *atomic.Int64, full *atomic.Bool) {
	t.Helper()
	asked, full = &atomic.Int64{}, &atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch {
		case r.URL.Path != "/v1/gifs/search":
			http.NotFound(w, r)
		case r.URL.Query().Get("api_key") != key:
			http.Error(w, `{"meta":{"status":401,"msg":"Unauthorized"}}`, http.StatusUnauthorized)
		case full.Load():
			http.Error(w, `{"meta":{"status":429}}`, http.StatusTooManyRequests)
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "o14YPU6vooy0o", "title": "second by name, first by Giphy: " + r.URL.Query().Get("q"), "images": map[string]any{
						"fixed_width": map[string]string{"url": "https://media2.giphy.com/media/o14YPU6vooy0o/200w.gif", "webp": "https://media2.giphy.com/media/o14YPU6vooy0o/200w.webp", "width": "200", "height": "113"}}},
					{"id": "1T96TRBBGYThC", "title": "a picture from elsewhere", "images": map[string]any{
						"fixed_width": map[string]string{"url": "https://example.com/x.gif", "width": "200", "height": "100"}}},
					{"id": "bad id!", "title": "not an id"},
				},
				"pagination": map[string]int{"total_count": 321, "count": 3, "offset": 0},
			})
		}
	}))
	t.Cleanup(srv.Close)
	old := giphyAPI
	giphyAPI = srv.URL
	t.Cleanup(func() { giphyAPI = old })
	return asked, full
}

func TestGiphySearchWithOwnKey(t *testing.T) {
	const key = "abcdefghijklmnopqrstuvwxyz012345"
	asked, full := fakeGiphy(t, key)
	a := testApp(t)
	a.secret = "s3"
	call := func(method, path, body string) map[string]any {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-PoeCrew-UI", "s3")
		w := httptest.NewRecorder()
		h := a.api(a.handleGiphy)
		switch {
		case strings.HasPrefix(path, "/api/giphy/key"):
			h = a.api(a.handleGiphyKey)
		case strings.HasPrefix(path, "/api/giphy/search"):
			h = a.api(a.handleGiphySearch)
		}
		h.ServeHTTP(w, r)
		if bytes.Contains(w.Body.Bytes(), []byte(key)) {
			t.Errorf("%s %s tells the key: %s", method, path, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	// No key yet: said so, and Giphy is not asked.
	if got := call("GET", "/api/giphy", ""); got["key"] != false || got["left"] != float64(giphyHour) || got["again"] != nil {
		t.Errorf("at the start: %v", got)
	}
	if got := call("GET", "/api/giphy/search?q=facepalm", ""); got["error"] != "giphy.key" || asked.Load() != 0 {
		t.Errorf("a search without a key: %v, %d requests", got, asked.Load())
	}
	// A key Giphy does not take is not kept; what cannot be a key is not even tried.
	if got := call("POST", "/api/giphy/key", `{"key":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}`); got["error"] != "giphy.key" || got["key"] != false {
		t.Errorf("a wrong key: %v", got)
	}
	n := asked.Load()
	if got := call("POST", "/api/giphy/key", `{"key":"short"}`); got["error"] != "giphy.key" || asked.Load() != n {
		t.Errorf("no key at all: %v", got)
	}
	// The right key is tried once and kept; trying it counts.
	if got := call("POST", "/api/giphy/key", `{"key":" `+key+` "}`); got["error"] != nil || got["key"] != true || got["left"] != float64(giphyHour-2) {
		t.Errorf("the right key: %v", got)
	}
	// A search: Giphy's order, a picture only from Giphy, no entry without a usable id, the words as typed.
	got := call("GET", "/api/giphy/search?q=michael+scott+no&offset=24", "")
	items, _ := got["items"].([]any)
	if got["error"] != nil || got["total"] != float64(321) || got["offset"] != float64(24) || len(items) != 2 || got["left"] != float64(giphyHour-3) {
		t.Fatalf("a search: %v", got)
	}
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	if first["id"] != "o14YPU6vooy0o" || first["thumb"] != "https://media2.giphy.com/media/o14YPU6vooy0o/200w.webp" || !strings.HasSuffix(first["title"].(string), "michael scott no") {
		t.Errorf("the first result: %v", first)
	}
	if second["id"] != "1T96TRBBGYThC" || second["thumb"] != "" {
		t.Errorf("a picture from another site is shown: %v", second)
	}
	for _, bad := range []string{"/api/giphy/search?q=", "/api/giphy/search?q=x&offset=-1", "/api/giphy/search?q=" + strings.Repeat("x", 51)} {
		n := asked.Load()
		if got := call("GET", bad, ""); got["error"] != "input.invalid" || asked.Load() != n {
			t.Errorf("%s: %v", bad, got)
		}
	}
	// The key is in the settings file and nowhere a page can read it.
	if file, _ := os.ReadFile(a.settingsPath); !bytes.Contains(file, []byte(key)) {
		t.Error("the key is not kept in the settings")
	}
	if state, _ := json.Marshal(a.handleState(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/state", nil))); bytes.Contains(state, []byte(key)) {
		t.Error("the app's state tells the key")
	}
	// Giphy says the hour is used up (the key is used elsewhere too): nothing is left, and the app stops asking.
	full.Store(true)
	got = call("GET", "/api/giphy/search?q=again", "")
	if got["error"] != "giphy.limit" || got["left"] != float64(0) {
		t.Errorf("Giphy's own limit: %v", got)
	}
	// From when it goes on: an hour after the oldest request that counts, so within the hour from now.
	if again, _ := got["again"].(float64); again <= float64(time.Now().Unix()+3500) || again > float64(time.Now().Unix()+3600) {
		t.Errorf("again = %v, now %d", got["again"], time.Now().Unix())
	}
	full.Store(false)
	n = asked.Load()
	if got := call("GET", "/api/giphy/search?q=again", ""); got["error"] != "giphy.limit" || asked.Load() != n {
		t.Errorf("after the limit: %v, asked %d times more", got, asked.Load()-n)
	}
	// An hour later the count is free again.
	a.mu.Lock()
	for i := range a.set.GiphyCalls {
		a.set.GiphyCalls[i] = time.Now().Unix() - 3601
	}
	a.mu.Unlock()
	if got := call("GET", "/api/giphy/search?q=later", ""); got["error"] != nil || got["left"] != float64(giphyHour-1) {
		t.Errorf("an hour later: %v", got)
	}
	// Removing the key: gone from the file, and the count with it.
	if got := call("POST", "/api/giphy/key", `{"key":""}`); got["key"] != false || got["left"] != float64(giphyHour) {
		t.Errorf("removing the key: %v", got)
	}
	if file, _ := os.ReadFile(a.settingsPath); bytes.Contains(file, []byte(key)) || bytes.Contains(file, []byte("giphy")) {
		t.Errorf("after removing, the settings still hold: %s", file)
	}
}

// With no answer from Giphy the search says so; the request still counts (Giphy may have counted it).
func TestGiphyOutOfReach(t *testing.T) {
	old := giphyAPI
	giphyAPI = "http://127.0.0.1:1"
	t.Cleanup(func() { giphyAPI = old })
	a := testApp(t)
	a.set.GiphyKey = "abcdefghijklmnopqrstuvwxyz012345"
	if _, _, code := a.giphySearch(a.set.GiphyKey, "x", 0); code != "giphy.net" {
		t.Errorf("out of reach: %q", code)
	}
	if left := a.giphyState()["left"]; left != giphyHour-1 {
		t.Errorf("left after a failed request: %v", left)
	}
}
