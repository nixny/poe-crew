package p2p

import (
	"maps"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tailscale.com/util/testenv"

	"poecrew/crewstate"
	"poecrew/triggers"
)

// What the dashboard and overlay show, computed only from the records, so every copy with the same records
// shows the same numbers.

// PlayerStats sums up one player.
type PlayerStats struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Pic        string                `json:"pic,omitempty"` // fingerprint of the player's picture, see Profile
	Role       string                `json:"role"`
	Removed    bool                  `json:"removed,omitempty"`
	Deaths     int                   `json:"deaths"`
	Characters map[string]*CharStats `json:"characters"`
	Stats      map[string]int64      `json:"stats,omitempty"` // latest value per chat command (kills, played …)
	LastAt     int64                 `json:"last_at,omitempty"`
	Level      int                   `json:"level,omitempty"` // of the character last seen (crewstate: LastLevel)
}

// CharStats sums up one character.
type CharStats struct {
	Class    string `json:"class,omitempty"`
	Level    int    `json:"level,omitempty"`
	Deaths   int    `json:"deaths"`
	Main     bool   `json:"main,omitempty"`
	BuildURL string `json:"build_url,omitempty"`
}

// FeedItem is one line of the crew's history.
type FeedItem struct {
	At     int64  `json:"at"`
	Player string `json:"player"`
	Name   string `json:"name"`
	Event
}

// maxName and maxListed are the limits the app keeps for its own player (names in characters, how many characters).
// What comes from another app may not have kept them.
const (
	maxName   = 40
	maxListed = 20
)

// shown is a name another app sent as the pages may show it: at most maxName characters, without line breaks and
// without the marks that turn the direction of what stands around it.
func shown(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(s), " "))
	if utf8.RuneCountInString(s) > maxName {
		s = string([]rune(s)[:maxName])
	}
	return strings.TrimSpace(s)
}

// nameOf is the player's name: from their profile, else from the crew list or their join. Caller holds s.mu.
func (s *Store) nameOf(id string) string {
	if r, ok := s.profiles[id]; ok {
		var p Profile
		if r.Decode(&p) == nil && shown(p.Name) != "" {
			return shown(p.Name)
		}
	}
	for _, m := range s.doc.Members {
		if m.ID == id && shown(m.Name) != "" {
			return shown(m.Name)
		}
	}
	if r, ok := s.joins[id]; ok {
		var j Join
		if r.Decode(&j) == nil && shown(j.Name) != "" {
			return shown(j.Name)
		}
	}
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// joined is a player who is in through a join.
type joined struct {
	name string
	at   int64
}

// joinedNow returns the players who are in through a join, not yet on the member list.
func (s *Store) joinedNow() map[string]joined {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]joined{}
	for id, j := range s.joins {
		if !hasMember(s.doc.Members, id) && s.isMember(id) {
			name := []rune(s.nameOf(id))
			if len(name) > 32 {
				name = name[:32]
			}
			out[id] = joined{string(name), j.At}
		}
	}
	return out
}

// Name returns a player's name as the crew knows it.
func (s *Store) Name(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nameOf(id)
}

// Profile returns a player's current profile.
func (s *Store) Profile(id string) (Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p Profile
	r, ok := s.profiles[id]
	if !ok || r.Decode(&p) != nil {
		return p, false
	}
	return p, true
}

// Addrs returns the addresses other members' apps announced in their profiles, except self's.
func (s *Store) Addrs(self string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, id := range sortedKeys(s.profiles) {
		if id == self || s.removedAt(id) >= 0 {
			continue
		}
		var p Profile
		if r := s.profiles[id]; r.Decode(&p) == nil && !p.Left {
			addrs := slices.DeleteFunc(p.Addrs, func(a string) bool { return !crewAddr(a) })
			out = append(out, addrs[:min(len(addrs), 3)]...)
		}
	}
	return out
}

