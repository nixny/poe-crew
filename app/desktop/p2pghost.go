package main

// A deleted crew's ghost. When the creator deletes a crew without a server, every member's app has to hear of it,
// and it can only hear it from another app. Since the apps rest outside the game (live.go), hardly anyone is
// reachable at the moment of deleting. So for the creator the crew is gone at once (no crew on the app page, none
// in the dashboard), but its run stays behind: whenever this app is awake it opens the way, syncs with the members
// and writes to the meeting point on Discord, and each member who syncs learns of the deletion and leaves. After 60
// days, or as soon as the creator creates or joins another crew, the ghost ends and takes this app's device out of the
// crew's tailnet, as leaving does.
//
// A player who leaves while the creator cannot hear it leaves a ghost as well, until the creator has heard. That matters
// most after handing the crew over: else nobody would ever know who manages it now.

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"poecrew/p2p"
	"poecrew/tailnet"
)

// ghostKeep is how long the deletion is passed on: long enough for a member who pauses between two leagues. At rest
// the ghost costs nothing (proposed by the infrastructure session instead of the first two weeks).
const ghostKeep = 60 * 24 * time.Hour

// p2pGhost turns the run of the crew this player just deleted or left into its ghost. It tells whether it did: the "end"
// action and p2pLoop may both come here, and only the first counts. The invitation keys are withdrawn by the caller.
func (a *app) p2pGhost(run *p2pRun) bool {
	a.mu.Lock()
	if a.p2p != run {
		a.mu.Unlock()
		return false
	}
	a.p2p, a.ghost = nil, run
	a.set.P2P, a.set.P2PTSKey, a.set.P2PEndedAt = false, "", time.Now().Unix()
	a.crewErrOver()
	a.save()
	a.mu.Unlock()
	_, storePath, _ := a.p2pPaths()
	run.mu.Lock()
	run.dirty = true
	run.mu.Unlock()
	a.p2pSave(run, storePath) // the deletion itself: it has to survive a restart
	go a.ghostLoop(run, storePath)
	run.meetPoke(true) // the members hear of it at the meeting point, whenever they play
	a.bump()
	return true
}

// resumeGhost opens the deleted crew again after a restart of the app, if its time is not over.
func (a *app) resumeGhost() {
	key, storePath, blobs := a.p2pPaths()
	id, err := p2p.LoadIdentity(key)
	var st *p2p.Store
	if err == nil {
		st, err = p2p.LoadStore(storePath)
	}
	if err == nil {
		doc, _ := st.Doc()
		if me, _ := st.Profile(id.ID()); !me.Left && !(doc.Ended && doc.Creator == id.ID()) {
			err = os.ErrNotExist // not a crew this player deleted or left
		}
	}
	if err != nil {
		a.mu.Lock()
		a.set.P2PEndedAt = 0
		a.save()
		a.mu.Unlock()
		return
	}
	run := a.p2pRunOf(&p2p.Node{ID: id, Store: st, Blobs: blobs}, false)
	if me, _ := st.Profile(id.ID()); me.Left {
		run.leaving = time.Now()
	}
	a.mu.Lock()
	a.ghost = run
	a.mu.Unlock()
	go a.ghostLoop(run, storePath)
	go a.meetLoop(run)
	if run.builtin {
		go a.tailnetSweep(run)
	}
}

