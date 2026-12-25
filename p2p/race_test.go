package p2p

import (
	"encoding/json"
	"testing"
	"time"

	"poecrew/crewstate"
)

// The pages read the crew's numbers while the game goes on: what they get is theirs, no event changes it any more.
func TestPagesWhilePlaying(t *testing.T) {
	a, _, _ := crewOfThree(t)
	lists(a.n, "Hero")
	id, st := a.n.ID.ID(), a.n.Store
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				json.Marshal([]any{st.APIMe(id, nil), st.Suggested(id), st.APIStats(crewstate.StatsQuery{}), st.APICrew(id, t0.Unix(), nil), st.Players(), st.APIFeed(""), st.Feed(20)})
			}
		}
	}()
	acts := []string{"G1_1", "G2_1", "G3_1", "MapCrypt", "HideoutX"}
	for i := range 300 {
		at := t0.Add(time.Duration(i) * time.Second)
		for _, e := range []Event{{Type: "level", Character: "Hero", Level: i%100 + 1}, {Type: "death", Character: "Hero", AreaID: acts[i%5], Area: acts[i%5]},
			{Type: "level", Character: "Friend", Level: i%100 + 1}, {Type: "death", Character: "Friend", AreaID: acts[i%5]},
			{Type: "stat", Stat: "played", Value: int64(i)}, {Type: "counters", Add: map[string]int64{"play_s": 1, "alttab": 1}}} {
			if _, err := a.n.AddEventAt(e, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	close(stop)
	<-done
}
