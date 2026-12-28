package server

// Taking over a version 1 crew (TECHNIK-PLAN.md §11, decided 20.12.: the friends' crew moves to 2.0 on the same Pi).
//
//	poecrew-server import-v1 <copy of the 1.x data folder> [crew name] [creator's 1.x name]
//
// It runs on a COPY of the 1.x data, with the 2.0 server stopped, and adds one crew to the 2.0 data folder
// (POECREW_DATA). Version 1 had no Discord accounts, only a name with a key or PIN, so every 1.x player becomes an
// "unclaimed" account: on their first Discord login the friend takes it over with their old name and PIN (or a
// one-time code the import writes for the host to pass on). Characters, levels, deaths, play time and the level
// history carry over; deaths per act come from the 1.x death times and act splits. Everything else 1.x knew (maps,
// titles, together, crashes, …) is kept unchanged with the account, so later pages can use it and nothing is lost.

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/titles"
	"poecrew/triggers"
)

// V1Claim is what an unclaimed account needs to be taken over, and the 1.x data kept as it was.
type V1Claim struct {
	Name     string          `json:"name"`               // the fixed 1.x player name
	PinHash  string          `json:"pin_hash,omitempty"` // 1.x: sha256(salt + ":" + PIN), hex
	PinSalt  string          `json:"pin_salt,omitempty"`
	CodeHash string          `json:"code_hash,omitempty"` // sha256 of the one-time code from the import
	Role     string          `json:"role"`                // role in the crew, handed to the claiming account
	Fails    []int64         `json:"fails,omitempty"`     // wrong PIN/code tries (rate limit)
	Raw      json.RawMessage `json:"raw,omitempty"`       // the 1.x player(s) with their logs, unchanged but for the PINs
}

// v1State is the part of the 1.x state.json the import reads; the players are also kept raw.
type v1State struct {
	Players  map[string]json.RawMessage `json:"players"`
	DeathLog map[string][]v1Death       `json:"death_log"`
	LevelLog map[string][]v1Level       `json:"level_log"`
	MapRuns  map[string]json.RawMessage `json:"map_runs"`
	Together map[string]int64           `json:"together"`
}

type v1Player struct {
	Name      string           `json:"name"`
	Display   string           `json:"display"`
	Owner     string           `json:"owner"`
	Class     string           `json:"class"`
	Level     int              `json:"level"`
	Deaths    int              `json:"deaths"`
	PlaytimeS int64            `json:"playtime_s"`
	Build     string           `json:"build"`
	PinHash   string           `json:"pin_hash"`
	PinSalt   string           `json:"pin_salt"`
	LastSeen  int64            `json:"last_seen"`
	Splits    []v1Split        `json:"splits"`
	Title     string           `json:"title"`
	Chars     []string         `json:"characters"`
	ActRank   int              `json:"act_best_rank"` // same scale as 2.0 (package gameplay: Part)
	Ascended  []string         `json:"ascended"`
	TitleAt   map[string]int64 `json:"title_at"`       // title name → first reached (negative: at the latest then)
	AreaDeath map[string]int   `json:"deaths_by_area"` // area → deaths ("(…)" keys are not areas)
	Crashes   []v1Crash        `json:"crashes"`
	Counters  map[string]int64 `json:"counters"`
	FunHits   int64            `json:"fun_hits"`
	FunRolls  int64            `json:"fun_rolls"`
	MapBosses struct {
		Kills int64 `json:"kills"`
	} `json:"map_bosses"`
	PlHits   int               `json:"pl_hits"` // death streaks with an announcer playlist, and which
	PlGot    map[string]int    `json:"pl_got"`
	FunGot   map[string]int    `json:"fun_got"`   // sorts of fun sounds ("up:<file>" for an upload)
	BossHelp map[string]v1Boss `json:"boss_help"` // per act ("Akt 1")
	raw      json.RawMessage
}

// v1Boss is how the boss of an act went: who helped, whom the player helped (names), when (0: only helped).
type v1Boss struct {
	Help []string `json:"help"`
	Gave []string `json:"gave"`
	TS   int64    `json:"ts"`
}

// v1Crash is one crash as 1.x kept it (reason in German: "Desync", "Grafik", …).
type v1Crash struct {
	T int64  `json:"t"`
	R string `json:"r"`
	A string `json:"a"` // area
}

// v1Run is one endgame map run as 1.x kept it (re-entries already joined into one run).
type v1Run struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Lvl    int    `json:"lvl"`
	Secs   int64  `json:"s"`
	Deaths int    `json:"d"`
	TS     int64  `json:"ts"`
	Lost   bool   `json:"x"`
}

type v1Split struct {
	Stage    string `json:"stage"`
	TS       int64  `json:"ts"`
	Playtime int64  `json:"playtime_s"` // the player's play time then
}

type v1Death struct {
	T int64  `json:"t"`
	A string `json:"a"`
}

type v1Level struct {
	T int64 `json:"t"`
	L int   `json:"l"`
}

// V1Result tells the host what was imported and the one-time codes to pass on privately.
type V1Result struct {
	CrewID  string
	Players []string
	Codes   map[string]string // 1.x name → one-time code (only for the host)
}

