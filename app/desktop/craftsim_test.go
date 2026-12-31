package main

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

type simPage struct {
	None, Wait, Done, Undo, White, Echo bool
	Rarity, Clicks, Best, Of            int
	Spent, Left, Mean                   float64
	Lines, Well                         []struct {
		ID, Text   string
		Goal, Mark bool
		Gone       float64
	}
	Wants []struct{ Have *int }
	Tools []struct {
		Do, ID, Name, Why string
		Price             float64
		Marks             []int
	}
	Tool  struct{ Why string }
	Omens []struct {
		ID, Does string
		On       bool
	}
	Odds struct {
		Hit, Lose float64
		Come      []struct {
			P, Goal float64
			Tiers   []struct{ P float64 }
		}
	}
	Ranks []struct {
		Do    string
		Names []string
		Cost  float64
	}
	Last struct {
		Good  string
		Times int
		Luck  *float64
	}
	Log   []any
	Error string
}

func simAsk(t *testing.T, a *app, body string) (p simPage) {
	t.Helper()
	for t0 := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		var v any
		if body == "" {
			v = a.handleSim(nil, httptest.NewRequest("GET", "/api/craft/sim", nil))
		} else {
			v = a.handleSimSet(nil, httptest.NewRequest("POST", "/api/craft/sim", strings.NewReader(body)))
		}
		b, _ := json.Marshal(v)
		p = simPage{}
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		if body = ""; !p.Wait {
			return p
		}
		if time.Since(t0) > time.Minute {
			t.Fatal("the simulator still waits")
		}
	}
}

func TestSimulator(t *testing.T) {
	a := craftTest(t)
	if p := simAsk(t, a, ""); !p.None {
		t.Errorf("no item: %+v", p)
	}
	setCraft(t, a, `{"base":"Sapphire Ring","level":82}`)
	if p := simAsk(t, a, ""); p.None || len(p.Tools) < 30 || p.Ranks != nil || p.Rarity != 0 {
		t.Errorf("without goals it can be played with all the same: %+v", p)
	}
	setCraft(t, a, `{"goals":["IncreasedLife7","FireResist6"]}`)
	r := craftWaits(t, a)
	w := craftChosen(r.Ways, "")
	if len(w.Ranks) < 2 || math.Abs(w.Ranks[0].Cost/w.Mean[1]-1) > 0.02 || w.Ranks[1].Cost < w.Ranks[0].Cost {
		t.Errorf("compared: %+v, the way costs %.1f", w.Ranks, w.Mean[1])
	}
	p := simAsk(t, a, "")
	if math.Abs(p.Mean/w.Mean[1]-1) > 0.02 || p.Left != p.Mean || len(p.Ranks) < 2 || len(p.Wants) != 2 {
		t.Errorf("left %v, mean %v, the way says %v; %+v", p.Left, p.Mean, w.Mean[1], p.Ranks)
	}
	// Crew's click is the best one; the figures are all there before it.
	for n := 0; !p.Done && n < 3000; n++ {
		if len(p.Well) > 0 {
			i := max(0, slices.IndexFunc(p.Well, func(l struct {
				ID, Text   string
				Goal, Mark bool
				Gone       float64
			}) bool {
				return l.Goal
			}))
			p = simAsk(t, a, `{"do":"take","i":`+string(rune('0'+i))+`}`)
			continue
		}
		clicks := p.Clicks
		if p = simAsk(t, a, `{"do":"crew"}`); p.Clicks == clicks {
			sum := 0.0
			for _, x := range p.Odds.Come {
				sum += x.P
			}
			if p.Tool.Why != "" || len(p.Odds.Come) > 0 && sum < 0.99 {
				t.Fatalf("Crew's click: %q, all that can come: %v", p.Tool.Why, sum)
			}
			p = simAsk(t, a, `{"do":"use"}`)
		}
		if p.Clicks != clicks+1 || p.Last.Good != "best" {
			t.Fatalf("click %d of %d was %q", p.Clicks, clicks+1, p.Last.Good)
		}
	}
	if !p.Done || p.Left != 0 || p.Best != p.Of || p.Spent <= 0 || len(p.Log) == 0 {
		t.Fatalf("at the end: %+v", p)
	}
	clicks := p.Clicks
	if p = simAsk(t, a, `{"do":"undo"}`); p.Done || p.Clicks != clicks-1 {
		t.Errorf("taken back: %d clicks", p.Clicks)
	}
	if p = simAsk(t, a, `{"do":"again"}`); p.Clicks != 0 || p.Undo || p.Spent != 0 {
		t.Errorf("from the start: %+v", p)
	}
	// A dear click is called one, and of two omens for a side the one chosen last counts.
	alchemy := `{"do":"tool","tool":{"do":"alchemy","id":"` + p.Tools[slices.IndexFunc(p.Tools, func(x struct {
		Do, ID, Name, Why string
		Price             float64
		Marks             []int
	}) bool {
		return x.Do == "alchemy"
	})].ID + `"}}`
	simAsk(t, a, alchemy)
	if p = simAsk(t, a, `{"do":"use"}`); p.Rarity != 2 || len(p.Lines) != 4 || p.Clicks != 1 {
		t.Errorf("alchemy: %+v", p)
	}
	id := map[string]string{}
	for _, x := range p.Tools {
		if id[x.Do] == "" {
			id[x.Do] = x.ID
		}
	}
	p = simAsk(t, a, `{"do":"tool","tool":{"do":"chaos","id":"`+id["chaos"]+`"}}`)
	if len(p.Omens) != 3 || len(p.Odds.Come) < 10 || p.Lines[0].Gone != 0.25 {
		t.Errorf("chaos: %+v", p.Omens)
	}
	p = simAsk(t, a, `{"do":"tool","tool":{"do":"chaos","id":"`+id["chaos"]+`","omens":["`+p.Omens[0].ID+`","`+p.Omens[1].ID+`"]}}`)
	if p.Omens[0].On || !p.Omens[1].On {
		t.Errorf("two omens for a side: %+v", p.Omens)
	}
	simAsk(t, a, `{"do":"tool","tool":{"do":"chaos","id":"`+id["chaos"]+`"}}`)
	if p = simAsk(t, a, `{"do":"until"}`); p.Last.Times < 1 || p.Clicks != 1+p.Last.Times {
		t.Errorf("until a hit: %d times, %d clicks", p.Last.Times, p.Clicks)
	}
	if p = simAsk(t, a, `{"do":"tool","tool":{"do":"new","id":"x"}}`); p.Error == "" {
		t.Error("a currency there is not")
	}
	if p = simAsk(t, a, `{"do":"white"}`); !p.White || p.Rarity != 0 || !(p.Left > 0) {
		t.Errorf("a white one: %+v", p)
	}
	var run struct {
		N          int
		Mean, Said float64
		Costs      []float64
	}
	b, _ := json.Marshal(a.handleSimRun(nil, httptest.NewRequest("POST", "/api/craft/sim/run", nil)))
	if json.Unmarshal(b, &run); run.N < 100 || len(run.Costs) != 51 || math.Abs(run.Mean/run.Said-1) > 0.4 {
		t.Errorf("a thousand times: %s", b)
	}
	// From which price on one that has something already is worth it: with it less is left to pay than with a plain one.
	var bought struct {
		Wait bool
		Rows []struct{ Magic, Fixed *struct{ Cost float64 } }
	}
	for t0 := time.Now(); time.Since(t0) < time.Minute; time.Sleep(10 * time.Millisecond) {
		b, _ = json.Marshal(a.handleBought(nil, httptest.NewRequest("GET", "/api/craft/bought", nil)))
		if json.Unmarshal(b, &bought); !bought.Wait {
			break
		}
	}
	for _, x := range bought.Rows {
		if x.Magic == nil || x.Fixed == nil || !(x.Magic.Cost < w.Mean[1]) || !(x.Fixed.Cost < w.Mean[1]) {
			t.Errorf("bought: %s, now %.1f", b, w.Mean[1])
		}
	}
	if len(bought.Rows) != 2 {
		t.Errorf("bought: %s", b)
	}
}

