package crewstate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"poecrew/titles"
	"poecrew/triggers"
)

const morning = int64(1_767_225_600) // 2026-01-01 00:00 UTC

func playerOf(st Stats, id string) StatsPlayer {
	for _, p := range st.Players {
		if p.Account == id {
			return p
		}
	}
	return StatsPlayer{}
}

// Maps per hour: all runs by the whole time in the endgame, from ten minutes on, whatever the time asked for.
func TestMapsPerHour(t *testing.T) {
	p := newParty(t, "a", "b", "c")
	p.member("a", "HeroA")
	run := func(id string, at, secs int64) {
		p.do(id, at, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 70, Value: secs})
	}
	for i := range int64(6) {
		run("a", morning+i*1000, 300) // 1800 s in maps
	}
	p.do("a", morning+7000, Event{Kind: "counters", Add: map[string]int64{"endgame_other_s": 900, "endgame_hideout_s": 900}})
	run("b", morning+100, 599)
	run("c", morning+100, 600)
	for _, since := range []int64{0, morning + 4500} {
		st := p.g.StatsFor(StatsQuery{Now: morning + 8000, Since: since})
		got := []float64{playerOf(st, "a").MapsPerHour, playerOf(st, "b").MapsPerHour, playerOf(st, "c").MapsPerHour, st.Pages.MapsPerHour}
		if want := []float64{8, 0, 6, 7.64}; !slices.Equal(got, want) { // 6 in 2700 s, too short, 1 in 600 s, 7 in 3300 s
			t.Errorf("since %d: %v, want %v", since, got, want)
		}
	}
}

// What a player's maps bring and what they did today: levels, different maps, tiers, the worst area.
func TestPlayerNumbers(t *testing.T) {
	p := newParty(t, "a", "b")
	hero := func(at int64, level int) {
		p.do("a", at, Event{Kind: "level", Character: "Hero", Class: "Monk", Level: level})
	}
	run := func(at int64, area string, lvl, deaths int) {
		p.do("a", at, Event{Kind: "map", Area: area, AreaID: "Map" + area, AreaLevel: lvl, Value: 100, Deaths: deaths})
	}
	day := morning + 86400
	hero(morning, 64)
	hero(morning+900, 65)
	p.do("a", morning+10, Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"})
	for i := range int64(12) {
		run(morning+1000+i*200, []string{"Crypt", "Bog", "Forge"}[i%3], 65+int(i%2), 0)
		if i == 5 {
			hero(morning+1000+i*200+50, 66)
		}
	}
	hero(day+100, 67)
	run(day+500, "Crypt", 70, 1)
	p.goes("a", day+510, "MapCrypt", "9")
	p.do("a", day+511, Event{Kind: "area_name", Area: "Crypt"})
	p.do("a", day+520, Event{Kind: "death", Character: "Hero"})
	hero(day+600, 68)

	a := playerOf(p.g.StatsFor(StatsQuery{Now: day + 1000}), "a")
	if want := (&MapLevels{Span: Span{65, 68, 13}, Last: Span{65, 68, 10}}); !reflect.DeepEqual(a.MapLevels, want) {
		t.Errorf("levels by maps %+v", a.MapLevels)
	}
	if a.Camp.Level != 64 {
		t.Errorf("level when the campaign was done: %d", a.Camp.Level)
	}
	if a.Today != (DayPlayer{Maps: 1, Deaths: 1, From: 66, To: 68}) {
		t.Errorf("today %+v", a.Today)
	}
	if a.MapsDistinct != 3 || !reflect.DeepEqual(a.MapsByLevel, map[string]int{"65": 6, "66": 6, "70": 1}) || a.WorstArea == nil || a.WorstArea.Area != "Crypt" {
		t.Errorf("maps %d, %v, worst %+v", a.MapsDistinct, a.MapsByLevel, a.WorstArea)
	}
	// Midnight is the viewer's: two hours east of UTC the day began before these runs, one day later nothing happened yet.
	if a := playerOf(p.g.StatsFor(StatsQuery{Now: day + 86400 + 10}), "a"); a.Today != (DayPlayer{From: 68, To: 68}) {
		t.Errorf("the day after: %+v", a.Today)
	}
	b := playerOf(p.g.StatsFor(StatsQuery{Now: day + 1000}), "b")
	if b.MapLevels != nil || b.WorstArea != nil || b.Today != (DayPlayer{}) || b.MapsPerHour != 0 || b.Camp.Level != 0 {
		t.Errorf("who never played: %+v", b.PagePlayer)
	}
}

// Who died most, per area and per map: the first three. Both parts have their own longest death streaks.
func TestWhoMost(t *testing.T) {
	p := newParty(t, "a", "b", "c", "d")
	h := &p.g.Crew.History
	at := morning
	for i, id := range []string{"a", "b", "c", "d"} {
		for range i + 1 {
			at += 1000
			h.death(DeathRec{At: at, Acc: id, Part: "campaign", Area: "Clearfell"})
			p.do(id, at, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 70, Value: 100, Deaths: 2})
		}
	}
	for i := range int64(30) { // long ones in the campaign, short ones in the endgame
		for j := range int64(5) {
			h.death(DeathRec{At: at + 5000*(i+1) + j, Acc: "a", Part: "campaign", Area: "Mud"})
		}
	}
	for j := range int64(3) {
		h.death(DeathRec{At: at + 900000 + j, Acc: "b", Part: "endgame", Area: "Crypt"})
	}
	pg := p.g.StatsFor(StatsQuery{Now: at + 999999}).Pages
	i := slices.IndexFunc(pg.AreaDeaths["campaign"], func(x AreaCount) bool { return x.Area == "Clearfell" })
	if x := pg.AreaDeaths["campaign"][i]; x.N != 10 || !reflect.DeepEqual(x.By, []By{{"d", 4}, {"c", 3}, {"b", 2}}) {
		t.Errorf("area: %+v", x)
	}
	if x := pg.MapCatalog[0]; x.Deaths != 20 || !reflect.DeepEqual(x.By, []By{{"d", 8}, {"c", 6}, {"b", 4}}) {
		t.Errorf("map: %+v", x)
	}
	n := map[string]int{}
	for _, s := range pg.DeathStreaks {
		n[s.Part]++
	}
	if n["campaign"] != 20 || n["endgame"] != 1 {
		t.Errorf("streaks per part: %v", n)
	}
}