// ImportV1 reads the 1.x state.json in src and adds its crew to st. creator is the 1.x name whose claim gets the
// creator role (empty: the first player by name).
func ImportV1(src string, st *State, crewName, creator string, now time.Time) (V1Result, error) {
	var res V1Result
	b, err := os.ReadFile(filepath.Join(src, "state.json"))
	if err != nil {
		return res, err
	}
	var v1 v1State
	if err := json.Unmarshal(b, &v1); err != nil {
		return res, fmt.Errorf("1.x state.json: %w", err)
	}
	if len(v1.Players) == 0 {
		return res, errors.New("1.x state.json has no players")
	}
	for _, a := range st.Accounts {
		if a.V1 != nil {
			return res, errors.New("a 1.x crew was imported already")
		}
	}
	players := map[string]*v1Player{}
	for key, raw := range v1.Players {
		p := &v1Player{raw: raw}
		if err := json.Unmarshal(raw, p); err != nil {
			return res, fmt.Errorf("1.x player %q: %w", key, err)
		}
		if p.Name == "" {
			p.Name = key
		}
		players[strings.ToLower(p.Name)] = p
	}
	// People are the players without an owner; a second character (Owner set) belongs to its owner's account.
	var people []string
	alts := map[string][]*v1Player{}
	for k, p := range players {
		if o := strings.ToLower(p.Owner); o != "" && players[o] != nil && o != k {
			alts[o] = append(alts[o], p)
			continue
		}
		people = append(people, k)
	}
	sort.Strings(people)
	if creator == "" {
		creator = people[0]
	}
	if players[strings.ToLower(creator)] == nil {
		return res, fmt.Errorf("creator %q is not a 1.x player", creator)
	}
	if name, ok := cleanName(crewName, 40); ok {
		crewName = name
	} else {
		crewName = "Crew"
	}
	runs, mapNames := v1Runs(v1.MapRuns)
	mapLists := len(subDirs(filepath.Join(src, "sounds", "mapserie"))) > 0
	ids := map[string]string{} // 1.x name → account
	ts := now.Unix()
	cr := &Crew{ID: newID(), Name: crewName, Members: map[string]*Member{}, JoinCode: newCode(16), Created: ts, LastActive: ts, LastPlayed: ts}
	res.CrewID, res.Codes = cr.ID, map[string]string{}
	for _, k := range people {
		p := players[k]
		role := RoleMember
		if k == strings.ToLower(creator) {
			role = RoleCreator
		}
		raw, _ := json.Marshal(map[string]any{
			"player": p.raw, "alts": rawOf(alts[k]), "death_log": v1.DeathLog[k], "level_log": v1.LevelLog[k],
			"map_runs": v1.MapRuns[k], "together": togetherOf(v1.Together, k),
		})
		raw = withoutPins(raw)
		code := newCode(12)
		name := p.Display
		if name == "" {
			name = p.Name
		}
		if n, ok := cleanName(name, 32); ok {
			name = n
		} else {
			name = "Player"
		}
		acc := &Account{ID: newID(), DiscordID: "v1:" + k, Name: name, CrewID: cr.ID, Created: ts, LastSeen: ts,
			V1: &V1Claim{Name: p.Name, PinHash: p.PinHash, PinSalt: p.PinSalt, CodeHash: hashCode(code), Role: role, Raw: raw}}
		ids[k] = acc.ID
		way := v1WayOf(p, v1.LevelLog[k], runs[k], mapNames)
		acc.Characters = append(acc.Characters, v1Character(p, way, v1.DeathLog[k], v1.LevelLog[k], true))
		acc.ActBest = way.best
		v1Numbers(&acc.Player, p, v1.DeathLog[k])
		v1History(&cr.Crew.History, &acc.Player, acc.ID, p, way, v1.DeathLog[k])
		timed := v1Campaign(&cr.Crew.History, acc.ID, p, way)
		for _, a := range alts[k] {
			ak := strings.ToLower(a.Name)
			ids[ak] = acc.ID
			way := v1WayOf(a, v1.LevelLog[ak], runs[ak], mapNames)
			acc.ActBest = max(acc.ActBest, way.best)
			v1Numbers(&acc.Player, a, v1.DeathLog[ak])
			v1History(&cr.Crew.History, &acc.Player, acc.ID, a, way, v1.DeathLog[ak])
			if !timed { // one campaign per player: a second character's play time is its own, not the player's
				timed = v1Campaign(&cr.Crew.History, acc.ID, a, way)
			}
			ch := v1Character(a, way, v1.DeathLog[ak], v1.LevelLog[ak], false)
			if acc.character(ch.Name) != nil { // two 1.x entries saw the same game character: keep both apart
				ch.Name = a.Name
				if n, ok := cleanName(a.Name, 32); ok {
					ch.Name = n
				}
			}
			acc.Characters = append(acc.Characters, ch)
		}
		for _, c := range p.Ascended {
			if c = clip(c, 32); c != "" && len(acc.Ascended) < 20 {
				acc.Ascended = append(acc.Ascended, c)
			}
		}
		st.Accounts[acc.ID] = acc
		cr.Members[acc.ID] = &Member{Role: role, Joined: ts}
		res.Players = append(res.Players, p.Name)
		res.Codes[p.Name] = code
	}
	for k, p := range players {
		v1Together(st.Accounts[ids[k]], p, ids, togetherOf(v1.Together, k))
		if mapLists {
			st.Accounts[ids[k]].MapLists += v1MapLists(p.Name, runs[k])
		}
	}
	h := &cr.Crew.History
	sort.SliceStable(h.Deaths, func(i, j int) bool { return h.Deaths[i].At < h.Deaths[j].At })
	sort.SliceStable(h.Acts, func(i, j int) bool { return h.Acts[i].At < h.Acts[j].At })
	st.Crews[cr.ID] = cr
	noted := map[string]map[string]int64{}
	for id := range cr.Members {
		noted[id] = maps.Clone(st.Accounts[id].Titles)
	}
	g := replayV1Maps(st, cr, runs, players, v1.LevelLog)
	for _, m := range g.Members {
		// Titles the 1.x numbers reach that 1.x had not noted: "at the latest now", not the time of the run that
		// happened to be replayed when the (already complete) death or level numbers reached them.
		for id := range m.P.Titles {
			if _, ok := noted[m.ID][id]; !ok {
				m.P.Titles[id] = -ts
			}
		}
		m.Award(-ts)
	}
	return res, nil
}

