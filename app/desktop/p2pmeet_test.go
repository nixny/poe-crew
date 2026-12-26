package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"

	"poecrew/app/core"
	"poecrew/p2p"
)

const (
	testHookToken = "abcdefghijklmnopqrstuvwxyz_0123456789-ABCDEFG"
	testHook      = "https://discord.com/api/webhooks/123456789012345678/" + testHookToken
)

// hookServer keeps the messages of any webhook, as Discord does. (Its limits and tricks are tested in package p2p.)
type hookServer struct {
	mu         sync.Mutex
	url        string
	next       int
	msgs       map[string]*hookMessage // webhook/message
	files      map[string][]byte
	gone       string // this webhook was deleted
	calls      int
	busy, most int
	real       bool      // as slow and as strict as measured on 23.12.: 5 requests every 2 seconds, all together
	full       time.Time // until then everything is used up
	refused    int
}

type hookMessage struct {
	ID          string     `json:"id"`
	Content     string     `json:"content"`
	Edited      string     `json:"edited_timestamp,omitempty"`
	Attachments []hookFile `json:"attachments"`
}

type hookFile struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Size     int    `json:"size"`
	URL      string `json:"url"`
}

func withHooks(t *testing.T) *hookServer {
	t.Helper()
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	f := &hookServer{next: 1000, msgs: map[string]*hookMessage{}, files: map[string][]byte{}}
	srv := httptest.NewServer(f)
	f.url = srv.URL
	old := p2p.DiscordAPI
	p2p.DiscordAPI = srv.URL
	t.Cleanup(func() { p2p.DiscordAPI = old; srv.Close() })
	return f
}

func (f *hookServer) id() string { f.next++; return strconv.Itoa(f.next) }

func (f *hookServer) count() (calls, most int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, f.most
}

func (f *hookServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls++
	f.busy++
	f.most = max(f.most, f.busy)
	f.mu.Unlock()
	lag := 20 * time.Millisecond
	if f.real {
		lag = time.Duration(120+rand.IntN(120)) * time.Millisecond
	}
	time.Sleep(lag)
	f.mu.Lock()
	defer f.mu.Unlock()
	defer func() { f.busy-- }()
	if f.real && !strings.HasPrefix(r.URL.Path, "/cdn/") {
		const step = 400 * time.Millisecond
		full := max(time.Until(f.full), 0)
		if full > 4*step {
			f.refused++
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"retry_after":%.3f}`, full.Seconds())
			return
		}
		f.full = time.Now().Add(full + step)
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(int((4*step-full)/step)))
		w.Header().Set("X-RateLimit-Reset-After", fmt.Sprintf("%.3f", (full+step).Seconds()))
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/cdn/"); ok {
		if b, ok := f.files[id]; ok {
			w.Write(b)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	hook, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/webhooks/"), "/messages/")
	if hook == f.gone {
		http.Error(w, `{"message":"Unknown Webhook","code":10015}`, http.StatusNotFound)
		return
	}
	m := f.msgs[hook+"/"+id]
	switch {
	case r.Method == http.MethodPost:
		m = &hookMessage{ID: f.id()}
		f.msgs[hook+"/"+m.ID] = m
	case m == nil:
		http.Error(w, `{"message":"Unknown Message","code":10008}`, http.StatusNotFound)
		return
	case r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(m)
		return
	case r.Method == http.MethodDelete:
		delete(f.msgs, hook+"/"+id)
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		m.Edited = f.id()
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
	for mr := multipart.NewReader(r.Body, p["boundary"]); ; {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(part)
		if files[part.FormName()] = b; part.FormName() == "payload_json" {
			json.Unmarshal(b, &in)
		}
	}
	var att []hookFile
	for _, a := range in.Attachments {
		id := strings.Trim(string(a.ID), `"`)
		if i := slices.IndexFunc(m.Attachments, func(x hookFile) bool { return x.ID == id }); i >= 0 {
			att = append(att, m.Attachments[i])
			continue
		}
		b := files["files["+id+"]"]
		n := hookFile{ID: f.id(), Filename: a.Filename, Size: len(b)}
		f.files[n.ID], n.URL = b, f.url+"/cdn/"+n.ID
		att = append(att, n)
	}
	m.Content, m.Attachments = in.Content, att
	json.NewEncoder(w).Encode(m)
}

