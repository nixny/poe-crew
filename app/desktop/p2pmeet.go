package main

// The crew's meeting point on Discord (package p2p, meet.go) in the app. Beside Tailscale it is asked every two
// minutes, so nobody has to be awake together with anyone else. For who has no Tailscale it is the way itself: then
// the app looks every few seconds and own news goes out at once. Either way only while the app is awake (live.go),
// and once more just before it rests.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"poecrew/p2p"
)

const (
	meetEvery  = 2 * time.Minute  // beside Tailscale
	meetGuest  = 20 * time.Second // beside Tailscale, for a while after an invitation: a friend may join any moment
	meetSoon   = 30 * time.Second // beside Tailscale, after something of the player's own
	meetInvite = 15 * time.Minute // that while
	meetGone   = 5 * time.Minute  // the webhook was deleted, or this app is too old: asking often changes nothing
	meetFail   = 30 * time.Second
)

var errMeetOnlyWay = errors.New("p2p: someone in the crew has no other way than Discord")

func (a *app) meetPath() string { return filepath.Join(a.p2pDir(), "meet.json") }

// alive tells whether the run is still the app's crew or the ghost of the one it deleted.
func (a *app) alive(run *p2pRun) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.p2p == run || a.ghost == run
}

// meetLoop keeps the crew up to date through its meeting point, if it has one, as long as the run lives.
func (a *app) meetLoop(run *p2pRun) {
	was := false // awake at the last look
	for a.alive(run) {
		wait := 30 * time.Second
		awake := a.awake()
		if awake {
			if !was { // the game starts: what happened meanwhile
				run.mu.Lock()
				run.meetNext = time.Time{}
				run.mu.Unlock()
			}
			wait = a.meetRound(run, false)
		} else if was {
			a.meetRound(run, true) // what happened since the last round, for who plays later
		}
		was = awake
		select {
		case <-time.After(wait):
		case <-run.meetWake:
		}
	}
}

// meetEnd ends the run's exchange: a round under way is given up, and none runs after this.
func (r *p2pRun) meetEnd() {
	r.stop()
	r.meetMu.Lock()
	defer r.meetMu.Unlock()
}

// meetNews has a word to say there: at once if someone has no other way, else soon, in case the PC is switched off
// right after the game.
func (r *p2pRun) meetNews() {
	if r.node.MeetOnly() {
		r.meetPoke(true)
		return
	}
	r.mu.Lock()
	if by := time.Now().Add(meetSoon); r.meetNext.After(by) {
		r.meetNext = by
	}
	r.mu.Unlock()
	r.meetPoke(false)
}

// meetPoke makes the loop look now. news: something of the player's own waits; it does not wait for its turn.
func (r *p2pRun) meetPoke(news bool) {
	if news {
		r.mu.Lock()
		r.meetNext = time.Time{}
		r.mu.Unlock()
	}
	select {
	case r.meetWake <- struct{}{}:
	default:
	}
}

// meetRound exchanges with the meeting point if it is time, and says how long until the next look. last: the app is
// about to rest.
func (a *app) meetRound(run *p2pRun, last bool) time.Duration {
	run.meetMu.Lock()
	defer run.meetMu.Unlock()
	m := a.meetState(run)
	if doc, _ := run.node.Store.Doc(); doc.Meet == nil && m.Cfg.Board == "" {
		run.mu.Lock()
		run.meetErr, run.meetAt = "", time.Time{}
		run.mu.Unlock()
		return 30 * time.Second
	}
	now := time.Now()
	run.mu.Lock()
	next := run.meetNext
	slow, guest := run.meetSlow, now.Before(run.meetGuest)
	run.mu.Unlock()
	if slow && run.node.MeetOnly() { // someone without Tailscale just joined
		next = time.Time{}
	}
	if next.Before(m.Wait) { // Discord asked to wait
		next = m.Wait
	}
	if !last && now.Before(next) {
		return next.Sub(now)
	}
	_, storePath, _ := a.p2pPaths()
	a.p2pSave(run, storePath) // on disk before the others can have it
	limit := time.Minute
	if !last { // nobody waits for this one: time for the largest file too
		limit += p2p.FileTime(p2p.MaxBlob)
	}
	_, err := a.meetDo(run, limit, func(ctx context.Context) error {
		_, err := run.node.MeetSync(ctx, m, last)
		return err
	})
	now = time.Now()
	wait := m.Next(now, err)
	slow = err == nil && !m.More && !run.node.MeetOnly()
	switch {
	case slow && guest:
		wait = meetGuest
	case slow:
		wait = meetEvery
	case errors.Is(err, p2p.ErrMeetGone), errors.Is(err, p2p.ErrMeetOut), errors.Is(err, p2p.ErrNewer):
		wait = meetGone
	case err != nil && !errors.Is(err, p2p.ErrMeetWait):
		wait = meetFail
	}
	run.mu.Lock()
	run.meetNext, run.meetSlow = now.Add(wait), slow
	run.mu.Unlock()
	return wait
}