// The boss of an act: alone, together with somebody who beats it for the first time too, or with help. And how long
// two played together.
func TestActBossesShown(t *testing.T) {
	p := newParty(t, "a", "b", "c")
	fight := func(at int64, ids ...string) {
		for _, id := range ids {
			p.goes(id, at, "G1_15", "7"+ids[0])
			p.do(id, at+200, Event{Kind: "counters", Add: map[string]int64{"play_s": 200}})
		}
		for _, id := range ids {
			if p.g.Member(id).P.ActBest < 2 {
				p.next(id, at+300, "G2_1", 2, true)
			} else {
				p.goes(id, at+300, "G2_1", "x"+id)
			}
		}
	}
	for _, id := range []string{"a", "b", "c"} {
		p.member(id, "Hero"+id)
		p.do(id, morning, Event{Kind: "act", AreaID: "G1_1", Part: "act", N: 1})
	}
	fight(morning+1000, "a", "b")
	fight(morning+5000, "c", "a")
	for _, id := range []string{"a", "b", "c"} {
		p.do(id, morning+9000, Event{Kind: "session_end"})
	}
	st := p.g.StatsFor(StatsQuery{Now: morning + 10000})
	for id, want := range map[string]ActBoss{"a": {"together", []string{"b"}}, "b": {"together", []string{"a"}}, "c": {"help", []string{"a"}}} {
		if got := playerOf(st, id).ActBosses["1"]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", id, got, want)
		}
	}
	if want := []Pair{{"a", "b", 300}, {"a", "c", 300}}; !reflect.DeepEqual(st.Pages.Together, want) {
		t.Errorf("together %+v", st.Pages.Together)
	}
}

