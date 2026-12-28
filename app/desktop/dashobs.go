package main

// OBS for a crew without a server: OBS on this PC opens the page on the local dashboard address, and its data
// comes from the app's own copy (p2p.Store.APIObs, the same shape a server sends). The links are kept on this PC
// (settings, only their hashes); a server crew's links live on its server.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/server"
)

// obsMaxLinks: as on a server, at most this many OBS links per player.
const obsMaxLinks = 5

// obsKeep: as many links are kept to copy again; the oldest go first.
const obsKeep = 40

// handleObsKeep keeps a link just made, to copy it again later; without a URL it forgets one (withdrawn).
func (a *app) handleObsKeep(w http.ResponseWriter, r *http.Request) any {
	var in core.ObsKept
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil || in.ID == "" {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set.ObsKept = slices.DeleteFunc(slices.Clone(a.set.ObsKept), func(l core.ObsKept) bool { return l.ID == in.ID })
	if in.URL != "" {
		a.set.ObsKept = append(a.set.ObsKept, in)
	}
	if n := len(a.set.ObsKept) - obsKeep; n > 0 {
		a.set.ObsKept = a.set.ObsKept[n:]
	}
	a.save()
	a.bump()
	return map[string]bool{"ok": true}
}

func obsHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// dashP2PObsLinks answers the dashboard's OBS link calls (list, make, revoke) for a crew without a server.
// Viewer links need a server others can reach, so there are none here.
func (a *app) dashP2PObsLinks(w http.ResponseWriter, r *http.Request, run *p2pRun, kind, id string, onlyMe bool) {
	crew := run.node.Store.CrewID()
	name := run.node.Store.Name(run.node.ID.ID())
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, l := range a.set.P2PObs {
			if l.Crew == crew {
				list = append(list, map[string]any{"id": l.ID, "kind": "obs", "by": name, "created": l.Created, "last_used": l.LastUsed, "only_me": l.OnlyMe})
			}
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"links": list})
	case r.URL.Path == "/api/v2/crew/obs":
		if kind != "" && kind != "obs" {
			dashP2PRefuse(w) // viewer links: other devices need a server to reach
			return
		}
		n := 0
		for _, l := range a.set.P2PObs {
			if l.Crew == crew {
				n++
			}
		}
		if n >= obsMaxLinks {
			writeJSONStatus(w, http.StatusTooManyRequests, map[string]string{"error": "obs.limit"})
			return
		}
		b := make([]byte, 24)
		rand.Read(b)
		tok := base64.RawURLEncoding.EncodeToString(b)
		idb := make([]byte, 9)
		rand.Read(idb)
		before := "" // see server.ObsOnlyMe: an older app must not take the link for the whole crew's
		if onlyMe {
			before = server.ObsOnlyMe
		}
		a.set.P2PObs = append(a.set.P2PObs, core.ObsLink{ID: base64.RawURLEncoding.EncodeToString(idb), Crew: crew,
			Hash: obsHash(before + tok), Created: time.Now().Unix(), OnlyMe: onlyMe})
		a.save()
		// The full link is shown once; the dashboard adds the chosen building blocks as ?show=…
		writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true, "url": dashURL() + "/obs/" + tok})
	default: // revoke
		for i, l := range a.set.P2PObs {
			if l.ID == id && l.Crew == crew {
				a.set.P2PObs = append(a.set.P2PObs[:i], a.set.P2PObs[i+1:]...)
				a.save()
				writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true})
				return
			}
		}
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	}
}

// dashP2PObs answers the OBS page's data (/api/v2/obs/<token>) and its players' pictures
// (/api/v2/obs/<token>/avatar/<id>) from the crew without a server. No key: OBS has none; the link's token guards.
func (a *app) dashP2PObs(w http.ResponseWriter, r *http.Request, run *p2pRun) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v2/obs/")
	tok, pic, _ := strings.Cut(rest, "/avatar/")
	link, ok := a.obsLink(run.node.Store.CrewID(), tok)
	if !ok {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	st, only := run.node.Store, "" // the one player the link shows, "" for the whole crew
	if link.OnlyMe {
		only = run.node.ID.ID()
	}
	if pic == "" {
		w.Header().Set("Referrer-Policy", "no-referrer")
		writeJSONStatus(w, http.StatusOK, st.APIObs(time.Now().Unix(), only, func(id, _ string) string {
			return "/api/v2/obs/" + url.PathEscape(tok) + "/avatar/" + url.PathEscape(id)
		}))
		return
	}
	sum := st.PicOf(pic)
	data, err := run.node.Blobs.Get(sum)
	if sum == "" || err != nil || only != "" && pic != only {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}

// obsLink finds this PC's OBS link for the crew by its token, and notes its use.
func (a *app) obsLink(crew, token string) (core.ObsLink, bool) {
	if token == "" || strings.Contains(token, "/") {
		return core.ObsLink{}, false
	}
	h, mine := obsHash(token), obsHash(server.ObsOnlyMe+token)
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.set.P2PObs {
		l := &a.set.P2PObs[i]
		only := subtle.ConstantTimeCompare([]byte(l.Hash), []byte(mine)) == 1
		if l.Crew == crew && (only || subtle.ConstantTimeCompare([]byte(l.Hash), []byte(h)) == 1) {
			l.OnlyMe = l.OnlyMe || only
			if now := time.Now().Unix(); now-l.LastUsed > 3600 { // roughly when it was used, without saving on every poll
				l.LastUsed = now
				a.save()
			}
			return *l, true
		}
	}
	return core.ObsLink{}, false
}
