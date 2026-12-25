package p2p

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"poecrew/crewstate"
	"poecrew/triggers"
)

// newerDoc is what a newer app of the creator would sign next: the crew document with more in it.
func newerDoc(t *testing.T, a *peer, edit func(map[string]any)) {
	t.Helper()
	doc, v := a.n.Store.Doc()
	raw, _ := json.Marshal(doc)
	m := map[string]any{}
	json.Unmarshal(raw, &m)
	edit(m)
	r, err := NewRecord(a.n.ID, KindCrew, v+1, t0.Unix(), m)
	if err != nil {
		t.Fatal(err)
	}
	// The creator's own copy has it whatever this version makes of it: their app is the newer one.
	a.n.Store.mu.Lock()
	defer a.n.Store.mu.Unlock()
	a.n.Store.chain = append(a.n.Store.chain, r)
	var d CrewDoc
	r.Decode(&d)
	a.n.Store.doc = d
}

// TestNewerLists: a newer version has a media list and a line this one does not know. The crew document counts all the
// same, with its new name; such a file is neither fetched nor shown, and stays when an older app writes the document.
func TestNewerLists(t *testing.T) {
	a, b, _ := crewOfThree(t)
	song := fakeMP3(120)
	sum, _ := a.n.Blobs.Put(song)
	newerDoc(t, a, func(m map[string]any) {
		m["name"] = "Neuer Name"
		m["media"] = map[string]any{"song_boss#" + sum[:12]: map[string]any{"sum": sum, "name": "1", "kind": "song", "ext": "mp3", "size": len(song)}}
		m["lines"] = triggers.LineSet{Last: 1, Off: []string{"boss/3"}, Own: []triggers.OwnLine{{N: 1, Group: "boss", Text: "Geschafft"}}}
	})
	mustSync(t, b, a)
	if doc, _ := b.n.Store.Doc(); doc.Name != "Neuer Name" || b.n.Store.Behind() {
		t.Fatalf("the document did not count: %q, behind %v", doc.Name, b.n.Store.Behind())
	}
	if b.n.Blobs.Has(sum) || len(b.n.Store.APIMedia(nil).Media) != 0 {
		t.Fatal("a file of an unknown list was fetched or is shown")
	}
	doc, _ := b.n.Store.Doc()
	crewstate.Lines(doc.Lines, nil, "de", false)
	if _, err := b.n.AddEvent(Event{Type: "death", Character: "BenTheTitan"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Noch neuer"; return nil }); err != nil {
		t.Fatal(err)
	}
	if doc, _ := a.n.Store.Doc(); len(doc.Media) != 1 {
		t.Fatal("the file of the unknown list is gone")
	}
}

// TestBehind: a document this app does not understand at all. It says so, the rest of the exchange goes on in both
// directions, a friend cannot join with this app, and a copy a newer version wrote is not opened.
func TestBehind(t *testing.T) {
	a, b, _ := crewOfThree(t)
	code, err := a.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	newerDoc(t, a, func(m map[string]any) {
		m["name"] = "Neuer Name"
		m["members"].([]any)[0].(map[string]any)["role"] = "captain"
	})
	lists(a.n, "AnnaHero")
	lists(b.n, "BenTheTitan")
	for _, p := range []*peer{a, b} {
		pr, _ := p.n.Store.Profile(p.n.ID.ID())
		if _, err := p.n.AddEvent(Event{Type: "death", Character: pr.Characters[0].Name}); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, b, a)
	if !b.n.Store.Behind() || a.n.Store.Behind() {
		t.Fatalf("behind: Ben %v, Anna %v", b.n.Store.Behind(), a.n.Store.Behind())
	}
	if deaths(b.n, a.n.ID.ID()) != 1 || deaths(a.n, b.n.ID.ID()) != 1 {
		t.Fatalf("deaths did not travel: %d at Ben's, %d at Anna's", deaths(b.n, a.n.ID.ID()), deaths(a.n, b.n.ID.ID()))
	}
	if doc, _ := b.n.Store.Doc(); doc.Name != "Testcrew" {
		t.Fatalf("a document nobody understands counted: %q", doc.Name)
	}
	// Anna's app pushes to Ben's: his takes the rest, and does not answer that Anna is no member.
	if err := a.n.Sync(context.Background(), b.srv.URL); err != nil {
		t.Fatalf("Anna to Ben: %v", err)
	}
	dave := newIdentity(t)
	if _, err := JoinCrew(context.Background(), dave, code, "Dave", nil, nil, t0); !errors.Is(err, ErrNewer) {
		t.Fatalf("joining with an old app: %v", err)
	}
	if a.n.Store.IsMember(dave.ID()) || len(a.n.Store.MemberIDs()) != 3 {
		t.Fatal("an app that could not join is in the crew")
	}
	// Ben's own copy opens as before; Anna's, written by the newer app, does not: saved again, its end would be gone.
	path := filepath.Join(t.TempDir(), "crew.json")
	b.n.Store.Save(path)
	if st, err := LoadStore(path); err != nil || st.Behind() {
		t.Fatalf("Ben's copy: %v", err)
	}
	a.n.Store.Save(path)
	if _, err := LoadStore(path); !errors.Is(err, ErrNewer) {
		t.Fatalf("a newer version's copy: %v", err)
	}
	// What this app itself gets wrong has nothing to do with versions.
	d, _, _ := crewOfThree(t)
	if _, err := d.n.UpdateCrew(func(d *CrewDoc) error { d.Members[0].Role = "captain"; return nil }); err == nil || errors.Is(err, ErrNewer) {
		t.Fatalf("a wrong change of one's own: %v", err)
	}
	if d.n.Store.Behind() {
		t.Fatal("behind through a change of one's own")
	}
}

// TestMediaBy: the page names who added a file. That is the creator of then, also after the crew was handed over.
func TestMediaBy(t *testing.T) {
	a, b, _ := crewOfThree(t)
	now := t0
	a.n.Now, b.n.Now = func() time.Time { return now }, func() time.Time { return now }
	place := func(p *peer, n int, name string) {
		t.Helper()
		data := fakeMP3(n)
		sum, _ := p.n.Blobs.Put(data)
		now = now.Add(time.Hour)
		if _, err := p.n.SetMedia("song_good#"+sum[:12], &MediaItem{Sum: sum, Name: name, Kind: "song", Ext: "mp3", Size: int64(len(data)), Created: now.Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	place(a, 100, "A1")
	now = now.Add(time.Hour)
	if _, err := a.n.HandOver(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	place(b, 101, "B1")
	mustSync(t, a, b)
	for _, p := range []*peer{a, b} {
		got := map[string]string{}
		for _, m := range p.n.Store.APIMedia(nil).Media {
			got[m.Name] = m.By
		}
		if got["A1"] != "Anna" || got["B1"] != "Ben" {
			t.Fatalf("added by: %v", got)
		}
	}
}

// TestTidyFiles: a file the creator deleted goes from the others' PCs too; pictures, files named otherwise and what
// just came stay.
func TestTidyFiles(t *testing.T) {
	a, b, _ := crewOfThree(t)
	b.n.Now = time.Now
	put := func(p *peer, n int) string {
		sum, err := p.n.Blobs.Put(fakeMP3(n))
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	gone, stays := put(a, 100), put(a, 101)
	for _, sum := range []string{gone, stays} {
		if _, err := a.n.SetMedia("song_good#"+sum[:12], &MediaItem{Sum: sum, Name: "x", Kind: "song", Ext: "mp3", Size: 1}); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, b, a)
	pic, mine, fresh := put(b, 102), put(b, 103), put(b, 104)
	if _, err := b.n.SetProfile(Profile{Name: "Ben", Pic: pic}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(b.n.Blobs.Dir, "notes.txt"), []byte("x"), 0o600)
	old := time.Now().Add(-2 * tidyAfter)
	ents, _ := os.ReadDir(b.n.Blobs.Dir)
	for _, e := range ents {
		if e.Name() != fresh {
			os.Chtimes(filepath.Join(b.n.Blobs.Dir, e.Name()), old, old)
		}
	}
	if n := b.n.TidyFiles(mine); n != 0 {
		t.Fatalf("%d files went although the crew has all of them", n)
	}
	if _, err := a.n.SetMedia("song_good#"+gone[:12], nil); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	if n := b.n.TidyFiles(mine); n != 1 || b.n.Blobs.Has(gone) {
		t.Fatalf("%d files went, the deleted one still here: %v", n, b.n.Blobs.Has(gone))
	}
	left := []string{}
	ents, _ = os.ReadDir(b.n.Blobs.Dir)
	for _, e := range ents {
		left = append(left, e.Name())
	}
	want := []string{stays, pic, mine, fresh, "notes.txt"}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Fatalf("left: %v", left)
	}
	// Added once more after it lay here unused: it counts as just come.
	os.Chtimes(filepath.Join(b.n.Blobs.Dir, mine), old, old)
	put(b, 103)
	if n := b.n.TidyFiles(); n != 0 {
		t.Fatal("a file that was just added again went")
	}
}

// TestBehindOnDiscord: the same over the crew's meeting point: the rest arrives, and joining says why it does not work.
func TestBehindOnDiscord(t *testing.T) {
	t0 = time.Now()
	withFakeHook(t)
	now := t0
	clock := func() time.Time { return now }
	m := meetCrew(t, clock, "Ben")
	a, b := m[0], m[1]
	code, err := a.n.MakeInvite("Dave", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	newerDoc(t, &peer{n: a.n}, func(m map[string]any) {
		m["members"].([]any)[0].(map[string]any)["role"] = "captain"
	})
	a.die(t, "Clearfell")
	for range 3 {
		for _, p := range []*meeter{a, b} {
			now = now.Add(time.Minute)
			p.sync(t, true)
		}
	}
	if !b.n.Store.Behind() || deaths(b.n, a.n.ID.ID()) != 1 {
		t.Fatalf("behind %v, %d deaths", b.n.Store.Behind(), deaths(b.n, a.n.ID.ID()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := JoinMeet(ctx, newIdentity(t), code, "Dave", nil, nil, clock); !errors.Is(err, ErrNewer) {
		t.Fatalf("joining with an old app: %v", err)
	}
}

// TestLook: whoever may join sees the crew first, and nothing changes by it; whoever may not sees nothing.
func TestLook(t *testing.T) {
	a, _, _ := crewOfThree(t)
	changed := 0
	a.n.Changed = func() { changed++ }
	ask := func(id *Identity, code string, look bool) (*Node, error) {
		c, inv, err := DecodeInvite(code)
		if err != nil {
			t.Fatal(err)
		}
		j, _ := NewRecord(id, KindJoin, 1, t0.Unix(), Join{CrewID: inv.CrewID, Name: "Dave", Invite: c.Invite})
		n := &Node{ID: id, Store: NewStore(inv.CrewID, inv.Root)}
		_, err, _ = n.askIn(context.Background(), a.srv.URL, j, look)
		return n, err
	}
	code, err := a.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	dave := newIdentity(t)
	n, err := ask(dave, code, true)
	if doc, _ := n.Store.Doc(); err != nil || doc.Name != "Testcrew" {
		t.Fatalf("looking: %q, %v", doc.Name, err)
	}
	if a.n.Store.IsMember(dave.ID()) || changed != 0 {
		t.Fatalf("in the crew by looking: %v, changes %d", a.n.Store.IsMember(dave.ID()), changed)
	}
	if _, err := ask(dave, code, false); err != nil || !a.n.Store.IsMember(dave.ID()) || changed != 1 {
		t.Fatalf("joining: %v, changes %d", err, changed)
	}
	if _, err := ask(dave, code, true); err != nil { // a member who joins again
		t.Fatalf("a member looks: %v", err)
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.InviteEpoch++; return nil }); err != nil { // every invitation withdrawn
		t.Fatal(err)
	}
	if n, err := ask(newIdentity(t), code, true); err == nil {
		doc, _ := n.Store.Doc()
		t.Fatalf("an invitation that does not count shows the crew %q", doc.Name)
	}
}
