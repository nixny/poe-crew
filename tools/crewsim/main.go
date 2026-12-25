// Command crewsim plays a whole crew against a test server, to see the system under everyday use and under stress:
// ten fellow players (dev login, no Discord) join a crew, play the campaign and the endgame through the same API the
// app uses, spam it in bursts and try edge cases. The overlay of an app logged in to the same crew shows their cards,
// the server's dashboard their stats.
//
// Only for a test server started with POECREW_DEV_LOGIN=1 (and, for the blocked-crew check, POECREW_OPERATORS=
// dev:<viewer>). Never against a real crew's server.
//
//	crewsim -server http://127.0.0.1:8097 [-viewer nixny] [-phases setup,cover,day,stress,edge] [-day 8m]
//	        [-speed 1] [-app-settings dir/settings.json] [-report report.md]
//
// Phases:
//
//	setup   the viewer creates the crew "Sim-Crew", ten players log in, join and add their characters
//	cover   every number of the stats page and every kind of card gets something, paced so cards can be watched
//	day     everyday play at a realistic pace (compressed by -speed): levels, deaths, acts, maps, crashes, /played
//	stress  bursts: all at once, one batch larger than the feed, parallel hammering with latency figures
//	edge    edge cases the server must handle: duplicates, wrong input, limits, leaving, kicking, a full crew
//
// Tokens and join codes are never printed or written, except the viewer's token into -app-settings (mode 0600).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"poecrew/triggers"
)

const appVersion = "2.0.0"

var (
	base   string
	hc     = &http.Client{Timeout: 20 * time.Second}
	rng    = rand.New(rand.NewSource(time.Now().UnixNano()))
	speed  = 1.0
	report = &Report{}
)

