package p2p

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// countingTransport counts the bytes a node sends and receives, to see what the exchange costs.
type countingTransport struct {
	sent, recv atomic.Int64
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.ContentLength > 0 {
		c.sent.Add(r.ContentLength)
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		resp.Body = &countingBody{ReadCloser: resp.Body, n: &c.recv}
	}
	return resp, err
}

type countingBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	k, err := b.ReadCloser.Read(p)
	b.n.Add(int64(k))
	return k, err
}

// TestConvergence plays a messy evening: six players, people coming and going, events while others are away,
// syncs between random pairs, a removal and a hand-over in between. At the end, after everyone has met
// everyone, all copies must be identical: same records, same numbers.
func TestConvergence(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint("seed", seed), func(t *testing.T) { convergeOnce(t, seed) })
	}
}

func convergeOnce(t *testing.T, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, 2))
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	peers := []*peer{a, b, c}
	for i := range 3 { // three more join through random members
		via := peers[rng.IntN(len(peers))]
		code, err := a.n.MakeInvite("", time.Hour, []string{via.srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		n, err := JoinCrew(ctx, newIdentity(t), code, fmt.Sprintf("P%d", i+4), blobs(t), nil, t0)
		if err != nil {
			t.Fatalf("join %d: %v", i, err)
		}
		n.Now = func() time.Time { return t0 }
		peers = append(peers, serve(t, n))
	}
	creator := a
	removed := map[*peer]bool{}
	for round := range 400 {
		p := peers[rng.IntN(len(peers))]
		switch x := rng.IntN(100); {
		case x < 45: // play
			if !removed[p] {
				typ := []string{"death", "level", "area"}[rng.IntN(3)]
				lists(p.n, "C"+p.n.ID.ID()[:3])
				p.n.AddEvent(Event{Type: typ, Character: "C" + p.n.ID.ID()[:3], Level: rng.IntN(100) + 1})
			}
		case x < 55: // come or go
			p.down.Store(!p.down.Load())
		case x < 58: // new profile
			if !removed[p] {
				p.n.SetProfile(Profile{Name: fmt.Sprintf("N%d", round)})
			}
		default: // meet someone
			q := peers[rng.IntN(len(peers))]
			if q != p && !q.down.Load() && !p.down.Load() {
				p.n.Sync(ctx, q.srv.URL) // errors are normal here (removed players, offline)
			}
		}
		if round == 150 { // the creator removes the last player who joined
			victim := peers[len(peers)-1]
			if !creator.n.Store.IsMember(victim.n.ID.ID()) { // one can only remove a player one knows: meet first
				victim.down.Store(false)
				creator.n.Sync(ctx, victim.srv.URL)
			}
			if _, err := creator.n.Remove(victim.n.ID.ID()); err != nil {
				t.Fatal(err)
			}
			removed[victim] = true
		}
		if round == 250 { // and hands the crew over to Ben
			if _, err := creator.n.HandOver(b.n.ID.ID()); err != nil {
				t.Fatal(err)
			}
			creator = b
		}
	}
	// Everyone comes back and meets everyone (twice, so records pass through). Someone whose join the creator had
	// not seen at the removal is out (all open invitations stop counting then) and is treated like removed.
	for _, p := range peers {
		p.down.Store(false)
	}
	for range 2 {
		for _, p := range peers {
			for _, q := range peers {
				if p != q {
					p.n.Sync(ctx, q.srv.URL)
				}
			}
		}
	}
	for _, p := range peers {
		if !removed[p] && !b.n.Store.IsMember(p.n.ID.ID()) {
			removed[p] = true
		}
	}
	for range 2 {
		for _, p := range peers {
			for _, q := range peers {
				if p != q && !removed[p] && !removed[q] {
					if err := p.n.Sync(ctx, q.srv.URL); err != nil {
						t.Fatalf("final sync: %v", err)
					}
				}
			}
		}
	}
	want := a.n.Store.Summary()
	wantPlayers := a.n.Store.Players()
	for i, p := range peers {
		if removed[p] {
			continue
		}
		if got := p.n.Store.Summary(); !reflect.DeepEqual(got, want) {
			t.Fatalf("copy %d differs:\n got %+v\nwant %+v", i, got, want)
		}
		if got := p.n.Store.Players(); !reflect.DeepEqual(got, wantPlayers) {
			t.Fatalf("copy %d computes other numbers", i)
		}
	}
	if d, _ := a.n.Store.Doc(); d.Creator != b.n.ID.ID() {
		t.Fatal("hand-over lost")
	}
	total := 0
	for _, n := range want.Events {
		total += int(n)
	}
	t.Logf("converged: %d players, %d events, crew version %d", len(wantPlayers), total, want.Crew)
}

// TestTrafficFullCrew measures what a sync costs in a full crew: 20 players with 2000 events each (a long
// league), first a cold start (a new member gets everything), then an idle sync (nothing new), then one death.
func TestTrafficFullCrew(t *testing.T) {
	t0 = time.Now()
	if testing.Short() {
		t.Skip("slow")
	}
	ctx := context.Background()
	an, _ := CreateCrew(newIdentity(t), "Big", "Anna", nil, t0)
	an.Now = func() time.Time { return t0 }
	a := serve(t, an)
	// 18 members, made directly in Anna's store (no network needed to build the copy).
	for i := range 18 {
		id := newIdentity(t)
		code, _ := an.MakeInvite("", time.Hour, nil)
		ic, _, _ := DecodeInvite(code)
		j, _ := NewRecord(id, KindJoin, 1, t0.Unix(), Join{CrewID: an.Store.CrewID(), Name: fmt.Sprintf("P%d", i), Invite: ic.Invite})
		if _, err := an.Store.Add(j); err != nil {
			t.Fatal(err)
		}
		m := &Node{ID: id, Store: an.Store, Now: an.Now}
		lists(m, "Char")
		for k := range 2000 {
			if _, err := m.AddEvent(Event{Type: "level", Character: "Char", Level: k%100 + 1, Area: "The Riverbank"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	ct := &countingTransport{}
	newID := newIdentity(t)
	code, _ := an.MakeInvite("", time.Hour, []string{a.srv.URL})
	start := time.Now()
	n, err := JoinCrew(ctx, newID, code, "New", nil, &http.Client{Transport: ct}, t0)
	if err != nil {
		t.Fatal(err)
	}
	cold := time.Since(start)
	coldBytes := ct.sent.Load() + ct.recv.Load()
	ct.sent.Store(0)
	ct.recv.Store(0)
	start = time.Now()
	if err := n.Sync(ctx, a.srv.URL); err != nil {
		t.Fatal(err)
	}
	idle, idleBytes := time.Since(start), ct.sent.Load()+ct.recv.Load()
	ct.sent.Store(0)
	ct.recv.Store(0)
	an.AddEvent(Event{Type: "death", Character: "AnnaChar", Area: "Ogham"})
	n.Sync(ctx, a.srv.URL)
	oneBytes := ct.sent.Load() + ct.recv.Load()
	start = time.Now()
	players := n.Store.Players()
	statsTime := time.Since(start)
	if got := n.Store.Summary().Events; len(got) != 19 {
		t.Fatalf("authors: %d", len(got))
	}
	t.Logf("cold start: %d events, %.1f MB, %v", 18*2000+1, float64(coldBytes)/1e6, cold.Round(time.Millisecond))
	t.Logf("idle sync: %.1f KB, %v", float64(idleBytes)/1e3, idle.Round(time.Millisecond))
	t.Logf("one new death: %.1f KB", float64(oneBytes)/1e3)
	t.Logf("computing the numbers for %d players: %v", len(players), statsTime.Round(time.Millisecond))
}
