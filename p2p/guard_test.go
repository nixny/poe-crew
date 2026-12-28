package p2p

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/triggers"
)

// What a member, one who was removed, or whoever has an old code can do to a crew (security review, 24.12.).

// One player with the invitation makes up any number of others. The crew stays within its size and the creator can still
// remove them, also when they all "left" again and count as nobody.
func TestMadeUpPlayers(t *testing.T) {
	t0 = time.Now()
	for _, left := range []bool{false, true} {
		a, b, _ := crewOfThree(t)
		mustSync(t, a, b)
		ben, _ := b.n.Store.joinOf(b.n.ID.ID())
		var j Join
		ben.Decode(&j)
		for i := range 220 {
			id := newIdentity(t)
			r, err := NewRecord(id, KindJoin, 1, t0.Unix(), Join{CrewID: j.CrewID, Name: strings.Repeat("ä", 60) + fmt.Sprint(i), Invite: j.Invite})
			if err != nil {
				t.Fatal(err)
			}
			a.n.Store.Add(r)
			if left {
				p, _ := NewRecord(id, KindProfile, 1, t0.Unix(), Profile{Name: "x", Left: true})
				a.n.Store.Add(p)
			}
		}
		if n := len(a.n.Store.MemberIDs()); n > MaxMembers || !left && n < MaxMembers {
			t.Fatalf("left %v: %d members", left, n)
		}
		if _, err := a.n.Remove(b.n.ID.ID()); err != nil {
			t.Fatalf("left %v: the creator cannot remove them: %v", left, err)
		}
		if _, err := a.n.InvalidateInvites(); err != nil {
			t.Fatal(err)
		}
	}
}