func main() {
	flag.StringVar(&base, "server", "http://127.0.0.1:8097", "test server (dev login on)")
	viewer := flag.String("viewer", "nixny", "the watching account: creates the crew, logs the test app in")
	phases := flag.String("phases", "setup,cover,day,stress,edge", "phases to run, in this order")
	day := flag.Duration("day", 8*time.Minute, "length of the everyday phase")
	flag.Float64Var(&speed, "speed", 1, "everyday pace: 2 = twice as many events per minute")
	appSettings := flag.String("app-settings", "", "write a settings.json there that logs a test app in as the viewer")
	out := flag.String("report", "", "write the report (Markdown) there too")
	flag.StringVar(&codeFile, "code-file", "", "write the crew's join code there (0600), for a real app to join the simulated crew")
	playerLog := flag.String("player-log", "", "with -app-settings: the test app plays as the viewer and reads this game log (created) instead of only watching")
	flag.Parse()
	base = strings.TrimRight(base, "/")

	info, err := get(nil, "/api/v2/info")
	if err != nil || info.status != 200 || info.body["dev_login"] != true {
		log.Fatalf("%s is not a test server with dev login (POECREW_DEV_LOGIN=1): %v", base, err)
	}
	c := &Crew{}
	c.viewer = login(*viewer)
	if *appSettings != "" {
		writeAppSettings(*appSettings, c.viewer, *playerLog)
	}
	for _, ph := range strings.Split(*phases, ",") {
		start := time.Now()
		phase = strings.TrimSpace(ph)
		say("── phase %s ──", ph)
		switch strings.TrimSpace(ph) {
		case "setup":
			c.setup()
		case "cover":
			c.cover()
		case "day":
			c.everyday(*day)
		case "stress":
			c.stress()
		case "edge":
			c.edge()
		case "me":
			c.me()
		case "meruns":
			c.meRuns()
		default:
			log.Fatalf("unknown phase %q", ph)
		}
		report.phases = append(report.phases, fmt.Sprintf("%s: %s", ph, time.Since(start).Round(time.Second)))
	}
	c.checkStats()
	txt := report.String()
	fmt.Println(txt)
	if *out != "" {
		if err := os.WriteFile(*out, []byte(txt), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	if report.failed() > 0 {
		os.Exit(1)
	}
}

// ── Players ──

type Char struct {
	Name, Class string
	Level       int
	Main        bool
}

type Player struct {
	Name   string
	token  string
	epoch  string
	seq    int64
	mu     sync.Mutex
	Chars  []*Char
	end    bool // plays the endgame (maps) instead of the campaign
	act    int  // campaign: the act the player is in (1–6)
	tier   int  // endgame: area level of the next maps
	played int64
}

func (p *Player) main() *Char { return p.Chars[0] }

// ten fellow players: half in the campaign at different acts, half in the endgame.
func roster() []*Player {
	mk := func(name, char, class string, lvl int, end bool, act, tier int) *Player {
		return &Player{Name: name, Chars: []*Char{{Name: char, Class: class, Level: lvl, Main: true}}, end: end, act: act, tier: tier}
	}
	ps := []*Player{
		mk("Rafa", "Rafarion", "Titan", 92, true, 0, 79),
		mk("Sven", "Svenja", "Deadeye", 88, true, 0, 76),
		mk("Mara", "Marabu", "Infernalist", 84, true, 0, 72),
		mk("Lena", "Lenara", "Pathfinder", 79, true, 0, 70),
		mk("Ole", "Olekk", "Invoker", 74, true, 0, 66),
		mk("Jule", "Julchen", "Witch", 31, false, 3, 0), // ascends in the cover phase
		mk("Tim", "Timbo", "Mercenary", 22, false, 2, 0),
		mk("Kai", "Kaikai", "Warrior", 12, false, 1, 0),
		mk("Nina", "Ninotschka", "Sorceress", 45, false, 5, 0),
		mk("Bo", "Bobo", "Monk", 8, false, 1, 0), // dies a lot: the death milestones
	}
	ps[0].Chars = append(ps[0].Chars, &Char{Name: "RafaAlt", Class: "Ranger", Level: 40})
	return ps
}

// Of the area IDs of acts 5 and 6 only G5_15 is known from the game. The others are made up: only the number of the
// act counts, the names are real.
var actAreas = map[int][][2]string{
	1: {{"G1_2", "Clearfell"}, {"G1_4", "Grelwood"}, {"G1_5", "Red Vale"}, {"G1_town", "Clearfell Encampment"}},
	2: {{"G2_1", "Vastiri Outskirts"}, {"G2_2", "Traitor's Passage"}, {"G2_3", "The Halani Gates"}},
	3: {{"G3_1", "Sandswept Marsh"}, {"G3_4", "Ogham Farmlands"}, {"G3_5", "Ogham Village"}},
	4: {{"G4_1", "Kingsmarch"}, {"G4_2", "Isle of Kin"}},
	5: {{"G5_15", "Noble Terraces"}, {"G5_1", "Estate of the High Templar"}},
	6: {{"G6_1", "Nexus of Nightmare"}, {"G6_2", "Oriana's Dream"}},
}

var maps = [][2]string{{"MapCanyon", "Canyon"}, {"MapSpring", "Spring"}, {"MapBluff", "Bluff"}, {"MapSunTemple", "Sun Temple"},
	{"MapForge", "Forge"}, {"MapZiggurat", "Ziggurat"}, {"MapCrypt", "Crypt"}, {"MapSavannah", "Savannah"}}

type Crew struct {
	viewer  *Player
	players []*Player
	code    string
	seen    map[string]bool // kinds of cards seen in the feed during the cover phase
}

func (c *Crew) all() []*Player { return append([]*Player{c.viewer}, c.players...) }

// ── Setup ──

func (c *Crew) setup() {
	v := c.viewer
	r := v.post("/api/v2/crews", map[string]any{"name": "Sim-Crew"})
	switch {
	case r.status == 200:
		say("%s created the crew Sim-Crew", v.Name)
	case r.code() == "crew.already":
		say("%s already has a crew: it is used", v.Name)
	default:
		log.Fatalf("create crew: %d %s", r.status, r.code())
	}
	c.code = str(v.get("/api/v2/crew/code").body["code"])
	if codeFile != "" { // only into a private file, never onto the screen
		if err := os.WriteFile(codeFile, []byte(c.code+"\n"), 0o600); err != nil {
			log.Fatal(err)
		}
		say("join code written to %s", codeFile)
	}
	v.end, v.tier = true, 68
	if len(v.Chars) == 0 { // the phase me gave the viewer a game of their own already
		v.Chars = []*Char{{Name: "NixTest", Class: "Huntress", Level: 60, Main: true}}
		v.setChars()
		if r.code() != "crew.already" { // a rerun: no second card for the same level
			v.events(ev{"kind": "level", "character": "NixTest", "class": "Huntress", "level": 60})
		}
	}
	v.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
	c.players = roster()
	for i, p := range c.players {
		*p = *withLogin(p)
		r := p.post("/api/v2/crew/join", map[string]any{"code": c.code})
		if r.status != 200 && r.code() != "crew.already" {
			log.Fatalf("%s join: %d %s", p.Name, r.status, r.code())
		}
		if i == 0 { // the first of the crew in the endgame, now that there is a crew: nobody is first alone
			v.enterArea("MapCrypt", "Crypt", 1000)
		}
		p.setChars()
		p.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
		if r.code() == "crew.already" { // a rerun: the players are where they were; no second wave of their levels
			continue
		}
		// The characters' current levels, so the stats start where the players are (no cards below 70: 5-steps).
		for _, ch := range p.Chars {
			p.events(ev{"kind": "level", "character": ch.Name, "class": ch.Class, "level": ch.Level})
		}
		if p.end { // where they are: ranks for the comparison page
			p.enterArea("MapCrypt", "Crypt", 1000)
		} else {
			a := actAreas[p.act][0]
			p.enterArea(a[0], a[1], p.act)
		}
		say("%s joined (%s, %s level %d)", p.Name, p.main().Name, p.main().Class, p.main().Level)
	}
	// Count only the viewer and the roster: a rerun finds the newcomer of the last run still in the crew.
	n := 0
	for _, x := range anyList(c.viewer.get("/api/v2/crew").body["crew"].(map[string]any)["members"]) {
		if m, _ := x.(map[string]any); str(m["name"]) != "Neuling" {
			n++
		}
	}
	report.check("setup", "crew has viewer + 10 players", n == 11, fmt.Sprintf("%d members besides the newcomer", n))
}

func withLogin(p *Player) *Player {
	l := login(p.Name)
	l.Chars, l.end, l.act, l.tier = p.Chars, p.end, p.act, p.tier
	return l
}

func (p *Player) setChars() {
	var list []map[string]any
	for _, ch := range p.Chars {
		list = append(list, map[string]any{"name": ch.Name, "class": ch.Class, "main": ch.Main})
	}
	if r := p.post("/api/v2/me/characters", map[string]any{"characters": list}); r.status != 200 {
		log.Fatalf("%s characters: %d %s", p.Name, r.status, r.code())
	}
}

// ── Me: the viewer's own game, to see a long-played main character in the app and the dashboard ──

// me gives the viewer a main character in the endgame and a second one, with their history: levels and deaths in
// every part of the game. Run it first on a fresh server (-phases me,setup,meruns): without a crew the numbers count
// but nothing goes into the feed, so a long history makes no death streak of a hundred and no wave of cards.
func (c *Crew) me() {
	v := c.viewer
	if r := v.get("/api/v2/crew"); r.body["crew"] != nil {
		log.Fatalf("phase me: %s is already in a crew; run it first on a fresh server", v.Name)
	}
	main := &Char{Name: "NixnyRonin", Class: "Monk", Main: true}
	alt := &Char{Name: "NixnyFrost", Class: "Sorceress"}
	v.Chars = []*Char{main, alt}
	v.setChars()
	// deaths per part of the game: the six acts, then the endgame (where most happen)
	parts := []struct {
		id, name string
		upTo     int // the main's level when leaving the part
		deaths   int
	}{
		{"G1_4", "Grelwood", 14, 9}, {"G2_2", "Traitor's Passage", 26, 11}, {"G3_4", "Ogham Farmlands", 38, 8},
		{"G4_2", "Isle of Kin", 46, 6}, {"G5_15", "Noble Terraces", 56, 9}, {"G6_1", "Nexus of Nightmare", 66, 7},
		{"MapCrypt", "Crypt", 91, 87},
	}
	for _, pt := range parts {
		v.events(ev{"kind": "area_gen", "area_id": pt.id}, ev{"kind": "area_name", "area": pt.name})
		for main.Level < pt.upTo {
			main.Level++
			cls := main.Class
			if main.Level >= 33 {
				cls = "Invoker" // the ascendancy, from the trial in act 2
			}
			main.Class = cls
			v.events(ev{"kind": "level", "character": main.Name, "class": cls, "level": main.Level})
		}
		for i := 0; i < pt.deaths; i++ {
			v.events(ev{"kind": "death", "character": main.Name, "area_id": pt.id})
		}
	}
	v.events(ev{"kind": "played", "value": 212*3600 + 17*60})
	v.events(ev{"kind": "area_gen", "area_id": "G2_1"}, ev{"kind": "area_name", "area": "Vastiri Outskirts"})
	v.levelTo(alt, 38)
	for i := 0; i < 12; i++ {
		v.events(ev{"kind": "death", "character": alt.Name, "area_id": "G2_1"})
	}
	// the main last, so it is the character last played
	v.events(ev{"kind": "level", "character": main.Name, "class": main.Class, "level": main.Level})
	say("%s: %s (%s) level %d with 137 deaths, %s (%s) level %d", v.Name, main.Name, main.Class, main.Level, alt.Name, alt.Class, alt.Level)
}

// meRuns: the viewer's map runs in the crew (after setup): tiers going up, mostly clean, some fast, a few lost.
func (c *Crew) meRuns() {
	v := c.viewer
	v.enterArea("MapCrypt", "Crypt", 1000)
	for i := 0; i < 64; i++ {
		lvl := 65 + i/4
		if lvl > 80 {
			lvl = 80
		}
		deaths, lost, secs := 0, false, 260+rng.Intn(360)
		switch {
		case i%9 == 4:
			deaths = 1 + rng.Intn(2)
		case i%17 == 8:
			deaths, lost = 3, true
		case i%5 == 0:
			secs = 150 + rng.Intn(60)
		}
		v.mapRun(lvl, secs, deaths, lost)
	}
	say("%s: 64 map runs up to area level 80", v.Name)
}

// ── Cover: every stat and card ──

func (c *Crew) cover() {
	pace := func() { time.Sleep(time.Duration(1500+rng.Intn(1500)) * time.Millisecond) }
	ps := c.players
	rafa, sven, mara, lena, ole, jule, tim, kai, nina, bo := ps[0], ps[1], ps[2], ps[3], ps[4], ps[5], ps[6], ps[7], ps[8], ps[9]

	say("campaign: acts, the crew's first arrivals, overtaking, ascending")
	kai.enterAct(2) // first of the crew in act 2? (Tim is in 2 already: Kai only catches up)
	pace()
	tim.enterAct(3)
	pace()
	jule.enterAct(4) // first in act 4
	pace()
	kai.enterAct(3) // passes nobody, Tim was there first
	pace()
	kai.enterAct(4) // but now: Tim is still in 3
	pace()
	tim.enterAct(4)
	pace()
	nina.enterAct(6) // the last act
	pace()
	jule.levelTo(jule.main(), 32)
	jule.main().Class = "Infernalist" // Witch → ascendancy: the ascend card
	jule.levelTo(jule.main(), 33)
	pace()

	c.snap()
	say("levels: 5-steps below 70, every level from 70, song levels")
	kai.levelTo(kai.main(), 15)
	pace()
	ole.levelTo(ole.main(), 75)
	pace()
	lena.levelTo(lena.main(), 80)
	pace()
	rafa.levelTo(rafa.main(), 93)
	pace()
	rafa.levelTo(rafa.Chars[1], 45) // second character

	c.snap()
	say("deaths in every part of the game (deaths by part)")
	for _, a := range [][2]string{{"G1_4", "Grelwood"}, {"G2_1", "Vastiri Outskirts"}, {"G3_1", "Sandswept Marsh"},
		{"G4_1", "Kingsmarch"}, {"G5_15", "Noble Terraces"}, {"G6_1", "Nexus of Nightmare"}, {"MapCrypt", "Crypt"}, {"HideoutFelled", "Felled Hideout"}} {
		p := nina // one character in every part: the "deaths by part" chart
		p.events(ev{"kind": "area_gen", "area_id": a[0]}, ev{"kind": "area_name", "area": a[1]},
			ev{"kind": "death", "character": p.main().Name})
		pace()
	}

	c.snap()
	say("Bo dies 100 times: #35 gong, 42, 67, 69 nice, #70, #100 song, streaks; the crew passes 250 deaths")
	for i := 0; i < 100; i++ {
		if i == 50 {
			c.snap()
		}
		bo.events(ev{"kind": "area_gen", "area_id": "G1_4"}, ev{"kind": "area_name", "area": "Grelwood"},
			ev{"kind": "death", "character": bo.main().Name})
		if i%10 == 0 {
			time.Sleep(400 * time.Millisecond)
		}
	}
	c.snap()
	for _, p := range ps[:8] { // the crew's 250: more deaths spread over the others
		for i := 0; i < 20; i++ {
			p.events(ev{"kind": "death", "character": p.main().Name})
		}
	}
	pace()

	c.snap()
	say("maps: clean runs, fast runs, deadly runs, lost runs, uniques, tiers 68–83, crowns, records")
	for _, p := range []*Player{rafa, sven, mara, lena, ole, c.viewer} {
		for range triggers.CrownMin { // from so many runs on the averages count for a crown
			p.mapRun(70+rng.Intn(10), 70+rng.Intn(120), 0, false)
		}
	}
	for _, lvl := range []int{68, 70, 75, 78, 80, 82, 83} { // area-level milestones and tiers
		rafa.mapRun(lvl, 90+rng.Intn(60), 0, false)
		pace()
	}
	sven.mapRun(80, 45, 0, false) // record time of the crew (61 s) after the next one
	sven.mapRunArea("MapCanyon", "Canyon", 80, 61, 0, false)
	pace()
	mara.mapRunArea("MapCanyon", "Canyon", 80, 63, 0, false) // slower: no record
	lena.mapRun(78, 400, 6, false)                           // deadly (5+ deaths)
	pace()
	ole.mapRun(76, 300, 2, true) // lost
	pace()
	mara.mapRunArea("MapUniqueVault", "The Vault", 79, 240, 0, false) // unique map
	pace()
	for i := 0; i < 10; i++ { // a clean streak of 10 (song)
		lena.mapRun(79, 120+rng.Intn(60), 0, false)
	}
	pace()

	c.snap()
	say("crashes and a crash streak, /played for everyone")
	ole.events(ev{"kind": "crash", "reason": "DX12"})
	pace()
	ole.events(ev{"kind": "crash", "reason": "DX12"})
	pace()
	for _, p := range c.all() {
		p.played += int64(3600 * (10 + rng.Intn(300)))
		p.events(ev{"kind": "played", "value": p.played})
	}

	c.snap()
	say("endgame for everyone: the crew milestone when all reach the maps")
	for _, p := range c.all() {
		if !p.end {
			p.enterArea("MapCanyon", "Canyon", 1000)
		}
	}
	time.Sleep(4 * time.Second) // the overlay polls every 3 s
	c.checkFeedKinds()

	say("a newcomer joins late and starts the campaign")
	neu := login("Neuling")
	neu.Chars, neu.act = []*Char{{Name: "Frischling", Class: "Huntress", Level: 1, Main: true}}, 1
	neu.post("/api/v2/crew/join", map[string]any{"code": c.code})
	neu.setChars()
	neu.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
	neu.enterAct(1)
	neu.levelTo(neu.main(), 5)
	c.players = append(c.players, neu)
}

func (p *Player) enterAct(n int) {
	p.act = n
	a := actAreas[n][0]
	p.events(ev{"kind": "area_gen", "area_id": a[0]}, ev{"kind": "area_name", "area": a[1]},
		ev{"kind": "act", "area_id": a[0], "part": "act", "n": n})
}

// enterArea is what the app sends on entering an area; the act event names the new part of the game.
func (p *Player) enterArea(id, name string, n int) {
	p.events(ev{"kind": "area_gen", "area_id": id}, ev{"kind": "area_name", "area": name},
		ev{"kind": "act", "area_id": id, "n": n})
}

func (p *Player) levelTo(ch *Char, lvl int) {
	for ch.Level < lvl {
		ch.Level++
		p.events(ev{"kind": "level", "character": ch.Name, "class": ch.Class, "level": ch.Level})
	}
}

func (p *Player) mapRun(lvl, secs, deaths int, lost bool) {
	m := maps[rng.Intn(len(maps))]
	p.mapRunArea(m[0], m[1], lvl, secs, deaths, lost)
}

func (p *Player) mapRunArea(id, name string, lvl, secs, deaths int, lost bool) {
	run := ev{"kind": "map", "area_id": id, "area": name, "area_level": lvl, "value": secs}
	died := map[string]int{"PartyFriend": 1} // somebody who plays along dies in every map: that is not the player's death
	if deaths > 0 {
		died[p.main().Name] = deaths
	}
	if run["died"] = died; lost {
		run["lost_by"] = []string{p.main().Name}
	}
	p.events(ev{"kind": "area_gen", "area_id": id}, ev{"kind": "area_name", "area": name}, run)
}

// ── Everyday ──

func (c *Crew) everyday(d time.Duration) {
	end := time.Now().Add(d)
	beat := time.Time{}
	n := 0
	for time.Now().Before(end) {
		if time.Since(beat) > time.Minute {
			for _, p := range c.all() {
				p.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
			}
			beat = time.Now()
		}
		p := c.players[rng.Intn(len(c.players))]
		n++
		switch {
		case p.end:
			x := rng.Float64()
			switch {
			case x < 0.55:
				deaths := 0
				if rng.Float64() < 0.2 {
					deaths = 1 + rng.Intn(3)
				}
				p.mapRun(p.tier+rng.Intn(4), 80+rng.Intn(400), deaths, rng.Float64() < 0.05)
				say("%s ran a map (level %d, %d deaths)", p.Name, p.tier, deaths)
				if p.tier < 83 && rng.Float64() < 0.15 {
					p.tier++
				}
			case x < 0.75:
				p.events(ev{"kind": "death", "character": p.main().Name})
				say("%s died", p.Name)
			case x < 0.95:
				if p.main().Level < 100 {
					p.levelTo(p.main(), p.main().Level+1)
					say("%s reached level %d", p.Name, p.main().Level)
				}
			case x < 0.98:
				p.played += 600
				p.events(ev{"kind": "played", "value": p.played})
			default:
				p.events(ev{"kind": "crash", "reason": "timeout"})
				say("%s crashed", p.Name)
			}
		default:
			a := actAreas[max(1, min(p.act, 6))]
			area := a[rng.Intn(len(a))]
			x := rng.Float64()
			switch {
			case x < 0.5:
				p.levelTo(p.main(), p.main().Level+1)
				say("%s reached level %d", p.Name, p.main().Level)
			case x < 0.8:
				p.events(ev{"kind": "area_gen", "area_id": area[0]}, ev{"kind": "area_name", "area": area[1]},
					ev{"kind": "death", "character": p.main().Name})
				say("%s died in %s", p.Name, area[1])
			case x < 0.95 && p.act < 6:
				p.enterAct(p.act + 1)
				say("%s reached act %d", p.Name, p.act)
			default:
				p.played += 600
				p.events(ev{"kind": "played", "value": p.played})
			}
		}
		time.Sleep(time.Duration(float64(3000+rng.Intn(9000))/speed) * time.Millisecond)
	}
	report.check("day", "everyday play without errors", report.errs["day"] == 0, fmt.Sprintf("%d actions, %d errors", n, report.errs["day"]))
}

// ── Stress ──

func (c *Crew) stress() {
	feedBefore := c.feedLen()

	say("burst: all ten at the same moment, 20 events each")
	var wg sync.WaitGroup
	t0 := time.Now()
	for _, p := range c.players {
		wg.Add(1)
		go func(p *Player) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if i%2 == 0 {
					p.events(ev{"kind": "death", "character": p.main().Name})
				} else if p.main().Level < 100 {
					p.levelTo(p.main(), p.main().Level+1)
				}
			}
		}(p)
	}
	wg.Wait()
	report.check("stress", "burst of 200 events from 10 players", report.errs["stress"] == 0,
		fmt.Sprintf("%s, feed %d → %d (max 200)", time.Since(t0).Round(time.Millisecond), feedBefore, c.feedLen()))
	time.Sleep(6 * time.Second)

	say("overflow: one batch of 300 deaths, more than the feed keeps (200) within one overlay poll (3 s)")
	bo := c.players[9]
	var batch []ev
	for i := 0; i < 300; i++ {
		batch = append(batch, ev{"kind": "death", "character": bo.main().Name})
	}
	r := bo.events(batch...)
	acc := num(r.body["accepted"])
	report.check("stress", "batch of 300 accepted at once", r.status == 200 && acc == 300,
		fmt.Sprintf("accepted %d; feed now %d: the overlay can show at most the last 200 of them", acc, c.feedLen()))
	time.Sleep(6 * time.Second)

	say("hammer: 10 players × 100 requests in parallel")
	lat := &latencies{}
	t0 = time.Now()
	for _, p := range c.players {
		wg.Add(1)
		go func(p *Player) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				var r resp
				if i%3 == 0 {
					r = p.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
				} else if i%3 == 1 {
					r = p.events(ev{"kind": "area_gen", "area_id": "MapCrypt"}, ev{"kind": "area_name", "area": "Crypt"})
				} else {
					r = p.get("/api/v2/crew/stats")
				}
				lat.add(r.took, r.status)
			}
		}(p)
	}
	wg.Wait()
	el := time.Since(t0)
	report.check("stress", "1000 parallel requests", lat.bad == 0,
		fmt.Sprintf("%.0f requests/s; %s; %d failed", 1000/el.Seconds(), lat.String(), lat.bad))

	say("same second: two identical deaths of one character")
	tim := c.players[6]
	tim.events(ev{"kind": "death", "character": tim.main().Name}, ev{"kind": "death", "character": tim.main().Name})
	report.note("stress", "two identical deaths in the same second: watch the overlay, since e3d3534 it shows two cards; "+
		"a wave shows the newest five cards with a single sound")
}