// player is an app that is awake (as if the game ran).
func player(t *testing.T) *app {
	t.Helper()
	a := testApp(t)
	a.set.Onboarded = true
	a.wakes()
	t.Cleanup(a.p2pStop)
	t.Cleanup(a.ghostStop)
	return a
}

func (a *app) wakes() { a.gate.seen(&a.gate.asked); a.p2pNudge() }
func (a *app) rests() { a.gate.asked.Store(0); a.gate.invite.Store(0); a.p2pNudge() }

func (a *app) do(t *testing.T, action string, in p2pIn) map[string]any {
	t.Helper()
	out, err := a.p2pAction(action, in)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	m, _ := out.(map[string]any)
	return m
}

func (a *app) code(t *testing.T) string {
	t.Helper()
	return a.do(t, "invite", p2pIn{Days: 7})["code"].(string)
}

func (a *app) dies() {
	a.plays("Hero")
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Hero"})
}

// plays puts characters on the player's profile page, as far as they are not there: only those count.
func (a *app) plays(names ...string) {
	run := a.p2pNow()
	if run == nil {
		return
	}
	pr, _ := run.node.Store.Profile(run.node.ID.ID())
	had := len(pr.Characters)
	for _, name := range names {
		if !slices.ContainsFunc(pr.Characters, func(c p2p.Character) bool { return c.Name == name }) {
			pr.Characters = append(pr.Characters, p2p.Character{Name: name})
		}
	}
	if len(pr.Characters) > had {
		run.node.SetProfile(pr)
	}
}

// deathsOf is how many deaths of b the app a knows.
func (a *app) deathsOf(b *app) int {
	ra, rb := a.p2pNow(), b.p2pNow()
	if ra == nil || rb == nil {
		return -1
	}
	n := 0
	for _, e := range ra.node.Store.Feed(1000) {
		if e.Type == "death" && e.Player == rb.node.ID.ID() {
			n++
		}
	}
	return n
}

