package crewstate

import (
	"maps"
	"slices"
	"strings"

	"poecrew/gameplay"
)

// Playing together (titles "Gemeinsam", version 1's rules): who was in the same instance of an area at the same
// time, and who had help with the boss at the end of an act.
//
// The game log names an instance by its area and seed, the same for everybody in it. A player's stay lasts from
// entering it to the next area. Each finished stay is compared once with those the others finished before, so it does
// not matter in which order the stays become known: an app may report an evening later.

// Stay is one player's time in one instance of an area.
type Stay struct {
	Key  string `json:"k,omitempty"` // the instance: area and seed
	Acc  string `json:"a,omitempty"`
	From int64  `json:"t,omitempty"`
	To   int64  `json:"e,omitempty"`
}

// Boss is how a player beat the boss at the end of an act.
type Boss struct {
	Key  string   `json:"k,omitempty"` // the instance, From and To the last minutes in it
	From int64    `json:"t,omitempty"`
	To   int64    `json:"e,omitempty"`
	Help []string `json:"help,omitempty"` // who was there and had beaten it before
	With []string `json:"with,omitempty"` // who was there and beat it for the first time too (kept since 24.12.)
	Last bool     `json:"last,omitempty"` // the campaign's last act
	Crew bool     `json:"crew,omitempty"` // somebody else of the crew played already: help was possible
	// Known: everybody has told where they were then (or did not for a week). Not known is not the same as alone.
	Known bool `json:"known,omitempty"`
}

const (
	stayMin    = 3         // seconds; shorter ones are only passing through
	stayGap    = 600       // an app reports something every three minutes: a stay ends at most this long after that
	stayKeep   = 24 * 3600 // how long a finished stay waits for those the others report late
	bossLast   = 300       // whoever was there in the last minutes before leaving was there for the boss
	bossMin    = 15        // for at least this long
	bossBefore = 60        // had beaten it: was in the next act this long before
	bossWait   = 7 * 24 * 3600
	minActs    = 4 // the game always had at least four acts (see follows)
)

// enter: the player came into another area. Towns and hideouts have the seed 1 for everybody and are no instance.
func (g *Game) enter(m *Member, area, seed string, at int64) {
	g.leave(m, at)
	if g.Crew != nil && len(g.Members) > 1 && area != "" && seed != "" && seed != "1" {
		m.P.In = Stay{Key: area + "#" + seed, From: at}
	}
}

// leave ends the player's stay.
func (g *Game) leave(m *Member, at int64) {
	st := m.P.In
	m.P.In = Stay{}
	st.Acc, st.To = m.ID, min(at, m.P.Seen+stayGap)
	if st.Key == "" || g.Crew == nil || st.To-st.From < stayMin {
		return
	}
	cr := g.Crew
	if at-cr.StaysCut > 3600 { // every hour the old ones go
		cr.StaysCut = at
		left := make(map[string][]Stay, len(cr.Stays))
		for k, l := range cr.Stays {
			for _, x := range l {
				if at-x.To < stayKeep {
					left[k] = append(left[k], x)
				}
			}
		}
		cr.Stays = left
	}
	for _, x := range cr.Stays[st.Key] {
		if both := min(st.To, x.To) - max(st.From, x.From); x.Acc != m.ID && both > 0 {
			m.P.with(x.Acc, both)
			if o := g.Member(x.Acc); o != nil {
				o.P.with(m.ID, both)
			}
		}
	}
	if cr.Stays == nil {
		cr.Stays = map[string][]Stay{}
	}
	cr.Stays[st.Key] = append(slices.Clip(cr.Stays[st.Key]), st) // a copy: a Clone shares the old list
	if part, n, _ := gameplay.Part(st.Key); part == "act" {
		if m.P.ActStay == nil {
			m.P.ActStay = map[int]Stay{}
		}
		m.P.ActStay[n] = st
	}
	for _, o := range g.Members { // the others' bosses, if the helper leaves after them
		if o != m {
			for act := range o.P.Bosses {
				g.help(o, act, st)
			}
		}
	}
}

func (p *Player) with(id string, secs int64) {
	if p.Together == nil {
		p.Together = map[string]int64{}
	}
	p.Together[id] += secs
}

