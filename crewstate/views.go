package crewstate

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"poecrew/media"
	"poecrew/titles"
	"poecrew/triggers"
)

// The answers of the crew pages (/api/v2/me, /crew, /crew/stats, /crew/feed, /crew/media). The server and an app
// without a server fill the same types, so the dashboard shows either without knowing which it talks to.

// ── /api/v2/crew/stats ───────────────────────────────────────────────────────

// Stats is the answer of /api/v2/crew/stats: the crew's visible characters with their history (comparison page),
// each player's place in the campaign and endgame numbers, the map crowns and the crew's best times.
type Stats struct {
	Characters []StatsChar         `json:"characters"`
	Players    []StatsPlayer       `json:"players"`
	Crowns     map[string][]string `json:"crowns"`
	MapBest    []MapBest           `json:"map_best"`
	*Pages                         // the pages' crew-wide numbers (StatsFor), at the top level
}

// StatsChar is one character on the comparison page.
type StatsChar struct {
	Account  string         `json:"account"`
	Player   string         `json:"player"`
	Name     string         `json:"name"`
	Class    string         `json:"class,omitempty"`
	Main     bool           `json:"main,omitempty"`
	Level    int            `json:"level,omitempty"`
	Deaths   int            `json:"deaths"`
	Played   int64          `json:"played,omitempty"`
	LevelAt  []int64        `json:"level_at,omitempty"`
	DeathsBy map[string]int `json:"deaths_by,omitempty"`
}

// StatsPlayer is one player's place in the campaign and endgame numbers (pages Kampagne, Endgame, Könige).
type StatsPlayer struct {
	Account string   `json:"account"`
	Name    string   `json:"name"`
	Rank    int      `json:"rank,omitempty"`
	Maps    MapStats `json:"maps"`
	// Titles reached (ID → when, negative: at the latest then) and the numbers they count (package titles: Stat),
	// for the progress of the others.
	Titles      map[string]int64 `json:"titles"`
	Values      map[string]int   `json:"values"`
	Title       string           `json:"title,omitempty"` // shown at the name (package titles: Shown)
	HasPlayed   bool             `json:"has_played"`      // false: counts in no ranking (Member.Played)
	*PagePlayer                  // the pages' numbers per player (StatsFor), at this level
}

// MapBest is the crew's best time on one map.
type MapBest struct {
	Map  string `json:"map"`
	Secs int    `json:"secs"`
	By   string `json:"by,omitempty"`
}

// Stats returns the crew's statistics: current members by name, their visible characters.
func (g *Game) Stats() Stats {
	out := Stats{Characters: []StatsChar{}, Players: []StatsPlayer{}, MapBest: []MapBest{}}
	ms := g.current()
	for _, m := range ms {
		for _, ch := range m.Chars {
			if ch.Hidden {
				continue
			}
			out.Characters = append(out.Characters, StatsChar{Account: m.ID, Player: m.Name, Name: ch.Name, Class: ch.Class,
				Main: ch.Main, Level: ch.Level, Deaths: ch.Deaths, Played: ch.Played, LevelAt: slices.Clone(ch.LevelAt), DeathsBy: maps.Clone(ch.DeathsBy)})
		}
	}
	for _, m := range ms {
		mp := m.P.Maps
		mp.ListName = ""
		out.Players = append(out.Players, StatsPlayer{Account: m.ID, Name: m.Name, Rank: m.P.ActBest, Maps: mp,
			Titles: PublicTitles(m.P.Titles), Values: m.PublicValues(), Title: titles.Shown(m.P.TitleChosen, m.P.Titles),
			HasPlayed: m.Played()})
	}
	out.Crowns = g.Crowns()
	if g.Crew != nil {
		for area, secs := range g.Crew.MapBest {
			b := MapBest{Map: area, Secs: secs}
			if o := g.Member(g.Crew.MapBestBy[area]); o != nil && !o.Gone {
				b.By = o.Name
			}
			out.MapBest = append(out.MapBest, b)
		}
	}
	sort.Slice(out.MapBest, func(i, j int) bool {
		if out.MapBest[i].Secs != out.MapBest[j].Secs {
			return out.MapBest[i].Secs < out.MapBest[j].Secs
		}
		return out.MapBest[i].Map < out.MapBest[j].Map
	})
	return out
}