// v1Way is a 1.x entry's way through the game, as far as 1.x noted it.
type v1Way struct {
	marks   []v1Mark        // the campaign's places in the order they were reached (without the endgame)
	endAt   int64           // when the endgame was reached (0: not yet)
	endPlay int64           // the play time then (0: not noted)
	best    int             // the furthest place (package gameplay: rank)
	maps    map[string]bool // the names of maps: 1.x kept area names, not ids
}

type v1Mark struct {
	at, play int64
	rank     int
	part     string // package crewstate: GamePart
}

// v1WayOf reads it from the splits. The endgame counts from its split, or, when 1.x noted none (a character that
// was in the endgame already), from the first map run; never while the character was too low for it and only in
// somebody else's map (crewstate.EndgameLevel).
func v1WayOf(v *v1Player, levels []v1Level, runs []v1Run, mapNames map[string]bool) v1Way {
	w := v1Way{maps: mapNames}
	carried := func(t int64) bool {
		l := v1LevelAt(v, levels, t)
		return l > 0 && l < crewstate.EndgameLevel
	}
	splits := slices.Clone(v.Splits)
	sort.SliceStable(splits, func(i, j int) bool { return splits[i].TS < splits[j].TS })
	for _, s := range splits {
		switch r := v1Rank(s.Stage); {
		case r == 0 || s.TS <= 0:
		case r < 1000:
			w.marks = append(w.marks, v1Mark{at: s.TS, play: max(s.Playtime, 0), rank: r, part: v1Part(s.Stage)})
			w.best = max(w.best, r)
		case w.endAt == 0 && !carried(s.TS):
			w.endAt, w.endPlay = s.TS, max(s.Playtime, 0)
		}
	}
	for _, r := range runs {
		if w.endAt == 0 && r.TS > 0 && !carried(r.TS) {
			w.endAt = r.TS
		}
	}
	switch {
	case w.endAt > 0:
		w.best = 1000
	case v.ActRank < 1000:
		w.best = max(w.best, v.ActRank)
	case v.Level == 0 || v.Level >= crewstate.EndgameLevel: // 1.x says endgame and nothing speaks against it
		w.best = 1000
	}
	return w
}

// v1LevelAt is the entry's level at time t, 0 if unknown: one below the level 1.x noted next. The last one before
// may be old, 1.x was not always running. After the last note it is the entry's level.
func v1LevelAt(v *v1Player, levels []v1Level, t int64) int {
	level, at := v.Level, int64(0)
	for _, l := range levels {
		if l.T > t && l.L > 1 && (at == 0 || l.T < at) {
			level, at = l.L-1, l.T
		}
	}
	return level
}

// part is the part of the game an area belonged to at time t ("a1", …, "maps", "other").
func (w v1Way) part(t int64, area string) string {
	if w.endAt > 0 && t >= w.endAt || w.maps[area] {
		return "maps"
	}
	part := "other"
	if len(w.marks) > 0 && w.marks[0].rank == 2 { // 1.x noted the second act first: before it was the first
		part = "a1"
	}
	for _, m := range w.marks {
		if t >= m.at && m.part != "" {
			part = m.part
		}
	}
	return part
}

// phase is part for the pages: "campaign" or "endgame".
func (w v1Way) phase(t int64, area string) string {
	if w.part(t, area) == "maps" {
		return "endgame"
	}
	return "campaign"
}

// v1Campaign adds the entry's campaign to the crew's history: the places with the play time when they were
// reached. It tells whether there was one.
func v1Campaign(h *crewstate.History, acc string, v *v1Player, w v1Way) bool {
	best := 0
	for _, m := range w.marks {
		if m.rank > best { // only what was further than before, as crewstate notes it
			best = m.rank
			h.Acts = append(h.Acts, crewstate.ActRec{At: m.at, Acc: acc, Rank: m.rank, Play: m.play})
		}
	}
	if best > 0 && w.endAt > 0 {
		h.Acts = append(h.Acts, crewstate.ActRec{At: w.endAt, Acc: acc, Rank: 1000, Play: w.endPlay})
	}
	return best > 0
}

