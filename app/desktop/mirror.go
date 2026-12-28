package main

// The app's copy of its crew's data on the server (decision 21.12.: only the app talks to the server, the dashboard
// shows what the app has). Every read the dashboard makes is kept on disk, so the dashboard still shows the crew
// when the server cannot be reached; a background loop keeps the main parts and all of the crew's files (GIFs,
// sounds, songs) up to date, so new files reach every member's PC by themselves. The server stays the place
// where the numbers are worked out; this is a copy, not a second source.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/media"
	"poecrew/p2p"
)

// mirrorEvery is how often the app refreshes its copy while it runs with a crew server.
const mirrorEvery = 2 * time.Minute

// mirrorPaths are the reads the dashboard needs for its pages; they are kept fresh even while no browser is open.
var mirrorPaths = []string{"/api/v2/info", "/api/v2/langs", "/api/v2/me", "/api/v2/crew", "/api/v2/crew/stats", "/api/v2/crew/media"}

// mirrorItem is one kept answer of the server.
type mirrorItem struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
	At     int64  `json:"at"` // unix seconds when the server sent it
	Body   []byte `json:"body"`
}

// mirror is the copy on disk: one file per read, under <settings dir>/mirror. It belongs to one login on one
// server; another login starts a fresh copy, so nobody sees another account's data.
type mirror struct {
	mu    sync.Mutex
	dir   string
	owner string
	wake  chan struct{}
	down  bool  // the last live read failed: kept answers count as a copy until one succeeds
	wrote int64 // unix seconds of the last change that went through: answers kept up to then are not fresh
}

// changed notes a change that went through to the server: the next reads ask the server again instead of showing a
// kept answer from before it (a new link, a saved profile).
func (m *mirror) changed() {
	m.mu.Lock()
	m.wrote = time.Now().Unix()
	m.mu.Unlock()
}

// fresh tells whether a kept answer may be shown without asking the server: young enough and after the last change.
func (m *mirror) fresh(it *mirrorItem) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Since(time.Unix(it.At, 0)) < dashFresh && it.At > m.wrote
}

// setDown notes whether the server answered the last live read.
func (m *mirror) setDown(down bool) {
	m.mu.Lock()
	m.down = down
	m.mu.Unlock()
}

func (m *mirror) isDown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.down
}

func (a *app) mirror() *mirror {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mir == nil {
		a.mir = &mirror{dir: filepath.Join(filepath.Dir(a.settingsPath), "mirror"), wake: make(chan struct{}, 1)}
	}
	return a.mir
}

// mirrorOwner names the login a copy belongs to: server and token, hashed (the token itself is not written).
func mirrorOwner(server, token string) string {
	sum := sha256.Sum256([]byte(server + "\n" + token))
	return hex.EncodeToString(sum[:12])
}

// use makes sure the copy on disk belongs to owner; a copy of another login is thrown away.
func (m *mirror) use(owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner == owner {
		return
	}
	if b, err := os.ReadFile(filepath.Join(m.dir, "owner")); err != nil || strings.TrimSpace(string(b)) != owner {
		os.RemoveAll(m.dir)
		if err := os.MkdirAll(m.dir, 0o700); err == nil {
			os.WriteFile(filepath.Join(m.dir, "owner"), []byte(owner+"\n"), 0o600)
		}
	}
	m.owner = owner
}

func (m *mirror) file(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(m.dir, hex.EncodeToString(sum[:16])+".json")
}

// get returns the kept answer for key (path and query), or nil.
func (m *mirror) get(key string) *mirrorItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := os.ReadFile(m.file(key))
	if err != nil {
		return nil
	}
	var it mirrorItem
	if json.Unmarshal(b, &it) != nil {
		return nil
	}
	return &it
}

// put keeps an answer; written to a temporary file first, so a crash never leaves half a file.
func (m *mirror) put(key string, it *mirrorItem) {
	b, err := json.Marshal(it)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return
	}
	f := m.file(key)
	if err := os.WriteFile(f+".tmp", b, 0o600); err == nil {
		os.Rename(f+".tmp", f)
	}
}

// soon asks the background loop to refresh right away, e.g. after a change made in the dashboard.
func (m *mirror) soon() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// mirrorLoop keeps the copy fresh while the app runs with a crew server: the dashboard's main reads and every
// released file of the crew.
func (a *app) mirrorLoop() {
	m := a.mirror()
	first := time.After(5 * time.Second) // after the start, once the other parts are up
	for {
		select {
		case <-first:
		case <-time.After(mirrorEvery):
		case <-m.wake:
		}
		on := a.online() // asked before the client is made (live.go)
		a.mu.Lock()
		c := a.client()
		solo, crew := a.solo != nil, a.p2p != nil
		a.mu.Unlock()
		// A crew without a server: the dashboard answers from the app's own copy (dashp2p.go). Playing alone it passes on
		// to the app's own server; it ran only once the player had opened it, and OBS found nothing (nixny, 28.12.).
		if crew || solo {
			if err := a.ensureDash(); err != nil {
				log.Printf("dashboard: %v", err)
			}
			continue
		}
		if c == nil || c.Token == "" {
			continue
		}
		// The dashboard on this PC runs while the app runs with a crew server (OBS may ask at any time).
		if err := a.ensureDash(); err != nil {
			log.Printf("dashboard: %v", err)
		}
		if !on { // at rest the copy is not refreshed; a waking asks for it at once
			continue
		}
		a.syncMirror(c)
	}
}

// syncMirror refreshes the main reads and fetches the crew's files the copy does not have yet.
func (a *app) syncMirror(c *core.Client) {
	m := a.mirror()
	m.use(mirrorOwner(c.Server, c.Token))
	for _, p := range mirrorPaths {
		it, err := fetchItem(c, p)
		m.setDown(err != nil)
		if err != nil {
			return // the server is out of reach: keep the old copy, try again later
		}
		if it.Status < 300 {
			m.put(p, it)
			if p == "/api/v2/me" {
				a.liveMe(it.Body)
			}
		}
	}
	items, err := c.Media()
	if err != nil {
		return
	}
	sc := a.mediaCache()
	need := map[string]bool{}
	for _, it := range items {
		// Nothing to fetch for an entry that is no file (a GIF kept on Giphy by its id has no address here), and
		// nothing in advance for a GIF without a place: it never plays (media.NoPlace). Its copy may stay.
		if it.Blocked || it.URL == "" {
			continue
		}
		file := path.Base(it.URL)
		sum := strings.TrimSuffix(file, path.Ext(file))
		need[sum] = true
		if it.Slot == media.NoPlace {
			continue
		}
		if sc.blobs.Has(sum) {
			continue
		}
		c.HTTP.Timeout = p2p.FileTime(it.Size) // over a slow line a large one took longer than an answer may
		data, err := c.Fetch(it.URL, p2p.MaxBlob)
		if err != nil {
			log.Printf("mirror: %v", err)
			continue
		}
		if _, _, code := media.Check(it.Kind, data, media.Default); code != "" {
			log.Printf("mirror: %s refused: %s", it.URL, code)
			continue
		}
		if _, err := sc.blobs.PutExpect(data, sum); err != nil {
			log.Printf("mirror: %v", err)
		}
	}
	// What the crew removed (or another crew's files) goes from this computer too; the copies used to stay for good.
	// A file younger than an hour stays: it may have been fetched for a card just before the list knew it.
	sc.blobs.Tidy(need, time.Now().Add(-mediaCacheKeep))
}

const mediaCacheKeep = time.Hour