// A crew with as many files as version 1's (184) and more, placed one by one: everything still works, a friend can join,
// and the copy does not keep every version of the document.
func TestManyFiles(t *testing.T) {
	a, b, c := crewOfThree(t)
	mustSync(t, a, c)
	song := fakeMP3(20)
	for i := range 600 {
		sum := fmt.Sprintf("%064x", i+1)
		if _, err := a.n.UpdateCrew(func(d *CrewDoc) error {
			d.Media["pool_death#"+sum[52:]] = MediaItem{Sum: sum, Name: fmt.Sprintf("ein lustiges Geräusch %03d.mp3", i), Kind: "sound", Ext: "mp3", Size: int64(len(song)), Created: t0.Unix()}
			return nil
		}); err != nil {
			t.Fatalf("file %d: %v", i, err)
		}
	}
	doc, v := a.n.Store.Doc()
	if v != 601 || len(doc.Media) != 600 || len(a.n.Store.docs()) != 2 {
		t.Fatalf("version %d with %d files, %d documents kept", v, len(doc.Media), len(a.n.Store.docs()))
	}
	for _, p := range []*peer{a, b} {
		p.n.Blobs = nil // the files are not what this is about
	}
	mustSync(t, b, a) // from the first version to the last at once
	if _, err := a.n.HandOver(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	c.n.Blobs = nil
	mustSync(t, c, a)
	for i := range 3 {
		if _, err := c.n.UpdateCrew(func(d *CrewDoc) error { d.Name = fmt.Sprint("Neu", i); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(c.n.Store.docs()); n != 3 { // the first, the hand-over, the latest
		t.Fatalf("%d documents kept", n)
	}
	code, _ := c.n.MakeInvite("Dora", time.Hour, []string{c.srv.URL})
	d, err := JoinCrew(t.Context(), newIdentity(t), code, "Dora", nil, nil, t0)
	if err != nil {
		t.Fatalf("a friend joins: %v", err)
	}
	mustSync(t, a, c)
	mustSync(t, b, c)
	alike(t, "after it all", c, a, b, &peer{n: d})
	if _, err := c.n.Remove(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "crew.json")
	if err := c.n.Store.Save(path); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, v := st.Doc(); v != 606 || st.created() != t0.Unix() {
		t.Fatalf("read again: version %d, made %d", v, st.created())
	}
}

// A document that skips a hand-over does not count before that one is there.
func TestSkippedHandOver(t *testing.T) {
	a, b, c := crewOfThree(t)
	mustSync(t, a, c)
	a.n.HandOver(b.n.ID.ID())
	mustSync(t, b, a)
	b.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil })
	docs := b.n.Store.docs()
	if ok, err := c.n.Store.Add(docs[len(docs)-1]); ok || err != errGap {
		t.Fatalf("%v %v", ok, err)
	}
	mustSync(t, c, b)
	if d, _ := c.n.Store.Doc(); d.Name != "Neu" {
		t.Fatalf("%q", d.Name)
	}
}

// The crew's switches for what the app brings along reach everybody with the crew document, stay with the next change
// and over a hand-over, and only the creator can set them. An app from before there were three switches off all or none.
func TestStandardOff(t *testing.T) {
	a, b, c := crewOfThree(t)
	mustSync(t, a, c)
	sees := func(x *peer, off ...string) {
		t.Helper()
		if i := x.n.Store.APICrew(x.n.ID.ID(), t0.Unix(), nil); i.StdOff == nil || !slices.Equal(i.StdOff, off) || i.NoStandard != (len(off) == 3) {
			t.Fatalf("%v (all: %v), want %v", i.StdOff, i.NoStandard, off)
		}
	}
	set := func(x *peer, part string, off bool) error {
		_, err := x.n.UpdateCrew(func(d *CrewDoc) error { return d.SetStdOff(part, off) })
		return err
	}
	if err := set(b, "", true); err != errNotCreatr {
		t.Fatalf("a member: %v", err)
	}
	if err := set(a, "", true); err != nil {
		t.Fatal(err)
	}
	a.n.HandOver(b.n.ID.ID())
	mustSync(t, b, a)
	b.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil })
	mustSync(t, c, b)
	sees(b, "gifs", "lines", "sounds")
	sees(c, "gifs", "lines", "sounds")
	if err := set(b, "gifs", false); err != nil {
		t.Fatal(err)
	}
	mustSync(t, c, b)
	sees(c, "lines", "sounds")
	rules := func(x *peer) (gifs, sounds int, lines bool) {
		x.n.Store.mu.Lock()
		defer x.n.Store.mu.Unlock()
		g := x.n.Store.replay().game
		for _, f := range g.Files {
			if strings.HasPrefix(f.List, "gif:") {
				gifs++
			} else {
				sounds++
			}
		}
		return gifs, sounds, len(triggers.RoastPool(g.Lines)) > 0
	}
	if gifs, sounds, lines := rules(c); gifs == 0 || sounds != 0 || lines {
		t.Fatalf("drawn from: %d GIFs, %d sounds, lines %v", gifs, sounds, lines)
	}
	if err := set(b, "", false); err != nil {
		t.Fatal(err)
	}
	mustSync(t, c, b)
	sees(c)
	if gifs, sounds, lines := rules(c); gifs == 0 || sounds == 0 || !lines {
		t.Fatalf("back on: %d GIFs, %d sounds, lines %v", gifs, sounds, lines)
	}
	// The creator's app is one from before: it writes its one switch and drops the parts.
	for _, off := range []bool{true, false} {
		doc := CrewDoc{NoStandard: off}
		if doc.settle(); doc.StdOff.All() != off || doc.NoStandard != off || !off && len(doc.StdOff) != 0 {
			t.Fatalf("from before, off %v: %v", off, doc.StdOff)
		}
	}
}

// A former creator signs two different documents with one number. Whoever got the wrong one cannot follow the crew's
// management any more, but still exchanges everything else.
func TestForkedCrew(t *testing.T) {
	a, b, c := crewOfThree(t)
	mustSync(t, a, c)
	doc, v := a.n.Store.Doc()
	doc.Name = "Fork"
	r, _ := NewRecord(a.n.ID, KindCrew, v+1, t0.Unix(), doc)
	a.n.HandOver(b.n.ID.ID())
	c.n.Store.Add(r)
	mustSync(t, b, a)
	b.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil })
	b.dies(t)
	mustSync(t, c, b)
	if n := deaths(c.n, b.n.ID.ID()); n != 1 {
		t.Fatalf("Cleo sees %d deaths of Ben", n)
	}
}