// v1History adds a 1.x entry's deaths (death_log: time, area) to the crew's history, and its counters, crashes per
// part and play time to the player.
func v1History(h *crewstate.History, p *crewstate.Player, acc string, v *v1Player, w v1Way, deaths []v1Death) {
	for _, d := range deaths {
		if d.T > 0 {
			h.Deaths = append(h.Deaths, crewstate.DeathRec{At: d.T, Acc: acc, Part: w.phase(d.T, d.A), Act: w.part(d.T, d.A), Area: clip(d.A, 60)})
		}
	}
	for _, c := range v.Crashes {
		if p.CrashParts == nil {
			p.CrashParts = map[string]int{}
		}
		p.CrashParts[w.phase(c.T, c.A)]++
	}
	add := map[string]int64{}
	for k, n := range v.Counters {
		add[k] = n
	}
	add["play_s"] = max(0, v.PlaytimeS-v.Counters["afk_s"])
	add["fun_hits"], add["fun_rolls"] = v.FunHits, v.FunRolls
	for k, n := range add {
		if n <= 0 {
			continue
		}
		if p.Counters == nil {
			p.Counters = map[string]int64{}
		}
		if k == "afk_max_s" {
			p.Counters[k] = max(p.Counters[k], n)
		} else {
			p.Counters[k] += n
		}
	}
	if v.MapBosses.Kills > 0 {
		if p.Counters == nil {
			p.Counters = map[string]int64{}
		}
		p.Counters["map_bosses"] += v.MapBosses.Kills
	}
}

// v1Rank is the place of a 1.x split stage ("Akt 2", "Zwischenspiel 1", "Endgame") on 2.0's scale (package gameplay).
func v1Rank(stage string) int {
	s := strings.ToLower(strings.TrimSpace(stage))
	n := 0
	switch {
	case strings.HasPrefix(s, "endgame") || strings.HasPrefix(s, "maps") || strings.HasPrefix(s, "atlas"):
		return 1000
	case strings.HasPrefix(s, "zwischenspiel") || strings.HasPrefix(s, "interlude"):
		fmt.Sscanf(strings.TrimLeft(s, "zwischenspielinterlude "), "%d", &n)
		return 100 + max(n, 1)
	case strings.HasPrefix(s, "akt") || strings.HasPrefix(s, "act"):
		fmt.Sscanf(strings.TrimLeft(s, "aktc "), "%d", &n)
		if strings.Contains(s, "grausam") || strings.Contains(s, "cruel") {
			return 200 + n
		}
		return n
	}
	return 0
}

// v1Numbers adds a 1.x entry's numbers the titles count (package titles) to a player: the titles 1.x noted, the
// longest death streak (from the death times), deaths per area and the crashes.
func v1Numbers(p *crewstate.Player, v *v1Player, deaths []v1Death) {
	for name, at := range v.TitleAt {
		for _, t := range titles.ByV1(name) {
			old, ok := p.Titles[t.ID]
			if ok && !(at > 0 && (old < 0 || at < old)) {
				continue // a known time wins over "at the latest", the earlier over the later
			}
			if p.Titles == nil {
				p.Titles = map[string]int64{}
			}
			p.Titles[t.ID] = at
		}
	}
	ts := make([]int64, 0, len(deaths))
	for _, d := range deaths {
		ts = append(ts, d.T)
	}
	slices.Sort(ts)
	n := 0
	for i, t := range ts {
		if i > 0 && t-ts[i-1] <= triggers.StreakWindow {
			n++
		} else {
			n = 1
		}
		p.StreakBest = max(p.StreakBest, n)
	}
	for area, c := range v.AreaDeath {
		if area == "" || strings.HasPrefix(area, "(") || c <= 0 || len(p.AreaDeaths) >= 400 {
			continue
		}
		if p.AreaDeaths == nil {
			p.AreaDeaths = map[string]int{}
		}
		p.AreaDeaths[clip(area, 60)] += c
	}
	reasons := map[string]string{"desync": "desync", "grafik": "graphics", "speicher": "memory", "hänger": "hang", "datei fehlt": "file", "fehler": "error"}
	var times []int64
	for _, c := range v.Crashes {
		p.Crashes++
		if r := reasons[strings.ToLower(c.R)]; r != "" {
			if p.CrashReasons == nil {
				p.CrashReasons = map[string]int{}
			}
			p.CrashReasons[r]++
		}
		times = append(times, c.T)
	}
	slices.Sort(times)
	for i := range times {
		n := 0
		for j := i; j < len(times) && times[j]-times[i] <= 3600; j++ {
			n++
		}
		p.CrashHourMax = max(p.CrashHourMax, n)
	}
}

