package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"poecrew/server/discordtest"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
)

// TestLatency measures how long a line in one player's game log takes to become a card on another player's overlay, with
// the app's own loops on both sides, and whether anything is lost, comes twice or in the wrong order. It is a tool, not
// a check: POECREW_MEASURE names what to measure (see the cases), e.g.
//
//	POECREW_MEASURE=server,load go test ./app/desktop -run TestLatency -v
//
// Tailscale and Discord are stand-ins on this PC (Discord with the pace and the limit measured on 23.12.); on the
// internet their own way comes on top, for Tailscale some 20 to 60 ms.
func TestLatency(t *testing.T) {
	what := strings.Split(os.Getenv("POECREW_MEASURE"), ",")
	if what[0] == "" {
		t.Skip("measures for minutes; set POECREW_MEASURE")
	}
	has := func(s string) bool { return slices.Contains(what, s) }
	m := &measure{t: t, wrote: map[string]time.Time{}, from: map[string]int{}}
	crews, players, gap := 8, 2, 8*time.Second // quiet: single events, several crews side by side for the numbers
	if has("load") {
		crews, players, gap = 1, 8, 5*time.Second
	}
	if has("storm") {
		crews, players, gap = 1, 8, 1500*time.Millisecond
	}
	var srv *ownServer
	var hook *hookServer
	control := ""
	switch {
	case has("server"):
		srv = startServer(t)
	case has("tailscale"):
		c := &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, t.Logf, "127.0.0.1"), AllNodesSameUser: true}
		c.HTTPTestServer = httptest.NewUnstartedServer(c)
		c.HTTPTestServer.Start()
		t.Cleanup(c.HTTPTestServer.Close)
		control = c.HTTPTestServer.URL
	default:
		hook = withHooks(t)
		hook.real = true
	}
	if has("discord") {
		crews = 1 // the limit counts per webhook, and there is one here
		if !has("load") && !has("storm") {
			gap = 12 * time.Second
		}
	}
	for c := range crews {
		var first *app
		code := ""
		for i := range players {
			a := player(t)
			a.version, a.set.Overlay, a.set.OverlayAnyTime = "2.0.0", true, true
			g := &gamer{m: m, a: a, crew: c, name: fmt.Sprintf("C%dP%d", c, i)}
			dir := t.TempDir()
			var err error
			if g.log, err = os.Create(filepath.Join(dir, "Client.txt")); err != nil {
				t.Fatal(err)
			}
			g.line("***** LOG FILE OPENING *****")
			a.set.LogPath = g.log.Name()
			switch {
			case srv != nil:
				a.set.Server, a.set.Token = srv.url, srv.login(g.name)
				var chars []map[string]any // a server counts only the characters in the profile
				for n := range 8 {
					chars = append(chars, map[string]any{"name": fmt.Sprintf("%sN%d", g.name, n), "class": "Mercenary", "level": 70, "main": n == 0})
				}
				srv.post(a.set.Token, "/api/v2/me/characters", map[string]any{"characters": chars})
				if i == 0 {
					srv.post(a.set.Token, "/api/v2/crews", map[string]any{"name": fmt.Sprint("Crew ", c)})
					code = srv.get(a.set.Token, "/api/v2/crew/code")["code"].(string)
				} else {
					srv.post(a.set.Token, "/api/v2/crew/join", map[string]any{"code": code})
				}
			case i == 0:
				in := p2pIn{Crew: fmt.Sprint("Crew ", c), Name: g.name, Consent: true}
				if hook != nil && has("discord") {
					in.Channel, in.Way = testHook, "discord"
				}
				if control != "" {
					a.set.P2PTSKey, a.set.P2PTSControl = "tskey-auth-test", control
				}
				a.do(t, "create", in)
				if in.Channel == "" {
					waitFor(t, "the way is open", func() bool { return a.p2pState()["addr"] != "" })
				}
				first = a
			default:
				a.do(t, "join", p2pIn{Code: first.code(t), Name: g.name, Consent: true})
			}
			var heroes []string
			for n := range 8 {
				heroes = append(heroes, fmt.Sprintf("%sN%d", g.name, n))
			}
			a.plays(heroes...) // in one go, as the profile page does; nothing with a server
			go a.eventLoop()
			go a.feedLoop()
			go g.overlay()
			m.all = append(m.all, g)
		}
	}
	time.Sleep(12 * time.Second) // everyone read the log once and knows the crew
	if srv == nil {
		for _, g := range m.all {
			waitFor(t, "everyone knows everyone", func() bool { return g.a.members() == players })
		}
	}

	last := 2 * time.Minute
	var playing sync.WaitGroup
	end := time.Now().Add(last)
	for _, g := range m.all {
		playing.Add(1)
		go func() {
			defer playing.Done()
			for {
				time.Sleep(time.Duration(float64(gap) * (0.3 + 1.4*rand.Float64())))
				if time.Now().After(end) {
					return
				}
				g.event()
			}
		}()
	}
	var back time.Time
	if has("away") { // the way is gone for 25 seconds
		time.Sleep(30*time.Second + rand.N(2*time.Second)) // any moment between two of the server's saves
		if srv != nil {
			srv.kill() // hard, as in a power cut
			time.Sleep(25 * time.Second)
			srv.start()
		} else { // one player loses the net
			g := m.all[len(m.all)-1]
			m.away = g
			g.a.p2pDown(g.a.p2pNow())
			g.a.set.OverlayAnyTime = false
			g.a.rests()
			time.Sleep(25 * time.Second)
			g.a.set.OverlayAnyTime = true
			g.a.wakes()
		}
		back = time.Now()
	}
	playing.Wait()
	wait := 25 * time.Second
	if has("discord") {
		wait = 60 * time.Second
	}
	time.Sleep(wait)
	over := time.Now()
	m.report(back)
	if srv == nil { // the numbers: every copy has every event
		for _, g := range m.all {
			want := 0
			for _, c := range m.from {
				if c == g.crew {
					want++
				}
			}
			has, first := 0, -1
			for ; time.Since(over) < 5*time.Minute; time.Sleep(time.Second) { // late is not lost
				has = 0
				for _, e := range g.a.p2pNow().node.Store.Feed(100000) {
					if e.Type == "level" {
						has++
					}
				}
				if first < 0 {
					first = has
				}
				if has == want {
					break
				}
			}
			if has != want {
				t.Errorf("%s has %d of %d events", g.name, has, want)
			} else if first != want {
				t.Logf("%s had %d of %d events, all of them %.0f s after the last one", g.name, first, want, (time.Since(over) + wait).Seconds())
			}
		}
	} else {
		n := 0
		for _, g := range m.all {
			if strings.HasSuffix(g.name, "P0") {
				for _, it := range srv.get(g.a.set.Token, "/api/v2/crew/feed")["feed"].([]any) {
					if it.(map[string]any)["kind"] == "level" {
						n++
					}
				}
			}
		}
		t.Logf("server: %d level-ups in the feeds, %d written (a feed holds a limited number)", n, len(m.wrote))
	}
	if hook != nil {
		calls, _ := hook.count()
		t.Logf("Discord: %d requests, %d refused", calls, hook.refused)
	}
}