// Without Tailscale: the creator pastes the webhook, a friend joins with the code, and what happens reaches the others
// within seconds. The app opens no door for others, says nothing of the webhook, and is quiet at rest.
func TestCrewOverDiscordOnly(t *testing.T) {
	f := withHooks(t)
	var said bytes.Buffer
	var saidMu sync.Mutex
	log.SetOutput(writerFunc(func(b []byte) (int, error) { saidMu.Lock(); defer saidMu.Unlock(); return said.Write(b) }))
	defer log.SetOutput(os.Stderr)
	anna, ben := player(t), player(t)
	if _, err := anna.p2pAction("create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: "https://example.org/x"}); p2pErrCode(err) != "p2p.meet_address" {
		t.Fatalf("not a webhook: %v", err)
	}
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	code := anna.code(t)
	if need := ben.do(t, "code", p2pIn{Code: code}); need["tailscale"] != false || need["discord"] != true {
		t.Fatalf("the code needs %v", need)
	}
	anna.rests() // nobody has to be there for joining
	ben.do(t, "join", p2pIn{Code: code, Name: "Ben", Consent: true})
	ben.dies()
	anna.wakes()
	waitFor(t, "Ben's death reaches Anna", func() bool { return anna.deathsOf(ben) == 1 })
	anna.dies()
	waitFor(t, "Anna's death reaches Ben", func() bool { return ben.deathsOf(anna) == 1 })
	for _, a := range []*app{anna, ben} {
		st := a.p2pState()
		raw, _ := json.Marshal(st)
		if st["heard"] != nil || st["meet"] != true || st["meet_only"] != true || st["meet_error"] != "" || st["meet_at"] == nil || st["addr"] != "" || strings.Contains(string(raw), testHookToken) {
			t.Fatalf("state: %s", raw)
		}
		run := a.p2pNow()
		run.mu.Lock()
		door := run.srv != nil || run.tn != nil
		run.mu.Unlock()
		if door {
			t.Fatal("a crew over Discord opens a door on this PC")
		}
	}
	if _, err := anna.p2pAction("meet_off", p2pIn{}); !errors.Is(err, errMeetOnlyWay) {
		t.Fatalf("switched off the only way: %v", err)
	}

	// Rest: one last word and the look whether it is still there (again, if the other wrote over it), then silence.
	anna.rests()
	ben.dies()
	ben.rests()
	before, last := 0, time.Now()
	waitFor(t, "the last word", func() bool {
		if n, _ := f.count(); n != before {
			before, last = n, time.Now()
		}
		return time.Since(last) > 3*time.Second // longer than from the word to the look
	})
	time.Sleep(12 * time.Second)
	if after, _ := f.count(); after != before {
		t.Fatalf("%d requests at rest", after-before)
	}
	anna.wakes()
	waitFor(t, "what happened just before the rest", func() bool { return anna.deathsOf(ben) == 2 })

	// Removed: the crew goes on elsewhere, and the player's app says so.
	id := ben.p2pNow().node.ID.ID()
	anna.do(t, "remove", p2pIn{ID: id})
	waitFor(t, "the crew moved", func() bool { d, _ := anna.p2pNow().node.Store.Doc(); return d.Meet.Board != "" })
	anna.dies()
	time.Sleep(time.Second)
	ben.wakes()
	waitFor(t, "Ben hears that he was removed", func() bool { st := ben.p2pState(); return st["refused"] == 1 && st["tried"] == 1 })
	if ben.deathsOf(anna) != 1 {
		t.Fatal("the removed player reads along")
	}
	// The code from before does not bring him back, a new one does, with everything the crew kept of him.
	if _, err := ben.p2pAction("join", p2pIn{Code: code}); err == nil {
		t.Fatal("the removed player is back with the old code")
	}
	if st := ben.p2pState(); st["refused"] != 1 || st["meet_error"] != "p2p.meet_out" {
		t.Fatalf("after the old code: %v", st)
	}
	ben.do(t, "join", p2pIn{Code: anna.code(t)})
	waitFor(t, "Ben is back", func() bool {
		return ben.p2pNow() != nil && ben.deathsOf(anna) == 2 && anna.p2pNow().node.Store.Here(ben.p2pNow().node.ID.ID())
	})
	ben.dies()
	waitFor(t, "and what he does counts again", func() bool { return anna.deathsOf(ben) == 3 })

	// He leaves by himself: the others hear of it there.
	ben.do(t, "leave", p2pIn{})
	waitFor(t, "Anna hears that he left", func() bool { return len(anna.p2pNow().node.Store.MemberIDs()) == 1 })
	saidMu.Lock()
	defer saidMu.Unlock()
	if strings.Contains(said.String(), testHookToken) {
		t.Fatal("the webhook is in the log")
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(b []byte) (int, error) { return w(b) }

// Beside Tailscale: the crew syncs as before, and what someone did while alone waits at the meeting point. Who joins
// there while the others sleep is known to them as soon as they meet.
func TestMeetingPointBesideTailscale(t *testing.T) {
	withHooks(t)
	anna, ben, cleo := player(t), player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	waitFor(t, "Anna's way is open", func() bool { return anna.p2pState()["addr"] != "" })
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	if st := anna.p2pState(); st["meet"] != false || st["meet_only"] != false {
		t.Fatalf("a meeting point nobody set up: %v", st)
	}
	if _, err := ben.p2pAction("meet", p2pIn{Channel: testHook}); err == nil {
		t.Fatal("only the creator sets it up")
	}
	anna.do(t, "meet", p2pIn{Channel: testHook})
	waitFor(t, "Ben hears of it and was there", func() bool { return ben.p2pState()["meet_at"] != nil })
	code := anna.code(t)
	if need := cleo.do(t, "code", p2pIn{Code: code}); need["tailscale"] != true || need["discord"] != true {
		t.Fatalf("the code needs %v", need)
	}

	anna.rests()
	waitFor(t, "Anna rests", func() bool { return anna.p2pState()["resting"] == true })
	ben.dies()
	ben.rests() // alone all evening
	waitFor(t, "Ben rests", func() bool { return ben.p2pState()["resting"] == true })
	cleo.do(t, "join", p2pIn{Code: code, Name: "Cleo", Consent: true})
	waitFor(t, "Cleo has Ben's evening", func() bool { return cleo.deathsOf(ben) == 1 })
	if cleo.p2pState()["meet_only"] != false {
		t.Fatal("Cleo has Tailscale")
	}
	cleo.rests()
	waitFor(t, "Cleo rests", func() bool { return cleo.p2pState()["resting"] == true })
	anna.wakes()
	waitFor(t, "Anna too, and she knows Cleo", func() bool {
		return anna.deathsOf(ben) == 1 && anna.p2pNow().node.Store.IsMember(cleo.p2pNow().node.ID.ID())
	})
	ben.wakes()
	cleo.wakes()
	waitFor(t, "they meet over Tailscale", func() bool { return cleo.p2pState()["reached"] == 2 })

	// Dina wants no Tailscale, though the code has it: she has the others' news within seconds, and they hers.
	dina := player(t)
	dina.do(t, "join", p2pIn{Code: anna.code(t), Name: "Dina", Consent: true, Way: "discord"})
	if st := dina.p2pState(); st["meet_only"] != true || st["addr"] != "" {
		t.Fatalf("Dina's way: %v", st)
	}
	dina.dies()
	waitFor(t, "Dina's death reaches everyone", func() bool { return anna.deathsOf(dina) == 1 && ben.deathsOf(dina) == 1 })
	ben.dies()
	waitFor(t, "Ben's reaches Dina", func() bool { return dina.deathsOf(ben) == 2 })
	if _, err := anna.p2pAction("meet_off", p2pIn{}); !errors.Is(err, errMeetOnlyWay) {
		t.Fatalf("Dina's only way was switched off: %v", err)
	}
	anna.do(t, "remove", p2pIn{ID: dina.p2pNow().node.ID.ID()})

	anna.do(t, "meet_off", p2pIn{})
	waitFor(t, "switched off everywhere", func() bool {
		return ben.p2pState()["meet"] == false && cleo.p2pState()["meet"] == false && cleo.p2pState()["meet_error"] == ""
	})
}

// The webhook is deleted in Discord: the app says so; the creator enters another one, and a new code brings the
// friends back. Later the crew gets Tailscale after all, and another code takes them along.
func TestMeetingPointGone(t *testing.T) {
	f := withHooks(t)
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	f.mu.Lock()
	f.gone = strings.TrimPrefix(testHook, "https://discord.com/api/webhooks/")
	f.mu.Unlock()
	for _, a := range []*app{anna, ben} {
		waitFor(t, "the app says it", func() bool { return a.p2pState()["meet_error"] == "p2p.meet_gone" })
	}
	if _, err := anna.p2pAction("meet", p2pIn{Channel: testHook}); p2pErrCode(err) != "p2p.meet_gone" {
		t.Fatalf("the same dead webhook: %v", err)
	}
	other := strings.Replace(testHook, "1234567", "7654321", 1)
	anna.do(t, "meet", p2pIn{Channel: other})
	ben.dies()
	ben.do(t, "join", p2pIn{Code: anna.code(t)})
	waitFor(t, "together again", func() bool { return anna.deathsOf(ben) == 1 && ben.p2pState()["meet_error"] == "" })

	// A crew that began without anything and added the webhook later: this PC has no Tailscale, so Discord is the way.
	run := ben.p2pNow()
	run.mu.Lock()
	run.discord = false
	run.mu.Unlock()
	if st := ben.p2pState(); st["meet_only"] != true {
		t.Fatalf("no address, no Tailscale, but not Discord only: %v", st)
	}
	run.mu.Lock()
	run.discord = true
	run.mu.Unlock()

	anna.do(t, "tailnet", p2pIn{}) // an installed Tailscale (here: this PC)
	waitFor(t, "Anna's way is open", func() bool { return anna.p2pState()["addr"] != "" })
	code := anna.code(t)
	if _, err := ben.p2pAction("join", p2pIn{Code: code}); !errors.Is(err, errNoConsent) {
		t.Fatalf("Tailscale unasked: %v", err)
	}
	ben.do(t, "join", p2pIn{Code: code, Consent: true})
	waitFor(t, "both ways", func() bool {
		st := ben.p2pState()
		return st["meet_only"] == false && st["reached"] == 1 && st["meet"] == true
	})
}

// The recommended way out of the makeshift: the creator sets Tailscale up (the guide), and each friend changes over
// with a new code, over the app's built-in Tailscale. A private control server stands in for Tailscale's.
func TestFromDiscordToBuiltInTailscale(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	withHooks(t)
	derpMap := integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1")
	control := &testcontrol.Server{DERPMap: derpMap, AllNodesSameUser: true}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	anna, ben, cleo := player(t), player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	for _, a := range []*app{ben, cleo} {
		a.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	}
	ben.dies()
	waitFor(t, "Ben's death reaches Anna", func() bool { return anna.deathsOf(ben) == 1 })

	// What the "tailnet" action does with the guide's key (it takes only https control servers).
	anna.mu.Lock()
	anna.set.P2PDiscord, anna.set.P2PTSKey, anna.set.P2PTSControl, anna.set.P2PCode = false, "tskey-auth-test", control.HTTPTestServer.URL, ""
	anna.mu.Unlock()
	anna.p2pStop()
	if err := anna.p2pStart(nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := anna.p2pUp(anna.p2pNow(), nil); err != nil {
		t.Fatal(err)
	}
	code := anna.code(t)
	if need := ben.do(t, "code", p2pIn{Code: code}); need["tailscale"] != true || need["discord"] != true {
		t.Fatalf("the new code needs %v", need)
	}
	ben.do(t, "join", p2pIn{Code: code, Consent: true})
	cleo.do(t, "join", p2pIn{Code: code, Way: "discord"}) // she stays with Discord, unasked for Tailscale
	waitFor(t, "Ben is over Tailscale", func() bool {
		st := ben.p2pState()
		return st["meet_only"] == false && st["builtin_tailscale"] == true && st["reached"] == 1
	})
	if st := cleo.p2pState(); st["meet_only"] != true || st["meet_error"] != "" || dirExists(filepath.Join(cleo.p2pDir(), "tailnet")) {
		t.Fatalf("Cleo: %v", st)
	}
	anna.dies()
	waitFor(t, "Anna's death reaches both", func() bool { return ben.deathsOf(anna) == 1 && cleo.deathsOf(anna) == 1 })
	cleo.dies()
	waitFor(t, "Cleo's too", func() bool { return ben.deathsOf(cleo) == 1 && anna.deathsOf(cleo) == 1 })
}

// The same with Discord: while it does not answer, "make a new code" leaves the old one, and a friend still gets in.
func TestRenewKeepsTheOldCodeOverDiscord(t *testing.T) {
	f := withHooks(t)
	anna, ben, cleo := player(t), player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	code := anna.code(t)
	hook := func(gone string) { f.mu.Lock(); f.gone = gone; f.mu.Unlock() }
	hook("123456789012345678/" + testHookToken)
	if _, err := anna.p2pAction("renew_invite", p2pIn{Days: 7}); p2pErrCode(err) != "p2p.meet_gone" {
		t.Fatalf("renewed without Discord: %v", err)
	}
	hook("")
	ben.do(t, "join", p2pIn{Code: code, Name: "Ben", Consent: true})
	waitFor(t, "Ben is in with the old code", func() bool { return anna.members() == 2 })
	next := anna.do(t, "renew_invite", p2pIn{Days: 7})["code"].(string)
	if _, err := cleo.p2pAction("join", p2pIn{Code: code, Name: "Cleo", Consent: true}); err == nil {
		t.Fatal("the old code still counts")
	}
	cleo.do(t, "join", p2pIn{Code: next, Name: "Cleo", Consent: true})
	waitFor(t, "Cleo is in with the new code", func() bool { return anna.members() == 3 })
}

// The crew meets in a way only a newer app knows: this one says that it is too old, not that Discord does not work, and
// asks seldom.
func TestMeetingPointIsNewer(t *testing.T) {
	withHooks(t)
	anna := player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true, Channel: testHook})
	run := anna.p2pNow()
	run.mu.Lock()
	run.meetErr = "p2p.meet_failed"
	run.mu.Unlock()
	if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { m := *d.Meet; m.V = 99; d.Meet = &m; return nil }); err != nil {
		t.Fatal(err)
	}
	wait := anna.meetRound(run, true)
	if st := anna.p2pState(); st["outdated"] != true || st["meet_error"] != "" || wait != meetGone {
		t.Fatalf("outdated %v, meet_error %q, next look in %v", st["outdated"], st["meet_error"], wait)
	}
}
