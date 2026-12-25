package p2p

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Managing a crew without a server, case by case (the final acceptance of 23.12.): who is removed and invited again,
// who leaves, and everything at once in any order.

// content is everything a copy holds, not just how much of it (Summary): two copies may not differ in a single record.
func content(n *Node) map[string]string {
	s := n.Store
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for i, r := range s.chain {
		out[fmt.Sprint("doc ", i+1)] = r.Sig
	}
	for id, r := range s.joins {
		out["join "+id] = r.Sig
	}
	for id, r := range s.profiles {
		out["profile "+id] = r.Sig
	}
	for id, evs := range s.events {
		for i, r := range evs {
			out[fmt.Sprint("event ", id, i+1)] = r.Sig
		}
	}
	return out
}

func alike(t *testing.T, what string, ps ...*peer) {
	t.Helper()
	for i, p := range ps[1:] {
		if a, b := content(ps[0].n), content(p.n); !reflect.DeepEqual(a, b) {
			t.Fatalf("%s: copy %d differs: %d and %d records", what, i+1, len(a), len(b))
		}
	}
}

func (p *peer) dies(t *testing.T) {
	t.Helper()
	lists(p.n, "Hero")
	if _, err := p.n.AddEvent(Event{Type: "death", Character: "Hero"}); err != nil {
		t.Fatal(err)
	}
}

// A removed player comes back with an invitation made after the removal, and only with such a one. What they did in
// between counts nowhere, though a friend who was away still has it and brings it along later.
func TestRemovedComesBack(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	now := t0
	for _, p := range []*peer{a, b, c} {
		p.n.Now = func() time.Time { return now }
	}
	c.n.SetProfile(Profile{Name: "Cleo", Addrs: []string{c.srv.URL}})
	c.dies(t)
	mustSync(t, c, a)
	mustSync(t, b, a)
	old, _ := a.n.MakeInvite("", 7*24*time.Hour, []string{a.srv.URL})
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	// Cleo has not heard of it; neither has Ben. He gets her next two deaths and a new name.
	now = now.Add(time.Minute)
	c.dies(t)
	c.dies(t)
	c.n.SetProfile(Profile{Name: "Cleo the Second", Addrs: []string{c.srv.URL}, Characters: []Character{{Name: "Hero"}}})
	mustSync(t, c, b)
	if deaths(b.n, c.n.ID.ID()) != 3 {
		t.Fatal("Ben should have all three")
	}

	now = now.Add(time.Minute)
	if _, err := JoinCrew(ctx, c.n.ID, old, "Cleo", blobs(t), nil, now); err == nil {
		t.Fatal("back with an invitation from before the removal")
	}
	code, _ := a.n.MakeInvite("Cleo", time.Hour, []string{a.srv.URL})
	cn, err := JoinCrew(ctx, c.n.ID, code, "Cleo", blobs(t), nil, now)
	if err != nil {
		t.Fatalf("a new invitation does not bring her back: %v", err)
	}
	cn.Now = c.n.Now
	c = serve(t, cn)
	if deaths(c.n, c.n.ID.ID()) != 1 {
		t.Fatalf("she starts from what the crew kept: %d deaths, want 1", deaths(c.n, c.n.ID.ID()))
	}
	// Events held back from before her return must not get lost: they count from then on.
	if _, err := c.n.AddEventAt(Event{Type: "death", Character: "Hero"}, now.Add(-90*time.Second)); err != nil {
		t.Fatalf("an event from before the return: %v", err)
	}
	for range 2 {
		mustSync(t, b, a)
		mustSync(t, c, b)
		mustSync(t, c, a)
	}
	alike(t, "after the return", a, b, c)
	if deaths(a.n, c.n.ID.ID()) != 2 || deaths(b.n, c.n.ID.ID()) != 2 {
		t.Fatalf("Cleo's deaths: %d at Anna, %d at Ben, want 2", deaths(a.n, c.n.ID.ID()), deaths(b.n, c.n.ID.ID()))
	}

	// The creator's next change writes her down; a newcomer who hears it all at once sees the same.
	if _, err := a.n.InvalidateInvites(); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	mustSync(t, c, a)
	alike(t, "written down", a, b, c)
	if !c.n.Store.Here(c.n.ID.ID()) {
		t.Fatal("Cleo is out again by a change that was not about her")
	}
	code, _ = a.n.MakeInvite("Dave", time.Hour, []string{b.srv.URL})
	dn, err := JoinCrew(ctx, newIdentity(t), code, "Dave", blobs(t), nil, now)
	if err != nil {
		t.Fatal(err)
	}
	d := serve(t, dn)
	mustSync(t, b, a)
	alike(t, "a newcomer", b, d)

	// Out a second time, and back a second time.
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	if a.n.Store.Here(c.n.ID.ID()) || deaths(a.n, c.n.ID.ID()) != 2 {
		t.Fatal("the second removal")
	}
	if err := c.n.Sync(ctx, a.srv.URL); err == nil {
		t.Fatal("still exchanges after the second removal")
	}
	now = now.Add(time.Minute)
	code, _ = a.n.MakeInvite("Cleo", time.Hour, []string{a.srv.URL})
	if cn, err = JoinCrew(ctx, c.n.ID, code, "Cleo", blobs(t), nil, now); err != nil {
		t.Fatalf("the second return: %v", err)
	}
	if deaths(cn, c.n.ID.ID()) != 2 {
		t.Fatal("the second return lost something")
	}
}