// TestLatencyNeverTogether: two friends with Tailscale and the sync over Discord beside it, who never play at the same
// time. How long until what one did is at the meeting point, and how long until the other has it after starting to play?
func TestLatencyNeverTogether(t *testing.T) {
	if os.Getenv("POECREW_MEASURE") != "never-together" {
		t.Skip("measures for minutes; set POECREW_MEASURE")
	}
	withHooks(t).real = true
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	waitFor(t, "the way is open", func() bool { return anna.p2pState()["addr"] != "" })
	anna.do(t, "meet", p2pIn{Channel: testHook})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	waitFor(t, "both know each other", func() bool {
		return anna.members() == 2 && ben.members() == 2 && len(anna.p2pPeers(anna.p2pNow())) == 1
	})
	for _, a := range []*app{anna, ben} { // only what a game keeps awake counts here
		a.gate.invite.Store(0)
	}
	time.Sleep(25 * time.Second)
	var there, here []time.Duration
	ps := []*app{anna, ben}
	for i := range 6 {
		plays, other := ps[i%2], ps[1-i%2]
		plays.wakes()
		other.rests()
		waitFor(t, "the other rests", resting(other))
		time.Sleep(time.Duration(5+rand.IntN(10)) * time.Second)
		n, t0 := other.deathsOf(plays), time.Now()
		plays.dies()
		run := plays.p2pNow()
		for {
			run.mu.Lock()
			done := run.meetAt.After(t0)
			run.mu.Unlock()
			if done {
				break
			}
			if plays.wakes(); time.Since(t0) > 3*time.Minute {
				t.Fatal("not at the meeting point after three minutes")
			}
			time.Sleep(50 * time.Millisecond)
		}
		there = append(there, time.Since(t0))
		plays.rests()
		waitFor(t, "the player rests", resting(plays))
		if other.deathsOf(plays) != n {
			t.Fatal("test: the other was not at rest")
		}
		t1 := time.Now()
		other.wakes()
		waitFor(t, "the other has it", func() bool { return other.deathsOf(plays) == n+1 })
		here = append(here, time.Since(t1))
	}
	t.Logf("RESULT never together: at the meeting point after median %s, worst %s; the other has it after starting to play in median %s, worst %s",
		at(there, 0.5), at(there, 1), at(here, 0.5), at(here, 1))
}

