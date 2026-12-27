package p2p

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeHook is Discord as a webhook sees it: post, read one, change, delete; files with keep-or-drop on a change; an
// optional limit per route and window like Discord's, and a delay on both ways.
type fakeHook struct {
	mu      sync.Mutex
	next    int64
	msgs    map[string]*fakeMsg
	files   map[string][]byte
	gone    bool
	limit   int
	shared  bool // one limit for all methods together, as measured
	full    time.Time
	window  time.Duration
	now     func() time.Time
	used    map[string]int
	since   map[string]time.Time
	delay   func() time.Duration
	refused int
	url     string
	plain   []string // what must never be readable
}

type fakeMsg struct {
	ID          string    `json:"id"`
	Content     string    `json:"content"`
	Edited      *string   `json:"edited_timestamp"`
	Attachments []fakeAtt `json:"attachments"`
}

type fakeAtt struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Size     int    `json:"size"`
}

const testHook = "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_0123456789-ABCDEFG"

func withFakeHook(t *testing.T) *fakeHook {
	f := &fakeHook{next: 1000, msgs: map[string]*fakeMsg{}, files: map[string][]byte{}, used: map[string]int{}, since: map[string]time.Time{}, now: time.Now}
	srv := httptest.NewServer(f)
	f.url = srv.URL
	old := DiscordAPI
	DiscordAPI = srv.URL + "/api"
	t.Cleanup(func() { DiscordAPI = old; srv.Close() })
	return f
}

func (f *fakeHook) id() string { f.next++; return strconv.FormatInt(f.next, 10) }

func (f *fakeHook) wait() {
	if f.delay != nil {
		time.Sleep(f.delay())
	}
}

func (f *fakeHook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.wait()
	defer f.wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if link, ok := strings.CutPrefix(r.URL.Path, "/cdn/"); ok {
		b, ok := f.files[link]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_0123456789-ABCDEFG")
	if !ok || f.gone {
		http.Error(w, `{"message":"Unknown Webhook","code":10015}`, http.StatusNotFound)
		return
	}
	if f.shared && f.limit > 0 { // as measured: one more every window/limit, up to limit; a refusal asks for nearly all of it
		step := f.window / time.Duration(f.limit)
		full := max(f.full.Sub(f.now()), 0) // until everything is allowed again
		w.Header().Set("X-RateLimit-Reset-After", fmt.Sprintf("%.3f", min(full+step, f.window).Seconds()))
		if full > f.window-step {
			f.refused++
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"retry_after":%.3f}`, full.Seconds())
			return
		}
		f.full = f.now().Add(full + step)
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(int((f.window-full-step)/step)))
	} else if f.limit > 0 {
		route := r.Method
		if n := f.now(); n.Sub(f.since[route]) >= f.window {
			f.since[route], f.used[route] = n, 0
		}
		left := f.window - f.now().Sub(f.since[route])
		w.Header().Set("X-RateLimit-Reset-After", fmt.Sprintf("%.3f", left.Seconds()))
		if f.used[route] >= f.limit {
			f.refused++
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"retry_after":%.3f}`, left.Seconds())
			return
		}
		f.used[route]++
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(f.limit-f.used[route]))
	}
	msg := f.msgs[strings.TrimPrefix(rest, "/messages/")]
	switch {
	case r.Method == http.MethodPost && rest == "":
		msg = &fakeMsg{ID: f.id()}
		f.msgs[msg.ID] = msg
	case msg == nil:
		http.Error(w, `{"message":"Unknown Message","code":10008}`, http.StatusNotFound)
		return
	case r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(msg)
		return
	case r.Method == http.MethodDelete:
		delete(f.msgs, msg.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		s := strconv.FormatInt(f.next, 10) + "e"
		f.next++
		msg.Edited = &s
	}
	var in struct {
		Content     string `json:"content"`
		Attachments []struct {
			ID       json.RawMessage `json:"id"`
			Filename string          `json:"filename"`
		} `json:"attachments"`
	}
	files := map[string][]byte{}
	_, p, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	mr := multipart.NewReader(r.Body, p["boundary"])
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(part)
		if part.FormName() == "payload_json" {
			json.Unmarshal(b, &in)
		} else {
			files[part.FormName()] = b
		}
		for _, s := range f.plain {
			if strings.Contains(string(b), s) {
				panic("readable for Discord: " + s)
			}
		}
	}
	if len(in.Content) > 2000 || len(in.Attachments) > 10 {
		http.Error(w, `{"message":"Invalid Form Body"}`, http.StatusBadRequest)
		return
	}
	var att []fakeAtt
	for _, a := range in.Attachments {
		id := strings.Trim(string(a.ID), `"`)
		if i := slices.IndexFunc(msg.Attachments, func(x fakeAtt) bool { return x.ID == id }); i >= 0 {
			att = append(att, msg.Attachments[i])
			continue
		}
		b := files["files["+id+"]"]
		n := fakeAtt{ID: f.id(), Filename: a.Filename, Size: len(b)}
		f.files[n.ID] = b
		n.URL = f.url + "/cdn/" + n.ID
		att = append(att, n)
	}
	for _, o := range msg.Attachments { // a file no longer kept is gone at once, as with Discord
		if !slices.Contains(att, o) {
			delete(f.files, o.ID)
		}
	}
	msg.Content, msg.Attachments = in.Content, att
	json.NewEncoder(w).Encode(msg)
}

