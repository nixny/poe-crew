package p2p

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// goOn syncs like an app: a "wait" only means another try.
func (a *meeter) goOn(t *testing.T) {
	t.Helper()
	for range 12 {
		_, err := a.n.MeetSync(context.Background(), a.m, false)
		if err == nil && !a.m.More {
			return
		}
		if err != nil && !errors.Is(err, ErrMeetWait) {
			t.Fatal(err)
		}
	}
	t.Fatal("still not through")
}

func (a *meeter) board(t *testing.T) string {
	t.Helper()
	doc, _ := a.n.Store.Doc()
	if doc.Meet == nil {
		t.Fatal("no meeting point in the crew document")
	}
	return doc.Meet.Board
}

// A removed player knows the board and its key. The crew moves on without them: everyone else follows by themselves,
// also who was away, and what happens then stays out of the removed player's sight.
func TestMeetRemove(t *testing.T) {
	f := withFakeHook(t)
	clock := time.Now()
	c := meetCrew(t, func() time.Time { return clock }, "Ben", "Cleo", "Dina")
	a, b, cl, d := c[0], c[1], c[2], c[3]
	for _, p := range c {
		p.goOn(t)
	}
	old := a.board(t)
	oldCode, err := a.n.MakeInvite("Late", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.die(t, "Crypt") // away from now on, with something nobody knows yet
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	a.goOn(t)
	now := a.board(t)
	if now == old || now == "" || a.m.Cfg.Board != now {
		t.Fatalf("the crew did not move: %s → %s, Anna at %s", old, now, a.m.Cfg.Board)
	}
	for _, m := range f.msgs { // the old key opens nothing that says where to
		var any json.RawMessage
		if (&Meet{Cfg: cl.m.Cfg}).openText(m.Content, &any) == nil && strings.Contains(string(any), now) {
			t.Fatal("the new board is named where the removed player can read it")
		}
	}
	// A write that was under way takes the note off the old board: it comes back.
	f.mu.Lock()
	for i, x := range f.msgs[old].Attachments {
		if x.Filename == "moved" {
			f.msgs[old].Attachments = append(f.msgs[old].Attachments[:i:i], f.msgs[old].Attachments[i+1:]...)
		}
	}
	f.mu.Unlock()
	clock = clock.Add(meetNoteStays + time.Second)
	a.goOn(t)
	clock = clock.Add(meetNoteStays + time.Second)
	a.goOn(t)
	if len(a.m.Left) != 0 {
		t.Fatal("the note is not settled")
	}

	b.goOn(t)
	a.die(t, "Forge")
	a.goOn(t)
	if b.goOn(t); b.m.Cfg.Board != now || deaths(b.n, a.n.ID.ID()) != 1 {
		t.Fatalf("Ben at %s, Anna's death there: %d", b.m.Cfg.Board, deaths(b.n, a.n.ID.ID()))
	}
	if _, err := cl.n.MeetSync(context.Background(), cl.m, false); !errors.Is(err, ErrMeetOut) {
		t.Fatalf("the removed player: %v", err)
	}
	if deaths(cl.n, a.n.ID.ID()) != 0 || cl.m.Cfg.Board == now {
		t.Fatal("the removed player reads along")
	}
	clock = clock.Add(20 * 24 * time.Hour)
	b.die(t, "Crypt")
	b.goOn(t)
	d.goOn(t)
	a.goOn(t)
	d.goOn(t)
	if d.m.Cfg.Board != now || deaths(a.n, d.n.ID.ID()) != 1 || !same(a, d) {
		t.Fatalf("who was away for weeks did not follow: at %s", d.m.Cfg.Board)
	}
	// The invitation from before leads to the old board and lets nobody in.
	if _, _, err := JoinMeet(context.Background(), newIdentity(t), oldCode, "Late", nil, nil, time.Now); err == nil {
		t.Fatal("an old code still lets someone in")
	}
	e := a.invite(t, func() time.Time { return clock }, "Emil")
	if a.goOn(t); e.m.Cfg.Board != now || !same(a, e) {
		t.Fatal("a new code does not lead to the new board")
	}
}

// TestMeetOffWhileMoving: right after a removal the creator switches the meeting point off, while their app is still
// opening the new board. The last word counts, and nothing stays behind at Discord.
func TestMeetOffWhileMoving(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	for _, p := range c {
		p.goOn(t)
	}
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	before, opened := len(f.msgs), 0
	a.m.HTTP = &http.Client{Transport: tripper(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			if opened++; opened == 1 {
				if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Meet = nil; return nil }); err != nil {
					t.Error(err)
				}
			}
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	a.goOn(t)
	if doc, _ := a.n.Store.Doc(); opened != 1 || doc.Meet != nil || a.m.Cfg.Board != "" {
		t.Fatalf("%d boards opened, the crew's meeting point: %+v, Anna at %q", opened, doc.Meet, a.m.Cfg.Board)
	}
	if len(f.msgs) > before {
		t.Fatalf("%d messages at Discord, %d before", len(f.msgs), before)
	}
	b.goOn(t) // hears of it at the old board
	b.goOn(t) // and leaves it
	if doc, _ := b.n.Store.Doc(); doc.Meet != nil || b.m.Cfg.Board != "" {
		t.Fatalf("Ben: %+v, at %q", doc.Meet, b.m.Cfg.Board)
	}
}

// Whoever has the key of a board could leave a note there. Only the creator's counts, and the board goes on.
func TestMeetForgedNote(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	at := &Meet{Cfg: cl.m.Cfg}
	for _, by := range []string{cl.n.ID.ID(), a.n.ID.ID()} {
		note := meetNoteDoc{By: by, To: map[string]string{}} // "nobody belongs to the crew any more"
		note.Sig = cl.n.ID.sign(note.signed(at.Cfg.Board))
		raw, err := at.seal(note)
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		content := f.msgs[at.Cfg.Board].Content
		f.mu.Unlock()
		if _, err := at.call(context.Background(), time.Now(), http.MethodPatch, at.Cfg.Board, content, nil, []meetFile{{"moved", raw}}); err != nil {
			t.Fatal(err)
		}
		b.die(t, "Crypt")
		b.goOn(t)
		if a.goOn(t); !same(a, b) || b.m.Cfg.Board != a.m.Cfg.Board {
			t.Fatal("a forged note stopped the crew")
		}
	}
}

// Another webhook, handing over, taking back codes, switching off: everyone follows.
func TestMeetMoves(t *testing.T) {
	f := withFakeHook(t)
	clock := time.Now()
	c := meetCrew(t, func() time.Time { return clock }, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	all := func(what string, at *meeter) {
		t.Helper()
		for range 3 {
			clock = clock.Add(meetNoteStays + time.Second)
			for _, p := range c {
				p.goOn(t)
			}
		}
		board := at.board(t)
		for i, p := range c {
			if p.m.Cfg.Board != board || !same(a, p) {
				t.Fatalf("%s: player %d is at %s, not %s", what, i, p.m.Cfg.Board, board)
			}
		}
	}
	hook, _ := ParseHook(testHook)
	if err := b.n.MeetOpen(context.Background(), b.m, hook); !errors.Is(err, errNotCreatr) {
		t.Fatalf("a member moved the crew: %v", err)
	}
	first := a.board(t)
	if err := a.n.MeetOpen(context.Background(), a.m, hook); err != nil {
		t.Fatal(err)
	}
	if all("another board", a); a.board(t) == first {
		t.Fatal("still at the first board")
	}
	if _, err := a.n.InvalidateInvites(); err != nil {
		t.Fatal(err)
	}
	before := a.m.Cfg.Board
	if all("codes taken back", a); a.board(t) == before {
		t.Fatal("whoever has an old code still reads along")
	}
	before = a.m.Cfg.Board
	if _, err := a.n.HandOver(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	if all("handed over", b); b.board(t) == before {
		t.Fatal("the new creator did not open a board of their own")
	}

	// The webhook is deleted in Discord: nothing gets through, and a code from the creator's new one brings back the
	// members one by one.
	f.mu.Lock()
	f.msgs = map[string]*fakeMsg{}
	f.mu.Unlock()
	if _, err := cl.n.MeetSync(context.Background(), cl.m, false); !errors.Is(err, ErrMeetGone) {
		t.Fatalf("board deleted: %v", err)
	}
	if err := b.n.MeetOpen(context.Background(), b.m, hook); err != nil {
		t.Fatal(err)
	}
	b.goOn(t)
	code, err := b.n.MakeInvite("", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	ic, inv, err := DecodeInvite(code)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*meeter{a, cl} {
		if err := p.n.MeetAt(t.Context(), p.m, ic, inv); err != nil {
			t.Fatal(err)
		}
	}
	all("after the webhook was deleted", b)

	b.die(t, "Crypt")
	if _, err := b.n.UpdateCrew(func(d *CrewDoc) error { d.Meet = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*meeter{b, a, cl} {
		p.goOn(t) // hears of it
		p.goOn(t) // passes it on and stops
		if doc, _ := p.n.Store.Doc(); doc.Meet != nil || p.m.Cfg.Board != "" || !same(b, p) {
			t.Fatal("switched off, but not everyone heard of it")
		}
	}
	f.mu.Lock()
	f.gone = true
	f.mu.Unlock()
	a.goOn(t) // asks nobody any more
}

// The app is closed and opened again in between: the place and the own page are kept.
func TestMeetKept(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben")
	a, b := c[0], c[1]
	b.goOn(t)
	raw, err := json.Marshal(b.m)
	if err != nil {
		t.Fatal(err)
	}
	n := len(f.msgs)
	b.m = &Meet{}
	if err := json.Unmarshal(raw, b.m); err != nil {
		t.Fatal(err)
	}
	b.die(t, "Crypt")
	b.sync(t, true)
	if a.goOn(t); len(f.msgs) != n || !same(a, b) {
		t.Fatalf("%d messages, before %d", len(f.msgs), n)
	}

	// The place is lost (the PC went off at the wrong moment): the page is found again on the board.
	b.m = &Meet{}
	b.die(t, "Forge")
	b.sync(t, true)
	if a.goOn(t); len(f.msgs) != n || !same(a, b) {
		t.Fatalf("%d messages after the place was lost, before %d", len(f.msgs), n)
	}
	f.mu.Lock()
	delete(f.msgs, b.m.Mine) // someone deletes the page in Discord
	f.mu.Unlock()
	b.die(t, "Crypt")
	b.sync(t, true)
	if a.goOn(t); len(f.msgs) != n || !same(a, b) {
		t.Fatalf("%d messages after the page was deleted, before %d", len(f.msgs), n)
	}
}

// Sounds and pictures travel too: a few with each round, only once each, and they go away when the crew does not use
// them any more. A new board does not mean sending them again.
func TestMeetFiles(t *testing.T) {
	f := withFakeHook(t)
	clock := time.Now()
	c := meetCrew(t, func() time.Time { return clock }, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	pic := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("Picture"), 40)...)
	sum, err := b.n.Blobs.Put(pic)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.n.SetProfile(Profile{Name: "Ben", Pic: sum}); err != nil {
		t.Fatal(err)
	}
	var songs []string
	for i := range 5 {
		song := fakeMP3(200 + i)
		s, err := a.n.Blobs.Put(song)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.n.SetMedia("song_good#"+string(rune('a'+i)), &MediaItem{Sum: s, Name: "Crew", Kind: "song", Ext: "mp3", Size: int64(len(song))}); err != nil {
			t.Fatal(err)
		}
		songs = append(songs, s)
	}
	if _, err := a.n.MeetSync(context.Background(), a.m, false); err != nil || !a.m.More {
		t.Fatalf("all files in one round: %v, more %v", err, a.m.More)
	}
	for range 2 {
		for _, p := range c {
			p.goOn(t)
		}
	}
	for i, p := range c {
		if !p.n.Blobs.Has(sum) {
			t.Errorf("player %d has no picture of Ben", i)
		}
		for _, s := range songs {
			if !p.n.Blobs.Has(s) {
				t.Errorf("player %d lacks a song", i)
			}
		}
	}
	files := func() (n int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, m := range f.msgs {
			if len(m.Attachments) == 1 && m.Attachments[0].Filename == "file" {
				n++
			}
		}
		return n
	}
	if files() != 6 {
		t.Fatalf("%d files at Discord", files())
	}
	if _, err := a.n.SetMedia("song_good#a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil { // the crew moves
		t.Fatal(err)
	}
	for range 2 {
		a.goOn(t)
		b.goOn(t)
	}
	if files() != 5 {
		t.Fatalf("%d files at Discord after one was taken out and the crew moved", files())
	}
	if d := a.invite(t, func() time.Time { return clock }, "Dina"); true {
		d.goOn(t)
		if !d.n.Blobs.Has(sum) || !d.n.Blobs.Has(songs[1]) || d.n.Blobs.Has(songs[0]) {
			t.Fatal("a newcomer after the move does not get the files")
		}
	}
}

// Only the two players share the cipher, both get the same, and it is bound to its use.
func TestBetween(t *testing.T) {
	a, b, c := newIdentity(t), newIdentity(t), newIdentity(t)
	ab, err := a.between(b.ID(), "x")
	if err != nil {
		t.Fatal(err)
	}
	sealed := sealWith(ab, []byte("new place"), "board")
	ba, _ := b.between(a.ID(), "x")
	if got, err := openWith(ba, sealed, "board"); err != nil || string(got) != "new place" {
		t.Fatalf("%q %v", got, err)
	}
	ca, _ := c.between(a.ID(), "x")
	other, _ := b.between(a.ID(), "y")
	if _, err := openWith(ca, sealed, "board"); err == nil {
		t.Fatal("a third player opens it")
	}
	if _, err := openWith(other, sealed, "board"); err == nil {
		t.Fatal("it opens for another use")
	}
	if _, err := openWith(ba, sealed, "other board"); err == nil {
		t.Fatal("it opens for another board")
	}
	if _, err := a.between("no key", "x"); err == nil {
		t.Fatal("not a player")
	}
}

// A test that forgets the fake never asks the real Discord.
func TestMeetNoTestAsksRealDiscord(t *testing.T) {
	m := &Meet{Cfg: MeetConfig{Hook: "123456789012345678/abcdefghijklmnopqrstuvwxyz"}}
	if _, err := m.call(context.Background(), time.Now(), http.MethodGet, "1", "", nil, nil); !errors.Is(err, errTestDiscord) || m.Stats.API != 0 {
		t.Fatalf("asked: %v", err)
	}
}