// Who leaves is gone for the others as soon as they hear of it: not on the lists, no address to try, no reason to meet
// over Discord only. The history stays, and a valid invitation brings them back, an old one does not.
func TestLeave(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	a.n.SetProfile(Profile{Name: "Anna", Addrs: []string{a.srv.URL}})
	b.n.SetProfile(Profile{Name: "Ben", Addrs: []string{b.srv.URL}})
	c.n.SetProfile(Profile{Name: "Cleo", Addrs: []string{c.srv.URL}})
	c.dies(t)
	mustSync(t, c, a)
	mustSync(t, b, a)
	if a.n.MeetOnly() {
		t.Fatal("everyone has an address")
	}
	old, _ := a.n.MakeInvite("", 7*24*time.Hour, []string{a.srv.URL})
	pr, _ := c.n.Store.Profile(c.n.ID.ID())
	pr.Left, pr.Addrs = true, nil // as the app does it
	c.n.SetProfile(pr)
	mustSync(t, c, b) // only Ben is there
	mustSync(t, a, b)
	id := c.n.ID.ID()
	for _, p := range []*peer{a, b} {
		crew := p.n.Store.APICrew(p.n.ID.ID(), t0.Unix(), nil)
		if len(crew.Members) != 2 || p.n.Store.Here(id) || len(p.n.Store.MemberIDs()) != 2 || p.n.MeetOnly() ||
			strings.Contains(fmt.Sprint(p.n.Store.Addrs("")), c.srv.URL) || deaths(p.n, id) != 1 {
			t.Fatalf("Cleo left, and still: %+v", crew.Members)
		}
	}
	if _, err := a.n.HandOver(id); err == nil {
		t.Fatal("handed the crew to someone who left")
	}
	if _, err := a.n.InvalidateInvites(); err != nil {
		t.Fatal(err)
	}
	if _, err := JoinCrew(ctx, c.n.ID, old, "Cleo", blobs(t), nil, t0); err == nil {
		t.Fatal("back with a withdrawn invitation")
	}
	code, _ := a.n.MakeInvite("", time.Hour, []string{a.srv.URL})
	cn, err := JoinCrew(ctx, c.n.ID, code, "Cleo", blobs(t), nil, t0)
	if err != nil {
		t.Fatalf("back with a new one: %v", err)
	}
	pr, _ = cn.Store.Profile(id) // she has it back from the others
	pr.Left = false
	cn.SetProfile(pr) // the app does so when it starts (p2pAnnounce)
	cl := serve(t, cn)
	mustSync(t, cl, a)
	if !a.n.Store.Here(id) || deaths(a.n, id) != 1 {
		t.Fatal("Cleo is not back")
	}
}