// The crew's milestones: those it has, whenever, and how far it is with the others. Everybody in the endgame is one,
// also for a crew that did not note when.
func TestMilestones(t *testing.T) {
	p := newParty(t, "a", "b", "never")
	p.member("a", "HeroA")
	p.member("b", "HeroB")
	run := func(id string, at int64, lvl int) {
		p.do(id, at, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: lvl, Value: 100})
	}
	for _, id := range []string{"a", "b"} {
		p.do(id, morning, Event{Kind: "counters", Add: map[string]int64{"play_s": 100}})
		p.do(id, morning, Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2})
	}
	p.do("a", morning+10, Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"})
	run("a", morning+100, 71)
	pages := func() *Pages { return p.g.StatsFor(StatsQuery{Now: morning + 9999, Since: morning + 5000}).Pages }
	pg := pages()
	open := map[string]triggers.Mile{}
	for _, x := range pg.MilesOpen {
		open[x.Key] = x
	}
	if len(pg.Milestones) != 2 || open["lvl75"] != (triggers.Mile{Key: "lvl75", Have: 71, Need: 75}) || open["maps50"].Have != 1 || open["clean15"].Have != 1 ||
		open["endall"] != (triggers.Mile{Key: "endall", Have: 1, Need: 2}) || len(open) != 12 {
		t.Errorf("has %+v, open %+v", pg.Milestones, pg.MilesOpen)
	}
	p.do("b", morning+500, Event{Kind: "act", AreaID: "MapCrypt", Part: "endgame"})
	want := Milestone{Key: "endall", Account: "b", At: morning + 500}
	if pg := pages(); !slices.Contains(pg.Milestones, want) || len(pg.MilesOpen) != 11 {
		t.Errorf("all there: %+v", pg.Milestones)
	}
	noted := len(p.g.Crew.History.Miles)
	p.g.Crew.History.Miles = slices.DeleteFunc(p.g.Crew.History.Miles, func(r MileRec) bool { return r.Key == "endall" })
	if noted-len(p.g.Crew.History.Miles) != 1 {
		t.Error("everybody in the endgame was not noted")
	}
	if pg := pages(); !slices.Contains(pg.Milestones, want) || len(pg.MilesOpen) != 11 {
		t.Errorf("not noted: %+v", pg.Milestones)
	}
}

// The list of messages names everything that was new, also what gets no card.
func TestNews(t *testing.T) {
	p := newParty(t, "a", "b")
	p.member("a", "Hero")
	p.member("b", "HeroB")
	news := func(id string, at int64, e Event) []News {
		var out []News
		if it := p.g.Apply(p.g.Member(id), e, at, true, nil); it != nil {
			for _, n := range it.News {
				if n.Kind != "title" && n.Kind != "mile" {
					out = append(out, n)
				}
			}
		}
		return out
	}
	m := func(area string, lvl int, secs int64) Event {
		return Event{Kind: "map", Area: area, AreaID: "Map" + area, AreaLevel: lvl, Value: secs}
	}
	lost := m("Bog", 70, 100)
	lost.Deaths, lost.Lost, lost.Boss = 1, true, "The Bodach"
	lost.BossDied = []string{"hero"}
	won := m("Bog", 70, 100)
	won.Boss, won.BossDied = "The Bodach", []string{"Friend"}
	for i, c := range []struct {
		who  string
		e    Event
		want []News
	}{
		{"b", Event{Kind: "level", Character: "HeroB", Class: "Monk", Level: 20}, nil},
		{"a", Event{Kind: "act", AreaID: "G1_1", Part: "act", N: 1}, nil},
		{"b", Event{Kind: "act", AreaID: "G2_1", Part: "act", N: 2}, nil},
		{"a", Event{Kind: "act", AreaID: "G3_1", Part: "act", N: 3}, []News{{Kind: "overtook", Who: []string{"b"}}}},
		{"a", Event{Kind: "level", Character: "Hero", Class: "Warrior", Level: 60}, nil},
		{"a", Event{Kind: "level", Character: "Hero", Class: "Titan", Level: 61}, []News{{Kind: "ascend", ID: "Titan"}}},
		{"a", m("Crypt", 70, 200), nil},
		{"a", m("Crypt", 70, 200), nil},
		{"a", m("Crypt", 72, 150), []News{{Kind: "tier", N: 8}, {Kind: "best", N: 150, Was: 200}}},
		{"a", m("UniqueVault", 70, 100), []News{{Kind: "unique"}}},
		{"a", lost, []News{{Kind: "lost"}}},
		{"a", won, []News{{Kind: "boss", ID: "The Bodach"}}},
	} {
		if got := news(c.who, morning+int64(i)*1000, c.e); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d: %+v, want %+v", i, got, c.want)
		}
	}
	if ms := p.g.Member("a").P.Maps; ms.Bosses != 1 || playerOf(p.g.StatsFor(StatsQuery{Now: morning}), "a").MapBosses != 1 {
		t.Errorf("bosses beaten: %d", ms.Bosses)
	}
	at := morning + 100000
	for i := 1; i <= 25; i++ {
		got := news("b", at+int64(i)*1000, m("Crypt", 70, 300))
		if i == 25 != hasNews(got, "clean", 25) {
			t.Errorf("run %d without dying: %+v", i, got)
		}
	}
	for i := 1; i <= 250; i++ {
		got := news("b", at+100000+int64(i)*1000, Event{Kind: "death", Character: "HeroB"})
		if i == 250 != hasNews(got, "crew", 250) {
			t.Fatalf("death %d of the crew: %+v", i, got)
		}
	}
}