// current lists the members still in the crew, by name.
func (g *Game) current() []*Member {
	var ms []*Member
	for _, m := range g.Members {
		if !m.Gone {
			ms = append(ms, m)
		}
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].Name != ms[j].Name {
			return ms[i].Name < ms[j].Name
		}
		return ms[i].ID < ms[j].ID
	})
	return ms
}

// ── /api/v2/crew/feed ────────────────────────────────────────────────────────

// FeedMax is how many entries a crew's history keeps.
const FeedMax = 200

// FeedEntry is one entry of /api/v2/crew/feed ({"feed": [...]}, oldest first): the history entry with the
// player's current name.
type FeedEntry struct {
	FeedItem
	Name string `json:"name"`
}

// FeedView adds the players' names to the history entries, as viewer sees them: a secret title's card only for its
// holder ("" = nobody's: the OBS view).
func FeedView(items []FeedItem, name func(id string) string, viewer string) []FeedEntry {
	out := make([]FeedEntry, 0, len(items))
	for _, f := range items {
		if f, ok := f.For(viewer); ok {
			out = append(out, FeedEntry{f, name(f.Account)})
		}
	}
	return out
}

// For is the entry as viewer sees it: secret titles only for their holder. ok: there is something to see.
func (f FeedItem) For(viewer string) (_ FeedItem, ok bool) {
	f.Cards = VisibleCards(f.Cards, viewer)
	secret := func(n News) bool {
		t, known := titles.ByID(n.ID)
		return n.Kind == "title" && f.Account != viewer && (!known || t.Secret)
	}
	if slices.ContainsFunc(f.News, secret) {
		f.News = slices.DeleteFunc(slices.Clone(f.News), secret)
	}
	return f, f.Kind != "title" || len(f.News) > 0
}

// VisibleCards leaves out the secret title cards of others.
func VisibleCards(cs []triggers.Card, viewer string) []triggers.Card {
	keep := true
	for _, c := range cs {
		if c.Kind == "title" && c.For != "" && c.For != viewer {
			keep = false
		}
	}
	if keep {
		return cs
	}
	out := make([]triggers.Card, 0, len(cs))
	for _, c := range cs {
		if !(c.Kind == "title" && c.For != "" && c.For != viewer) {
			out = append(out, c)
		}
	}
	return out
}

// ── /api/v2/me ───────────────────────────────────────────────────────────────

// Me is the answer of /api/v2/me: the caller's profile.
type Me struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	NameChangeFrom int64        `json:"name_change_from"` // 0: the name can be changed now
	Lang           string       `json:"lang"`
	Avatar         string       `json:"avatar"`
	Level          int          `json:"level"` // main character's (else the highest) level, for the picture's frame
	Rank           int          `json:"rank"`
	OwnAvatar      bool         `json:"own_avatar"`
	Discord        bool         `json:"discord"`
	Crew           *MeCrew      `json:"crew"`
	CrewOut        *CrewOut     `json:"crew_out,omitempty"` // why the player is in no crew any more, until they have seen it
	Characters     []*Character `json:"characters"`
	Suggested      []*Character `json:"suggested"`
	Operator       bool         `json:"operator"`
	CanCreateCrew  bool         `json:"can_create_crew"`
	DiscordID      string       `json:"discord_id"`
	Session        string       `json:"session"` // web, app
	V1Open         bool         `json:"v1_open"` // a 1.x crew waits for its players: offer taking over
	V1             bool         `json:"v1"`
	// Titles: all the caller has, secret ones too (only here); the chosen one and the one shown at the name.
	Titles      map[string]int64 `json:"titles"`
	TitleChosen string           `json:"title_chosen"`
	Title       string           `json:"title"`
	// SecretTitles: the full entries of the caller's own secret titles (name, text, hint), only here.
	SecretTitles []titles.Title `json:"secret_titles"`
}

// MeCrew is the caller's crew in /api/v2/me.
type MeCrew struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Blocked bool   `json:"blocked"`
	// Rev says whether the crew changed (members, their roles, names and pictures, the crew's name, the join code):
	// another text means load it again. /api/v2/crew/feed has the same one.
	Rev string `json:"rev"`
}

// CrewOut tells a player that they are out of their crew without having left it.
type CrewOut struct {
	Name string `json:"name"` // the crew's
	Why  string `json:"why"`  // removed (by the creator), deleted (by the creator), inactive (nobody played for long)
	At   int64  `json:"at"`
}