// replayV1Maps runs the 1.x map runs of all players through the 2.0 rules (package crewstate), in time order and
// without cards: the endgame numbers, the crew's best times and crowns, the milestones the crew had. One system
// counts them, so they match what 2.0 counts from then on.
func replayV1Maps(st *State, cr *Crew, all map[string][]v1Run, players map[string]*v1Player, levels map[string][]v1Level) *crewstate.Game {
	accOf := map[string]string{} // 1.x key → account ID (a second character's runs count for its owner)
	for id := range cr.Members {
		if a := st.Accounts[id]; a != nil && a.V1 != nil {
			accOf[strings.ToLower(a.V1.Name)] = id
		}
	}
	type run struct {
		acc   string
		r     v1Run
		level int
	}
	var runs []run
	for k, rs := range all {
		owner := k
		if p := players[k]; p != nil && p.Owner != "" {
			owner = strings.ToLower(p.Owner)
		}
		id := accOf[owner]
		if id == "" {
			continue
		}
		for _, r := range rs {
			level := 0
			if p := players[k]; p != nil {
				level = v1LevelAt(p, levels[k], r.TS)
			}
			runs = append(runs, run{id, r, level})
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].r.TS < runs[j].r.TS })
	g := (&Server{st: st}).game(cr, nil)
	for _, x := range runs {
		m := g.Member(x.acc)
		if m == nil {
			continue
		}
		e := crewstate.Event{Kind: "map", AreaID: clip(x.r.ID, 60), Area: clip(x.r.Name, 60), AreaLevel: x.r.Lvl,
			Value: x.r.Secs, Deaths: x.r.Deaths, Lost: x.r.Lost, CharLevel: x.level}
		g.Apply(m, e, x.r.TS, false, nil) // no cards, no feed: history only
	}
	return g
}

// v1Runs reads the map runs per 1.x key (lower case), each in time order, and the names of the maps.
func v1Runs(raw map[string]json.RawMessage) (map[string][]v1Run, map[string]bool) {
	out, names := map[string][]v1Run{}, map[string]bool{}
	for k, b := range raw {
		var rs []v1Run
		if json.Unmarshal(b, &rs) != nil {
			continue
		}
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].TS < rs[j].TS })
		out[strings.ToLower(k)] = rs
		for _, r := range rs {
			if r.Name != "" {
				names[r.Name] = true
			}
		}
	}
	return out, names
}

// withoutPins takes the PINs out of what is kept of a 1.x player: they are only good for the one time in V1Claim, which
// forgets them then.
func withoutPins(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"pin_`)) {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return raw
	}
	var clean func(any)
	clean = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			delete(v, "pin_hash")
			delete(v, "pin_salt")
			for _, x := range v {
				clean(x)
			}
		case []any:
			for _, x := range v {
				clean(x)
			}
		}
	}
	clean(v)
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

func rawOf(ps []*v1Player) []json.RawMessage {
	out := []json.RawMessage{}
	for _, p := range ps {
		out = append(out, p.raw)
	}
	return out
}

// togetherOf picks the "played together" seconds of one player ("a|b" keys, lower case).
func togetherOf(all map[string]int64, k string) map[string]int64 {
	out := map[string]int64{}
	for pair, secs := range all {
		a, b, _ := strings.Cut(pair, "|")
		switch k {
		case a:
			out[b] = secs
		case b:
			out[a] = secs
		}
	}
	return out
}

// v1Together adds what 1.x counted for the titles about playlists, fun sounds and playing together. ids are the accounts
// of the 1.x names; a name without one stays as it is.
func v1Together(acc *Account, p *v1Player, ids map[string]string, together map[string]int64) {
	id := func(name string) string {
		if to := ids[strings.ToLower(name)]; to != "" {
			return to
		}
		return clip(name, 40)
	}
	acc.StreakLists += p.PlHits
	for l := range p.PlGot {
		acc.ListsGot = append(acc.ListsGot, "streak:"+l)
	}
	for s := range p.FunGot {
		acc.FunGot = append(acc.FunGot, triggers.FunSort(strings.TrimPrefix(s, "up:")))
	}
	for _, l := range []*[]string{&acc.ListsGot, &acc.FunGot} { // in order: maps have none
		slices.Sort(*l)
		*l = slices.Compact(*l)
	}
	for name, secs := range together {
		if o := id(name); o != acc.ID && secs > 0 {
			if acc.Together == nil {
				acc.Together = map[string]int64{}
			}
			acc.Together[o] += secs
		}
	}
	last := 0
	for act := range p.BossHelp {
		if n := v1Rank(act); n < 100 && p.BossHelp[act].TS > 0 {
			last = max(last, n)
		}
	}
	for act, b := range p.BossHelp {
		acc.Helped += len(b.Gave)
		n := v1Rank(act)
		if _, ok := acc.Bosses[n]; ok || n < 1 || n >= 100 || b.TS <= 0 {
			continue
		}
		boss := crewstate.Boss{To: b.TS, Last: n == last && v1Rank("Endgame") <= p.ActRank, Crew: true, Known: true}
		for _, h := range b.Help {
			boss.Help = append(boss.Help, id(h))
		}
		if acc.Bosses == nil {
			acc.Bosses = map[int]crewstate.Boss{}
		}
		acc.Bosses[n] = boss
	}
}

// v1MapLists counts the clean map streaks 1.x played a playlist for. It kept no number: its page worked it out from the
// player's name and the time of the streak's first run (12 %), as here.
func v1MapLists(name string, runs []v1Run) int {
	n, clean, first := 0, 0, int64(0)
	for _, r := range runs {
		if r.Deaths > 0 {
			clean = 0
			continue
		}
		if clean == 0 {
			first = r.TS
		}
		if clean++; clean == 5 {
			h := fnv.New32a()
			fmt.Fprintf(h, "%s|%d|mp", name, first)
			if float64(h.Sum32())/(1<<32)*100 < 12 {
				n++
			}
		}
	}
	return n
}

