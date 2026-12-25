package main

import (
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"
)

// crewTurn lets one action at a time make, join, move or end the crew without a server. Some take a minute, and a page
// loaded anew in the middle of one, or a second window, offers the same button again. Two at once made two OAuth clients
// in the player's Tailscale, one of which nobody knew of, and a crew that was gone with the next start of the app
// (pointed out by the Mac session, 25.12.).
type crewTurn struct {
	mu   sync.Mutex
	did  [sha256.Size]byte // what the last one was asked (a hash: it may hold an access token)
	done time.Time
	out  any
	err  error
}

// take runs do when it is its turn. Who asked for the very thing that was done while they waited gets its answer.
func (c *crewTurn) take(action string, in p2pIn, do func() (any, error)) (any, error) {
	b, _ := json.Marshal(in)
	what, asked := sha256.Sum256(append([]byte(action+"\n"), b...)), time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.did == what && c.done.After(asked) {
		return c.out, c.err
	}
	c.out, c.err = do()
	c.did, c.done = what, time.Now()
	return c.out, c.err
}

// p2pAction does what the player asked for on a page.
func (a *app) p2pAction(action string, in p2pIn) (any, error) {
	switch action {
	case "create", "join", "leave", "end", "tailnet":
		return a.turn.take(action, in, func() (any, error) { return a.p2pDo(action, in) })
	}
	return a.p2pDo(action, in)
}

// p2pEnded leaves a crew its creator deleted, unless the player left it themself meanwhile: they may be in another by now.
func (a *app) p2pEnded(run *p2pRun) {
	a.turn.mu.Lock()
	defer a.turn.mu.Unlock()
	if a.p2pNow() != run {
		return
	}
	a.p2pLeave(run, a.withdrawInviteKeys())
	a.mu.Lock()
	a.lastErr = "p2p.crew_ended"
	a.mu.Unlock()
	a.bump()
}