// MainLevel is the level of the main character, else the highest, of the visible characters.
func MainLevel(chars []*Character) int {
	if ch := ShownChar(chars); ch != nil {
		return ch.Level
	}
	return 0
}

// ShownChar is the character that stands for the player: the main character, else the visible one with the highest
// level (the first of equal ones); nil when all are hidden.
func ShownChar(chars []*Character) *Character {
	var best *Character
	for _, ch := range chars {
		if ch.Hidden {
			continue
		}
		if ch.Main {
			return ch
		}
		if best == nil || ch.Level > best.Level {
			best = ch
		}
	}
	return best
}

// ── /api/v2/crew ─────────────────────────────────────────────────────────────

// CrewInfo is the crew in the answer of /api/v2/crew ({"crew": …}, null without a crew).
type CrewInfo struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Created          int64        `json:"created"`
	MyRole           string       `json:"my_role"`
	Members          []MemberView `json:"members"`
	MaxMembers       int          `json:"max_members"`
	Blocked          bool         `json:"blocked"`
	InactiveDeleteAt int64        `json:"inactive_delete_at,omitempty"` // nobody played for long: deleted then
	// StdOff: the parts of what the app brings along that the crew switched off, "sounds", "gifs", "lines" (package
	// media). NoStandard: all of them, for apps from before there were three switches. Always sent: a server that does
	// not know a setting leaves it out.
	StdOff     []string `json:"std_off"`
	NoStandard bool     `json:"no_standard"`
}

// MemberView is one member in the crew's list.
type MemberView struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Role       string          `json:"role"`
	Joined     int64           `json:"joined"`
	LastSeen   int64           `json:"last_seen"`
	Avatar     string          `json:"avatar,omitempty"`
	Characters []CharacterView `json:"characters"`
	AppVersion string          `json:"app_version,omitempty"` // only filled for admins
	Unclaimed  bool            `json:"unclaimed,omitempty"`   // from version 1, not taken over by its player yet
	Status     string          `json:"status"`                // live (the game runs), off (design: chips)
	Area       string          `json:"area,omitempty"`        // where they last were in the game
	Rank       int             `json:"rank,omitempty"`        // furthest place in the campaign (package gameplay)
	Level      int             `json:"level,omitempty"`       // level of the main (or highest) character
	Title      string          `json:"title,omitempty"`       // shown at the name (package titles: Shown)
}

// CharacterView is one visible character in the crew's list.
type CharacterView struct {
	Name     string `json:"name"`
	Class    string `json:"class,omitempty"`
	Level    int    `json:"level,omitempty"`
	Main     bool   `json:"main,omitempty"`
	BuildURL string `json:"build_url,omitempty"`
	Last     bool   `json:"last,omitempty"` // the one played last: a level-up or a death named it
	Now      bool   `json:"now,omitempty"`  // and the player was not back at the choice of characters since
}

// CharacterViews lists the visible characters and the level the crew list shows (main character's, else highest). last
// is the name of the one played last (Player.LastChar), sure whether it still is (Player.CharSure).
func CharacterViews(chars []*Character, last string, sure bool) ([]CharacterView, int) {
	out := []CharacterView{}
	for _, ch := range chars {
		if !ch.Hidden {
			is := last != "" && strings.EqualFold(ch.Name, last)
			out = append(out, CharacterView{ch.Name, ch.Class, ch.Level, ch.Main, ch.BuildURL, is, is && sure})
		}
	}
	return out, MainLevel(chars)
}

// RoleOrder sorts a crew list: the creator first, then the members by name.
func RoleOrder(ms []MemberView) {
	rank := map[string]int{"creator": 0, "member": 1}
	sort.SliceStable(ms, func(i, j int) bool {
		if rank[ms[i].Role] != rank[ms[j].Role] {
			return rank[ms[i].Role] < rank[ms[j].Role]
		}
		return ms[i].Name < ms[j].Name
	})
}

// ── /api/v2/crew/media ───────────────────────────────────────────────────────

// MediaList is the answer of /api/v2/crew/media.
type MediaList struct {
	Media  []MediaEntry                `json:"media"`
	Usage  map[string]map[string]int64 `json:"usage"` // per kind: count, bytes
	Used   int64                       `json:"used"`
	Quota  int64                       `json:"quota"`
	Themes []media.Theme               `json:"themes"`
	// Standard is what the crew changed about the files the app brings along (package media: std.go): id → "" for one it
	// took out, or the stage it put a GIF into. Always sent: a server that does not know them leaves it out.
	Standard map[string]string `json:"standard"`
}