// ── Edge cases ──

func (c *Crew) edge() {
	ps := c.players
	kai, tim, nina := ps[7], ps[6], ps[8]

	// Duplicates and numbering.
	kai.mu.Lock()
	seq := kai.seq
	kai.mu.Unlock()
	r := kai.raw(map[string]any{"epoch": kai.epoch, "events": []ev{{"seq": seq, "kind": "death", "character": kai.main().Name}}})
	report.check("edge", "a batch sent twice is not counted twice", num(r.body["accepted"]) == 0, fmt.Sprintf("accepted %v", r.body["accepted"]))
	r = kai.raw(map[string]any{"epoch": kai.epoch, "events": []ev{{"seq": 0, "kind": "death", "character": kai.main().Name},
		{"seq": -5, "kind": "death", "character": kai.main().Name}}})
	report.check("edge", "seq 0 and negative are not counted", num(r.body["accepted"]) == 0, fmt.Sprintf("accepted %v", r.body["accepted"]))
	before := c.deathsOf(kai)
	kai.epoch = fmt.Sprintf("sim-%s-reset-%d", kai.Name, time.Now().UnixNano())
	kai.seq = 0
	kai.events(ev{"kind": "death", "character": kai.main().Name})
	report.check("edge", "a reset app (new epoch) counts from 1 again", c.deathsOf(kai) == before+1, fmt.Sprintf("deaths %d → %d", before, c.deathsOf(kai)))

	// Characters the account does not list.
	feed := c.feedLen()
	tim.events(ev{"kind": "level", "character": "PartyFremder", "class": "Ranger", "level": 50})
	sug := fmt.Sprint(tim.get("/api/v2/me").body["suggested"])
	report.check("edge", "level of an unknown character → suggestion, no feed entry", strings.Contains(sug, "PartyFremder") && c.feedLen() == feed,
		"suggested: "+clipStr(sug, 80))
	tim.events(ev{"kind": "death", "character": "PartyFremder"})
	report.check("edge", "death of an unknown character is ignored", c.feedLen() == feed, "")
	tim.events(ev{"kind": "level", "character": tim.main().Name, "class": tim.main().Class, "level": 0},
		ev{"kind": "level", "character": tim.main().Name, "class": tim.main().Class, "level": 101})
	report.check("edge", "level 0 and 101 make no entry", c.feedLen() == feed, "")

	// Map runs the rules refuse.
	rafa := ps[0]
	maps0 := c.mapsOf(rafa)
	rafa.events(ev{"kind": "map", "area_id": "MapCrypt", "area": "Crypt", "area_level": 75, "value": 200, "continued": true},
		ev{"kind": "map", "area_id": "MapCrypt", "area": "Crypt", "area_level": 75, "value": 0},
		ev{"kind": "map", "area_id": "MapCrypt", "area": "Crypt", "area_level": 75, "value": 7 * 3600},
		ev{"kind": "map", "area_id": "MapCrypt", "area": "Crypt", "area_level": 75, "value": 200, "deaths": 201})
	report.check("edge", "a continued map run is no new one, 0 s, 7 h and 201 deaths are refused", c.mapsOf(rafa) == maps0, fmt.Sprintf("maps %d → %d", maps0, c.mapsOf(rafa)))

	// Long and odd text is cut, not refused.
	r = nina.events(ev{"kind": "area_gen", "area_id": "G1_4"}, ev{"kind": "area_name", "area": strings.Repeat("Ü🎮", 80)},
		ev{"kind": "crash", "reason": strings.Repeat("x", 500)})
	report.check("edge", "overlong area and crash text is cut, not refused", r.status == 200, fmt.Sprintf("%d", r.status))

	// Wrong requests.
	big := make([]ev, 1001)
	for i := range big {
		big[i] = ev{"kind": "played", "value": 1}
	}
	r = kai.raw(map[string]any{"epoch": kai.epoch, "events": big})
	report.check("edge", "a batch of 1001 events is refused", r.status == 400, fmt.Sprintf("%d %s", r.status, r.code()))
	r = kai.do("POST", "/api/v2/app/events", []byte("{kaputt"), true, appVersion)
	report.check("edge", "broken JSON is refused", r.status == 400, fmt.Sprintf("%d %s", r.status, r.code()))
	r = kai.do("POST", "/api/v2/app/events", []byte(strings.Repeat("a", 2<<20)), true, appVersion)
	report.check("edge", "a body over 1 MiB is refused", r.status == 400 || r.status == 413, fmt.Sprintf("%d %s", r.status, r.code()))
	r = kai.do("POST", "/api/v2/app/heartbeat", jsonb(map[string]any{"playing": true}), false, appVersion)
	report.check("edge", "without X-PoeCrew header: refused (csrf)", r.status == 403 && r.code() == "csrf", fmt.Sprintf("%d %s", r.status, r.code()))
	r = kai.do("POST", "/api/v2/app/heartbeat", jsonb(map[string]any{"playing": true}), true, "1.9.0")
	report.check("edge", "an app older than the minimum is told to update", r.status == 426, fmt.Sprintf("%d %s", r.status, r.code()))
	anon := &Player{Name: "anon"}
	r = anon.post("/api/v2/app/heartbeat", map[string]any{"playing": true})
	report.check("edge", "without login: 401", r.status == 401, fmt.Sprintf("%d %s", r.status, r.code()))

	// Names.
	for _, n := range []struct {
		name string
		ok   bool
	}{{"Ünïcødé🎮", true}, {"<script>", false}, {"x", false}, {strings.Repeat("n", 33), false}, {"  Leer  zeichen  ", true}} {
		r := (&Player{}).postAnon("/auth/dev", map[string]any{"name": n.name, "for": "app"})
		report.check("edge", fmt.Sprintf("login name %q %s", clipStr(n.name, 20), map[bool]string{true: "accepted", false: "refused"}[n.ok]),
			(r.status == 200) == n.ok, fmt.Sprintf("%d %s", r.status, r.code()))
	}

	// Characters.
	var many []map[string]any
	for i := 0; i < 21; i++ {
		many = append(many, map[string]any{"name": fmt.Sprintf("Char%02d", i), "class": "Monk"})
	}
	r = tim.post("/api/v2/me/characters", map[string]any{"characters": many})
	report.check("edge", "21 characters are refused", r.status >= 400 && r.code() == "characters.too_many", fmt.Sprintf("%d %s", r.status, r.code()))
	r = tim.post("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Doppel"}, {"name": "doppel"}}})
	report.check("edge", "the same character twice is refused", r.status >= 400 && r.code() == "character.duplicate", fmt.Sprintf("%d %s", r.status, r.code()))
	tim.setChars()

	// Crew: rights, leaving, kicking, full, wrong codes.
	r = tim.post("/api/v2/crew/rename", map[string]any{"name": "Gekapert"})
	report.check("edge", "a member cannot rename the crew", r.status == 403, fmt.Sprintf("%d %s", r.status, r.code()))
	r = c.viewer.post("/api/v2/crew/leave", map[string]any{})
	report.check("edge", "the creator cannot leave while others are in it", r.status >= 400, fmt.Sprintf("%d %s", r.status, r.code()))

	r = kai.post("/api/v2/crew/leave", map[string]any{})
	st := kai.get("/api/v2/crew/stats")
	kai.events(ev{"kind": "death", "character": kai.main().Name})
	report.check("edge", "after leaving: no stats, own events still accepted", r.status == 200 && st.status == 409, fmt.Sprintf("leave %d, stats %d %s", r.status, st.status, st.code()))
	r = kai.post("/api/v2/crew/join", map[string]any{"code": c.code})
	report.check("edge", "rejoining with the code", r.status == 200, fmt.Sprintf("%d %s", r.status, r.code()))

	acc := c.accountOf(tim)
	r = c.viewer.post("/api/v2/crew/kick", map[string]any{"account": acc})
	report.check("edge", "the creator kicks a member", r.status == 200, fmt.Sprintf("%d %s", r.status, r.code()))
	r = tim.post("/api/v2/crew/join", map[string]any{"code": c.code})
	report.check("edge", "a kicked member does not come back with the old code", r.code() == "crew.code_invalid", fmt.Sprintf("%d %s", r.status, r.code()))
	c.code = str(c.viewer.get("/api/v2/crew/code").body["code"]) // a new one since then
	if codeFile != "" {
		os.WriteFile(codeFile, []byte(c.code+"\n"), 0o600)
	}
	r = tim.post("/api/v2/crew/join", map[string]any{"code": c.code})
	report.check("edge", "but with the new one", r.status == 200, fmt.Sprintf("%d %s", r.status, r.code()))

	var fillers []*Player
	crewNow, _ := c.viewer.get("/api/v2/crew").body["crew"].(map[string]any)
	room := num(crewNow["max_members"]) - len(anyList(crewNow["members"]))
	for i := 0; i < room; i++ { // fill up to the limit (20)
		f := login(fmt.Sprintf("Fueller%d", i+1))
		f.post("/api/v2/crew/join", map[string]any{"code": c.code})
		fillers = append(fillers, f)
	}
	extra := login("Nummer21")
	r = extra.post("/api/v2/crew/join", map[string]any{"code": c.code})
	report.check("edge", "member 21 is turned away (crew full)", r.code() == "crew.full", fmt.Sprintf("%d %s", r.status, r.code()))
	for _, f := range fillers {
		f.post("/api/v2/crew/leave", map[string]any{})
	}

	wrong := login("Rater")
	var last resp
	for i := 0; i < 12; i++ {
		last = wrong.post("/api/v2/crew/join", map[string]any{"code": "AAAA-BBBB-CCCC-DDDD"})
	}
	report.check("edge", "guessing codes is slowed down after 10 tries", last.status == 429, fmt.Sprintf("%d %s", last.status, last.code()))

	// Blocked crew (needs POECREW_OPERATORS=dev:<viewer>).
	crewID := str(c.viewer.get("/api/v2/crew").body["crew"].(map[string]any)["id"])
	since := c.lastFeedAt() // read before blocking: a blocked crew's feed answers 403
	r = c.viewer.post("/api/v2/op/crew/block", map[string]any{"id": crewID, "blocked": true})
	if r.status == 200 {
		feed := c.viewer.get("/api/v2/crew/feed")
		feedN := c.rawFeedLenAfterBlock(nina, since)
		c.viewer.post("/api/v2/op/crew/block", map[string]any{"id": crewID, "blocked": false})
		c.code = str(c.viewer.get("/api/v2/crew/code").body["code"]) // blocking renews the code
		report.check("edge", "a blocked crew: feed and stats closed", feed.status == 403 && feed.code() == "crew.blocked", fmt.Sprintf("%d %s", feed.status, feed.code()))
		report.check("edge", "a blocked crew collects no new events", feedN == 0, fmt.Sprintf("%d new feed entries while blocked", feedN))
	} else {
		report.note("edge", "blocked crew not tried: start the server with POECREW_OPERATORS=dev:<viewer>")
	}
}