// v1Character turns a 1.x player entry into a character: level history as LevelAt, deaths per act from the death
// times and areas on its way (v1Way). It is named like the character in
// the game (1.x "characters", the newest one), so the game log and the app's list find it again; the 1.x player
// name only if 1.x saw none.
func v1Character(p *v1Player, w v1Way, deaths []v1Death, levels []v1Level, main bool) *Character {
	ch := &Character{ID: newID(), Name: p.Name, Class: clip(p.Class, 32), Main: main, Level: p.Level, Deaths: p.Deaths, Played: p.PlaytimeS}
	if n, ok := cleanName(p.Name, 32); ok {
		ch.Name = n
	}
	for i := len(p.Chars) - 1; i >= 0; i-- {
		if n, ok := cleanName(p.Chars[i], 32); ok {
			ch.Name = n
			break
		}
	}
	if u := strings.TrimSpace(p.Build); strings.HasPrefix(u, "https://") && len(u) <= 300 && !strings.ContainsAny(u, " <>\"") {
		ch.BuildURL = u
	}
	for _, l := range levels {
		if l.L >= 1 && l.L <= 100 && l.T > 0 {
			ch.Reached(l.L, l.T)
		}
	}
	for _, d := range deaths {
		if ch.DeathsBy == nil {
			ch.DeathsBy = map[string]int{}
		}
		ch.DeathsBy[w.part(d.T, d.A)]++
	}
	return ch
}

// v1Part maps a 1.x split stage ("act1" … "act4", "interlude1", "maps", …) to a 2.0 game part (stats.go).
func v1Part(stage string) string {
	s := strings.ToLower(strings.TrimSpace(stage))
	num := func(prefix string) int {
		var n int
		fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(s, prefix)), "%d", &n)
		return n
	}
	switch {
	case strings.HasPrefix(s, "act") || strings.HasPrefix(s, "akt"):
		if n := num(s[:3]); n > 0 {
			return fmt.Sprintf("a%d", n)
		}
	case strings.HasPrefix(s, "interlude") || strings.HasPrefix(s, "zwischenspiel"):
		n := num("interlude")
		if strings.HasPrefix(s, "zwischenspiel") {
			n = num("zwischenspiel")
		}
		return fmt.Sprintf("c%d", max(n, 1))
	case strings.Contains(s, "map") || strings.Contains(s, "endgame"):
		return "maps"
	}
	return ""
}

func hashCode(code string) string {
	h := sha256.Sum256([]byte(normCode(code)))
	return hex.EncodeToString(h[:])
}

// v1PinOK checks a 1.x PIN the way version 1 stored it.
func v1PinOK(c *V1Claim, pin string) bool {
	if c.PinHash == "" || pin == "" {
		return false
	}
	h := sha256.Sum256([]byte(c.PinSalt + ":" + pin))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(c.PinHash)) == 1
}

