package main

// More of the dashboard for a crew without a server, so it offers what a server crew's dashboard offers, through
// the same addresses and answers: the join code (a standing invitation), an own picture, the weekly name rule,
// leaving, and trying a file on everyone's overlay.

import (
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"poecrew/media"
	"poecrew/p2p"
	"poecrew/server"
	"poecrew/triggers"
)

// p2pCodeDays: the standing invitation lasts as long as the longest one the app makes; a new one comes when it ran out.
const p2pCodeDays = 30

// dashP2PJoinCode answers /api/v2/crew/code (renew: /code/renew) for the creator: the crew's standing invitation,
// usable by anyone who has it, like a server's join code. Renewing withdraws every invitation (also older ones)
// and makes a new one.
func (a *app) dashP2PJoinCode(w http.ResponseWriter, run *p2pRun, renew bool) {
	doc, _ := run.node.Store.Doc()
	if doc.Creator != run.node.ID.ID() {
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "auth.forbidden"})
		return
	}
	a.mu.Lock()
	code := a.set.P2PCode
	a.mu.Unlock()
	action := "invite"
	if renew {
		code, action = "", "renew_invite"
	}
	// A new one when there is none, it is still that of a crew before this one, it runs out within a day, or all
	// invitations were withdrawn (also in the app).
	c, inv, err := p2p.DecodeInvite(code)
	if err != nil || inv.CrewID != run.node.Store.CrewID() || inv.Epoch != doc.InviteEpoch || time.Now().Unix() > inv.Expires-86400 {
		out, err := a.p2pAction(action, p2pIn{Days: p2pCodeDays})
		if err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": dashP2PCode(p2pErrCode(err))})
			return
		}
		code = out.(map[string]any)["code"].(string)
		a.keepCode(code)
	} else if now := a.p2pCodeNow(run, c, inv); now != "" {
		code = now
		a.keepCode(code)
	}
	out := map[string]any{"code": code}
	if renew {
		out["ok"] = true
	}
	writeJSONStatus(w, http.StatusOK, out)
}

func (a *app) keepCode(code string) {
	a.mu.Lock()
	a.set.P2PCode = code
	a.save()
	a.mu.Unlock()
}

// dashP2PAvatar sets (or with del removes) the player's own picture, which goes before the Discord one.
func (a *app) dashP2PAvatar(w http.ResponseWriter, r *http.Request, run *p2pRun, del bool) {
	sum := ""
	if !del {
		max := server.DefaultLimits.AvatarMaxBytes
		data, err := io.ReadAll(io.LimitReader(r.Body, max+1))
		if err != nil || int64(len(data)) > max {
			writeJSONStatus(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file.too_big"})
			return
		}
		data, ext := media.CleanPicture(data) // as on a server
		if ext == "" {
			writeJSONStatus(w, http.StatusUnsupportedMediaType, map[string]string{"error": "file.type"})
			return
		}
		if sum, err = run.node.Blobs.Put(data); err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "local.p2p_failed"})
			return
		}
	}
	a.mu.Lock()
	a.set.P2PPic = sum
	a.save()
	a.mu.Unlock()
	a.p2pAnnounce()
	writeJSONStatus(w, http.StatusOK, map[string]bool{"ok": true})
}

// dashP2PLeave leaves the crew, with a server's rule: the creator hands the crew over first, unless alone (p2pAction).
func (a *app) dashP2PLeave(w http.ResponseWriter) {
	if _, err := a.p2pAction("leave", p2pIn{}); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errCreatorLeaves) {
			status = http.StatusConflict
		}
		writeJSONStatus(w, status, map[string]string{"error": dashP2PCode(p2pErrCode(err))})
		return
	}
	writeJSONStatus(w, http.StatusOK, map[string]bool{"ok": true})
}

// p2pTests: as on a server, at most 20 tries an hour.
var p2pTests struct {
	sync.Mutex
	at []time.Time
}

// dashP2PTest plays one of the crew's files on everyone's overlay as a test card (the creator, who manages the
// files). It is an event like any other, so it reaches the crew the same way; it counts nowhere.
func (a *app) dashP2PTest(w http.ResponseWriter, run *p2pRun, key string) {
	doc, _ := run.node.Store.Doc()
	it, ok := doc.Media[key]
	g, std := media.FindGiphy(doc.Giphy, key), media.StdOf(key)
	if doc.Creator != run.node.ID.ID() {
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "auth.forbidden"})
		return
	}
	if !ok && g == nil && std == nil {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	p2pTests.Lock()
	now, keep := time.Now(), p2pTests.at[:0]
	for _, t := range p2pTests.at {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	p2pTests.at = keep
	if len(keep) >= 20 {
		p2pTests.Unlock()
		writeJSONStatus(w, http.StatusTooManyRequests, map[string]string{"error": "rate.limited"})
		return
	}
	p2pTests.at = append(p2pTests.at, now)
	p2pTests.Unlock()
	c := triggers.TestCard(it.Kind, it.Sum, it.Name) // as a server makes it (server/media.go)
	if g != nil {
		c = triggers.TestCard("gif", g.Sum(), g.Name)
	} else if std != nil {
		c = triggers.TestCard(std.Kind, std.Ref(), std.Title["en"])
	}
	a.p2pRecord(run, p2p.Event{Type: "test", Area: c.Area, Cards: []triggers.Card{c}}, now)
	writeJSONStatus(w, http.StatusOK, map[string]bool{"ok": true})
}