func hasNews(l []News, kind string, n int) bool {
	return slices.ContainsFunc(l, func(x News) bool { return x.Kind == kind && x.N == n })
}

// A secret title is news for its holder only: neither its ID nor that there was one reaches anybody else.
func TestSecretNews(t *testing.T) {
	secret, open := "", ""
	for _, x := range titles.All {
		if x.Secret && secret == "" {
			secret = x.ID
		}
		if !x.Secret && open == "" {
			open = x.ID
		}
	}
	feed := []FeedItem{
		{Account: "a", Kind: "title", News: []News{{Kind: "title", ID: secret}}},
		{Account: "a", Kind: "title", News: []News{{Kind: "title", ID: secret}, {Kind: "title", ID: open}}},
		{Account: "a", Kind: "map", News: []News{{Kind: "lost"}, {Kind: "title", ID: secret}, {Kind: "title", ID: "no such title"}}},
	}
	see := func(viewer string) (out []string) {
		for _, f := range FeedView(feed, func(id string) string { return id }, viewer) {
			s := f.Kind
			for _, n := range f.News {
				s += " " + n.Kind + ":" + n.ID
			}
			out = append(out, s)
		}
		return out
	}
	others := []string{"title title:" + open, "map lost:"}
	if got := see("b"); !slices.Equal(got, others) {
		t.Errorf("another player sees %q", got)
	}
	if got := see(""); !slices.Equal(got, others) {
		t.Errorf("a stream sees %q", got)
	}
	if got := see("a"); len(got) != 3 || got[0] != "title title:"+secret {
		t.Errorf("the holder sees %q", got)
	}
	if len(feed[2].News) != 3 {
		t.Error("looking at it changed the history")
	}
}

// The log of map runs: newest first, a part at a time without a gap or a double, for one player or all, and only
// of those in the crew.
func TestMapLog(t *testing.T) {
	p := newParty(t, "a", "b", "gone")
	for i := range int64(120) {
		id := []string{"a", "b", "gone"}[i%3]
		p.do(id, morning+i/4*100, Event{Kind: "map", Area: fmt.Sprint("M", i), AreaID: "MapUniqueX", AreaLevel: 70, Value: 100 + i}) // four at a time
	}
	p.g.Member("gone").Gone = true
	page := func(who string, n int) (all []MapRow) {
		q := MapQuery{Account: who, N: n}
		for range 100 {
			l := p.g.MapLog(q)
			all = append(all, l.Maps...)
			if !l.More {
				return all
			}
			q.Before = l.Maps[len(l.Maps)-1].At
		}
		t.Fatal("never ends")
		return nil
	}
	for _, n := range []int{1, 7, 50, 1000} {
		all, seen := page("", n), map[string]bool{}
		for i, r := range all {
			if seen[r.Map] || i > 0 && r.At > all[i-1].At || r.Account == "gone" || !r.Unique || r.Lvl != 70 {
				t.Fatalf("%d at a time, row %d: %+v", n, i, r)
			}
			seen[r.Map] = true
		}
		if len(all) != 80 || len(page("a", n)) != 40 || len(page("gone", n)) != 0 || len(page("nobody", n)) != 0 {
			t.Errorf("%d at a time: %d runs, of a %d", n, len(all), len(page("a", n)))
		}
	}
	if l := p.g.MapLog(MapQuery{N: 0}); len(l.Maps) == 0 || len(l.Maps) > 4 || !l.More {
		t.Errorf("at least one: %d", len(l.Maps))
	}
	if l := (&Game{}).MapLog(MapQuery{N: 5}); l.Maps == nil || l.More {
		t.Errorf("without a crew: %+v", l)
	}
}

