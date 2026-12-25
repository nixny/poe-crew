package crewstate

import (
	"strings"

	"poecrew/titles"
	"poecrew/triggers"
)

// maxAreas bounds the deaths kept per area (title "Stammplatz"); a new area beyond it is not counted.
const maxAreas = 400

// maxNames bounds the short lists an event or a player has: whoever sends more made it up.
const maxNames = 50

// fastestMin: a clean run shorter than this does not count as the fastest (a map left at once).
const fastestMin = 20

// TitleValues are the player's numbers for the titles (package titles: Stat), the same with or without a server.
func (m *Member) TitleValues() map[string]int {
	p := m.P
	level, played := 0, int64(0)
	for _, ch := range m.Chars {
		level = max(level, ch.Level)
		played += ch.Played
	}
	area := 0
	for _, n := range p.AreaDeaths {
		area = max(area, n)
	}
	ms := p.Maps
	c := func(k string) int { return int(min(p.Counters[k], 1<<31-1)) }
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	together, most := int64(0), int64(0)
	for _, s := range p.Together {
		together, most = together+s, max(most, s)
	}
	helpedBy := 0
	for _, b := range p.Bosses {
		helpedBy += flag(len(b.Help) > 0)
	}
	return map[string]int{
		// from the app's counters ("counters" events, version 1's names)
		"identified": c("identified"), "trades": c("trades"), "craft_fails": c("craftfail"), "inventory_full": c("invfull"),
		"locked_doors": c("locked"), "respawn_early": c("respawnerr"), "omens": c("omens"), "achievements": c("achievements"),
		"disconnects": c("disconnects"), "loads": c("loading_n"), "alt_tab": c("alttab"), "fun_sounds": c("fun_hits"),
		"hideout_h": c("endgame_hideout_s") / 3600, "town_h": c("endgame_town_s") / 3600, "camp_h": c("endgame_camp_s") / 3600,
		"afk_longest": c("afk_max_s"), "afk_total": c("afk_s"), "controller": c("input_pad_s"),
		"deaths": m.Deaths(), "death_streak": p.StreakBest, "area_deaths": area, "play_h": int(played / 3600),
		"level": level, "maps": ms.Total, "map_fastest": ms.Fastest, "map_slowest": ms.Slowest,
		"map_clean_streak": ms.CleanBest, "map_death_streak": ms.DeathBest, "maps_lost": ms.Lost,
		"maps_lost_streak": ms.LostBest, "map_ahead": ms.AheadBest, "crashes": p.Crashes,
		"crash_hour": p.CrashHourMax, "crash_desync": p.CrashReasons["desync"], "crash_graphics": p.CrashReasons["graphics"],
		"fun_kinds": len(p.FunGot), "streak_playlists": p.StreakLists, "all_playlists": flag(p.AllLists), "map_playlists": p.MapLists,
		"together_h": int(together / 3600), "together_one_h": int(most / 3600),
		"bosses_helped_by": helpedBy, "bosses_helped": p.Helped, "bosses_alone": flag(p.alone()),
	}
}

// Award gives the player the titles their numbers reach now, at time at (negative: at the latest then). It returns
// the new ones.
func (m *Member) Award(at int64) []string {
	got := titles.Reached(m.TitleValues(), m.P.Titles)
	if len(got) == 0 {
		return nil
	}
	if m.P.Titles == nil {
		m.P.Titles = map[string]int64{}
	}
	for _, id := range got {
		m.P.Titles[id] = at
	}
	return got
}

// titleCard is the card for the rarest of the titles just reached; a secret one plays only for its holder.
func titleCard(m *Member, ids []string) triggers.Card {
	var best titles.Title
	for _, id := range ids {
		if t, ok := titles.ByID(id); ok && t.Rank() > best.Rank() {
			best = t
		}
	}
	c := triggers.Card{Kind: "title", TitleID: best.ID, Title: best.V1, Rarity: best.Rarity, Icon: best.Icon}
	if best.Secret {
		c.For = m.ID
	}
	return c
}

// PublicTitles are a player's titles as the others see them: without the secret ones.
func PublicTitles(have map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for id, at := range have {
		if t, ok := titles.ByID(id); ok && !t.Secret {
			out[id] = at
		}
	}
	return out
}

// PublicValues are a player's numbers for the progress of titles, without those only secret titles use.
func (m *Member) PublicValues() map[string]int {
	out := m.TitleValues()
	for s := range titles.SecretStat {
		delete(out, s)
	}
	return out
}

// find is the member's character of that name, without adding one.
func (m *Member) find(name string) *Character {
	for _, ch := range m.Chars {
		if name != "" && strings.EqualFold(ch.Name, name) {
			return ch
		}
	}
	return nil
}