// A crew takes as many players as one on a server.
func TestCrewIsFull(t *testing.T) {
	ctx := context.Background()
	a, _, _ := crewOfThree(t)
	code, _ := a.n.MakeInvite("", time.Hour, []string{a.srv.URL})
	for i := len(a.n.Store.MemberIDs()); i < MaxMembers; i++ {
		if _, err := JoinCrew(ctx, newIdentity(t), code, fmt.Sprint("P", i), nil, nil, t0); err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
	}
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Late", nil, nil, t0); err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatalf("one too many: %v", err)
	}
}

// Everything at once, in any order, with copies that are away for a while: in the end all have the very same records,
// exactly one player manages the crew, and nobody who was removed is in it.
func TestManagingInAnyOrder(t *testing.T) {
	t0 = time.Now()
	runs := 100
	if testing.Short() {
		runs = 20
	}
	if v, err := strconv.Atoi(os.Getenv("POECREW_TEST_RUNS")); err == nil {
		runs = v
	}
	crossed := 0
	for seed := range runs {
		r := rand.New(rand.NewSource(int64(seed)))
		now := t0
		clock := func() time.Time { return now }
		an, err := CreateCrew(newIdentity(t), "Crew", "P0", blobs(t), now)
		if err != nil {
			t.Fatal(err)
		}
		an.Now = clock
		ps := []*peer{serve(t, an)}
		var said []string
		creator := func() *peer { // the one who knows to be it
			for _, p := range ps {
				if d, _ := p.n.Store.Doc(); d.Creator == p.n.ID.ID() {
					return p
				}
			}
			return nil
		}
		enter := func(i int) { // i: a player in ps, or a new one
			c := creator()
			if c == nil {
				return
			}
			code, err := c.n.MakeInvite("", time.Hour, []string{c.srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			id := newIdentity(t)
			if i < len(ps) {
				id = ps[i].n.ID
			}
			n, err := JoinCrew(context.Background(), id, code, fmt.Sprint("P", i), blobs(t), nil, now)
			if err != nil {
				t.Fatalf("seed %d: P%d does not get in: %v\n%s", seed, i, err, strings.Join(said, "\n"))
			}
			n.Now = clock
			if i < len(ps) {
				if err := n.Recall(ps[i].n.Store); err != nil {
					t.Fatal(err)
				}
			}
			n.SetProfile(Profile{Name: fmt.Sprint("P", i)})
			if i < len(ps) {
				ps[i] = serve(t, n)
			} else {
				ps = append(ps, serve(t, n))
			}
		}
		for range 4 {
			enter(len(ps))
		}
		for range 60 {
			now = now.Add(time.Duration(r.Intn(4)) * time.Second) // JoinCrew asks with the real clock
			i, j := r.Intn(len(ps)), r.Intn(len(ps))
			p, q := ps[i], ps[j]
			c := creator()
			d, v := p.n.Store.Doc()
			switch k := r.Intn(12); {
			case k < 4:
				p.n.AddEvent(Event{Type: "death", Character: "Hero"})
				said = append(said, fmt.Sprintf("P%d dies", i))
			case k < 8 && i != j:
				err := p.n.Sync(context.Background(), q.srv.URL)
				said = append(said, fmt.Sprintf("P%d (doc %d) with P%d: %v", i, v, j, err))
			case k == 8 && c != nil && c != q && c.n.Store.IsMember(q.n.ID.ID()):
				_, err := c.n.Remove(q.n.ID.ID())
				said = append(said, fmt.Sprintf("P%d removed: %v", j, err))
			case k == 9 && c != nil && c != q && !c.n.Store.Here(q.n.ID.ID()):
				enter(j)
				said = append(said, fmt.Sprintf("P%d back", j))
			case k == 10 && c != nil && c != q && c.n.Store.Here(q.n.ID.ID()):
				_, err := c.n.HandOver(q.n.ID.ID())
				said = append(said, fmt.Sprintf("handed to P%d: %v", j, err))
			case k == 11 && d.Creator != p.n.ID.ID() && r.Intn(2) == 0:
				pr, _ := p.n.Store.Profile(p.n.ID.ID())
				pr.Left = true
				p.n.SetProfile(pr)
				said = append(said, fmt.Sprintf("P%d leaves", i))
			}
		}
		meet := func() {
			for range 4 { // everyone meets everyone
				for _, p := range ps {
					for _, q := range ps {
						if p != q {
							p.n.Sync(context.Background(), q.srv.URL) // removed players are refused
						}
					}
				}
			}
		}
		meet()
		c := creator()
		if c == nil {
			t.Fatalf("seed %d: nobody manages the crew\n%s", seed, strings.Join(said, "\n"))
		}
		if back, err := c.n.HandBack(); err != nil {
			t.Fatal(err)
		} else if back { // handed over to someone who was leaving
			crossed++
			now = now.Add(time.Second)
			meet()
			c = creator()
		}
		if c == nil || !c.n.Store.Here(c.n.ID.ID()) && len(c.n.Store.MemberIDs()) > 0 {
			t.Fatalf("seed %d: who left manages the crew\n%s", seed, strings.Join(said, "\n"))
		}
		want := content(c.n)
		for i, p := range ps {
			if !c.n.Store.IsMember(p.n.ID.ID()) {
				continue
			}
			if got := content(p.n); !reflect.DeepEqual(got, want) {
				for k, v := range want {
					if got[k] != v {
						said = append(said, fmt.Sprintf("P%d: %s is %.8q, not %.8q", i, k, got[k], v))
					}
				}
				for k := range got {
					if want[k] == "" {
						said = append(said, fmt.Sprintf("P%d has %s too many", i, k))
					}
				}
				t.Fatalf("seed %d: P%d has another crew\n%s", seed, i, strings.Join(said, "\n"))
			}
		}
	}
	t.Logf("%d runs, in %d the crew went to someone who was leaving", runs, crossed)
}

// The same over Discord alone, where nobody ever talks to anyone directly: the crew moves to a new board with every
// removal and every handover, and all who belong to it end up there with the very same records.
func TestMeetManagingInAnyOrder(t *testing.T) {
	runs := 20
	if testing.Short() {
		runs = 5
	}
	if v, err := strconv.Atoi(os.Getenv("POECREW_TEST_RUNS")); err == nil {
		runs = v
	}
	withFakeHook(t)
	tr := http.DefaultTransport.(*http.Transport)
	idle := tr.MaxIdleConnsPerHost
	tr.MaxIdleConnsPerHost = 100 // or this PC runs out of ports
	t.Cleanup(func() { tr.MaxIdleConnsPerHost = idle })
	for seed := range runs {
		t.Run(strconv.Itoa(seed), func(t *testing.T) { // mostly waiting, so all at once
			t.Parallel()
			meetInAnyOrder(t, seed)
		})
	}
}

func meetInAnyOrder(t *testing.T, seed int) {
	t.Helper()
	r := rand.New(rand.NewSource(int64(seed)))
	now := time.Now()
	clock := func() time.Time { return now }
	ps := meetCrew(t, clock, "P1", "P2", "P3")
	var said []string
	creator := func() *meeter {
		for _, p := range ps {
			if d, _ := p.n.Store.Doc(); d.Creator == p.n.ID.ID() {
				return p
			}
		}
		return nil
	}
	// Who leaves is done once the others can know it, as p2pTold in the app: then their app is silent.
	left := map[*meeter]int{} // 1: still telling it, 2: done
	round := func(p *meeter) error {
		if left[p] == 2 {
			return nil
		}
		_, err := p.n.MeetSync(context.Background(), p.m, false)
		if left[p] == 1 {
			if back, e := p.n.HandBack(); e != nil {
				t.Fatal(e)
			} else if back {
				said = append(said, "and gives the crew back")
			} else if err == nil || errors.Is(err, ErrMeetOut) {
				left[p] = 2
			}
		}
		return err
	}
	for range 50 {
		now = now.Add(time.Duration(r.Intn(40)) * time.Second)
		i := r.Intn(len(ps))
		p, c := ps[i], creator()
		switch k := r.Intn(12); {
		case k < 4 && left[p] == 0:
			p.n.AddEvent(Event{Type: "death", Character: "Hero"})
			said = append(said, fmt.Sprintf("P%d dies", i))
		case k < 8:
			said = append(said, fmt.Sprintf("P%d looks: %v", i, round(p)))
		case k == 8 && c != nil && c != p && c.n.Store.Here(p.n.ID.ID()):
			_, err := c.n.Remove(p.n.ID.ID())
			said = append(said, fmt.Sprintf("P%d removed: %v", i, err))
		case k == 9 && c != nil && c != p && !c.n.Store.Here(p.n.ID.ID()):
			for range 12 { // the app makes the code once the board is open (meetSettled)
				if err := round(c); err == nil {
					break
				}
			}
			code, err := c.n.MakeInvite("", time.Hour, nil)
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
			n, m, err := JoinMeet(context.Background(), p.n.ID, code, fmt.Sprint("P", i), &Blobs{Dir: t.TempDir()}, nil, clock)
			said = append(said, fmt.Sprintf("P%d back: %v", i, err))
			if err != nil {
				t.Fatalf("seed %d\n%s", seed, strings.Join(said, "\n"))
			}
			if err := n.Recall(p.n.Store); err != nil {
				t.Fatal(err)
			}
			n.SetProfile(Profile{Name: fmt.Sprint("P", i)})
			ps[i] = &meeter{n, m}
		case k == 10 && c != nil && c != p && c.n.Store.Here(p.n.ID.ID()):
			look := func() {
				for range 5 {
					if round(c) == nil {
						break
					}
				}
			}
			look() // so that nobody gets the crew who already left
			_, err := c.n.HandOver(p.n.ID.ID())
			look()
			said = append(said, fmt.Sprintf("handed to P%d: %v", i, err))
		case k == 11 && c != nil && c != p && left[p] == 0 && r.Intn(2) == 0:
			pr, _ := p.n.Store.Profile(p.n.ID.ID())
			pr.Left = true
			p.n.SetProfile(pr)
			left[p] = 1
			said = append(said, fmt.Sprintf("P%d leaves", i))
		}
	}
	for range 14 {
		now = now.Add(meetNoteStays + time.Second)
		for _, p := range ps {
			round(p) // who was removed is told so
		}
	}
	c := creator()
	if c == nil {
		t.Fatalf("seed %d: nobody manages the crew\n%s", seed, strings.Join(said, "\n"))
	}
	if !c.n.Store.Here(c.n.ID.ID()) && len(c.n.Store.MemberIDs()) > 0 {
		t.Fatalf("seed %d: who left manages the crew\n%s", seed, strings.Join(said, "\n"))
	}
	want := content(c.n)
	for i, p := range ps {
		if !c.n.Store.Here(p.n.ID.ID()) {
			continue // removed, or left: the crew moves on without them
		}
		if got := content(p.n); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: P%d has another crew: %d records, the creator %d; last look: %v\n%s", seed, i, len(got), len(want), round(p), strings.Join(said, "\n"))
		}
	}
}

// Someone new reads who managed the crew one after the other, whatever the players' keys sort like: before, the last
// handover could be missing at first, and a good invitation did not count.
func TestMeetJoinAfterManyHandOvers(t *testing.T) {
	withFakeHook(t)
	ps := meetCrew(t, time.Now, "Ben", "Cleo", "Dina")
	for _, to := range []int{2, 1, 3, 0, 2, 3, 1} {
		c := ps[0]
		for _, p := range ps {
			p.goOn(t)
			if d, _ := p.n.Store.Doc(); d.Creator == p.n.ID.ID() {
				c = p
			}
		}
		if _, err := c.n.HandOver(ps[to].n.ID.ID()); err != nil {
			t.Fatal(err)
		}
		c.goOn(t)
		ps[to].goOn(t) // hears of it
		ps[to].goOn(t) // and opens the crew's new board
	}
	for _, name := range []string{"Emil", "Fina"} {
		e := ps[1].invite(t, time.Now, name)
		ps[1].goOn(t)
		e.goOn(t)
		if !same(e, ps[1]) || e.n.Store.Summary().Crew < 15 {
			t.Fatalf("%s has another crew: %+v, not %+v", name, e.n.Store.Summary(), ps[1].n.Store.Summary())
		}
	}
}

// Only the creator's app can tell a player that they were removed, and only that player: the signed request cannot be
// passed on, no member can send one of their own, and it says nothing once the player is back.
func TestTellRemoved(t *testing.T) {
	a, b, c := crewOfThree(t)
	ctx, ben := context.Background(), b.n.ID.ID()
	if err := a.n.TellRemoved(ctx, b.srv.URL, ben); err == nil || b.n.ToldRemoved() {
		t.Fatalf("Ben is in the crew: %v", err)
	}
	if _, err := a.n.Remove(ben); err != nil {
		t.Fatal(err)
	}
	if err := c.n.TellRemoved(ctx, b.srv.URL, ben); err == nil || b.n.ToldRemoved() {
		t.Fatalf("a member removes another: %v", err)
	}
	if err := a.n.TellRemoved(ctx, c.srv.URL, ben); err == nil || c.n.ToldRemoved() {
		t.Fatalf("what is meant for Ben reached Cleo: %v", err)
	}
	if err := a.n.TellRemoved(ctx, b.srv.URL, ben); err != nil || !b.n.ToldRemoved() {
		t.Fatalf("the creator tells Ben: %v", err)
	}
	doc, _ := a.n.Store.Doc()
	again, _ := json.Marshal(outNotice{doc.CrewID, ben, doc.InviteEpoch})

	code, err := a.n.MakeInvite("Ben", 7*24*time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	bn, err := JoinCrew(ctx, b.n.ID, code, "Ben", nil, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	bn.Now = b.n.Now
	b2 := serve(t, bn)
	if _, _, err := a.n.doRaw(ctx, http.MethodPost, b2.srv.URL, "out", again); err == nil || bn.ToldRemoved() {
		t.Fatalf("Ben is back, and the old request counts again: %v", err)
	}
	if _, err := a.n.Remove(ben); err != nil {
		t.Fatal(err)
	}
	if err := a.n.TellRemoved(ctx, b2.srv.URL, ben); err != nil || !bn.ToldRemoved() {
		t.Fatalf("removed once more: %v", err)
	}
}

// Only a member of this crew can say that a player is not in it. At a member's address may be somebody else by now: the
// app of a friend who changed to another crew, or anything that answers 403. Nor do they get to see the invitation.
func TestRefusalIsTheCrews(t *testing.T) {
	a, b, c := crewOfThree(t)
	ctx := context.Background()
	if _, err := a.n.Remove(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	if err := b.n.Sync(ctx, a.srv.URL); !Refused(err) || !SaysRemoved(err) {
		t.Fatalf("the creator removed Ben: %v", err)
	}

	other, _, _ := crewOfThree(t)
	for name, h := range map[string]http.Handler{
		"another crew's app": other.n.Handler(),
		"anything else": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, wasRemoved, http.StatusForbidden)
		}),
	} {
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, strings.TrimPrefix(r.URL.Path, pathPrefix))
			h.ServeHTTP(w, r)
		}))
		err := c.n.Sync(ctx, srv.URL)
		srv.Close()
		if err == nil || Refused(err) || SaysRemoved(err) || !slices.Equal(asked, []string{"pull"}) {
			t.Errorf("%s: asked %v, %v", name, asked, err)
		}
	}
	// Nobody there, at an address with these digits: that is no refusal either.
	if err := c.n.Sync(ctx, "http://127.0.0.1:403"); err == nil || Refused(err) {
		t.Errorf("nobody there: %v", err)
	}
}