// A map's boss counts once per run: also when it won at first and was beaten on the way back in, and not again when
// the player goes back in after beating it.
func TestMapBossOnce(t *testing.T) {
	p := newParty(t, "a")
	p.member("a", "Hero")
	at := morning
	part := func(seed, boss string, died ...string) {
		at += 1000
		p.do("a", at, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 70, Seed: seed, Value: 100, Boss: boss, BossDied: died})
	}
	want := func(what string, beaten int, last string) {
		t.Helper()
		l := p.g.MapLog(MapQuery{N: 1}).Maps[0]
		if n := p.g.Member("a").P.Maps.Bosses; n != beaten || l.Boss != last {
			t.Errorf("%s: %d beaten, the last run's %q", what, n, l.Boss)
		}
	}
	part("1", "The Bodach", "Hero")
	want("lost to it", 0, "")
	part("1", "The Bodach")
	want("beaten on the way back in", 1, "The Bodach")
	part("1", "The Bodach", "Hero")
	want("back in once more", 1, "The Bodach")
	part("2", "")
	want("a map without a word", 1, "")
}

// The page "Kurioses" and where the endgame's time goes: over all the time, whatever the time asked for.
func TestOddNumbers(t *testing.T) {
	p := newParty(t, "a", "b")
	p.member("a", "Hero")
	add := map[string]int64{"play_s": 9000, "keys": 4, "disconnects": 2, "endgame_other_s": 1000, "endgame_hideout_s": 600, "endgame_town_s": 250, "endgame_camp_s": 50}
	odd := map[string]int64{}
	for i, k := range []string{"craftfail", "invfull", "locked", "respawnerr", "omens", "achievements", "identified", "trades", "alttab", "loading_n", "loading_ms"} {
		add[k], odd[k] = int64(i+1), int64(i+1)
	}
	p.do("a", morning, Event{Kind: "counters", Add: add})
	p.do("a", morning+3*3600, Event{Kind: "death", Character: "Hero", AreaID: "G1_1"}) // in the campaign
	p.do("a", morning+3*3600+100, Event{Kind: "map", Area: "Crypt", AreaID: "MapCrypt", AreaLevel: 70, Value: 400})
	p.do("a", morning+86400+23*3600, Event{Kind: "map", Area: "Bog", AreaID: "MapBog", AreaLevel: 70, Value: 300})
	for _, at := range []int64{0, 100, 5000} {
		p.do("a", morning+at, Event{Kind: "crash", Reason: "hang"})
	}
	p.do("a", morning+9000, Event{Kind: "crash", Reason: "file"})

	for _, since := range []int64{0, morning + 86400} {
		st := p.g.StatsFor(StatsQuery{Now: morning + 2*86400, Since: since, TZ: 120}) // two hours east of UTC
		a, b := playerOf(st, "a"), playerOf(st, "b")
		if want := (EndTime{Maps: 700, Hideout: 600, Town: 250, Camp: 50, Other: 100}); a.EndTime != want || a.EndgameSecs != 1700 {
			t.Errorf("since %d: %+v of %d s", since, a.EndTime, a.EndgameSecs)
		}
		if !reflect.DeepEqual(a.Counters, odd) {
			t.Errorf("since %d: counters %v", since, a.Counters)
		}
		if want := (CrashInfo{Reasons: map[string]int{"hang": 3, "file": 1}, HourMax: 2, Disconnects: 2}); !reflect.DeepEqual(a.Crash, want) {
			t.Errorf("since %d: crashes %+v", since, a.Crash)
		}
		var hours Hours
		hours.Deaths[5], hours.Maps[5], hours.Maps[1] = 1, 1, 1
		if a.Hours != hours {
			t.Errorf("since %d: hours %+v", since, a.Hours)
		}
		if b.EndTime != (EndTime{}) || b.Hours != (Hours{}) || len(b.Counters) != len(odd) || b.Counters["trades"] != 0 || b.Crash.Reasons == nil {
			t.Errorf("who never played: %+v", b.PagePlayer)
		}
		a.Crash.Reasons["hang"] = 99 // the answer is a copy
	}
	// Parts that are more than their sum (an app's reports came in pieces) do not take from the rest.
	p.do("b", morning, Event{Kind: "counters", Add: map[string]int64{"endgame_other_s": 10, "endgame_town_s": 30}})
	if b := playerOf(p.g.StatsFor(StatsQuery{Now: morning + 9}), "b"); b.EndTime != (EndTime{Town: 30}) {
		t.Errorf("more in parts than in all: %+v", b.EndTime)
	}
	raw, _ := json.Marshal(playerOf(p.g.StatsFor(StatsQuery{Now: morning + 9}), "b"))
	for _, k := range []string{`"end_time":{"maps":0,"hideout":0,"town":30,"camp":0,"other":0}`, `"crash":{"reasons":{},"hour_max":0,"disconnects":0}`, `"hours":{"maps":[0,`, `"loading_ms":0`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("%s is not in the answer", k)
		}
	}
}
