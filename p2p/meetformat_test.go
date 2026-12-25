package p2p

import (
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"testing"
	"time"
)

// The creator's app is newer, and the crew meets in a way this app does not know. Whichever way it hears of that, it says
// that it is too old and writes nothing there: it would take everything for spoilt and write over it.
func TestNewerMeetingPoint(t *testing.T) {
	f := withFakeHook(t)
	look := func() map[string]fakeMsg {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := map[string]fakeMsg{}
		for id, m := range f.msgs {
			out[id] = *m
		}
		return out
	}
	same := func(a, b map[string]fakeMsg) bool {
		return maps.EqualFunc(a, b, func(x, y fakeMsg) bool {
			p, _ := json.Marshal(x)
			q, _ := json.Marshal(y)
			return string(p) == string(q)
		})
	}
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	was := a.m.Cfg

	// What Anna's newer app does: a new board, written in its own way, the crew document, and the note on the old one.
	at := &Meet{Cfg: MeetConfig{Hook: was.Hook, Key: newMeetKey(), V: meetFormat + 1}}
	msg, err := at.call(t.Context(), time.Now(), "POST", "", "pcb9:in a way nobody knows yet", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	at.Cfg.Board = msg.ID
	doc, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Meet = &at.Cfg; return nil })
	if err != nil {
		t.Fatal(err)
	}
	a.m.Left = []meetLeft{{Cfg: was}}
	a.m.Cfg = at.Cfg
	a.n.meetNote(t.Context(), a.m)
	if a.m.Left[0].At == 0 {
		t.Fatal("no note")
	}

	// Ben hears of it from Anna's app, Cleo reads the note.
	if _, err := b.n.Store.Add(doc); err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]*meeter{"Ben": b, "Cleo": cl} {
		x.die(t, "Clearfell")
		before := look()
		for range 3 {
			if _, err := x.n.MeetSync(t.Context(), x.m, true); !errors.Is(err, ErrNewer) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if !same(before, look()) {
			t.Errorf("%s wrote something", name)
		}
		if !x.n.Store.Behind() || x.m.Cfg != was {
			t.Errorf("%s: behind %v, at %+v", name, x.n.Store.Behind(), x.m.Cfg)
		}
	}
	file := filepath.Join(t.TempDir(), "crew.json")
	if err := b.n.Store.Save(file); err != nil {
		t.Fatal(err)
	}
	if st, err := LoadStore(file); err != nil || !st.Behind() {
		t.Errorf("after a new start: %v", err)
	}

	// Joining, and a new code for a member. Also when the code says things this app does not read, or is of another kind.
	code, err := a.n.MakeInvite("Dora", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	ic, inv, err := DecodeInvite(code)
	if err != nil {
		t.Fatal(err)
	}
	inv.Way = "of more than this app reads"
	if ic.Invite, err = NewRecord(a.n.ID, KindInvite, 1, time.Now().Unix(), inv); err != nil {
		t.Fatal(err)
	}
	more, _ := EncodeInvite(ic)
	before := look()
	for _, code := range []string{code, more, "POECREW2.whatever", "POECREW12.x"} {
		if _, _, err := JoinMeet(t.Context(), newIdentity(t), code, "Dora", blobs(t), nil, time.Now); !errors.Is(err, ErrNewer) {
			t.Errorf("joining with %.12s: %v", code, err)
		}
	}
	if err := cl.n.MeetAt(t.Context(), cl.m, ic, inv); !errors.Is(err, ErrNewer) || cl.m.Cfg != was {
		t.Errorf("a new code: %v", err)
	}
	if !same(before, look()) {
		t.Error("a code made this app write something")
	}
	ic.Meet = &was
	if damaged, _ := EncodeInvite(ic); damaged != "" {
		if _, _, err := DecodeInvite(damaged); err == nil || errors.Is(err, ErrNewer) {
			t.Errorf("a changed code of this version: %v", err)
		}
	}
	for _, code := range []string{"POECREW0.x", "POECREW.x", "xPOECREW2.x"} {
		if _, _, err := DecodeInvite(code); errors.Is(err, ErrNewer) {
			t.Errorf("%s passes for a newer code", code)
		}
	}

	// Anna goes back to a way this app knows: the crew is together again.
	if err := a.n.MeetOpen(t.Context(), a.m, was.Hook); err != nil {
		t.Fatal(err)
	}
	recs, _ := a.n.Store.Missing(b.n.Store.Summary(), 1000)
	if _, err := b.n.Store.AddAll(recs); err != nil {
		t.Fatal(err)
	}
	b.sync(t, true)
	a.sync(t, true)
	if b.n.Store.Behind() || deaths(a.n, b.n.ID.ID()) != 1 {
		t.Errorf("behind %v, %d deaths", b.n.Store.Behind(), deaths(a.n, b.n.ID.ID()))
	}
}
