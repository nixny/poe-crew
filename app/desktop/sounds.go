package main

// Crew sounds for the overlay in server mode: the app keeps a copy of the crew's files in <settings dir>/media-cache,
// named by their SHA-256. Whoever decides a card picks its files (package triggers); a file that is not here yet is
// fetched when its card comes. Files are checked like on upload before they are kept. In P2P mode the crew's own copy is
// used instead (p2p.go).

import (
	"log"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/media"
	"poecrew/p2p"
)

type soundCache struct {
	mu    sync.Mutex
	blobs *p2p.Blobs
	urls  map[string]string // sha256 → where the server serves it (released files only)
	kinds map[string]string // sha256 → its kind (to check it when it is fetched)
	last  time.Time
	miss  time.Time // when a file missing in the list last made the app fetch it again
}

func (a *app) mediaCache() *soundCache {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sounds == nil {
		a.sounds = &soundCache{blobs: &p2p.Blobs{Dir: filepath.Join(filepath.Dir(a.settingsPath), "media-cache")}}
	}
	return a.sounds
}

// refreshServerSounds fetches the crew's file list, at most every five minutes: where mediaSum finds a file. The copies
// themselves are kept fresh by the mirror (mirror.go).
func (a *app) refreshServerSounds(c *core.Client) {
	sc := a.mediaCache()
	sc.mu.Lock()
	if time.Since(sc.last) < 5*time.Minute {
		sc.mu.Unlock()
		return
	}
	sc.mu.Unlock()
	a.fetchServerSounds(c)
}

// fetchServerSounds fetches the list now.
func (a *app) fetchServerSounds(c *core.Client) {
	sc := a.mediaCache()
	sc.mu.Lock()
	sc.last = time.Now()
	sc.mu.Unlock()
	items, err := c.Media()
	if err != nil {
		log.Printf("sounds: list: %v", err)
		sc.mu.Lock()
		sc.last = time.Now().Add(-4 * time.Minute) // try again in a minute
		sc.mu.Unlock()
		return
	}
	urls, kinds := map[string]string{}, map[string]string{}
	for _, it := range items {
		file := path.Base(it.URL)
		sum := strings.TrimSuffix(file, path.Ext(file))
		if it.Blocked || it.State == "new" || it.URL == "" { // "": no file of the crew's (a GIF on Giphy)
			continue
		}
		urls[sum], kinds[sum] = it.URL, it.Kind
	}
	sc.mu.Lock()
	sc.urls, sc.kinds = urls, kinds
	sc.mu.Unlock()
}

// soundMissWait: a file the list does not know is asked for again at most this often. A file uploaded since the last
// list played only up to five minutes later, and the card came with the app's sound until then (found by the Mac
// session, 24.12.); a file that is gone for good must not fetch the list at every card.
const soundMissWait = 20 * time.Second

// mediaSum makes a crew file the decision picked (triggers.Card.File / Gif) ready for the overlay: in the crew's
// own copy, or fetched once from the server into the cache. "" when it cannot be had (the built-in sound plays).
func (a *app) mediaSum(sum string) string {
	if sum == "" {
		return ""
	}
	if media.StdOf(sum) != nil { // a file of the starter pack ("std:<id>"): it is in the app itself
		return sum
	}
	a.mu.Lock()
	run, c := a.p2p, a.client()
	a.mu.Unlock()
	if run != nil {
		if run.node.Blobs.Has(sum) {
			return sum
		}
		return ""
	}
	sc := a.mediaCache()
	if sc.blobs.Has(sum) {
		return sum
	}
	if c == nil {
		return ""
	}
	sc.mu.Lock()
	url, kind := sc.urls[sum], sc.kinds[sum]
	again := url == "" && time.Since(sc.miss) >= soundMissWait
	if again {
		sc.miss = time.Now()
	}
	sc.mu.Unlock()
	if again { // not in the list: it may be new
		a.fetchServerSounds(c)
		sc.mu.Lock()
		url, kind = sc.urls[sum], sc.kinds[sum]
		sc.mu.Unlock()
	}
	if url == "" {
		return ""
	}
	data, err := c.Fetch(url, p2p.MaxBlob)
	if err != nil {
		log.Printf("sounds: %v", err)
		return ""
	}
	if _, _, code := media.Check(kind, data, media.Default); code != "" {
		return ""
	}
	if _, err := sc.blobs.PutExpect(data, sum); err != nil {
		return ""
	}
	return sum
}

// mediaFile finds a crew file for the app page and the overlay: in the P2P copy or in the cache. The P2P copy's
// folder counts before a crew exists too: the Discord picture lands there at sign-in (discord.go), and the
// first-start assistant shows it right away.
func (a *app) mediaFile(sum string) ([]byte, error) {
	if it := media.StdOf(sum); it != nil { // the starter pack comes with the app (web/std)
		return webFS.ReadFile("web/std/" + it.File())
	}
	a.mu.Lock()
	run := a.p2p
	a.mu.Unlock()
	blobs := (*p2p.Blobs)(nil)
	if run != nil {
		blobs = run.node.Blobs
	} else {
		_, _, blobs = a.p2pPaths()
	}
	if b, err := blobs.Get(sum); err == nil {
		return b, nil
	}
	return a.mediaCache().blobs.Get(sum)
}