// Addresses in a profile lead into the tailnet or nowhere, and no answer sends an app on to somewhere else.
func TestAddresses(t *testing.T) {
	for s, want := range map[string]bool{
		"http://100.101.2.3:47821":                 true,
		"http://[fd7a:115c:a1e0::5]:47821":         true,
		"http://127.0.0.1:5":                       true, // in a test
		"http://100.101.2.3:47821/":                false,
		"http://100.101.2.3:47821/admin?x=":        false,
		"http://a@100.101.2.3:47821":               false,
		"http://100.101.2.3":                       false,
		"https://100.101.2.3:47821":                false,
		"http://192.168.1.1:80":                    false,
		"http://10.0.0.1:80":                       false,
		"http://8.8.8.8:80":                        false,
		"http://169.254.169.254:80":                false,
		"http://router:80":                         false,
		"http://[::ffff:192.168.1.1]:80":           false,
		"ftp://100.101.2.3:47821":                  false,
		"http://100.101.2.3:47821#x":               false,
		"http://100.101.2.3:47821 http://1.1.1.1:": false,
		"": false,
	} {
		if crewAddr(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
	a, b, _ := crewOfThree(t)
	hits := 0
	victim := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer victim.Close()
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, victim.URL+"/setup.cgi?do=reboot", http.StatusTemporaryRedirect)
	}))
	defer away.Close()
	b.n.SetProfile(Profile{Name: "Ben", Addrs: []string{victim.URL + "/x", away.URL, "http://127.0.0.1:1", "http://127.0.0.1:2", "http://127.0.0.1:3"}})
	mustSync(t, a, b)
	if l := a.n.Store.Addrs(a.n.ID.ID()); !slices.Equal(l, []string{away.URL, "http://127.0.0.1:1", "http://127.0.0.1:2"}) {
		t.Errorf("addresses %v", l)
	}
	if err := a.n.Sync(t.Context(), away.URL); err == nil || hits > 0 {
		t.Errorf("sent on: %v, %d requests", err, hits)
	}
}

// A request is for one app: whoever gets it cannot show it to another.
func TestRequestForOne(t *testing.T) {
	a, b, c := crewOfThree(t)
	var auths, bodies []string
	cleo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		buf.ReadFrom(r.Body)
		auths, bodies = append(auths, r.Header.Get(headerAuth)), append(bodies, buf.String())
		r.Body = http.NoBody
		r2 := httptest.NewRequest(r.Method, r.URL.String(), &buf)
		r2.Header = r.Header
		c.n.Handler().ServeHTTP(w, r2)
	}))
	defer cleo.Close()
	if err := a.n.Sync(t.Context(), cleo.URL); err != nil {
		t.Fatal(err)
	}
	if len(auths) < 2 {
		t.Fatalf("%d requests", len(auths))
	}
	b.dies(t)
	send := func(auth, body string) int {
		req, _ := http.NewRequest("POST", c.srv.URL+pathPrefix+"pull", strings.NewReader(body))
		req.Header.Set(headerAuth, auth)
		req.Header.Set(headerProto, fmt.Sprint(protocol))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	last := auths[len(auths)-1]
	for what, code := range map[string]int{"another body": send(last, bodies[len(bodies)-1]+" "),
		"another sender": send(strings.Replace(last, a.n.ID.ID(), b.n.ID.ID(), 1), bodies[len(bodies)-1]), "no signature": send(last[:len(last)-5], bodies[len(bodies)-1])} {
		if code != http.StatusUnauthorized {
			t.Errorf("%s: %d", what, code)
		}
	}
	for i, auth := range auths {
		for _, x := range []struct {
			who  string
			at   *peer
			want bool
		}{{"Ben", b, false}, {"Cleo", c, i > 0}} { // the first one asked who is there
			req, _ := http.NewRequest("POST", x.at.srv.URL+pathPrefix+"pull", strings.NewReader(bodies[i]))
			req.Header.Set(headerAuth, auth)
			req.Header.Set(headerProto, fmt.Sprint(protocol))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if ok := resp.StatusCode == http.StatusOK; ok != x.want {
				t.Errorf("request %d shown to %s: %s", i, x.who, resp.Status)
			}
		}
	}
}

