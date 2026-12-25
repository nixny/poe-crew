package p2p

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// forge is a code that n signs without being the creator.
func forge(t *testing.T, n *Node, c InviteCode, epoch int64) string {
	t.Helper()
	r, err := NewRecord(n.ID, KindInvite, 1, n.now().Unix(), Invite{CrewID: n.Store.CrewID(), Root: n.Store.Root(), ID: "forged",
		Expires: n.now().Unix() + 3600, Epoch: epoch, Way: c.way()})
	if err != nil {
		t.Fatal(err)
	}
	c.Invite = r
	code, err := EncodeInvite(c)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// The creator's signature covers where a code leads.
func TestInviteCannotBeRedirected(t *testing.T) {
	a, _, _ := crewOfThree(t)
	code, err := a.n.MakeInviteWith("", time.Hour, []string{a.srv.URL}, &TailnetAccess{Key: "tskey-auth-a"})
	if err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func(*InviteCode){
		"address":       func(c *InviteCode) { c.Peers = []string{"http://100.64.0.66:47823"} },
		"tailnet":       func(c *InviteCode) { c.Tailnet = &TailnetAccess{Key: "tskey-auth-b"} },
		"no tailnet":    func(c *InviteCode) { c.Tailnet = nil },
		"meeting point": func(c *InviteCode) { c.Meet = &MeetConfig{Hook: "1/x", Key: newMeetKey(), Board: "1"} },
	} {
		c, _, err := DecodeInvite(code)
		if err != nil {
			t.Fatal(err)
		}
		change(&c)
		other, _ := EncodeInvite(c)
		if _, _, err := DecodeInvite(other); err == nil {
			t.Errorf("another %s went unnoticed", what)
		}
	}
}

// Whoever was removed cannot lure an app to a board they read along: neither with a code of their own nor with the one
// from before. A code of a creator the app has not heard of counts, once the board there tells of the hand-over.
func TestMeetAtOnlyTheCreators(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	for _, p := range c {
		p.goOn(t)
	}
	old, err := a.n.MakeInvite("", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	a.goOn(t)
	b.goOn(t)
	b.die(t, "Crypt")
	at := func(p *meeter, code string) error {
		ic, inv, err := DecodeInvite(code)
		if err != nil {
			t.Fatal(err)
		}
		return p.n.MeetAt(context.Background(), p.m, ic, inv)
	}
	seen := func() string { // everything at Discord
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := json.Marshal(f.msgs)
		return string(b)
	}
	place, before := b.m.Cfg, seen()
	if err := at(b, old); err == nil || b.m.Cfg != place {
		t.Fatalf("back to the board the removed player knows: %v", err)
	}
	doc, _ := b.n.Store.Doc()
	if err := at(b, forge(t, cl.n, InviteCode{Meet: &cl.m.Cfg}, doc.InviteEpoch+5)); !errors.Is(err, ErrInviteAuthor) || b.m.Cfg != place {
		t.Fatalf("a removed player's code counted: %v", err)
	}
	if seen() != before {
		t.Fatal("something was left at the wrong board")
	}

	// Ben is away while the crew is handed over, and the old webhook is gone when he comes back.
	d := a.invite(t, time.Now, "Dina")
	a.goOn(t)
	if _, err := a.n.HandOver(d.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	a.goOn(t)
	d.goOn(t)
	d.goOn(t)
	a.goOn(t)
	if doc, _ := b.n.Store.Doc(); doc.Creator != a.n.ID.ID() {
		t.Fatal("Ben heard of it already")
	}
	code, err := d.n.MakeInvite("", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := at(b, code); err != nil || b.m.Cfg.Board != d.board(t) {
		t.Fatalf("the new creator's code does not count: %v", err)
	}
	b.goOn(t)
	d.goOn(t)
	if !same(b, d) {
		t.Fatal("Ben and Dina are not together")
	}
}