// MediaEntry is one of the crew's files.
type MediaEntry struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Slot    string  `json:"slot"`
	Name    string  `json:"name"`
	Size    int64   `json:"size"`
	Seconds float64 `json:"seconds,omitempty"`
	URL     string  `json:"url"`
	By      string  `json:"by"`
	Created int64   `json:"created"`
	Blocked bool    `json:"blocked,omitempty"`
	Giphy   string  `json:"giphy,omitempty"` // a GIF kept by its id on Giphy: no file, so no address and no size
}

// GiphyEntries adds the crew's GIFs from Giphy to its list of files. name: a player's name.
func (l *MediaList) GiphyEntries(gifs []media.Giphy, name func(media.Giphy) string) {
	for _, g := range gifs {
		if !media.ValidSlot("gif", g.Slot) {
			continue // a newer version's list
		}
		l.Media = append(l.Media, MediaEntry{ID: g.ID(), Kind: "gif", Slot: g.Slot, Name: g.Name, By: name(g),
			Created: g.Created, Giphy: g.GIF})
		l.Usage["gif"]["count"]++
	}
}

// GiphyFiles are the same as the rules draw them.
func GiphyFiles(gifs []media.Giphy) []triggers.File {
	var out []triggers.File
	for _, g := range gifs {
		out = append(out, triggers.File{Sum: g.Sum(), Name: g.Name, List: g.Slot, Created: g.Created})
	}
	return out
}

// StdFiles are the standard files that play for a crew as the rules draw them: without those it switched off. They are
// older than anything of the crew's: in a list with one file, its own plays.
func StdFiles(changed map[string]string, off media.StdOff) []triggers.File {
	var out []triggers.File
	for slot, it := range media.StdIn(changed) {
		if gif := it.Kind == "gif"; gif && off.Has(media.StdGifs) || !gif && off.Has(media.StdSounds) {
			continue
		}
		out = append(out, triggers.File{Sum: it.Ref(), Name: it.ID, List: slot, Pos: it.Pos, Created: -1})
	}
	return out
}

// NewUsage returns an empty usage table with every kind of file (package media).
func NewUsage() map[string]map[string]int64 {
	u := map[string]map[string]int64{}
	for k := range media.Slots {
		u[k] = map[string]int64{"count": 0, "bytes": 0}
	}
	return u
}