type measure struct {
	t     *testing.T
	mu    sync.Mutex
	all   []*gamer
	away  *gamer               // was away for a while; nil: the server was
	wrote map[string]time.Time // character and level → the line was written
	from  map[string]int       // … in this crew
}

// gamer is a player: the game's log, the app, and what their overlay page showed.
type gamer struct {
	m      *measure
	a      *app
	crew   int
	name   string
	log    *os.File
	n      int
	mu     sync.Mutex
	pushed map[string]time.Time // the card was ready
	shown  map[string]time.Time // the page got it
	twice  int
	order  []string
}

func (g *gamer) line(text string) {
	fmt.Fprintf(g.log, "%s 100000 abc [INFO Client 77] %s\r\n", time.Now().Format("2006/01/02 15:04:05"), text)
}

// event is a level-up of a character and level nobody else has, so its card can be told apart.
func (g *gamer) event() {
	char, level := fmt.Sprintf("%sN%d", g.name, g.n/25), 71+g.n%25
	g.n++
	key := fmt.Sprint(char, " ", level)
	g.m.mu.Lock()
	g.m.wrote[key], g.m.from[key] = time.Now(), g.crew
	g.m.mu.Unlock()
	g.line(fmt.Sprintf(": %s (Mercenary) is now level %d", char, level))
}

// overlay asks for cards once a second, as the overlay page does.
func (g *gamer) overlay() {
	g.pushed, g.shown = map[string]time.Time{}, map[string]time.Time{}
	time.Sleep(rand.N(time.Second))
	var last int64
	tick, page := time.NewTicker(20*time.Millisecond), time.Now()
	for range tick.C {
		show := time.Since(page) >= time.Second
		if show {
			page = page.Add(time.Second)
		}
		now := time.Now()
		g.mu.Lock()
		for _, e := range g.a.cards.after(last) {
			last = e.ID
			if e.Kind != "level" {
				continue
			}
			key := fmt.Sprint(e.Character, " ", e.Level)
			if _, ok := g.pushed[key]; ok {
				g.twice++
				continue
			}
			g.pushed[key] = now
			g.order = append(g.order, key)
		}
		if show {
			for k := range g.pushed {
				if _, ok := g.shown[k]; !ok {
					g.shown[k] = now
				}
			}
		}
		g.mu.Unlock()
	}
}