// meetDo runs one exchange, notes how it went and keeps the place. The caller holds run.meetMu.
func (a *app) meetDo(run *p2pRun, limit time.Duration, do func(ctx context.Context) error) (code string, err error) {
	ctx, cancel := context.WithTimeout(run.ctx, limit)
	defer cancel()
	err = do(ctx)
	if run.ctx.Err() != nil { // stopped meanwhile: that says nothing about the meeting point
		return "", run.ctx.Err()
	}
	switch {
	case err == nil, errors.Is(err, p2p.ErrMeetWait):
	case errors.Is(err, p2p.ErrNewer): // nothing is wrong with Discord: the page says "outdated" (Store.Behind)
	case errors.Is(err, p2p.ErrMeetGone):
		code = "p2p.meet_gone"
	case errors.Is(err, p2p.ErrMeetOut):
		code = "p2p.meet_out"
	default:
		code = "p2p.meet_failed"
	}
	run.mu.Lock()
	changed := run.meetErr != code || run.meetAt.IsZero()
	if err == nil || code != "" || errors.Is(err, p2p.ErrNewer) {
		run.meetErr = code
	}
	if err == nil {
		run.meetAt = time.Now()
	}
	run.mu.Unlock()
	if changed {
		if code != "" {
			log.Printf("p2p meeting point: %v", err)
		}
		a.bump()
	}
	a.meetKeep(run)
	if err == nil {
		a.p2pFlush(run, true) // in touch with the crew: held-back events may go
	}
	return code, err
}

// meetState is the app's place at the meeting point, from the disk at first. The caller holds run.meetMu.
func (a *app) meetState(run *p2pRun) *p2p.Meet {
	if run.meet == nil {
		run.meet = &p2p.Meet{}
		if b, err := os.ReadFile(a.meetPath()); err == nil {
			if json.Unmarshal(b, run.meet) != nil {
				run.meet = &p2p.Meet{}
			}
			run.meetSaved = b
		}
	}
	if run.meet.HTTP == nil { // what goes to Discord counts for the page "Performance" (netcount.go)
		run.meet.HTTP = countedClient("discord", 30*time.Second)
	}
	return run.meet
}

// meetKeep writes the place down if it changed, unless the run is over (as p2pSave). It holds the key, like the crew's
// copy next to it.
func (a *app) meetKeep(run *p2pRun) {
	b, err := json.Marshal(run.meet)
	if err != nil || bytes.Equal(b, run.meetSaved) {
		return
	}
	a.crewFile.Lock()
	defer a.crewFile.Unlock()
	if !a.alive(run) {
		return
	}
	if err := os.WriteFile(a.meetPath(), b, 0o600); err != nil {
		log.Printf("p2p meeting point: save: %v", err)
		return
	}
	run.meetSaved = b
}

// meetTry repeats what Discord asked to wait for, within reason: the player waits for the answer.
func meetTry(ctx context.Context, m *p2p.Meet, do func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	for {
		err := do(ctx)
		if !errors.Is(err, p2p.ErrMeetWait) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(max(time.Until(m.Wait), 0) + 200*time.Millisecond):
		}
	}
}

// meetNow runs do and a round right away, for what the player just did, and gives its error.
func (a *app) meetNow(run *p2pRun, do func(ctx context.Context, m *p2p.Meet) error) error {
	run.meetMu.Lock()
	defer run.meetMu.Unlock()
	m := a.meetState(run)
	err := meetTry(run.ctx, m, func(ctx context.Context) error { return do(ctx, m) })
	if err == nil {
		_, err = a.meetDo(run, time.Minute, func(ctx context.Context) error {
			return meetTry(ctx, m, func(ctx context.Context) error { _, err := run.node.MeetSync(ctx, m, false); return err })
		})
	}
	a.meetKeep(run)
	run.meetPoke(true)
	return err
}

// meetSettled waits until the crew's new board is open after a move, before a code that has to name it is made.
func (a *app) meetSettled(run *p2pRun) error {
	if doc, _ := run.node.Store.Doc(); doc.Meet == nil || doc.Meet.Board != "" {
		return nil
	}
	return a.meetNow(run, func(context.Context, *p2p.Meet) error { return nil })
}

// meetFirst writes down the place of a crew that was just created or joined; its run reads it (meetState).
func (a *app) meetFirst(m *p2p.Meet) {
	b, err := json.Marshal(m)
	if err == nil {
		err = os.WriteFile(a.meetPath(), b, 0o600)
	}
	if err != nil {
		log.Printf("p2p meeting point: save: %v", err)
	}
}
