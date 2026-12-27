package main

// Searching Giphy from the media page (nixny, 27.12.: a Giphy window with a counter, "wie in 1.0").
//
// Giphy's rules for its API, as read on developers.giphy.com on 27.12.2026, and how they are kept here:
//   - every request comes from the user's own device: the app asks api.giphy.com itself, with the player's own key,
//     never through the crew's server;
//   - no copies of GIFs, no stored addresses or answers: the crew keeps only a GIF's id, and every app shows it from
//     Giphy (overlay.js, app.js). Nothing here is written to disk but the key and the times of the requests;
//   - results are passed on in Giphy's order, none left out, and the search words go out as typed.
//
// The key stays in the app's settings on this computer. It is never part of the page's state, the crew's data, a log
// line or a problem report: errors are told as codes, never with the address that was asked (it holds the key).

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var giphyAPI = "https://api.giphy.com" // a stand-in in tests

const (
	giphyHour  = 100 // requests an hour a new key has
	giphyPage  = 24  // results a request (a new key gets 50 at most)
	giphyQuery = 50  // letters of a search (Giphy's own limit)
)

var (
	giphyKeyRE = regexp.MustCompile(`^[A-Za-z0-9]{16,64}$`)
	giphyIDRE  = regexp.MustCompile(`^[A-Za-z0-9]{5,40}$`)
)

// giphyLeft tells how many requests are left this hour, dropping the ones that are over an hour old. Caller holds a.mu.
func (a *app) giphyLeft(now time.Time) int {
	keep := a.set.GiphyCalls[:0]
	for _, t := range a.set.GiphyCalls {
		if now.Unix()-t < 3600 && t <= now.Unix() {
			keep = append(keep, t)
		}
	}
	a.set.GiphyCalls = keep
	return max(0, giphyHour-len(keep))
}

// giphyAsk sends one request with the key and counts it. It returns the answer's body, or a code: "giphy.limit" (none
// left this hour, or Giphy says so), "giphy.key" (Giphy does not take the key), "giphy.net" (no answer).
func (a *app) giphyAsk(key, path string, q url.Values) ([]byte, string) {
	a.mu.Lock()
	now := time.Now()
	if a.giphyLeft(now) == 0 {
		a.mu.Unlock()
		return nil, "giphy.limit"
	}
	a.set.GiphyCalls = append(a.set.GiphyCalls, now.Unix())
	a.save()
	a.mu.Unlock()
	q.Set("api_key", key)
	resp, err := countedClient("other", 15*time.Second).Get(giphyAPI + path + "?" + q.Encode())
	if err != nil {
		return nil, "giphy.net" // the error names the address, and with it the key: it is not passed on
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		a.mu.Lock() // Giphy counts more than the app knows of (the key is used elsewhere too): nothing is left
		for len(a.set.GiphyCalls) < giphyHour {
			a.set.GiphyCalls = append(a.set.GiphyCalls, now.Unix())
		}
		a.save()
		a.mu.Unlock()
		return nil, "giphy.limit"
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, "giphy.key"
	case resp.StatusCode != http.StatusOK || err != nil:
		return nil, "giphy.net"
	}
	return body, ""
}

// giphyItem is one result as the page needs it: the id the crew keeps, and Giphy's own address of a small picture.
type giphyItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Thumb string `json:"thumb"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
}

// giphySearch asks for one page of results, in Giphy's order.
func (a *app) giphySearch(key, words string, offset int) (items []giphyItem, total int, code string) {
	q := url.Values{"q": {words}, "limit": {strconv.Itoa(giphyPage)}, "offset": {strconv.Itoa(offset)}}
	body, code := a.giphyAsk(key, "/v1/gifs/search", q)
	if code != "" {
		return nil, 0, code
	}
	var in struct {
		Data []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Images map[string]struct {
				URL    string `json:"url"`
				Webp   string `json:"webp"`
				Width  string `json:"width"`
				Height string `json:"height"`
			} `json:"images"`
		} `json:"data"`
		Pagination struct {
			Total int `json:"total_count"`
		} `json:"pagination"`
	}
	if json.Unmarshal(body, &in) != nil {
		return nil, 0, "giphy.net"
	}
	items = []giphyItem{}
	for _, d := range in.Data {
		if !giphyIDRE.MatchString(d.ID) {
			continue // not an id the crew could keep
		}
		it := giphyItem{ID: d.ID, Title: d.Title}
		for _, size := range []string{"fixed_width", "fixed_width_small", "downsized", "original"} {
			im, ok := d.Images[size]
			if !ok {
				continue
			}
			if it.Thumb = im.Webp; it.Thumb == "" {
				it.Thumb = im.URL
			}
			it.W, _ = strconv.Atoi(im.Width)
			it.H, _ = strconv.Atoi(im.Height)
			if it.Thumb != "" {
				break
			}
		}
		if u, err := url.Parse(it.Thumb); err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".giphy.com") {
			it.Thumb = "" // only Giphy's own pictures are shown; without one the page shows the GIF by its id
		}
		items = append(items, it)
	}
	return items, in.Pagination.Total, ""
}

// giphyState is what the page may know: whether a key is there, how many requests are left and, when none is, from
// when the next one is free ("again", Unix seconds: an hour after the oldest counted one). Never the key.
func (a *app) giphyState() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]any{"key": a.set.GiphyKey != "", "left": a.giphyLeft(time.Now()), "limit": giphyHour}
	if out["left"] == 0 && len(a.set.GiphyCalls) > 0 {
		out["again"] = slices.Min(a.set.GiphyCalls) + 3600
	}
	return out
}

// handleGiphy: GET /api/giphy.
func (a *app) handleGiphy(w http.ResponseWriter, r *http.Request) any { return a.giphyState() }

// handleGiphyKey: POST /api/giphy/key {"key": "…"}. The key is tried with one small search before it is kept; an
// empty key removes the one that is there.
func (a *app) handleGiphyKey(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Key string `json:"key"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	key := strings.TrimSpace(in.Key)
	if key != "" {
		if !giphyKeyRE.MatchString(key) {
			return map[string]any{"error": "giphy.key"}
		}
		if _, _, code := a.giphySearch(key, "ok", 0); code != "" {
			out := a.giphyState()
			out["error"] = code
			return out
		}
	}
	a.mu.Lock()
	a.set.GiphyKey = key
	if key == "" {
		a.set.GiphyCalls = nil // the count belongs to the key
	}
	a.save()
	a.mu.Unlock()
	return a.giphyState()
}

// handleGiphySearch: GET /api/giphy/search?q=&offset=.
func (a *app) handleGiphySearch(w http.ResponseWriter, r *http.Request) any {
	words := strings.TrimSpace(r.URL.Query().Get("q"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	a.mu.Lock()
	key := a.set.GiphyKey
	a.mu.Unlock()
	out := map[string]any{}
	switch {
	case key == "":
		out["error"] = "giphy.key"
	case words == "" || len([]rune(words)) > giphyQuery || offset < 0 || offset > 4999:
		out["error"] = "input.invalid"
	default:
		items, total, code := a.giphySearch(key, words, offset)
		if code != "" {
			out["error"] = code
		} else {
			out["items"], out["total"], out["offset"] = items, total, offset
		}
	}
	for k, v := range a.giphyState() {
		out[k] = v
	}
	return out
}