func (m *measure) report(back time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all, away []time.Duration
	missing, twice, wrong, expected := 0, 0, 0, 0
	for _, g := range m.all {
		g.mu.Lock()
		for key, at := range m.wrote {
			if m.from[key] != g.crew || strings.HasPrefix(key, g.name+"N") {
				continue
			}
			expected++
			shown, ok := g.shown[key]
			switch {
			case !ok:
				missing++
			case !back.IsZero() && at.Before(back) && at.After(back.Add(-26*time.Second)) && (m.away == nil || m.away == g || strings.HasPrefix(key, m.away.name+"N")):
				away = append(away, shown.Sub(back))
			default:
				all = append(all, shown.Sub(at))
			}
		}
		twice += g.twice
		for i := 1; i < len(g.order); i++ {
			if m.wrote[g.order[i]].Before(m.wrote[g.order[i-1]].Add(-time.Second)) {
				wrong++
			}
		}
		g.mu.Unlock()
	}
	m.t.Logf("RESULT %s: %d players, %d events, %d cards expected: median %s, 95 %% %s, worst %s; %d not shown, %d twice, %d out of order",
		os.Getenv("POECREW_MEASURE"), len(m.all), len(m.wrote), expected, at(all, 0.5), at(all, 0.95), at(all, 1), missing, twice, wrong)
	if !back.IsZero() {
		m.t.Logf("RESULT   written while away: %d cards, after the way was back: median %s, worst %s", len(away), at(away, 0.5), at(away, 1))
	}
}

func at(ds []time.Duration, q float64) string {
	if len(ds) == 0 {
		return "-"
	}
	slices.SortFunc(ds, cmp.Compare[time.Duration])
	return fmt.Sprintf("%.1f s", ds[min(int(q*float64(len(ds))), len(ds)-1)].Seconds())
}

// ownServer is the real server program, started for the measurement.
type ownServer struct {
	t         *testing.T
	exe, data string
	url, addr string
	cmd       *exec.Cmd
}

func startServer(t *testing.T) *ownServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &ownServer{t: t, data: t.TempDir(), addr: l.Addr().String()}
	l.Close()
	s.url, s.exe = "http://"+s.addr, filepath.Join(t.TempDir(), "poecrew-server")
	if out, err := exec.Command("go", "build", "-o", s.exe, "poecrew/tools/testserver").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	s.start()
	t.Cleanup(s.kill)
	return s
}

func (s *ownServer) start() {
	s.cmd = exec.Command(s.exe)
	s.cmd.Env = append(os.Environ(), "POECREW_DATA="+s.data, "POECREW_LISTEN="+s.addr)
	if err := s.cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	for range 100 {
		if c, err := net.Dial("tcp", s.addr); err == nil {
			c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.t.Fatal("the server does not start")
}

func (s *ownServer) kill() { s.cmd.Process.Kill(); s.cmd.Wait() }

func jsonOf(v any) []byte { b, _ := json.Marshal(v); return b }

func (s *ownServer) call(method, token, path string, body any) map[string]any {
	s.t.Helper()
	req, _ := http.NewRequest(method, s.url+path, bytes.NewReader(jsonOf(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-PoeCrew", "1")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

func (s *ownServer) post(token, path string, body any) map[string]any {
	return s.call(http.MethodPost, token, path, body)
}

func (s *ownServer) get(token, path string) map[string]any {
	return s.call(http.MethodGet, token, path, nil)
}

func (s *ownServer) login(name string) string {
	s.t.Helper()
	tok, err := discordtest.Token(http.DefaultClient, s.url, name)
	if err != nil {
		s.t.Fatal(err)
	}
	return tok
}