type meeter struct {
	n *Node
	m *Meet
}

func meetCrew(t *testing.T, now func() time.Time, friends ...string) []*meeter {
	t.Helper()
	ctx := context.Background()
	n, err := CreateCrew(newIdentity(t), "Treffpunkt", "Anna", nil, now())
	if err != nil {
		t.Fatal(err)
	}
	n.Now = now
	hook, err := ParseHook(testHook)
	if err != nil {
		t.Fatal(err)
	}
	n.Blobs = &Blobs{Dir: t.TempDir()}
	m := &Meet{}
	if err := n.MeetOpen(ctx, m, hook); err != nil {
		t.Fatal(err)
	}
	if _, err := n.SetProfile(Profile{Name: "Anna"}); err != nil {
		t.Fatal(err)
	}
	out := []*meeter{{n, m}}
	out[0].sync(t, true)
	for _, f := range friends {
		out = append(out, out[0].invite(t, now, f))
	}
	return out
}

func (a *meeter) invite(t *testing.T, now func() time.Time, name string) *meeter {
	t.Helper()
	code, err := a.n.MakeInvite(name, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, m, err := JoinMeet(context.Background(), newIdentity(t), code, name, &Blobs{Dir: t.TempDir()}, nil, now)
	if err != nil {
		t.Fatalf("%s joins: %v", name, err)
	}
	return &meeter{n, m}
}

func (a *meeter) sync(t *testing.T, last bool) int {
	t.Helper()
	n, err := a.n.MeetSync(context.Background(), a.m, last)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (a *meeter) die(t *testing.T, area string) {
	t.Helper()
	lists(a.n, "Hero")
	if _, err := a.n.AddEvent(Event{Type: "death", Character: "Hero", Area: area}); err != nil {
		t.Fatal(err)
	}
}

func same(a, b *meeter) bool { return reflect.DeepEqual(a.n.Store.Summary(), b.n.Store.Summary()) }

// A crew meets over a webhook alone: the friend joins with the code while nobody else's app runs, what happens
// reaches the others with one look each, nothing is readable for Discord, and a look without news costs one request.
func TestMeet(t *testing.T) {
	f := withFakeHook(t)
	f.plain = []string{"Clearfell", "Anna", "Treffpunkt", "death"}
	c := meetCrew(t, time.Now, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	a.sync(t, false)
	if len(a.n.Store.Players()) != 3 {
		t.Fatalf("Anna knows %d players", len(a.n.Store.Players()))
	}
	b.die(t, "Clearfell")
	b.sync(t, false)
	if a.sync(t, false); deaths(a.n, b.n.ID.ID()) != 1 {
		t.Fatal("Ben's death did not reach Anna")
	}
	api, files := a.m.Stats.API, a.m.Stats.Files
	a.sync(t, false)
	if a.m.Stats.API != api+1 || a.m.Stats.Files != files {
		t.Fatalf("a look without news: %d requests, %d files", a.m.Stats.API-api, a.m.Stats.Files-files)
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil }); err != nil {
		t.Fatal(err)
	}
	a.sync(t, false)
	b.sync(t, false)
	cl.sync(t, false)
	if doc, _ := cl.n.Store.Doc(); doc.Name != "Neu" || !same(a, b) || !same(a, cl) {
		t.Fatalf("copies differ: %+v %+v %+v", a.n.Store.Summary(), b.n.Store.Summary(), cl.n.Store.Summary())
	}
}

// Nobody is ever awake with anyone else: everything still arrives, also a removed player's past for who joins later,
// and a long history costs little when only the newest changes.
func TestMeetNeverTogether(t *testing.T) {
	withFakeHook(t)
	clock := time.Now()
	c := meetCrew(t, func() time.Time { return clock }, "Ben", "Cleo")
	a, b, cl := c[0], c[1], c[2]
	for i := range 700 {
		b.die(t, fmt.Sprintf("Map %d", i%40))
	}
	b.sync(t, true)
	clock = clock.Add(20 * time.Hour)
	for range 30 {
		cl.die(t, "Crypt")
	}
	cl.sync(t, true)
	clock = clock.Add(20 * time.Hour)
	a.sync(t, true)
	if deaths(a.n, b.n.ID.ID()) != 700 || deaths(a.n, cl.n.ID.ID()) != 30 {
		t.Fatalf("Anna has %d and %d", deaths(a.n, b.n.ID.ID()), deaths(a.n, cl.n.ID.ID()))
	}
	if _, err := a.n.Remove(cl.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	a.sync(t, true)
	clock = clock.Add(100 * time.Hour)
	d := a.invite(t, func() time.Time { return clock }, "Dina")
	if deaths(d.n, b.n.ID.ID()) != 700 || deaths(d.n, cl.n.ID.ID()) != 30 || d.n.Store.IsMember(cl.n.ID.ID()) {
		t.Fatalf("Dina has %d and %d", deaths(d.n, b.n.ID.ID()), deaths(d.n, cl.n.ID.ID()))
	}
	b.goOn(t) // follows to the new board
	a.sync(t, false)
	b.sync(t, true)
	sent := b.m.Stats.Bytes
	b.die(t, "Crypt")
	b.sync(t, true)
	if n := b.m.Stats.Bytes - sent; n > 150<<10 {
		t.Fatalf("one more death after 700 costs %d KB", n>>10)
	}
	if a.sync(t, false); !same(a, b) {
		t.Fatal("copies differ")
	}
}

// Everyone writes at once, over a slow line: boards get overwritten, nothing gets lost.
func TestMeetRaces(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben", "Cleo", "Dina", "Emil", "Fina")
	var dm sync.Mutex
	var waits atomic.Int64
	rng := rand.New(rand.NewPCG(4, 2))
	f.delay = func() time.Duration {
		dm.Lock()
		defer dm.Unlock()
		return time.Duration(rng.IntN(60)) * time.Millisecond
	}
	var wg sync.WaitGroup
	for _, p := range c {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				p.die(t, "Crypt")
				if _, err := p.n.MeetSync(context.Background(), p.m, i == 24); errors.Is(err, ErrMeetWait) { // goes with the next round
					waits.Add(1)
				} else if err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	f.delay = nil
	writes := 0
	for range 3 {
		for _, p := range c {
			p.sync(t, false)
		}
	}
	for _, p := range c {
		writes += p.m.Stats.BoardWrites
		if !same(c[0], p) || deaths(p.n, c[3].n.ID.ID()) != 25 {
			t.Fatalf("copies differ: %+v / %+v", c[0].n.Store.Summary(), p.n.Store.Summary())
		}
	}
	t.Logf("%d board writes for %d deaths of 6 players at once, %d times a file was replaced meanwhile", writes, 25*6, waits.Load())
}

// onFile does something just before the first download.
type onFile struct{ then func() }

func (o *onFile) RoundTrip(r *http.Request) (*http.Response, error) {
	if then := o.then; then != nil && strings.HasPrefix(r.URL.Path, "/cdn/") {
		o.then = nil
		then()
	}
	return http.DefaultTransport.RoundTrip(r)
}

// What goes wrong in Discord: a page or the whole webhook deleted, too many requests; the secret stays out of errors.
func TestMeetTrouble(t *testing.T) {
	f := withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben")
	a, b := c[0], c[1]
	f.mu.Lock()
	delete(f.msgs, b.m.Mine)
	f.mu.Unlock()
	b.die(t, "Crypt")
	b.sync(t, true)
	c2 := a.invite(t, time.Now, "Cleo")
	if deaths(c2.n, b.n.ID.ID()) != 1 || !c2.n.Store.IsMember(b.n.ID.ID()) {
		t.Fatal("Ben's page was deleted; it did not come back whole")
	}
	f.limit, f.window = 1, 700*time.Millisecond
	b.die(t, "Crypt")
	b.sync(t, true) // several requests under a limit of one: it waits as asked
	f.limit = 0
	time.Sleep(750 * time.Millisecond)
	if a.sync(t, false); deaths(a.n, b.n.ID.ID()) != 2 {
		t.Fatal("slowed down and lost")
	}
	// Another app writes the board between this app's look and its download: the file is gone, not the crew.
	cdn := &onFile{then: func() { b.die(t, "Crypt"); b.sync(t, true) }}
	b.die(t, "Crypt")
	b.sync(t, true)
	a.m.HTTP = &http.Client{Transport: cdn}
	if _, err := a.n.MeetSync(context.Background(), a.m, false); !errors.Is(err, ErrMeetWait) || time.Until(a.m.Wait) > time.Second {
		t.Fatalf("a file replaced meanwhile: %v", err)
	}
	if a.sync(t, false); deaths(a.n, b.n.ID.ID()) != 4 {
		t.Fatalf("%d of 4 deaths after a file was replaced", deaths(a.n, b.n.ID.ID()))
	}
	// The same while someone joins, and Discord asks to wait on top.
	code, err := a.n.MakeInvite("Dina", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	cdn = &onFile{then: func() {
		b.die(t, "Crypt")
		b.sync(t, true)
		f.mu.Lock()
		f.limit, f.window, f.shared = 5, 700*time.Millisecond, true
		f.full = time.Now().Add(f.window)
		f.mu.Unlock()
	}}
	n, _, err := JoinMeet(context.Background(), newIdentity(t), code, "Dina", nil, &http.Client{Transport: cdn}, time.Now)
	if err != nil || deaths(n, b.n.ID.ID()) != 5 {
		t.Fatalf("joining while the others play: %v", err)
	}
	f.limit = 0
	f.gone = true
	_, err = a.n.MeetSync(context.Background(), a.m, false)
	if !errors.Is(err, ErrMeetGone) {
		t.Fatalf("webhook deleted: %v", err)
	}
	DiscordAPI = "http://127.0.0.1:1"
	if _, err = a.n.MeetSync(context.Background(), a.m, false); err == nil || strings.Contains(err.Error(), "abcdefgh") {
		t.Fatalf("the webhook's secret in an error: %v", err)
	}
	for _, s := range []string{"https://discord.com/api/webhooks/1", "https://evil.example/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz", "x"} {
		if _, err := ParseHook(s); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if h, err := ParseHook(" https://ptb.discord.com/api/v10/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz \n"); err != nil || h != "123456789012345678/abcdefghijklmnopqrstuvwxyz" {
		t.Errorf("%q %v", h, err)
	}
}

// Friends join while the others keep Discord busy: the app waits for its turn as long as the player's click may take.
// It gave up after nine quick tries (found by the load test, 23.12.). When the time is over it says that Discord asks
// to wait.
func TestMeetJoinWhileDiscordIsBusy(t *testing.T) {
	f := withFakeHook(t)
	a := meetCrew(t, time.Now)[0]
	code, err := a.n.MakeInvite("Dina", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	busy := func(d time.Duration) (wait func()) { // the others take every free place for so long
		f.mu.Lock()
		f.limit, f.window, f.shared, f.full = 5, 200*time.Millisecond, true, time.Now().Add(200*time.Millisecond)
		f.mu.Unlock()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				f.mu.Lock()
				f.full = time.Now().Add(f.window)
				f.mu.Unlock()
			}
		}()
		return func() { <-done }
	}
	join := func(limit time.Duration) (*Node, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		n, _, err := JoinMeet(ctx, newIdentity(t), code, "Dina", nil, nil, time.Now)
		return n, err
	}
	wait := busy(1200 * time.Millisecond)
	if _, err := join(time.Second); !errors.Is(err, ErrMeetWait) {
		t.Errorf("no place in time: %v", err)
	}
	wait()
	wait = busy(4 * time.Second)
	n, err := join(40 * time.Second)
	if err != nil || len(n.Store.MemberIDs()) != 2 {
		t.Fatalf("joining a busy crew: %v", err)
	}
	wait()
}

// An evening with the limit measured at Discord (5 at once, one more every 0.4 s, all together): how
// long until the others see something, and what it costs. Busy: about three times what they do in a normal one.
func TestMeetEvening(t *testing.T)     { meetEvening(t, 8, 90, 20) }
func TestMeetBusyEvening(t *testing.T) { meetEvening(t, 8, 25, 45) }

// A full crew, everybody playing at once, is more than Discord takes at the usual pace: slower, but nothing gets stuck.
func TestMeetFullEvening(t *testing.T) { meetEvening(t, MaxMembers, 90, 120) }

func meetEvening(t *testing.T, players, every int, atMost float64) {
	f := withFakeHook(t)
	clock := time.Now()
	now := func() time.Time { return clock }
	f.now = now
	var friends []string
	for i := range players - 1 {
		friends = append(friends, fmt.Sprintf("P%d", i+2))
	}
	c := meetCrew(t, now, friends...)
	f.limit, f.window, f.shared = 5, 2*time.Second, true
	rng := rand.New(rand.NewPCG(7, 7))
	type sent struct {
		by, seq int
		at      time.Time
	}
	var open []sent
	var lag []float64
	seen := make([][]int, len(c))
	for i := range seen {
		seen[i] = make([]int, len(c))
	}
	start := map[*meeter]MeetStats{}
	next := make([]time.Time, len(c))
	for i, p := range c {
		start[p] = p.m.Stats
		next[i] = clock.Add(time.Duration(i) * 625 * time.Millisecond)
	}
	const secs, tick = 12 * 60, 200 * time.Millisecond
	quiet := max(60, int(atMost)*2) // nothing more happens: the last ones arrive
	count := make([]int, len(c))
	perSec := int(time.Second / tick)
	want := 0 // times somebody has to see something; who waits longer than the quiet gets as long again
	for s := 0; s < secs*perSec || len(lag) < want && s < 2*secs*perSec; s++ {
		clock = clock.Add(tick)
		for i, p := range c {
			if s < (secs-quiet)*perSec && rng.IntN(every*perSec) == 0 { // a death, level or map run
				p.die(t, "Crypt")
				count[i]++
				want += len(c) - 1
				open = append(open, sent{i, count[i], clock})
				if soon := clock.Add(500 * time.Millisecond); soon.Before(next[i]) && clock.After(p.m.Wait) {
					next[i] = soon
				}
			}
			if rng.IntN(60*perSec) == 0 {
				p.n.AddEvent(Event{Type: "area", Area: "Hideout"})
			}
			if clock.Before(next[i]) {
				continue
			}
			_, err := p.n.MeetSync(context.Background(), p.m, false)
			if err != nil && !errors.Is(err, ErrMeetWait) {
				t.Fatal(err)
			}
			next[i] = clock.Add(p.m.Next(clock, err))
			for j, q := range c {
				if i == j {
					continue
				}
				d := deaths(p.n, q.n.ID.ID())
				for k := range open {
					if o := open[k]; o.by == j && o.seq > seen[i][j] && o.seq <= d {
						lag = append(lag, clock.Sub(o.at).Seconds())
					}
				}
				seen[i][j] = d
			}
		}
	}
	sort.Float64s(lag)
	at := func(q float64) float64 { return lag[int(q*float64(len(lag)-1))] }
	var sum MeetStats
	for _, p := range c {
		s, o := p.m.Stats, start[p]
		sum.API += s.API - o.API
		sum.Files += s.Files - o.Files
		sum.Limited += s.Limited - o.Limited
		sum.BoardWrites += s.BoardWrites - o.BoardWrites
		sum.PageWrites += s.PageWrites - o.PageWrites
		sum.Bytes += s.Bytes - o.Bytes
	}
	t.Logf("seen by the others after: half %.0f s, 95%% %.0f s, 99%% %.0f s, worst %.0f s (%d times)", at(.5), at(.95), at(.99), at(1), len(lag))
	t.Logf("per minute, all %d together: %.1f requests, %.1f files, %.1f refused, %.1f board and %.1f page writes; per app and hour %.1f MB",
		players, float64(sum.API)*60/secs, float64(sum.Files)*60/secs, float64(sum.Limited)*60/secs, float64(sum.BoardWrites)*60/secs, float64(sum.PageWrites)*60/secs,
		float64(sum.Bytes)/float64(players)/1e6*3600/secs)
	// Generous on purpose: who meets whom at a full place is chance, 95% took 9 to 21 s from one run to the next, with a
	// full crew 39 to 122 s. A crew that got stuck was far off: 900 s, and half of it never arrived.
	if at(.95) > 3*atMost || len(lag) != want {
		t.Errorf("too slow or lost: %d of %d seen", len(lag), want)
	}
}