// With something fractured on it the plan goes on with this item alone. A plain one to practise with was then judged by a calculation that
// does not know it: no word on any click (31.12.).
func TestSimulatorFractured(t *testing.T) {
	a := craftTest(t)
	setCraft(t, a, `{"text":"Item Class: Rings\nRarity: Rare\nSol Band\nSapphire Ring\n--------\nItem Level: 82\n--------\n{ Fractured Suffix Modifier \"of the Volcano\" (Tier: 2) }\n+38(36-40)% to Fire Resistance\n"}`)
	setCraft(t, a, `{"goals":["IncreasedLife7","FireResist6"]}`)
	r := craftWaits(t, a)
	p := simAsk(t, a, "")
	if w := craftChosen(r.Ways, ""); w == nil || r.White == nil || math.Abs(p.Left/w.Mean[1]-1) > 0.02 {
		t.Fatalf("the item itself: left %v, plain ones %+v", p.Left, r.White)
	}
	own := p.Left
	for _, do := range []string{"white", "new"} {
		if p = simAsk(t, a, `{"do":"`+do+`"}`); p.Rarity != 0 || math.Abs(p.Left/r.White.Cost-1) > 0.05 || len(p.Ranks) < 2 {
			t.Fatalf("%s: left %v and %d clicks compared, plain ones cost %v", do, p.Left, len(p.Ranks), r.White.Cost)
		}
		simAsk(t, a, `{"do":"crew"}`)
		if p = simAsk(t, a, `{"do":"use"}`); p.Last.Good != "best" {
			t.Errorf("%s: Crew's click was %q", do, p.Last.Good)
		}
		if p = simAsk(t, a, `{"do":"again"}`); p.Left != own {
			t.Errorf("after %s the item itself again: left %v, was %v", do, p.Left, own)
		}
	}
}
