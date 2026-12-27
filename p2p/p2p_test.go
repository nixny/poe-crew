package p2p

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"poecrew/triggers"
)

// t0 is the test clock. Joiners use the real one, and a request more than five minutes off is refused, so a test sets t0
// as it starts (crewOfThree does): one start for all of them failed once the whole run took longer than that.
var t0 = time.Now()

// peer is one app on a test network: its node behind an HTTP server that can be switched off.
type peer struct {
	n    *Node
	srv  *httptest.Server
	down atomic.Bool
}

func newIdentity(t *testing.T) *Identity {
	t.Helper()
	id, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func serve(t *testing.T, n *Node) *peer {
	p := &peer{n: n}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.down.Load() {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		n.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func blobs(t *testing.T) *Blobs { return &Blobs{Dir: filepath.Join(t.TempDir(), "blobs")} }

// crewOfThree: Anna creates the crew; Ben joins through Anna; Cleo joins through Ben.
func crewOfThree(t *testing.T) (a, b, c *peer) {
	t.Helper()
	ctx := context.Background()
	t0 = time.Now()
	an, err := CreateCrew(newIdentity(t), "Testcrew", "Anna", blobs(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	an.Now = func() time.Time { return t0 }
	a = serve(t, an)
	code, err := an.MakeInvite("Ben", 7*24*time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	bn, err := JoinCrew(ctx, newIdentity(t), code, "Ben", blobs(t), nil, t0)
	if err != nil {
		t.Fatalf("Ben joins: %v", err)
	}
	bn.Now = func() time.Time { return t0 }
	b = serve(t, bn)
	code2, _ := an.MakeInvite("Cleo", 7*24*time.Hour, []string{b.srv.URL}) // Cleo reaches only Ben
	cn, err := JoinCrew(ctx, newIdentity(t), code2, "Cleo", blobs(t), nil, t0)
	if err != nil {
		t.Fatalf("Cleo joins via Ben: %v", err)
	}
	cn.Now = func() time.Time { return t0 }
	c = serve(t, cn)
	return a, b, c
}

// lists puts characters on the player's profile page, as far as they are not there: only those count.
func lists(n *Node, names ...string) {
	pr, _ := n.Store.Profile(n.ID.ID())
	had := len(pr.Characters)
	for _, name := range names {
		if !slices.ContainsFunc(pr.Characters, func(c Character) bool { return c.Name == name }) {
			pr.Characters = append(pr.Characters, Character{Name: name})
		}
	}
	if len(pr.Characters) > had {
		n.SetProfile(pr)
	}
}

func mustSync(t *testing.T, from *peer, to *peer) {
	t.Helper()
	if err := from.n.Sync(context.Background(), to.srv.URL); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func deaths(n *Node, id string) int {
	for _, p := range n.Store.Players() {
		if p.ID == id {
			return p.Deaths
		}
	}
	return -1
}

func TestRecordSignature(t *testing.T) {
	id := newIdentity(t)
	r, err := NewRecord(id, KindEvent, 1, 5, Event{Type: "death", Character: "A<b>&c"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Verify(); err != nil {
		t.Fatalf("own record: %v", err)
	}
	for name, mut := range map[string]func(*Record){
		"body":   func(r *Record) { r.Body = strings.Replace(r.Body, "death", "level", 1) },
		"seq":    func(r *Record) { r.Seq = 2 },
		"time":   func(r *Record) { r.At = 6 },
		"kind":   func(r *Record) { r.Kind = KindProfile },
		"author": func(r *Record) { r.Author = newIdentity(t).ID() },
	} {
		x := r
		mut(&x)
		if x.Verify() == nil {
			t.Errorf("%s changed but signature still valid", name)
		}
	}
}

func TestInviteCodeRoundTrip(t *testing.T) {
	t0 = time.Now()
	n, _ := CreateCrew(newIdentity(t), "C", "Anna", nil, t0)
	n.Now = func() time.Time { return t0 }
	code, err := n.MakeInvite("Ben", time.Hour, []string{"http://x"})
	if err != nil {
		t.Fatal(err)
	}
	c, inv, err := DecodeInvite(code)
	if err != nil || inv.CrewID != n.Store.CrewID() || inv.Root != n.ID.ID() || c.Peers[0] != "http://x" {
		t.Fatalf("decode: %v %+v", err, inv)
	}
	if _, _, err := DecodeInvite(code[:len(code)-4] + "AAAA"); err == nil {
		t.Fatal("damaged code accepted")
	}
}

// The core promise: Ben's deaths reach Anna through Cleo while Ben is offline, and everyone ends up with the
// same numbers.
func TestEventsTravelThroughOthers(t *testing.T) {
	a, b, c := crewOfThree(t)
	lists(a.n, "AnnaSorc")
	lists(b.n, "BenTheTitan")
	for range 3 {
		if _, err := b.n.AddEvent(Event{Type: "death", Character: "BenTheTitan", Area: "Canal"}); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, c, b) // Cleo meets Ben
	b.down.Store(true)
	mustSync(t, a, c) // Anna only meets Cleo
	if got := deaths(a.n, b.n.ID.ID()); got != 3 {
		t.Fatalf("Anna sees %d deaths of Ben, want 3", got)
	}
	// Anna's own events go the other way.
	a.n.AddEvent(Event{Type: "level", Character: "AnnaSorc", Level: 12})
	mustSync(t, c, a)
	b.down.Store(false)
	mustSync(t, b, c)
	for _, p := range []*peer{a, b, c} {
		if len(p.n.Store.Feed(10)) != 4 {
			t.Fatalf("feed length differs: %d", len(p.n.Store.Feed(10)))
		}
	}
	if sa, sb := a.n.Store.Summary(), b.n.Store.Summary(); sa.Events[b.n.ID.ID()] != sb.Events[b.n.ID.ID()] {
		t.Fatal("summaries differ")
	}
}

func TestForgeryRefused(t *testing.T) {
	a, b, c := crewOfThree(t)
	ctx := context.Background()
	// Cleo fakes an event in Ben's name: signed by Cleo, claims Ben.
	r, _ := NewRecord(c.n.ID, KindEvent, 1, t0.Unix(), Event{Type: "death"})
	r.Author = b.n.ID.ID()
	if err := c.n.call(ctx, a.srv.URL, "push", map[string]any{"records": []Record{r}}, nil); err == nil {
		t.Fatal("forged record accepted")
	}
	if deaths(a.n, b.n.ID.ID()) != 0 {
		t.Fatal("forged death counted")
	}
	// A member who is not the creator cannot change the crew document.
	doc, v := a.n.Store.Doc()
	doc.Name = "Hijacked"
	fake, _ := NewRecord(c.n.ID, KindCrew, v+1, t0.Unix(), doc)
	if _, err := a.n.Store.Add(fake); err == nil {
		t.Fatal("crew document from a non-creator accepted")
	}
	// An outsider gets nothing.
	out := &Node{ID: newIdentity(t), Store: NewStore(a.n.Store.CrewID(), a.n.Store.Root())}
	if err := out.Sync(ctx, a.srv.URL); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("outsider sync: %v", err)
	}
	// An invitation not signed by a creator does not get anyone in.
	code := forge(t, c.n, InviteCode{Peers: []string{a.srv.URL}}, 0)
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Mallory", nil, nil, t0); err == nil {
		t.Fatal("join with a member-made invitation accepted")
	}
}

func TestRequestAuth(t *testing.T) {
	a, b, _ := crewOfThree(t)
	// A request signed at another time than it claims, or replayed much later, is refused.
	old := b.n.Now
	b.n.Now = func() time.Time { return t0.Add(-time.Hour) }
	if err := b.n.Sync(context.Background(), a.srv.URL); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("stale request: %v", err)
	}
	b.n.Now = old
	mustSync(t, b, a)
}

func TestRemoval(t *testing.T) {
	a, b, c := crewOfThree(t)
	lists(c.n, "CleoChar")
	c.n.AddEvent(Event{Type: "death", Character: "CleoChar"})
	mustSync(t, a, c)
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	// Cleo keeps playing; her new events are refused everywhere, her old one stays.
	c.n.AddEvent(Event{Type: "death", Character: "CleoChar"})
	if err := c.n.Sync(context.Background(), b.srv.URL); err == nil {
		t.Fatal("removed player could still sync")
	}
	if got := deaths(b.n, c.n.ID.ID()); got != 1 {
		t.Fatalf("Ben sees %d deaths of Cleo, want the 1 before removal", got)
	}
	// Even if Cleo's later event reaches Ben through someone else's copy, it does not count.
	evs := c.n.Store.events[c.n.ID.ID()]
	if _, err := b.n.Store.Add(evs[1]); err == nil {
		t.Fatal("event after removal accepted")
	}
	if b.n.Store.IsMember(c.n.ID.ID()) {
		t.Fatal("removed player still a member")
	}
	// Order must not matter: a saved copy (crew chain first, joins after) and a newcomer who learns of the
	// removal before Cleo's join both keep Cleo's one death from before.
	p := filepath.Join(t.TempDir(), "crew.json")
	if err := a.n.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore(p)
	if err != nil {
		t.Fatalf("reload after removal: %v", err)
	}
	for _, pl := range st.Players() {
		if pl.ID == c.n.ID.ID() && (pl.Deaths != 1 || !pl.Removed) {
			t.Fatalf("reloaded: Cleo %+v", pl)
		}
	}
	code, _ := a.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	dn, err := JoinCrew(context.Background(), newIdentity(t), code, "Dave", nil, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	if got := deaths(dn, c.n.ID.ID()); got != 1 {
		t.Fatalf("newcomer sees %d deaths of removed Cleo, want 1", got)
	}
}

func TestHandOverAndLateInvite(t *testing.T) {
	a, b, _ := crewOfThree(t)
	if _, err := a.n.HandOver(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	doc, _ := b.n.Store.Doc()
	if doc.Creator != b.n.ID.ID() {
		t.Fatal("hand-over did not arrive")
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Mine"; return nil }); err == nil {
		t.Fatal("former creator can still change the crew")
	}
	// The new creator's invitation works for a newcomer reaching Anna, who checks it against the chain.
	code, err := b.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	dn, err := JoinCrew(context.Background(), newIdentity(t), code, "Dave", nil, nil, t0)
	if err != nil {
		t.Fatalf("Dave joins: %v", err)
	}
	if d, _ := dn.Store.Doc(); d.Creator != b.n.ID.ID() {
		t.Fatal("Dave did not get the whole chain")
	}
}

func TestInviteExpiryAndRevocation(t *testing.T) {
	a, _, _ := crewOfThree(t)
	ctx := context.Background()
	code, _ := a.n.MakeInvite("", time.Minute, []string{a.srv.URL})
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Late", nil, nil, t0.Add(2*time.Minute)); err == nil {
		t.Fatal("expired invitation accepted by the joiner")
	}
	_, inv, _ := DecodeInvite(code)
	a.n.UpdateCrew(func(d *CrewDoc) error { d.RevokedInvites = append(d.RevokedInvites, inv.ID); return nil })
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Withdrawn", nil, nil, t0); err == nil {
		t.Fatal("withdrawn invitation accepted")
	}
}

func TestMediaTravels(t *testing.T) {
	a, b, c := crewOfThree(t)
	song := fakeMP3(200)
	sum, err := a.n.Blobs.Put(song)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.SetMedia("song_good", &MediaItem{Sum: sum, Name: "Crew", Kind: "song", Ext: "mp3", Size: int64(len(song))}); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	a.down.Store(true)
	mustSync(t, c, b) // Cleo gets the song from Ben
	got, err := c.n.Blobs.Get(sum)
	if err != nil || string(got) != string(song) {
		t.Fatalf("song did not arrive: %v", err)
	}
	if _, err := c.n.Blobs.PutExpect([]byte("other"), sum); err == nil {
		t.Fatal("wrong file accepted under a fingerprint")
	}
	// A file that is not what its slot says (text as a song) is refused on the way in.
	junk := []byte("definitely not audio")
	jsum, _ := a.n.Blobs.Put(junk)
	a.down.Store(false)
	if _, err := a.n.SetMedia("song_death", &MediaItem{Sum: jsum, Name: "x", Kind: "song", Ext: "mp3", Size: int64(len(junk))}); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a) // which says nothing about the exchange itself
	if b.n.Blobs.Has(jsum) {
		t.Fatal("junk stored")
	}
	// A slot of the wrong kind is refused in the crew document itself.
	if _, err := a.n.SetMedia("death_random", &MediaItem{Sum: sum, Name: "x", Kind: "song", Ext: "mp3", Size: 1}); err == nil {
		t.Fatal("song on a sound slot accepted")
	}
}

// TestMediaListsBefore: a crew document from before 24.12. counts on, with its lists and switches of then. Everyone sees
// the files in the pools they belong to now, nothing is silent, and the creator's next change writes it that way.
func TestMediaListsBefore(t *testing.T) {
	a, b, _ := crewOfThree(t)
	doc, v := a.n.Store.Doc()
	raw, _ := json.Marshal(doc)
	old := map[string]any{}
	json.Unmarshal(raw, &old)
	item := func(kind string, n int) MediaItem {
		data := fakeMP3(n)
		sum, err := a.n.Blobs.Put(data)
		if err != nil {
			t.Fatal(err)
		}
		return MediaItem{Sum: sum, Name: kind + strconv.Itoa(n), Kind: kind, Ext: "mp3", Size: int64(len(data))}
	}
	song, death, meme := item("song", 100), item("sound", 101), item("sound", 102)
	old["media"] = map[string]MediaItem{"song_level#" + song.Sum[:12]: song, "song_act#" + song.Sum[:12]: song, "song_crew": song,
		"death#" + death.Sum[:12]: death, "death_random#" + meme.Sum[:12]: meme}
	old["off"] = map[string]bool{"death": true, "fun": true}
	r, err := NewRecord(a.n.ID, KindCrew, v+1, time.Now().Unix(), old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Store.Add(r); err != nil {
		t.Fatalf("a document from before is refused: %v", err)
	}
	mustSync(t, b, a)
	shown := func(p *peer) map[string]int {
		out := map[string]int{}
		ml := p.n.Store.APIMedia(nil)
		for _, m := range ml.Media {
			out[m.Slot]++
		}
		return out
	}
	if got := shown(b); !reflect.DeepEqual(got, map[string]int{"song_good": 1, "song_death": 1, "death_random": 1}) { // one song was in two of the lists
		t.Fatalf("lists of the document from before: %v", got)
	}
	for range 40 { // every roll of the fun sound counts, and none of the cards is silent
		r, err := b.n.AddEvent(Event{Type: "death", Character: "BenTheTitan"})
		if err != nil {
			t.Fatal(err)
		}
		var e Event
		r.Decode(&e)
		for _, c := range e.Cards {
			if c.Silent || c.File == death.Sum || c.Fun != (c.File == meme.Sum) {
				t.Fatalf("card %+v", c)
			}
		}
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil }); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	doc, _ = b.n.Store.Doc()
	want := []string{"death_random#" + meme.Sum[:12], "song_death#" + song.Sum[:12], "song_good#" + song.Sum[:12]}
	if got := sortedKeys(doc.Media); !slices.Equal(got, want) {
		t.Fatalf("after the next change: %v", got)
	}
	if ml := b.n.Store.APIMedia(nil); ml.Used != 2*song.Size+meme.Size {
		t.Fatalf("%d bytes in use", ml.Used)
	}
}

// fakeMP3 builds n MPEG-1 Layer III frames at 128 kbit/s, 44.1 kHz.
func fakeMP3(n int) []byte {
	const flen = 144 * 128000 / 44100
	var b []byte
	for range n {
		f := make([]byte, flen)
		f[0], f[1], f[2], f[3] = 0xFF, 0xFB, 0x90, 0x00
		b = append(b, f...)
	}
	return b
}

func TestSaveLoad(t *testing.T) {
	a, b, _ := crewOfThree(t)
	b.n.AddEvent(Event{Type: "level", Character: "BenTheTitan", Class: "Titan", Level: 83})
	b.n.SetProfile(Profile{Name: "Benjamin", Characters: []Character{{Name: "BenTheTitan", Main: true}}})
	mustSync(t, a, b)
	p := filepath.Join(t.TempDir(), "crew.json")
	if err := a.n.Store.Save(p); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Summary().Events[b.n.ID.ID()] != 1 || st.Name(b.n.ID.ID()) != "Benjamin" {
		t.Fatalf("loaded store differs: %+v", st.Summary())
	}
	for _, pl := range st.Players() {
		if pl.ID == b.n.ID.ID() && pl.Characters["BenTheTitan"].Level != 83 {
			t.Fatal("level lost")
		}
	}
}

func TestManyEventsInBatches(t *testing.T) {
	a, b, _ := crewOfThree(t)
	for i := range batchEvents*2 + 7 {
		b.n.AddEvent(Event{Type: "level", Character: "X", Level: i%100 + 1})
	}
	mustSync(t, a, b)
	if got := a.n.Store.Summary().Events[b.n.ID.ID()]; got != batchEvents*2+7 {
		t.Fatalf("got %d events", got)
	}
}

func TestIdentityFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k", "player.key")
	id1, err := LoadIdentity(p)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := LoadIdentity(p)
	if err != nil || id1.ID() != id2.ID() {
		t.Fatal("key not kept")
	}
	if id, err := NewcomerIdentity(p); err != nil || id.ID() != id1.ID() {
		t.Fatalf("a good key stays: %v", err)
	}
	for _, bad := range []string{"", "\x00\x00\x00", "bm90IGEga2V5"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := LoadIdentity(p); !errors.Is(err, ErrKeyDamaged) {
			t.Fatalf("%q: %v", bad, err)
		}
		if b, _ := os.ReadFile(p); string(b) != bad {
			t.Fatalf("%q was touched", bad)
		}
		fresh, err := NewcomerIdentity(p)
		if err != nil || fresh.ID() == id1.ID() {
			t.Fatalf("%q: a new key: %v", bad, err)
		}
		if again, err := LoadIdentity(p); err != nil || again.ID() != fresh.ID() {
			t.Fatalf("%q: the new key was not kept: %v", bad, err)
		}
		old, _ := filepath.Glob(p + ".damaged-*")
		if len(old) != 1 {
			t.Fatalf("%q: put aside: %v", bad, old)
		}
		if b, _ := os.ReadFile(old[0]); string(b) != bad {
			t.Fatalf("%q: put aside as %q", bad, b)
		}
		os.Remove(old[0])
	}
}

// A player's picture travels like crew media and shows in the player list; anything that is not a picture stays out.
func TestProfilePictureTravels(t *testing.T) {
	a, b, _ := crewOfThree(t)
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	sum, _ := a.n.Blobs.Put(png)
	if _, err := a.n.SetProfile(Profile{Name: "Anna", DiscordID: "123", Pic: sum}); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	if !b.n.Blobs.Has(sum) {
		t.Fatal("picture did not arrive")
	}
	found := false
	for _, p := range b.n.Store.Players() {
		found = found || (p.Name == "Anna" && p.Pic == sum)
	}
	if !found {
		t.Fatalf("player list: %+v", b.n.Store.Players())
	}
	junk := []byte("<html>not a picture</html>")
	jsum, _ := a.n.Blobs.Put(junk)
	a.n.SetProfile(Profile{Name: "Anna", Pic: jsum})
	mustSync(t, b, a) // a picture that is refused does not break the sync
	if b.n.Blobs.Has(jsum) {
		t.Fatal("junk picture stored")
	}
}

// Every app of the crew decides the same cards from the same history: a streak, the dice, the order of lines.
func TestFeedCardsAgree(t *testing.T) {
	a, b, _ := crewOfThree(t)
	lists(b.n, "BenTheTitan")
	at := t0.Add(-time.Hour)
	for i := 0; i < 36; i++ {
		at = at.Add(time.Minute) // a minute apart: a long streak
		if _, err := b.n.AddEventAt(Event{Type: "death", Character: "BenTheTitan"}, at); err != nil {
			t.Fatal(err)
		}
	}
	b.n.AddEventAt(Event{Type: "level", Character: "BenTheTitan", Level: 40}, at.Add(time.Minute))
	mustSync(t, a, b)
	fa, fb := a.n.Store.Feed(100), b.n.Store.Feed(100)
	if len(fa) != 37 || !reflect.DeepEqual(fa, fb) {
		t.Fatalf("feeds differ or are short: %d / %d", len(fa), len(fb))
	}
	if c := fa[0].Cards; len(c) != 1 || c[0].Song != "level" {
		t.Fatalf("newest (level 40): %+v", c)
	}
	if c := fa[1].Cards[0]; c.Kind != "streak" || c.Count != 36 {
		t.Fatalf("36th death in a row: %+v", c)
	}
	if c := fa[2].Cards[0]; c.Milestone != 35 || c.Count != 35 || c.Line == nil || c.Line.Pot != "roast" {
		t.Fatalf("35th death: %+v %+v", c, c.Line)
	}
}

// In a crew without a server the player's app decides acts, map runs and crashes from the crew's history.
func TestFoundCardsP2P(t *testing.T) {
	a, b, _ := crewOfThree(t)
	at := t0
	add := func(n *Node, e Event) []triggers.Card {
		at = at.Add(time.Minute)
		r, err := n.AddEventAt(e, at)
		if err != nil {
			t.Fatal(err)
		}
		var got Event
		r.Decode(&got)
		var out []triggers.Card // title cards are checked in crewstate and server
		for _, c := range got.Cards {
			if c.Kind != "title" {
				out = append(out, c)
			}
		}
		return out
	}
	if c := add(a.n, Event{Type: "act", AreaID: "G3_1", Part: "act", N: 3}); len(c) != 1 || !c[0].First {
		t.Fatalf("first in act 3: %+v", c)
	}
	mustSync(t, b, a)
	if c := add(b.n, Event{Type: "act", AreaID: "G3_2", Part: "act", N: 3}); len(c) != 1 || c[0].First {
		t.Fatalf("second in act 3: %+v", c)
	}
	if c := add(a.n, Event{Type: "act", AreaID: "G2_1", Part: "act", N: 2}); len(c) != 0 {
		t.Fatalf("back to act 2 is no news: %+v", c)
	}
	if c := add(a.n, Event{Type: "map", AreaID: "MapCrypt", Area: "Crypt", Level: 70, Value: 120}); len(c) != 2 || c[0].Count != 1 || !c[0].Own || c[1].Area != "lvl70" {
		t.Fatalf("first clean run (and the crew's first level 70 map): %+v", c)
	}
	mustSync(t, b, a)
	c := add(b.n, Event{Type: "map", AreaID: "MapCrypt", Area: "Crypt", Level: 70, Value: 80})
	if len(c) != 3 || c[1].Kind != "record" || c[1].Was != 120 || c[2].Msg != "crown_tie" || c[2].Part != "king" {
		t.Fatalf("crew best time and a shared map crown (no second level 70 milestone): %+v", c)
	}
	add(a.n, Event{Type: "crash", Reason: "desync"})
	if c := add(a.n, Event{Type: "crash"}); len(c) != 1 || c[0].Count != 2 {
		t.Fatalf("crash streak: %+v", c)
	}
}
