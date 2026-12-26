package p2p

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"poecrew/crewstate"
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
				lists(p.n, "C"+p.n.ID.ID()[:3])
				e := Event{Type: []string{"death", "level", "area", "stat"}[rng.IntN(4)], Character: "C" + p.n.ID.ID()[:3], Level: rng.IntN(100) + 1}
				if e.Type == "stat" {
					e = Event{Type: "stat", Stat: []string{"deaths", "played", "login"}[rng.IntN(3)], Value: int64(rng.IntN(200))}
				}
				p.n.AddEvent(e)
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

// brokenLine loses requests on the way there, and answers half way back.
type brokenLine struct{ on atomic.Bool }

func (l *brokenLine) RoundTrip(r *http.Request) (*http.Response, error) {
	x := rand.IntN(100)
	if l.on.Load() && x < 10 {
		return nil, errors.New("line cut")
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && l.on.Load() && x < 25 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(b[:len(b)/2]), iotest.ErrReader(io.ErrUnexpectedEOF)))
	}
	return resp, err
}

// TestFullCrewAtOnce: twenty apps play and exchange at the same time over lines that break, each away now and then.
// Afterwards nobody's counters are wrong, and everybody's pages are the same.
func TestFullCrewAtOnce(t *testing.T) {
	const events = 250
	ctx := context.Background()
	t0 = time.Now()
	line := &brokenLine{}
	hc := &http.Client{Transport: line, Timeout: 20 * time.Second}
	an, err := CreateCrew(newIdentity(t), "Full", "P0", blobs(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	an.HTTP = hc
	peers := []*peer{serve(t, an)}
	for i := 1; i < MaxMembers; i++ {
		code, err := an.MakeInvite("", time.Hour, []string{peers[rand.IntN(i)].srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		n, err := JoinCrew(ctx, newIdentity(t), code, fmt.Sprintf("P%d", i), blobs(t), hc, t0)
		if err != nil {
			t.Fatalf("join %d: %v", i, err)
		}
		peers = append(peers, serve(t, n))
	}
	want := make([]int, len(peers))
	var broke atomic.Int64
	line.on.Store(true)
	var wg sync.WaitGroup
	for i, p := range peers {
		lists(p.n, "Hero")
		wg.Go(func() {
			for k := range events {
				e := Event{Type: "level", Character: "Hero", Level: k%100 + 1}
				if rand.IntN(10) < 7 {
					e = Event{Type: "death", Character: "Hero", AreaID: "MapCrypt", Area: "Crypt"}
					want[i]++
				} else if k > 0 && rand.IntN(10) == 0 { // the game says there were two more
					want[i] += 2
					e = Event{Type: "stat", Stat: "deaths", Value: int64(want[i])}
				}
				rec, err := p.n.AddEvent(e)
				if err != nil {
					t.Error(err)
					return
				}
				if rand.IntN(25) == 0 {
					p.down.Store(!p.down.Load())
				}
				if q := peers[rand.IntN(len(peers))]; p.down.Load() || q == p {
					continue
				} else if rand.IntN(2) == 0 {
					p.n.Publish(ctx, []string{q.srv.URL}, rec)
				} else if p.n.Sync(ctx, q.srv.URL) != nil {
					broke.Add(1)
				}
			}
		})
	}
	wg.Wait()
	line.on.Store(false)
	for _, p := range peers {
		p.down.Store(false)
	}
	rounds := 0
	for same := false; !same; rounds++ { // everybody asks one other, as the apps do
		if rounds == 50 {
			t.Fatal("never the same")
		}
		for i, p := range peers {
			q := peers[(i+1+rand.IntN(len(peers)-1))%len(peers)]
			wg.Go(func() {
				if err := p.n.Sync(ctx, q.srv.URL); err != nil {
					t.Error("on a good line:", err)
				}
			})
		}
		wg.Wait()
		same = !slices.ContainsFunc(peers, func(p *peer) bool { return !reflect.DeepEqual(p.n.Store.Summary(), an.Store.Summary()) })
	}
	page := func(p *peer) string {
		b, _ := json.Marshal([]any{p.n.Store.APIStats(crewstate.StatsQuery{Now: t0.Unix() + 60}), p.n.Store.APIFeed("")})
		return string(b)
	}
	for i, p := range peers {
		if page(p) != page(peers[0]) {
			t.Errorf("copy %d shows other pages", i)
		}
		for j, q := range peers {
			if got := deaths(p.n, q.n.ID.ID()); got != want[j] {
				t.Errorf("copy %d has %d deaths of %d, not %d", i, got, j, want[j])
			}
		}
	}
	t.Logf("%d players, %d events, %d exchanges broke off; the same after %d rounds", len(peers), len(peers)*events, broke.Load(), rounds)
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