// Events from a clock far ahead come first in every list. They do not push out what the others do.
func TestEventsFromTheFuture(t *testing.T) {
	a, b, c := crewOfThree(t)
	lists(b.n, "Hero")
	lists(c.n, "Evil")
	b.n.AddEvent(Event{Type: "death", Character: "Hero"})
	for i := range 450 {
		c.n.AddEventAt(Event{Type: "death", Character: "Evil"}, t0.AddDate(3, 0, i))
	}
	mustSync(t, a, b)
	mustSync(t, a, c)
	count := func(id string) (feed, page int) {
		for _, f := range a.n.Store.Feed(50) {
			if f.Player == id {
				feed++
			}
		}
		for _, f := range a.n.Store.APIFeed("") {
			if f.Account == id {
				page++
			}
		}
		return feed, page
	}
	if f, p := count(b.n.ID.ID()); f != 1 || p != 1 {
		t.Errorf("Ben's death: %d in the overlay's list, %d on the page", f, p)
	}
	if f, p := count(c.n.ID.ID()); f != maxEarly || p != maxEarly {
		t.Errorf("Cleo's: %d and %d", f, p)
	}
	if n := deaths(a.n, c.n.ID.ID()); n != 450 {
		t.Errorf("counted %d", n)
	}
	if _, err := NewRecord(a.n.ID, KindEvent, 1, maxAt+1, Event{Type: "death"}); err == nil {
		t.Error("the year 2300")
	}
}

// Tens of thousands of made-up deaths do not keep the others' apps busy.
func TestFloodOfEvents(t *testing.T) {
	a, _, c := crewOfThree(t)
	lists(c.n, "Evil")
	recs, _ := c.n.Store.Missing(Summary{CrewID: a.n.Store.CrewID()}, 0)
	a.n.Store.AddAll(recs)
	st := a.n.Store
	id := c.n.ID.ID()
	for i := range 40000 { // put in directly: signing and checking is not what this is about
		st.events[id] = append(st.events[id], Record{Kind: KindEvent, Author: id, Seq: int64(i + 1), At: t0.Unix(),
			Body: `{"type":"death","character":"Evil","cards":[{"kind":"death","line":{"pot":"roast","idx":0}}]}`})
	}
	st.rp = nil
	from := time.Now()
	if n := deaths(a.n, id); n != 40000 {
		t.Fatalf("%d deaths", n)
	}
	if d := time.Since(from); d > 5*time.Second {
		t.Errorf("one look took %v", d)
	}
	if n := len(st.rp.game.Crew.RoastsUsed); n > 1 {
		t.Errorf("%d roasts noted", n)
	}
}

// A link to a build leads to a web page.
func TestBuildLinks(t *testing.T) {
	a, b, _ := crewOfThree(t)
	b.n.SetProfile(Profile{Name: "Ben", Characters: []Character{{Name: "One", BuildURL: "https://poe.ninja/x"}, {Name: "Two", BuildURL: "javascript:alert(1)"},
		{Name: "Three", BuildURL: "http://192.168.1.1/"}, {Name: "Four", BuildURL: `https://x" onclick="y`}}})
	mustSync(t, a, b)
	for _, p := range a.n.Store.Players() {
		for name, ch := range p.Characters {
			if (ch.BuildURL != "") != (name == "One") {
				t.Errorf("%s: %q", name, ch.BuildURL)
			}
		}
	}
}

// What another app sent as a name is shown like one: short, on one line, and without turning the text around it.
func TestNamesOfOthers(t *testing.T) {
	for in, want := range map[string]string{
		"Ben":                          "Ben",
		" Ben \n der\tZweite ":         "Ben der Zweite",
		"Be\u202en\u2066":              "Ben",
		"B\x00e\x1bn":                  "Ben",
		"👨‍👩‍👧":                        "👨‍👩‍👧",
		strings.Repeat("ä", 5000):      strings.Repeat("ä", maxName),
		"\u202e":                       "",
		strings.Repeat("a ", 20) + "b": strings.TrimSpace(strings.Repeat("a ", 20)),
	} {
		if got := shown(in); got != want {
			t.Errorf("%.40q: %.60q", in, got)
		}
	}
	a, b, _ := crewOfThree(t)
	pr := Profile{Name: strings.Repeat("B", 3000)}
	for i := range 60 {
		pr.Characters = append(pr.Characters, Character{Name: fmt.Sprint("Held", i, strings.Repeat("x", 50)), Class: strings.Repeat("y", 50)})
	}
	pr.Characters = append([]Character{{Name: "\u202e"}, {Name: "One", Main: true}, {Name: "ONE"}}, pr.Characters...)
	if _, err := b.n.SetProfile(pr); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, b)
	for _, p := range a.n.Store.Players() {
		if p.ID != b.n.ID.ID() {
			continue
		}
		if len(p.Name) != maxName || len(p.Characters) != maxListed-2 {
			t.Errorf("%d characters in the name, %d listed", len(p.Name), len(p.Characters))
		}
		for name, c := range p.Characters {
			if name == "" || len(name) > maxName || len(c.Class) > maxName {
				t.Errorf("%q %q", name, c.Class)
			}
		}
	}
}