// handleClaimV1 lets a logged-in Discord account take over its 1.x player: with the old name and PIN, or the
// one-time code from the import. The claiming account must not be in another crew. It gets the crew membership
// with its role, the characters and the kept 1.x data; the unclaimed account goes.
func (s *Server) handleClaimV1(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Name string `json:"name"`
		Pin  string `json:"pin"`
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if c.acc.V1 != nil {
		return fail(http.StatusConflict, "v1.claimed")
	}
	if s.rl.used("v1fail|"+c.acc.ID, time.Hour) >= 10 {
		return errTooMany
	}
	var old *Account
	for _, a := range s.st.Accounts {
		if !a.unclaimed() {
			continue
		}
		if in.Code != "" && subtle.ConstantTimeCompare([]byte(hashCode(in.Code)), []byte(a.V1.CodeHash)) == 1 {
			old = a
			break
		}
		if in.Code == "" && strings.EqualFold(a.V1.Name, strings.TrimSpace(in.Name)) {
			old = a
			break
		}
	}
	now := s.now().Unix()
	if old != nil && in.Code == "" {
		recent := 0
		for _, t := range old.V1.Fails {
			if now-t < 3600 {
				recent++
			}
		}
		// Per old player too, so guessing a PIN from many accounts does not work either, nor with patience: after twenty
		// wrong ones only the code counts.
		if recent >= 5 || len(old.V1.Fails) >= 20 {
			return errTooMany
		}
		if !v1PinOK(old.V1, in.Pin) {
			old.V1.Fails = append(old.V1.Fails, now)
			old = nil
		}
	}
	if old == nil {
		s.rl.allow("v1fail|"+c.acc.ID, 1<<30, time.Hour)
		return fail(http.StatusForbidden, "v1.wrong")
	}
	cr := s.st.Crews[old.CrewID]
	if cr == nil {
		return fail(http.StatusNotFound, "v1.wrong")
	}
	if c.acc.CrewID != "" && c.acc.CrewID != cr.ID && s.st.crewOf(c.acc) != nil {
		return fail(http.StatusConflict, "crew.already")
	}
	// Take over: membership with its role, characters (own ones of the same name win), the kept 1.x data.
	// Who joined with the code first and takes over later keeps the role: else the crew could lose its creator.
	m := &Member{Role: RoleMember, Joined: now}
	for _, was := range []*Member{cr.Members[old.ID], cr.Members[c.acc.ID]} {
		if was != nil {
			m.Joined = min(m.Joined, was.Joined)
			if was.Role == RoleCreator {
				m.Role = RoleCreator
			}
		}
	}
	delete(cr.Members, old.ID)
	cr.Members[c.acc.ID] = m
	c.acc.CrewID, c.acc.CrewOut = cr.ID, nil
	if c.acc.Avatar == "" { // the 1.x picture, unless the account has its own already
		c.acc.Avatar = old.Avatar
	}
	for _, m := range s.st.Media { // the crew's files the import put in the old player's name
		if m.UploadedBy == old.ID {
			m.UploadedBy = c.acc.ID
		}
	}
	for _, ch := range old.Characters {
		if own := c.acc.character(ch.Name); own != nil {
			mergeV1Char(own, ch) // the app listed it already (assistant before taking over): keep both histories
		} else if len(c.acc.Characters) < s.lim.MaxCharacters {
			c.acc.Characters = append(c.acc.Characters, ch)
		}
	}
	for _, ch := range old.Characters { // version 1 counted until the import, without marks
		c.acc.linesOf(ch.Name).unmarked(1, old.Created)
	}
	mainSet := false
	for _, ch := range c.acc.Characters {
		if ch.Main {
			if mainSet {
				ch.Main = false
			}
			mainSet = true
		}
	}
	mergeV1Player(&c.acc.Player, &old.Player)
	for area, by := range cr.MapBestBy { // the crew's best times the 1.x player holds
		if by == old.ID {
			cr.MapBestBy[area] = c.acc.ID
		}
	}
	cr.History.Rename(old.ID, c.acc.ID) // deaths, runs, campaign, crowns, milestones
	for id := range cr.Members {
		if a := s.st.Accounts[id]; a != nil {
			a.Player.Rename(old.ID, c.acc.ID) // who played with them, and with whose help
		}
	}
	delete(c.acc.Together, c.acc.ID)
	claim := *old.V1
	claim.PinHash, claim.PinSalt, claim.CodeHash, claim.Fails = "", "", "", nil // used up
	c.acc.V1 = &claim
	for i := range cr.Feed {
		if cr.Feed[i].Account == old.ID {
			cr.Feed[i].Account = c.acc.ID
		}
	}
	delete(s.st.Accounts, old.ID)
	s.dropAvatarFile(old.Avatar) // unless the claiming account took it
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "crew": cr.Name, "role": m.Role})
	return nil
}

// mergeV1Char adds a 1.x character's numbers to the account's character of the same name: 1.x ended where 2.0
// began, so deaths and deaths per part add up, the level is the higher one, and each level keeps the time it was
// first reached. The game's own numbers (/deaths, /played) have 1.x's in them already.
func mergeV1Char(own, old *Character) {
	own.Level = max(own.Level, old.Level)
	if own.DeathsWhole {
		own.Deaths = max(own.Deaths, old.Deaths)
	} else {
		own.Deaths += old.Deaths
	}
	if own.Played == 0 {
		own.Played = old.Played
	}
	if own.Class == "" {
		own.Class = old.Class
	}
	if own.BuildURL == "" {
		own.BuildURL = old.BuildURL
	}
	for part, n := range old.DeathsBy {
		if own.DeathsBy == nil {
			own.DeathsBy = map[string]int{}
		}
		own.DeathsBy[part] += n
	}
	for i, at := range old.LevelAt {
		if at == 0 {
			continue
		}
		if i >= len(own.LevelAt) {
			own.LevelAt = append(own.LevelAt, make([]int64, i+1-len(own.LevelAt))...)
		}
		if own.LevelAt[i] == 0 || at < own.LevelAt[i] {
			own.LevelAt[i] = at
		}
	}
}