// ghostLoop passes the deletion on while the app is awake, and ends the ghost when its time is over. That a player left
// is passed on until the creator knows it (p2pTold).
func (a *app) ghostLoop(g *p2pRun, storePath string) {
	var tried time.Time
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		a.mu.Lock()
		still, endedAt := a.ghost == g, a.set.P2PEndedAt
		a.mu.Unlock()
		if !still {
			return
		}
		if endedAt == 0 || time.Since(time.Unix(endedAt, 0)) >= ghostKeep {
			a.ghostEnd()
			return
		}
		want := a.awake()
		g.mu.Lock()
		up, shut := g.up, g.shut
		g.mu.Unlock()
		switch {
		case want && !up && !shut && time.Since(tried) >= netRetry:
			tried = time.Now()
			if err := a.p2pUp(g, nil); err != nil {
				log.Printf("p2p: deleted crew: %v", err)
				if tailnet.IsKeyRefused(err) { // the crew's network has shut this device out: that way never opens again
					if doc, _ := g.node.Store.Doc(); doc.Meet == nil {
						a.ghostEnd() // nor is there another one
						return
					}
					g.mu.Lock()
					g.shut = true
					g.mu.Unlock()
				}
			} else {
				up = true
			}
			a.mu.Lock()
			still = a.ghost == g
			a.mu.Unlock()
			if !still { // ended while the way was being opened
				a.p2pDown(g)
				return
			}
		case !want && up:
			a.p2pDown(g)
			up = false
		}
		var refused int
		var who map[string]bool
		if up {
			_, refused, who = a.syncAll(g, 20*time.Second)
		}
		g.mu.Lock()
		left := !g.leaving.IsZero()
		g.mu.Unlock()
		told := left && (len(who) == 0 && refused > 0 || a.p2pTold(g, who))
		a.p2pSave(g, storePath)
		if told {
			a.ghostEnd()
			return
		}
		select {
		case <-tick.C:
		case <-g.wake:
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// ghostStop closes the ghost without anything else (the app is reset or ends).
func (a *app) ghostStop() {
	a.mu.Lock()
	g := a.ghost
	a.ghost = nil
	a.mu.Unlock()
	if g != nil {
		g.meetEnd()
		a.p2pDown(g)
		// A round's save that is being written finishes first; later ones find the ghost gone and do nothing (p2pSave).
		// Without this the folder could still be written to after "stopped" (the Mac session saw a test's clean-up
		// fail on it once in twenty runs).
		a.crewFile.Lock()
		a.crewFile.Unlock()
	}
}

// ghostEnd ends the passing on for good: this app's device leaves the crew's tailnet, as when leaving a crew.
func (a *app) ghostEnd() {
	a.mu.Lock()
	g := a.ghost
	a.ghost = nil
	had := a.set.P2PEndedAt != 0
	a.set.P2PEndedAt = 0
	if had {
		a.save()
	}
	a.mu.Unlock()
	if g == nil {
		return
	}
	g.meetEnd()
	a.p2pQuitTailnet(g, false) // at rest the way stays closed: the creator's app removes its device through Tailscale's own API
	a.p2pDown(g)
	os.RemoveAll(filepath.Join(a.p2pDir(), "tailnet"))
	os.Remove(a.meetPath())
}

// p2pQuitTailnet takes this app's device out of the crew's tailnet, if the crew uses the built-in Tailscale. The
// creator's app may delete its own device; everyone else logs out, and the creator's app tidies such logged-out
// devices away (tailnetSweep), once more before it goes itself. wait: open the way first if the app rests (logging out
// needs it). It returns a warning for the page when the device could not be taken out.
func (a *app) p2pQuitTailnet(run *p2pRun, wait bool) string {
	run.mu.Lock()
	builtin := run.builtin
	run.mu.Unlock()
	if !builtin {
		return ""
	}
	if wait {
		a.p2pAwaitUp(run) // at rest the built-in Tailscale is off: it has to be up to log this device out
	}
	run.mu.Lock()
	tn, addr, out := run.tn, run.addr, run.isOut()
	run.mu.Unlock()
	removed := 0
	if ad := a.tsAdmin(); ad != nil && addr != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		var err error
		if removed, err = ad.RemoveDevicesAt(ctx, []string{addr}, "-"+deviceShort(run.node.ID.ID())); err == nil {
			tailnetTidy(ctx, ad, run) // for the last time: with this app the one goes that does it
		}
		cancel()
	}
	if tn == nil {
		if removed == 0 && !out { // who was removed: the creator's app took the device out
			return "p2p.tailnet_admin"
		}
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := tn.Logout(ctx); err != nil && removed == 0 {
		log.Printf("tailnet: logout: %v", err)
		if out {
			return ""
		}
		return "p2p.tailnet_admin"
	}
	return ""
}
