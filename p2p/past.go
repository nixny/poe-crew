package p2p

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"poecrew/crewstate"
)

// Lines of the player's game log from before the app was there ("read the log again", nixny, 28.12.): deaths and
// level-ups of the characters in the profile, many in one event of the type "past". An app until test.11 passes such an
// event on and counts nothing for it. The rules are those of a server (crewstate: Game.Past).

// PastLine is one of them, a level-up if it has a level. The names are short: there can be thousands.
type PastLine struct {
	At     int64  `json:"t"`
	Line   string `json:"m"` // the line's mark (Event.Line)
	Level  int    `json:"l,omitempty"`
	Class  string `json:"c,omitempty"`
	AreaID string `json:"i,omitempty"`
	Area   string `json:"a,omitempty"`
}

func (l PastLine) kind() string {
	if l.Level > 0 {
		return "level"
	}
	return "death"
}

// unmarkedLag: an event without a line's mark was written into the log up to so many seconds before it was recorded.
const unmarkedLag = 120

// past are the lines of such an event as the rules take them.
func (e Event) past() []crewstate.Past {
	out := make([]crewstate.Past, len(e.Past))
	for i, l := range e.Past {
		out[i] = crewstate.Past{Kind: l.kind(), Character: e.Character, Class: l.Class, Level: l.Level, AreaID: l.AreaID,
			Area: l.Area, At: l.At}
	}
	return out
}

// AddPast records what of these lines (per character) was not recorded before, and tells how many deaths and level-ups
// were new. The same lines may come again and again.
func (n *Node) AddPast(lines map[string][]PastLine) (recs []Record, deaths, levels int, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	me := n.ID.ID()
	now := max(n.now().Unix(), n.Store.notBefore(me))
	var events []Event
	events, deaths, levels = n.Store.newPast(me, lines, now)
	for _, e := range events {
		r, err := NewRecord(n.ID, KindEvent, n.Store.NextSeq(me), now, e)
		if err == nil {
			_, err = n.Store.Add(r)
		}
		if err != nil {
			return recs, 0, 0, err
		}
		recs = append(recs, r)
	}
	if len(recs) > 0 {
		n.changed()
	}
	return recs, deaths, levels, nil
}

// newPast packs the lines that are new into events, and counts what they bring.
func (s *Store) newPast(me string, lines map[string][]PastLine, now int64) (events []Event, deaths, levels int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.replay().game.Clone()
	m := g.Member(me)
	if m == nil {
		return nil, 0, 0
	}
	marks := map[string]bool{}
	type span struct{ from, to int64 }
	unmarked := map[string]span{} // an app from before 25.12. recorded no marks: what happened meanwhile is counted
	for _, r := range s.shown()[me] {
		var e Event
		if r.Decode(&e) != nil {
			continue
		}
		switch {
		case e.Type == "past":
			for _, l := range e.Past {
				marks[l.Line] = true
			}
		case e.Type != "death" && e.Type != "level":
		case e.Line != "":
			marks[e.Line] = true
		default:
			key := strings.ToLower(e.Character)
			u, ok := unmarked[key]
			if !ok {
				u.from = r.At - unmarkedLag
			}
			u.to = r.At
			unmarked[key] = u
		}
	}
	for _, name := range slices.Sorted(maps.Keys(lines)) {
		ch := m.Char(name)
		if ch == nil {
			continue // not in the profile: perhaps somebody who played along
		}
		u := unmarked[strings.ToLower(ch.Name)]
		e, size := Event{Type: "past", Character: ch.Name}, 0
		empty, _ := json.Marshal(e)
		done := func() {
			if len(e.Past) > 0 {
				d, l := g.Past(m, e.past(), now)
				events, deaths, levels = append(events, e), deaths+d, levels+l
			}
			e.Past, size = nil, 0
		}
		for _, l := range lines[name] {
			if l.Line == "" || marks[l.Line] || l.At <= 0 || l.At > now || l.At >= u.from && l.At <= u.to {
				continue
			}
			b, _ := json.Marshal(l)
			if len(b) > maxEventBody/2 {
				continue // nonsense
			}
			if len(empty)+len(`,"past":[]`)+size+len(b)+1 > maxEventBody {
				done()
			}
			marks[l.Line] = true
			e.Past, size = append(e.Past, l), size+len(b)+1
		}
		done()
	}
	return events, deaths, levels
}