// SortMedia puts the newest files first; several uploaded in the same second keep one order, by name.
func SortMedia(l []MediaEntry) {
	slices.SortFunc(l, func(a, b MediaEntry) int {
		return cmp.Or(cmp.Compare(b.Created, a.Created), strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
}

// ── /api/v2/obs/<token> ──────────────────────────────────────────────────────

// Obs is what the OBS page polls through its link (no login): the crew's players and latest history.
type Obs struct {
	Crew    string      `json:"crew"`
	Players []ObsPlayer `json:"players"`
	Feed    []ObsEntry  `json:"feed"`
	Now     int64       `json:"now"`
	OnlyMe  bool        `json:"only_me,omitempty"` // the link shows only the player who made it
	Odd     []ObsOdd    `json:"odd,omitempty"`     // curious numbers, one per kind that has any
}

// ObsOdd is a curious number and the player who leads it: one of Players, by the same name. Seconds or a count,
// depending on the kind; from which value on it is funny is for the page to decide.
type ObsOdd struct {
	Kind  string `json:"k"`
	Value int64  `json:"v"`
	Name  string `json:"name,omitempty"`
	Area  string `json:"area,omitempty"` // area: where the players shown died most, all of them together
}

// oddKinds are the curious numbers of a player, in the order the page gets them. The app reports all of them itself.
var oddKinds = []struct {
	kind string
	of   func(p *Player) int64
}{
	{"alttab", func(p *Player) int64 { return p.Counters["alttab"] }},
	{"afk", func(p *Player) int64 { return p.Counters["afk_max_s"] }}, // longest pause, seconds
	{"craft", func(p *Player) int64 { return p.Counters["craftfail"] }},
	{"crash", func(p *Player) int64 { return int64(p.Crashes) }},
	{"load", func(p *Player) int64 { return p.Counters["loading_ms"] / 1000 }}, // seconds
	{"streak", func(p *Player) int64 { return int64(p.StreakBest) }},
	{"home", func(p *Player) int64 { return p.Counters["endgame_hideout_s"] }}, // seconds
	{"door", func(p *Player) int64 { return p.Counters["locked"] }},
}

// odd gathers the curious numbers of these players. In a tie the first name in the alphabet leads: the page asks
// again and again, and the name must not jump.
func odd(ms []*Member) []ObsOdd {
	ms = slices.Clone(ms)
	sort.SliceStable(ms, func(i, j int) bool {
		return ms[i].Name < ms[j].Name || ms[i].Name == ms[j].Name && ms[i].ID < ms[j].ID
	})
	var out []ObsOdd
	for _, k := range oddKinds {
		best := ObsOdd{Kind: k.kind}
		for _, m := range ms {
			if v := k.of(m.P); v > best.Value {
				best.Value, best.Name = v, m.Name
			}
		}
		if best.Value > 0 {
			out = append(out, best)
		}
	}
	deaths := map[string]int64{}
	for _, m := range ms {
		for a, n := range m.P.AreaDeaths {
			deaths[a] += int64(n)
		}
	}
	worst := ObsOdd{Kind: "area"}
	for a, n := range deaths {
		if a != "" && (n > worst.Value || n == worst.Value && n > 0 && a < worst.Area) {
			worst.Value, worst.Area = n, a
		}
	}
	if worst.Value > 0 {
		out = append(out, worst)
	}
	return out
}

// ObsPlayer is one player on the OBS page: the main character and the deaths of the visible characters.
type ObsPlayer struct {
	Name      string `json:"name"`
	Character string `json:"character,omitempty"`
	Class     string `json:"class,omitempty"`
	Level     int    `json:"level,omitempty"`
	Deaths    int    `json:"deaths"`
	Rank      int    `json:"rank,omitempty"`     // the furthest place in the campaign (Place)
	RankNow   int    `json:"rank_now,omitempty"` // the one they were at last
	Avatar    string `json:"avatar,omitempty"`   // the player's picture (an address the OBS page can reach)
}

// ObsEntry is one entry of the history on the OBS page (without the cards).
type ObsEntry struct {
	At        int64  `json:"at"`
	Name      string `json:"name"`
	Character string `json:"character"`
	Kind      string `json:"kind"`
	Level     int    `json:"level"`
	Class     string `json:"class"`
	Area      string `json:"area"`
}

// ObsFeedMax is how many history entries the OBS page gets.
const ObsFeedMax = 30

// Obs returns the OBS page's data: the current members, most deaths first, and the newest history entries.
// only: just this player and their entries, nothing of the others ("" = the whole crew). avatar gives a member's
// picture address ("" for none).
func (g *Game) Obs(crew string, feed []FeedItem, now int64, only string, avatar func(m *Member) string) Obs {
	out := Obs{Crew: crew, Players: []ObsPlayer{}, Feed: []ObsEntry{}, Now: now, OnlyMe: only != ""}
	ms := g.current()
	if only != "" {
		ms = slices.DeleteFunc(ms, func(m *Member) bool { return m.ID != only })
		feed = slices.DeleteFunc(slices.Clone(feed), func(f FeedItem) bool { return f.Account != only })
	} else if slices.ContainsFunc(ms, (*Member).Played) { // its lists are rankings: only who played (a new crew shows everyone)
		ms = slices.DeleteFunc(ms, func(m *Member) bool { return !m.Played() })
	}
	out.Odd = odd(ms)
	for _, m := range ms {
		p := ObsPlayer{Name: m.Name}
		p.Rank, p.RankNow = m.Place()
		if avatar != nil {
			p.Avatar = avatar(m)
		}
		for _, ch := range m.Chars {
			if !ch.Hidden {
				p.Deaths += ch.Deaths
			}
		}
		if ch := ShownChar(m.Chars); ch != nil { // the main character, else the highest (as everywhere)
			p.Character, p.Class, p.Level = ch.Name, ch.Class, ch.Level
		}
		out.Players = append(out.Players, p)
	}
	sort.SliceStable(out.Players, func(i, j int) bool {
		if out.Players[i].Deaths != out.Players[j].Deaths {
			return out.Players[i].Deaths > out.Players[j].Deaths
		}
		return out.Players[i].Name < out.Players[j].Name
	})
	for _, f := range feed[max(len(feed)-ObsFeedMax, 0):] {
		name := ""
		if m := g.Member(f.Account); m != nil {
			name = m.Name
		}
		out.Feed = append(out.Feed, ObsEntry{At: f.At, Name: name, Character: f.Character, Kind: f.Kind, Level: f.Level,
			Class: f.Class, Area: f.Area})
	}
	return out
}

// ── /api/v2/crew/lines ───────────────────────────────────────────────────────

// LinesView is the answer of /api/v2/crew/lines: per theme of the media page (deaths, good) its groups
// of lines in a fixed order, the standard ones in the asked language and the crew's own ones.
type LinesView struct {
	Themes map[string][]LineGroup `json:"themes"`
}

// LineGroup is one group of lines.
type LineGroup struct {
	Group string     `json:"group"`          // roast, death, gen, fix, crew, streak, level (package triggers)
	How   string     `json:"how"`            // text key of how it is drawn: "lines.how.<group>"
	Own   bool       `json:"own"`            // own lines can be added
	Used  []string   `json:"used,omitempty"` // roast: the lines already heard in this round
	Items []LineItem `json:"items"`
}

// LineItem is one line.
type LineItem struct {
	ID   string `json:"id"`             // LineID of a standard line, "own:N" for an own one
	Mark int    `json:"mark,omitempty"` // the number it belongs to (35, 100, level 86, streak length …)
	Text string `json:"text"`
	Std  bool   `json:"std,omitempty"`
	Off  bool   `json:"off,omitempty"`
	OwnL bool   `json:"own,omitempty"`
}

// Lines builds the answer of /api/v2/crew/lines for the crew's choice ls, the roasts heard (Crew.RoastsUsed) and
// a language for the standard lines. solo: the player is alone (solo mode), so the lines that speak of a crew are not in
// the list, as they never come, and the ones for every 250th death are solo mode's own.
func Lines(ls *triggers.LineSet, used []int, lang string, solo bool) LinesView {
	texts := triggers.LineTexts(lang)
	if ls == nil {
		ls = &triggers.LineSet{}
	}
	off := map[string]bool{}
	for _, id := range ls.Off {
		off[id] = true
	}
	counts := ls
	if solo {
		counts = ls.Alone()
	}
	out := LinesView{Themes: map[string][]LineGroup{}}
	for _, g := range triggers.LineGroups {
		lg := LineGroup{Group: g, How: "lines.how." + g, Own: g != "fix", Items: []LineItem{}}
		var std []LineItem
		from := g
		if solo && g == "crew" {
			from = "crew_solo"
		}
		for id, t := range texts {
			pot, rest, _ := strings.Cut(id, "/")
			if pot != from || solo && triggers.NamesCrew(id) {
				continue
			}
			it := LineItem{ID: id, Text: t, Std: true, Off: off[id]}
			key, _, _ := strings.Cut(rest, "/")
			switch g {
			case "roast":
				it.Mark = 35
			case "gen":
				it.Mark = 1100
			case "crew":
				it.Mark = 250
			case "streak":
				n, _ := strconv.Atoi(key)
				it.Mark = n + 2
			default: // death, level, fix: the key is the number
				it.Mark, _ = strconv.Atoi(key)
			}
			std = append(std, it)
		}
		sort.Slice(std, func(i, j int) bool {
			if std[i].Mark != std[j].Mark {
				return std[i].Mark < std[j].Mark
			}
			return std[i].ID < std[j].ID
		})
		lg.Items = append(lg.Items, std...)
		for _, o := range ls.Own {
			if o.Group == g {
				lg.Items = append(lg.Items, LineItem{ID: "own:" + strconv.Itoa(o.N), Text: o.Text, OwnL: true})
			}
		}
		if g == "roast" {
			pool := triggers.RoastPool(counts)
			left := map[int]bool{}
			for _, i := range triggers.RoastsLeftIn(pool, used) {
				left[i] = true
			}
			for _, i := range pool {
				if !left[i] {
					if i >= triggers.OwnBase {
						lg.Used = append(lg.Used, "own:"+strconv.Itoa(i-triggers.OwnBase))
					} else {
						lg.Used = append(lg.Used, triggers.LineID("roast", "", i))
					}
				}
			}
		}
		th := triggers.LineTheme[g]
		out.Themes[th] = append(out.Themes[th], lg)
	}
	return out
}
