package main

// How the tools ask for prices and pictures. Grinding Gear Games' rules (https://www.pathofexile.com/developer/docs)
// and poe2scout ask a program to say who it is and where its makers can be reached, and to wait when it is told to.

import (
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const toolContact = "https://github.com/nixny/poe-crew"

const (
	waitUsual = 5 * time.Minute // told to wait, but not how long
	waitMost  = 6 * time.Hour
)

var errToldToWait = errors.New("the server asked for a pause")

// toldToWait: until when nothing is asked, by host.
var toldToWait = struct {
	mu    sync.Mutex
	until map[string]time.Time
}{until: map[string]time.Time{}}

// toolGet fetches a page. A host that said "too many requests" is left alone for as long as it asked.
func toolGet(c *http.Client, from string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	w := &toldToWait
	w.mu.Lock()
	pause := time.Now().Before(w.until[req.URL.Host])
	w.mu.Unlock()
	if pause {
		return nil, errToldToWait
	}
	req.Header.Set("User-Agent", "PoECrew/"+version+" (contact: "+toolContact+")")
	r, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	after := r.Header.Get("Retry-After")
	if r.StatusCode == http.StatusTooManyRequests || r.StatusCode == http.StatusServiceUnavailable && after != "" {
		w.mu.Lock()
		w.until[req.URL.Host] = time.Now().Add(retryAfter(after, time.Now()))
		w.mu.Unlock()
	}
	return r, nil
}

// retryAfter reads the header: seconds, or a date.
func retryAfter(s string, now time.Time) time.Duration {
	wait := waitUsual
	if n, err := strconv.ParseInt(s, 10, 32); err == nil && n > 0 {
		wait = time.Duration(n) * time.Second
	} else if at, err := http.ParseTime(s); err == nil && at.After(now) {
		wait = at.Sub(now)
	}
	return min(wait, waitMost)
}
