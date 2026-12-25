package p2p

import (
	"encoding/json"
	"testing"
	"time"
)

// Fuzz targets: whatever arrives from the network or a pasted code must never crash the app.
// Run longer with e.g.: go test -fuzz FuzzStoreAdd -fuzztime 60s ./p2p

func FuzzDecodeInvite(f *testing.F) {
	n, _ := CreateCrew(mustID(f), "C", "A", nil, time.Now())
	code, _ := n.MakeInvite("B", time.Hour, []string{"http://x"})
	f.Add(code)
	f.Add("POECREW1.")
	f.Add("POECREW1.e30")
	f.Fuzz(func(t *testing.T, s string) {
		DecodeInvite(s)
	})
}

func FuzzStoreAdd(f *testing.F) {
	id := mustID(f)
	n, _ := CreateCrew(id, "C", "A", nil, time.Now())
	ev, _ := NewRecord(id, KindEvent, 1, 1, Event{Type: "death"})
	b, _ := json.Marshal(ev)
	f.Add(b)
	recs, _ := n.Store.Missing(Summary{CrewID: n.Store.CrewID()}, 10)
	for _, r := range recs {
		b, _ := json.Marshal(r)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var r Record
		if json.Unmarshal(data, &r) != nil {
			return
		}
		st := NewStore(n.Store.CrewID(), n.Store.Root())
		st.AddAll(recs)
		st.Add(r)
		st.Players()
		st.Feed(10)
		st.Summary()
	})
}

func FuzzMeetOpen(f *testing.F) {
	m := &Meet{Cfg: MeetConfig{Key: newMeetKey()}}
	id := mustID(f)
	r, _ := NewRecord(id, KindEvent, 1, 1, Event{Type: "level", Level: 3})
	text, _ := m.sealText([]Record{r})
	f.Add(text)
	f.Add(meetPrefix)
	f.Fuzz(func(t *testing.T, s string) {
		var recs []Record
		m.openText(s, &recs)
	})
}

func FuzzSummaryMissing(f *testing.F) {
	id := mustID(f)
	n, _ := CreateCrew(id, "C", "A", nil, time.Now())
	n.AddEvent(Event{Type: "death"})
	f.Add([]byte(`{"crew":"x","crew_v":-5,"events":{"a":-1}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var s Summary
		if json.Unmarshal(data, &s) != nil {
			return
		}
		s.CrewID = n.Store.CrewID()
		n.Store.Missing(s, 10)
	})
}

func mustID(f *testing.F) *Identity {
	id, err := NewIdentity()
	if err != nil {
		f.Fatal(err)
	}
	return id
}