var (
	tailnet4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnet6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// crewAddr tells whether a member's app may be asked at an address: a place in the tailnet, and nothing more than that.
// A profile says what its author likes, and nobody gets to send the others' apps to a router at home or to a web page.
func crewAddr(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || s != "http://"+u.Host {
		return false
	}
	at, err := netip.ParseAddrPort(u.Host)
	if err != nil {
		return false
	}
	ip := at.Addr()
	return tailnet4.Contains(ip) || tailnet6.Contains(ip) ||
		ip.IsLoopback() && (testenv.InTest() || os.Getenv("POECREW_P2P_LISTEN") != "") // several apps on one PC
}

// AddrOwner returns the member whose profile lists addr, or "" if none does.
func (s *Store) AddrOwner(addr string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range sortedKeys(s.profiles) {
		var p Profile
		r := s.profiles[id]
		if r.Decode(&p) != nil || !s.isMember(id) {
			continue
		}
		for _, a := range p.Addrs {
			if a == addr {
				return id
			}
		}
	}
	return ""
}

// ProfilePics returns the picture fingerprints the players' profiles name (to fetch them like crew media).
func (s *Store) ProfilePics() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, id := range sortedKeys(s.profiles) {
		var pr Profile
		r := s.profiles[id]
		if r.Decode(&pr) == nil && validSum(pr.Pic) {
			out = append(out, pr.Pic)
		}
	}
	return out
}

// Players returns everyone who belongs or belonged to the crew, current members first. The numbers come from a
// replay of the history (package crewstate), as the crew pages show them.
func (s *Store) Players() []PlayerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	rp := s.replay()
	var out []PlayerStats
	for _, m := range rp.game.Members {
		p := PlayerStats{ID: m.ID, Name: m.Name, Role: RoleMember, Characters: map[string]*CharStats{},
			Stats: maps.Clone(rp.stats[m.ID]), LastAt: rp.lastAt[m.ID], Level: m.LastLevel()}
		if m.ID == s.doc.Creator {
			p.Role = RoleCreator
		}
		p.Removed = m.Gone
		if pr, ok := s.profileOf(m.ID); ok && validSum(pr.Pic) {
			p.Pic = pr.Pic
		}
		for _, ch := range m.Chars {
			p.Characters[ch.Name] = &CharStats{Class: ch.Class, Level: ch.Level, Deaths: ch.Deaths, Main: ch.Main,
				BuildURL: ch.BuildURL}
		}
		p.Deaths = m.Deaths()
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Removed != out[j].Removed {
			return !out[i].Removed
		}
		if out[i].Deaths != out[j].Deaths {
			return out[i].Deaths > out[j].Deaths
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Feed returns the crew's last n deaths and level-ups, newest first. Order is by the authors' clocks, so a player
// with a wrong clock may appear in the wrong place; the numbers are not affected. What one player did in the same second
// keeps its order.
func (s *Store) Feed(n int) []FeedItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []FeedItem
	for id, evs := range s.shown() {
		name := s.nameOf(id)
		pr, _ := s.profileOf(id)
		early := 0
		for _, r := range slices.Backward(evs) {
			if tooEarly(r.At) {
				if early++; early > maxEarly {
					continue
				}
			}
			var e Event
			if r.Decode(&e) != nil || !feedTypes[e.Type] {
				continue
			}
			if (e.Type == "death" || e.Type == "level") &&
				!slices.ContainsFunc(pr.Characters, func(c Character) bool { return strings.EqualFold(c.Name, e.Character) }) {
				continue // not a character of theirs (crewstate: suggest)
			}
			if e.Type == "map" && e.Continued {
				continue // the same run, told already
			}
			out = append(out, FeedItem{At: r.At, Player: id, Name: name, Event: e})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].Player < out[j].Player
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// A clock that is ahead says "later than now", and such events come first in every list. Only a player's last few of them
// are shown, so that they cannot push out what the others do.
const maxEarly = 5

func tooEarly(at int64) bool { return at > time.Now().Unix()+600 }

// feedTypes are the events the crew's feed shows.
var feedTypes = map[string]bool{"death": true, "level": true, "act": true, "map": true, "crash": true, "test": true}

// decide rolls the cards for one of the player's own events (package crewstate, the same rules as a server), with
// what the crew's history says: the replay brings every number up to now, then this event is decided.
func (s *Store) decide(player string, e Event, at int64) []triggers.Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	rp := s.rp
	if rp == nil {
		rp = s.replay()
	}
	g := rp.game.Clone() // the kept replay takes this event once it is recorded
	m := g.Member(player)
	if m == nil { // not in the crew's lists yet (cannot happen for a member; keeps a stray call harmless)
		m = &crewstate.Member{ID: player, Name: s.nameOf(player), P: &crewstate.Player{}}
		g.Members = append(g.Members, m)
	}
	var cards []triggers.Card
	for _, ce := range gameEvents(e) {
		if it := g.Apply(m, ce, at, true, nil); it != nil {
			cards = it.Cards
		}
	}
	if cards == nil && (e.Type == "act" || e.Type == "map" || e.Type == "crash") {
		cards = []triggers.Card{} // decided: no card (e.g. an act not further than before)
	}
	return cards
}