// beaten: the player came from act old to the place rank, so the boss of an act is beaten. Where: in the last instance
// of that act they were in.
func (g *Game) beaten(m *Member, old, rank int, areaID string, at int64) {
	if in := m.P.In.Key; in != "" && !strings.HasPrefix(in, areaID+"#") { // the new area is told only after this
		g.leave(m, at)
	}
	act := old
	if rank < 100 {
		act = rank - 1
	}
	st, ok := m.P.ActStay[act]
	if _, was := m.P.Bosses[act]; was || !ok || old >= 100 {
		return
	}
	b := Boss{Key: st.Key, From: max(st.From, st.To-bossLast), To: st.To, Last: rank >= 100}
	for _, o := range g.Members {
		b.Crew = b.Crew || o != m && o.P.Seen > 0 && !o.Unclaimed
	}
	if m.P.Bosses == nil {
		m.P.Bosses = map[int]Boss{}
	}
	m.P.Bosses[act] = b
	for _, x := range g.Crew.Stays[b.Key] {
		if x.Acc != m.ID {
			g.help(m, act, x)
		}
	}
}

// help notes the player of the stay x with m's boss of an act, if they were there: as a helper if they had beaten it
// before. Who beats it for the first time too is none, only somebody to do it with.
func (g *Game) help(m *Member, act int, x Stay) {
	b := m.P.Bosses[act]
	from, to := max(x.From, b.From), min(x.To, b.To)
	if x.Key != b.Key || to-from < min(bossMin, b.To-b.From) || slices.Contains(b.Help, x.Acc) {
		return
	}
	if !g.had(x.Acc, act, from-bossBefore) {
		if !slices.Contains(b.With, x.Acc) {
			b.With = append(slices.Clip(b.With), x.Acc)
			m.P.Bosses[act] = b
		}
		return
	}
	b.Help = append(slices.Clip(b.Help), x.Acc)
	m.P.Bosses[act] = b
	if o := g.Member(x.Acc); o != nil {
		o.P.Helped++
	}
}

// had tells whether a player was past an act before a time.
func (g *Game) had(id string, act int, before int64) bool {
	for _, r := range g.Crew.History.Acts {
		if r.Acc == id && r.Rank > act {
			// In time order, so the first one. If it is not the very next act, they were in that one before the crew saw them.
			return r.At < before || r.Rank > act+1 && act < minActs
		}
	}
	o := g.Member(id)
	if o == nil {
		return false
	}
	best, _ := o.Place()
	return best > act // already there when the crew saw them first
}

// settle notes for which of the player's bosses the others have told where they were.
func (g *Game) settle(m *Member, at int64) {
	for act, b := range m.P.Bosses {
		if b.Known || !b.Crew {
			continue
		}
		b.Known = true
		for _, o := range g.Members {
			if o != m && !o.Gone && !o.Unclaimed && o.P.Seen > 0 && at < b.To+bossWait && (o.P.Seen < b.To || o.P.In.Key == b.Key) {
				b.Known = false
			}
		}
		m.P.Bosses[act] = b
	}
}

// alone tells whether the player beat every act's boss without a helper, as far as that could have been otherwise.
func (p *Player) alone() bool {
	for n := 1; ; n++ {
		b, ok := p.Bosses[n]
		if !ok || !b.Known || !b.Crew || len(b.Help) > 0 {
			return false
		}
		if b.Last {
			return n >= minActs
		}
	}
}

// Rename moves what the player has with another one to that one's new account (taking over a version 1 player).
func (p *Player) Rename(from, to string) {
	if n, ok := p.Together[from]; ok {
		delete(p.Together, from)
		p.Together[to] += n
	}
	for _, b := range p.Bosses {
		for _, l := range [][]string{b.Help, b.With} {
			for i := range l {
				if l[i] == from {
					l[i] = to
				}
			}
		}
	}
}

// cloneTogether copies what together.go changes in place (Game.Clone).
func (p *Player) cloneTogether() {
	p.Together, p.ActStay, p.Bosses = maps.Clone(p.Together), maps.Clone(p.ActStay), maps.Clone(p.Bosses)
}
