package core

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A download has no limit for the whole of it, only for standing still: a slow but steady one comes through though it
// takes longer than the limit, and one that stops is given up.
func TestFetchGivesUpOnlyWhenNothingComes(t *testing.T) {
	old := fetchStall
	fetchStall = 300 * time.Millisecond
	t.Cleanup(func() { fetchStall = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		pause := 60 * time.Millisecond
		if r.URL.Path == "/stops" {
			pause = 2 * time.Second
		}
		for i := 0; i < 15; i++ {
			w.Write([]byte("0123456789"))
			fl.Flush()
			select {
			case <-time.After(pause):
			case <-r.Context().Done():
				return
			}
		}
	}))
	defer srv.Close()
	// The client's own limit for the whole request (as the app sets it) must not count.
	hc := &http.Client{Timeout: 200 * time.Millisecond}
	start := time.Now()
	b, err := fetch(hc, srv.URL+"/steady", 1<<20, nil)
	if err != nil || len(b) != 150 {
		t.Fatalf("slow but steady: %d bytes, %v", len(b), err)
	}
	if took := time.Since(start); took < 3*fetchStall/2 {
		t.Fatalf("the steady download took %v: too short to show anything", took)
	}
	start = time.Now()
	if _, err := fetch(hc, srv.URL+"/stops", 1<<20, nil); err == nil {
		t.Error("a download that stands still came through")
	}
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("giving up took %v", took)
	}
}
