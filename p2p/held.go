package p2p

import (
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// Own events without a number. A copy that lost its data (reinstalled, an old backup) does not know which numbers its
// player used before, and an event numbered twice would split the crew's copies for good. So after its start the app
// asks the others first, and until then it holds its player's events: they are in this copy, in its numbers and its
// feed, and their cards are decided, but they are not signed and never leave it. Settle numbers them.

// Hold records an own event without a number.
func (n *Node) Hold(e Event, at time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.Store.fromLine(n.ID.ID(), e); ok {
		return nil // the log line was read again
	}
	e, t := n.decided(e, at)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if n.Store.hold(e, Record{Kind: KindEvent, Author: n.ID.ID(), At: t, Body: string(b)}) {
		n.changed()
	}
	return nil
}

// Settle numbers the held events in their order and returns them, for the others. An event that does not count any
// more is dropped, and the last such error returned.
func (n *Node) Settle() (recs []Record, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for {
		r, ok, e := n.Store.settle(n.ID)
		if !ok {
			break
		}
		if e != nil {
			err = e
			continue
		}
		recs = append(recs, r)
	}
	if len(recs) > 0 {
		n.changed()
	}
	return recs, err
}

// hold keeps the event unless the others gave it back just now, while its cards were being decided: held then, it would
// count a second time for good.
func (s *Store) hold(e Event, r Record) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := lineIn(s.events[r.Author], e); known {
		return false
	}
	s.held = append(s.held, r)
	s.replayAdded(r.Author, r)
	return true
}

// settle turns the oldest held event into a record; ok is false when there is none.
func (s *Store) settle(id *Identity) (r Record, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.held) == 0 {
		return r, false, nil
	}
	h, ev := s.held[0], s.events[id.ID()]
	s.held = slices.Delete(s.held, 0, 1)
	s.rp = nil
	if len(ev) > 0 {
		h.At = max(h.At, ev[len(ev)-1].At)
	}
	r, err = NewRecord(id, KindEvent, int64(len(ev))+1, h.At, json.RawMessage(h.Body))
	if err == nil {
		_, err = s.add(r)
	}
	return r, true, err
}

// shown is every player's events as this app shows them: the held ones come after the player's numbered ones. The
// caller holds s.mu and only reads.
func (s *Store) shown() map[string][]Record {
	if len(s.held) == 0 {
		return s.events
	}
	m := maps.Clone(s.events)
	for _, h := range s.held {
		m[h.Author] = append(slices.Clip(m[h.Author]), h)
	}
	return m
}

// gaveBack: the others gave this copy an own event back that it had lost. It counts before what is held, and a held one
// from the same line of the game log was the same event. The caller holds s.mu.
func (s *Store) gaveBack(e Event) {
	s.rp = nil
	s.held = slices.DeleteFunc(s.held, func(h Record) bool {
		_, same := lineIn([]Record{h}, e)
		for _, l := range e.Past {
			if !same {
				_, same = lineIn([]Record{h}, Event{Type: l.kind(), Line: l.Line})
			}
		}
		return same
	})
}

// takeHeld takes over what an older copy of this player in this crew still holds.
func (s *Store) takeHeld(old *Store) {
	old.mu.Lock()
	held := slices.Clone(old.held)
	old.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range held {
		var e Event
		if h.Decode(&e) != nil {
			continue
		}
		if _, known := lineIn(s.events[h.Author], e); !known {
			s.held, s.rp = append(s.held, h), nil
		}
	}
}