// rawFeedLenAfterBlock sends a death while the crew is blocked and counts the new feed entries after unblocking.
func (c *Crew) rawFeedLenAfterBlock(p *Player, before int) int {
	time.Sleep(1100 * time.Millisecond) // a new second: entries before the block cannot share it
	p.events(ev{"kind": "death", "character": p.main().Name})
	c.viewer.post("/api/v2/op/crew/block", map[string]any{"id": str(c.viewer.get("/api/v2/crew").body["crew"].(map[string]any)["id"]), "blocked": false})
	n := 0
	for _, it := range c.feed() {
		if num(it["at"]) >= before && str(it["character"]) == p.main().Name {
			n++
		}
	}
	return n
}

// ── Checks on what the crew sees ──

func (c *Crew) feed() []map[string]any {
	r := c.viewer.get("/api/v2/crew/feed")
	var out []map[string]any
	if l, ok := r.body["feed"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func (c *Crew) feedLen() int { return len(c.feed()) }

func (c *Crew) lastFeedAt() int {
	f := c.feed()
	if len(f) == 0 {
		return 0
	}
	return num(f[len(f)-1]["at"]) + 1
}

// snap adds the kinds of cards in the feed now to c.seen: the feed keeps only its latest 200 entries.
func (c *Crew) snap() {
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	seen := c.seen
	for _, it := range c.feed() {
		seen["entry:"+str(it["kind"])] = true
		cards, _ := it["cards"].([]any)
		for _, x := range cards {
			cd, _ := x.(map[string]any)
			k := str(cd["kind"])
			seen[k] = true
			if m := str(cd["msg"]); m != "" {
				seen[k+":"+m] = true
			}
			if cd["first"] == true {
				seen["act:first"] = true
			}
			if cd["song"] != nil && str(cd["song"]) != "" {
				seen["song"] = true
			}
			if cd["tone"] == "gong" {
				seen["gong"] = true
			}
		}
	}
}

// checkFeedKinds: every kind of card the overlay knows came up at least once.
func (c *Crew) checkFeedKinds() {
	c.snap()
	seen := c.seen
	want := []string{"death", "streak", "level", "act", "act:first", "ascend", "overtake", "map", "crash", "crew", "song", "gong"}
	var miss []string
	for _, w := range want {
		if !seen[w] {
			miss = append(miss, w)
		}
	}
	var got []string
	for k := range seen {
		got = append(got, k)
	}
	sort.Strings(got)
	report.check("cover", "every kind of card came up", len(miss) == 0, "missing: "+strings.Join(miss, ", ")+" · seen: "+strings.Join(got, ", "))
}

// checkStats: every number of the stats page has data.
func (c *Crew) checkStats() {
	r := c.viewer.get("/api/v2/crew/stats")
	if r.status != 200 {
		report.check("stats", "stats readable", false, fmt.Sprintf("%d %s", r.status, r.code()))
		return
	}
	b := r.body
	chars, _ := b["characters"].([]any)
	players, _ := b["players"].([]any)
	have := map[string]bool{}
	for _, x := range chars {
		m, _ := x.(map[string]any)
		if num(m["level"]) > 0 {
			have["level"] = true
		}
		if num(m["deaths"]) > 0 {
			have["deaths"] = true
		}
		if num(m["played"]) > 0 {
			have["played"] = true
		}
		if l, _ := m["level_at"].([]any); len(l) > 0 {
			have["level_at"] = true
		}
		if d, _ := m["deaths_by"].(map[string]any); len(d) >= 4 {
			have["deaths_by (4+ parts)"] = true
		}
	}
	for _, x := range players {
		m, _ := x.(map[string]any)
		if num(m["rank"]) >= 1000 {
			have["rank endgame"] = true
		}
		if num(m["rank"]) > 0 && num(m["rank"]) < 1000 {
			have["rank campaign"] = true
		}
		mp, _ := m["maps"].(map[string]any)
		for _, k := range []string{"total", "clean", "clean_runs", "deaths", "fast_runs", "fast_secs", "best_tier"} {
			if num(mp[k]) > 0 {
				have["maps."+k] = true
			}
		}
		if u, _ := mp["uniques"].([]any); len(u) > 0 {
			have["maps.uniques"] = true
		}
	}
	cr, _ := b["crowns"].(map[string]any)
	for _, k := range []string{"king", "fast", "safe", "clean"} {
		if l, _ := cr[k].([]any); len(l) > 0 {
			have["crown "+k] = true
		}
	}
	if l, _ := b["map_best"].([]any); len(l) > 0 {
		have["map_best"] = true
	}
	want := []string{"level", "deaths", "played", "level_at", "deaths_by (4+ parts)", "rank campaign", "rank endgame",
		"maps.total", "maps.clean", "maps.clean_runs", "maps.deaths", "maps.fast_runs", "maps.fast_secs", "maps.best_tier",
		"maps.uniques", "crown king", "crown fast", "crown safe", "crown clean", "map_best"}
	for _, w := range want {
		report.check("stats", w, have[w], "")
	}
}

func (c *Crew) deathsOf(p *Player) int {
	for _, x := range anyList(c.viewer.get("/api/v2/crew/stats").body["characters"]) {
		if m, _ := x.(map[string]any); str(m["name"]) == p.main().Name {
			return num(m["deaths"])
		}
	}
	return -1
}

func (c *Crew) mapsOf(p *Player) int {
	for _, x := range anyList(c.viewer.get("/api/v2/crew/stats").body["players"]) {
		if m, _ := x.(map[string]any); str(m["name"]) == p.Name {
			mp, _ := m["maps"].(map[string]any)
			return num(mp["total"])
		}
	}
	return -1
}

func (c *Crew) accountOf(p *Player) string {
	crew, _ := c.viewer.get("/api/v2/crew").body["crew"].(map[string]any)
	for _, x := range anyList(crew["members"]) {
		if m, _ := x.(map[string]any); str(m["name"]) == p.Name {
			return str(m["id"])
		}
	}
	return ""
}

// ── HTTP ──

type ev map[string]any

type resp struct {
	status int
	body   map[string]any
	took   time.Duration
}

func (r resp) code() string { return str(r.body["error"]) }

func login(name string) *Player {
	r := (&Player{}).postAnon("/auth/dev", map[string]any{"name": name, "for": "app"})
	tok := str(r.body["token"])
	if r.status != 200 || tok == "" {
		log.Fatalf("dev login %s: %d %s", name, r.status, r.code())
	}
	return &Player{Name: name, token: tok, epoch: fmt.Sprintf("sim-%s-%d", name, time.Now().UnixNano())}
}

func get(p *Player, path string) (resp, error) {
	if p == nil {
		p = &Player{}
	}
	r := p.do("GET", path, nil, true, appVersion)
	if r.status == 0 {
		return r, fmt.Errorf("no answer")
	}
	return r, nil
}

func (p *Player) get(path string) resp { return p.do("GET", path, nil, true, appVersion) }

func (p *Player) post(path string, body any) resp {
	return p.do("POST", path, jsonb(body), true, appVersion)
}

func (p *Player) postAnon(path string, body any) resp {
	return (&Player{}).do("POST", path, jsonb(body), true, appVersion)
}

// events numbers and sends events like the app does.
func (p *Player) events(es ...ev) resp {
	p.mu.Lock()
	for _, e := range es {
		p.seq++
		e["seq"] = p.seq
	}
	p.mu.Unlock()
	return p.raw(map[string]any{"epoch": p.epoch, "events": es})
}

func (p *Player) raw(body any) resp {
	return p.do("POST", "/api/v2/app/events", jsonb(body), true, appVersion)
}

var phase = "setup"

var codeFile string

func (p *Player) do(method, path string, body []byte, header bool, ver string) resp {
	req, _ := http.NewRequest(method, base+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if header {
		req.Header.Set("X-PoeCrew", "1")
	}
	req.Header.Set("X-PoeCrew-App", ver)
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	t0 := time.Now()
	res, err := hc.Do(req)
	took := time.Since(t0)
	if err != nil {
		report.err(fmt.Sprintf("%s %s: %v", method, path, err))
		return resp{took: took}
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	out := map[string]any{}
	json.Unmarshal(b, &out)
	if res.StatusCode >= 500 {
		report.err(fmt.Sprintf("%s %s: %d", method, path, res.StatusCode))
	}
	return resp{status: res.StatusCode, body: out, took: took}
}

func writeAppSettings(path string, v *Player, gameLog string) {
	set := map[string]any{"server": base, "token": v.token, "onboarded": true, "overlay": true,
		"overlay_any_time": true, "watcher": true, "update_mode": "notify", "channel": "stable"}
	if gameLog != "" { // plays: reads this log; the app starts at its end, so lines appended later count
		delete(set, "watcher")
		set["log_path"] = gameLog
		os.MkdirAll(filepath.Dir(gameLog), 0o700)
		if _, err := os.Stat(gameLog); err != nil {
			os.WriteFile(gameLog, []byte(time.Now().Format("2006/01/02 15:04:05")+" ***** LOG FILE OPENING *****\n"), 0o600)
		}
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, jsonb(set), 0o600); err != nil {
		log.Fatal(err)
	}
	say("app settings for %s written to %s", v.Name, path)
}

// ── Report ──

type Report struct {
	mu     sync.Mutex
	rows   []row
	notes  []string
	errs   map[string]int
	errTxt []string
	phases []string
}

type row struct {
	phase, what, detail string
	ok                  bool
}

func (r *Report) check(phase, what string, ok bool, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, row{phase, what, detail, ok})
	mark := "ok  "
	if !ok {
		mark = "FAIL"
	}
	say("%s %s %s", mark, what, detail)
}

func (r *Report) note(phase, txt string) {
	r.mu.Lock()
	r.notes = append(r.notes, phase+": "+txt)
	r.mu.Unlock()
}

func (r *Report) err(txt string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errs == nil {
		r.errs = map[string]int{}
	}
	r.errs[phase]++
	if len(r.errTxt) < 20 {
		r.errTxt = append(r.errTxt, txt)
	}
}

func (r *Report) failed() int {
	n := 0
	for _, x := range r.rows {
		if !x.ok {
			n++
		}
	}
	return n
}

func (r *Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Crew simulation %s\n\nServer %s · %s\n\n", time.Now().Format("2006-01-02 15:04"), base, strings.Join(r.phases, " · "))
	fmt.Fprintf(&b, "%d checks, %d failed\n\n| Phase | Check | Result | Detail |\n|---|---|---|---|\n", len(r.rows), r.failed())
	for _, x := range r.rows {
		res := "ok"
		if !x.ok {
			res = "**FAIL**"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", x.phase, x.what, res, strings.ReplaceAll(x.detail, "|", "/"))
	}
	if len(r.notes) > 0 {
		b.WriteString("\nNotes:\n")
		for _, n := range r.notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	if len(r.errTxt) > 0 {
		b.WriteString("\nRequest errors:\n")
		for _, e := range r.errTxt {
			fmt.Fprintf(&b, "- %s\n", e)
		}
	}
	return b.String()
}

type latencies struct {
	mu  sync.Mutex
	d   []time.Duration
	bad int
}

func (l *latencies) add(d time.Duration, status int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.d = append(l.d, d)
	if status == 0 || status >= 400 {
		l.bad++
	}
}

func (l *latencies) String() string {
	if len(l.d) == 0 {
		return "no requests"
	}
	sort.Slice(l.d, func(i, j int) bool { return l.d[i] < l.d[j] })
	q := func(f float64) time.Duration { return l.d[int(f*float64(len(l.d)-1))].Round(time.Millisecond) }
	return fmt.Sprintf("p50 %s, p95 %s, max %s", q(.5), q(.95), q(1))
}

// ── Small helpers ──

func say(f string, a ...any) {
	fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
}

func jsonb(v any) []byte { b, _ := json.Marshal(v); return b }

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func num(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func anyList(v any) []any { l, _ := v.([]any); return l }

func clipStr(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