// Whoever is no member can make an app read no more than a join needs, and nothing without a proper head.
func TestStrangersAreBrief(t *testing.T) {
	a, b, _ := crewOfThree(t)
	stranger := newIdentity(t)
	big := bytes.Repeat([]byte(" "), maxJoinBody+1)
	for _, x := range []struct {
		who  string
		id   *Identity
		at   int64
		size int
		want int
	}{
		{"a stranger", stranger, t0.Unix(), 100, http.StatusForbidden},
		{"a stranger with much", stranger, t0.Unix(), len(big), http.StatusRequestEntityTooLarge},
		{"a stranger from long ago", stranger, t0.Unix() - 100000, len(big), http.StatusUnauthorized},
		{"a member with much", b.n.ID, t0.Unix(), len(big), http.StatusBadRequest}, // read, and it says nothing
		{"a member with too much", b.n.ID, t0.Unix(), maxReqBody + 1, http.StatusRequestEntityTooLarge},
	} {
		body := bytes.Repeat([]byte(" "), x.size)
		req, _ := http.NewRequest("POST", a.srv.URL+pathPrefix+"pull", bytes.NewReader(body))
		ts := fmt.Sprint(x.at)
		req.Header.Set(headerProto, fmt.Sprint(protocol))
		req.Header.Set(headerAuth, x.id.ID()+" "+ts+" "+a.n.ID.ID()+" "+x.id.sign(authBytes("POST", pathPrefix+"pull", ts, a.n.ID.ID(), body)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != x.want {
			t.Errorf("%s: %s", x.who, resp.Status)
		}
	}
}

// ── Discord ──────────────────────────────────────────────────────────────────

func (f *fakeHook) spoil(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs[msg].Content = "hello"
	at := fmt.Sprint("spoilt", len(f.msgs), time.Now().UnixNano())
	f.msgs[msg].Edited = &at
}

// Whoever once had a code can write over the crew's messages. The crew goes on, and can move away from them.
func TestSpoiltBoard(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	f.spoil(a.m.Cfg.Board)
	b.die(t, "Clearfell")
	b.sync(t, true)
	a.sync(t, true)
	if n := deaths(a.n, b.n.ID.ID()); n != 1 {
		t.Fatalf("after the board was spoilt: %d deaths", n)
	}
	cl.sync(t, true)
	if !same(a, cl) {
		t.Fatal("Cleo is behind")
	}

	f.spoil(b.m.Mine) // a page, and Anna's app was started anew
	a.m.Through, a.m.read, a.m.edited = false, nil, ""
	cl.die(t, "Clearfell")
	cl.sync(t, true)
	a.sync(t, true)
	if n := deaths(a.n, cl.n.ID.ID()); n != 1 {
		t.Fatalf("after a page was spoilt: %d deaths", n)
	}

	f.spoil(a.m.Cfg.Board)
	was := a.m.Cfg.Board
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	a.sync(t, true)
	if d, _ := a.n.Store.Doc(); d.Meet.Board == "" || d.Meet.Board == was {
		t.Fatalf("the crew did not move: %q", d.Meet.Board)
	}
}

// A wrong word about how far a player's page goes does not silence them.
func TestSilencedPlayer(t *testing.T) {
	withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	ben := meetName(b.n.ID.ID())
	for _, e := range []meetEntry{
		{M: a.m.Mine, V: 1<<63 - 1, meetHas: meetHas{E: 1e9, P: 1e9, C: 1e9, J: true}},
		{M: b.m.Mine, V: 1 << 39, meetHas: meetHas{E: 1e9, P: 1e9, C: 1e9, J: true}},
		{M: a.m.Mine, V: 1<<39 + 100, meetHas: meetHas{E: 1e9, P: 1e9, C: 1e9, J: true}},
	} {
		cl.sync(t, true)
		cl.m.Known[ben] = e
		cl.m.board = map[string]meetEntry{} // so that it writes the board
		cl.sync(t, true)
		b.sync(t, true)
		before := deaths(b.n, b.n.ID.ID())
		for range 3 {
			b.die(t, "Clearfell")
		}
		for range 2 {
			b.sync(t, true)
			a.sync(t, true)
		}
		if n := deaths(a.n, b.n.ID.ID()); n != before+3 {
			t.Errorf("%+v: Anna sees %d of %d deaths", e, n, before+3)
		}
		if k := a.m.Known[ben]; k.V > meetMaxV || k.M != b.m.Mine || k.E > 100 {
			t.Errorf("Anna takes %+v for Ben's page", k)
		}
	}
}

// The own page goes further than this copy, because the copy is an older one: what the page has comes back.
func TestOwnPageKnowsMore(t *testing.T) {
	withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben")
	b := c[1]
	path := filepath.Join(t.TempDir(), "crew.json")
	if err := b.n.Store.Save(path); err != nil {
		t.Fatal(err)
	}
	m := Meet{}
	kept, _ := json.Marshal(b.m)
	json.Unmarshal(kept, &m)
	for range meetNewsOld + 20 { // more than the board's news keep
		b.die(t, "Clearfell")
	}
	b.sync(t, true)
	b.die(t, "Clearfell")
	b.sync(t, true)
	old, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{ID: b.n.ID, Store: old, Blobs: b.n.Blobs, Now: b.n.Now}
	if _, err := n.MeetSync(context.Background(), &m, false); err != nil {
		t.Fatal(err)
	}
	if d := deaths(n, n.ID.ID()); d != meetNewsOld+21 {
		t.Fatalf("%d deaths", d)
	}
}

// Whatever is wrong with the old board, the creator can open a new one.
func TestMoveFromABrokenBoard(t *testing.T) {
	withFakeHook(t)
	a := meetCrew(t, time.Now, "Ben")[0]
	was := a.m.Cfg
	a.m.Cfg.Key = "broken"
	if err := a.n.MeetOpen(t.Context(), a.m, was.Hook); err != nil {
		t.Fatal(err)
	}
	if d, _ := a.n.Store.Doc(); d.Meet.Board == was.Board || a.m.Cfg != *d.Meet {
		t.Fatalf("%+v", d.Meet)
	}
}

// A small file on Discord does not fill the memory.
func TestSmallFileFullOfNothing(t *testing.T) {
	m := &Meet{Cfg: MeetConfig{Key: newMeetKey()}}
	g, _ := m.aead()
	pack := func(chunk string, size int) []byte {
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write([]byte("["))
		b := bytes.Repeat([]byte(chunk), 1<<16/len(chunk))
		for n := 0; n < size; n += len(b) {
			w.Write(b)
		}
		w.Write([]byte("{}]"))
		w.Close()
		return sealWith(g, z.Bytes(), meetPrefix)
	}
	for name, b := range map[string][]byte{"records": pack("{},", 16<<20), "spaces": pack(" ", meetMaxPlain+1<<20)} {
		var recs []Record
		if err := m.open(b, &recs); err == nil || len(recs) > 0 {
			t.Errorf("%s: %d records, %v", name, len(recs), err)
		}
	}
	var recs []Record // something this version does not know is left out, the rest counts
	r, _ := NewRecord(newIdentity(t), KindEvent, 1, 5, Event{Type: "death"})
	b, err := m.seal([]any{map[string]any{"k": "poll", "a": r.Author, "n": 1}, r})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.open(b, &recs); err != nil || len(recs) != 1 {
		t.Errorf("%d records, %v", len(recs), err)
	}
}