// mergeV1Player adds the 1.x campaign and endgame numbers to the claiming account's own: the furthest place, the
// map runs (the current clean streak is the account's own), the best tier, unique maps and ascendancies.
func mergeV1Player(own, old *crewstate.Player) {
	own.ActBest = max(own.ActBest, old.ActBest)
	for id, at := range old.Titles {
		if was, ok := own.Titles[id]; ok && !(at > 0 && (was < 0 || at < was)) {
			continue
		}
		if own.Titles == nil {
			own.Titles = map[string]int64{}
		}
		own.Titles[id] = at
	}
	own.StreakBest = max(own.StreakBest, old.StreakBest)
	for a, n := range old.AreaDeaths {
		if own.AreaDeaths == nil {
			own.AreaDeaths = map[string]int{}
		}
		own.AreaDeaths[a] += n
	}
	own.Crashes += old.Crashes
	for r, n := range old.CrashReasons {
		if own.CrashReasons == nil {
			own.CrashReasons = map[string]int{}
		}
		own.CrashReasons[r] += n
	}
	own.CrashHourMax = max(own.CrashHourMax, old.CrashHourMax)
	own.StreakLists += old.StreakLists
	own.MapLists += old.MapLists
	own.AllLists = own.AllLists || old.AllLists
	own.Helped += old.Helped
	own.Seen = max(own.Seen, old.Seen)
	for _, l := range []struct{ own, old *[]string }{{&own.ListsGot, &old.ListsGot}, {&own.FunGot, &old.FunGot}} {
		*l.own = append(*l.own, *l.old...)
		slices.Sort(*l.own)
		*l.own = slices.Compact(*l.own)
	}
	for id, secs := range old.Together {
		if own.Together == nil {
			own.Together = map[string]int64{}
		}
		own.Together[id] += secs
	}
	for act, b := range old.Bosses { // 1.x saw them first
		if own.Bosses == nil {
			own.Bosses = map[int]crewstate.Boss{}
		}
		own.Bosses[act] = b
	}
	for k, n := range old.CrashParts {
		if own.CrashParts == nil {
			own.CrashParts = map[string]int{}
		}
		own.CrashParts[k] += n
	}
	for k, n := range old.Counters {
		if own.Counters == nil {
			own.Counters = map[string]int64{}
		}
		if k == "afk_max_s" {
			own.Counters[k] = max(own.Counters[k], n)
		} else {
			own.Counters[k] += n
		}
	}
	own.LastRun = nil // its numbers "without it" do not know 1.x's
	m, o := &own.Maps, &old.Maps
	m.CleanBest = max(m.CleanBest, o.CleanBest)
	m.DeathBest = max(m.DeathBest, o.DeathBest)
	m.Lost += o.Lost
	m.LostBest = max(m.LostBest, o.LostBest)
	if o.Fastest > 0 && (m.Fastest == 0 || o.Fastest < m.Fastest) {
		m.Fastest = o.Fastest
	}
	m.Slowest = max(m.Slowest, o.Slowest)
	m.AheadBest = max(m.AheadBest, o.AheadBest)
	if m.Total == 0 {
		m.Clean = o.Clean
	}
	m.Total += o.Total
	m.CleanRuns += o.CleanRuns
	m.Deaths += o.Deaths
	m.FastRuns += o.FastRuns
	m.FastSecs += o.FastSecs
	m.BestTier = max(m.BestTier, o.BestTier)
	for _, u := range o.Uniques {
		if !slices.Contains(m.Uniques, u) {
			m.Uniques = append(m.Uniques, u)
		}
	}
	for _, c := range old.Ascended {
		if !slices.Contains(own.Ascended, c) {
			own.Ascended = append(own.Ascended, c)
		}
	}
}

// v1Unclaimed tells whether imported 1.x players are still waiting to be taken over.
func (s *Server) v1Unclaimed() bool {
	for _, a := range s.st.Accounts {
		if a.unclaimed() {
			return true
		}
	}
	return false
}

// importV1Main runs "poecrew-server import-v1 [-with-builtin-sounds <1.x web/sounds>] <src> [crew name] [creator]".
// The built-in 1.x sounds are never taken unless asked for (they are not part of 2.0).
func importV1Main(args []string) error {
	builtin := ""
	if len(args) >= 2 && args[0] == "-with-builtin-sounds" {
		builtin, args = args[1], args[2:]
	}
	if len(args) < 1 {
		return errors.New("usage: poecrew-server import-v1 [-with-builtin-sounds <1.x server/web/sounds>] <copy of the 1.x data folder> [crew name] [creator's 1.x name]")
	}
	src, crewName, creator := args[0], "Crew", ""
	if len(args) > 1 {
		crewName = args[1]
	}
	if len(args) > 2 {
		creator = args[2]
	}
	cfg := loadConfig()
	if same, _ := filepath.Abs(src); same == mustAbs(cfg.DataDir) {
		return errors.New("source and 2.0 data folder are the same")
	}
	path := filepath.Join(cfg.DataDir, "state.json")
	st, err := loadState(path)
	if err != nil {
		return err
	}
	res, err := ImportV1(src, st, crewName, creator, time.Now())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	files, err := ImportV1Files(src, builtin, cfg.DataDir, st, res, DefaultLimits, time.Now().Unix())
	if err != nil {
		return err
	}
	if err := saveState(path, st); err != nil {
		return err
	}
	// The one-time codes go into a file only the host can read, never onto the screen or into a log.
	var buf bytes.Buffer
	buf.WriteString("Crew 2.0 – one-time codes to take over the 1.x players (pass each on privately):\n\n")
	for _, n := range res.Players {
		fmt.Fprintf(&buf, "%-24s %s\n", n, res.Codes[n])
	}
	codes := filepath.Join(cfg.DataDir, "v1-claim-codes.txt")
	if err := os.WriteFile(codes, buf.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("Imported %d players into crew %q. One-time codes: %s (only you can read it).\n", len(res.Players), crewName, codes)
	fmt.Printf("Pictures: %d. Songs and sounds: %d (%.1f MB).\n", files.Pictures, files.Media, float64(files.Bytes)/(1<<20))
	if len(files.Skipped) > 0 {
		fmt.Printf("Not taken (%d):\n", len(files.Skipped))
		for _, s := range files.Skipped {
			fmt.Println("  " + s)
		}
	}
	fmt.Println("Players take their old profile over in the app (\"take over from version 1\" in the assistant or the")
	fmt.Println("crew tab) with their 1.x name and PIN, or with the code.")
	return nil
}

func mustAbs(p string) string {
	a, _ := filepath.Abs(p)
	return a
}
