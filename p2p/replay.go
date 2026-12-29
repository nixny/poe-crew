package p2p

import (
	"maps"
	"sort"
	"strings"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/titles"
	"poecrew/triggers"
)

// A crew without a server keeps only the signed events. Its numbers and the cards of a new event come from a replay:
// every event again, in time order, through the same rules a server uses (package crewstate). The cards a replay
// meets were decided by the player's own app back then and travel in the event.

// replayed is the crew after a replay of its whole history.
type replayed struct {
	game   *crewstate.Game
	feed   []crewstate.FeedItem        // oldest first, at most 2 × crewstate.FeedMax
	stats  map[string]map[string]int64 // per player: latest value per chat command (kills, played …)
	lastAt map[string]int64            // per player: time of the newest event
	afk    map[string]bool             // per player: their newest event said "away from the keyboard"
	// Where the replay stands, so an event that comes after all others is applied on top (most do: the crew plays
	// now) instead of replaying everything again.
	at       int64            // time of the latest step
	late     bool             // an older event was put on top: good enough to decide the next card, not to show
	playerAt map[string]int64 // per player: time their last step counted at
}

// replay returns the crew after its whole history (package crewstate), kept until a record changes more than one
// new event on top can bring. The result is shared: callers only read it (decide works on a Clone). Caller holds
// s.mu.
func (s *Store) replay() *replayed {
	if s.rp != nil && !s.rp.late {
		return s.rp
	}
	rp := &replayed{game: &crewstate.Game{Crew: &crewstate.Crew{}, Lines: s.doc.Lines},
		stats: map[string]map[string]int64{}, lastAt: map[string]int64{}, playerAt: map[string]int64{}, afk: map[string]bool{}}
	if s.doc.StdOff.Has(media.StdLines) {
		rp.game.Lines = s.doc.Lines.OwnOnly()
	}
	for _, key := range sortedKeys(s.doc.Media) {
		it := s.doc.Media[key]
		if list := media.Now(ListOfKey(key)); list != "" {
			rp.game.Files = append(rp.game.Files, triggers.File{Sum: it.Sum, Name: it.Name, List: list, Created: it.Created})
		}
	}
	rp.game.Files = append(rp.game.Files, crewstate.GiphyFiles(s.doc.Giphy)...)
	rp.game.Files = append(rp.game.Files, crewstate.StdFiles(s.doc.Std, s.doc.StdOff)...)
	ids := map[string]bool{}
	for _, m := range s.doc.Members {
		ids[m.ID] = true
	}
	for id := range s.joins {
		ids[id] = true
	}
	for _, rm := range s.doc.Removed {
		ids[rm.ID] = true
	}
	events := s.shown()
	for id := range events {
		ids[id] = true
	}
	for _, id := range sortedKeys(ids) {
		m := &crewstate.Member{ID: id, Name: s.nameOf(id), P: &crewstate.Player{}, Gone: !s.here(id)}
		if pr, ok := s.profileOf(id); ok { // the characters the player listed, even before any event
			m.P.TitleChosen = pr.Title
			for _, c := range pr.Characters[:min(len(pr.Characters), maxListed)] {
				name := shown(c.Name)
				if name == "" || m.Char(name) != nil {
					continue
				}
				ch := &crewstate.Character{ID: name, Name: name, Main: c.Main, BuildURL: webLink(c.BuildURL),
					Hidden: c.Hidden, Char: crewstate.Char{Class: shown(c.Class)}}
				if c.Level > 0 && c.Level <= 100 { // the quiet start value; events count over it
					ch.Level = c.Level
				}
				m.Chars = append(m.Chars, ch)
			}
		}
		rp.game.Members = append(rp.game.Members, m)
	}
	// All events in time order. A player's own events keep their order (their numbers) even if the player's clock
	// went back: such an event counts at the time of the one before it.
	type step struct {
		at     int64
		player string
		seq    int
		r      Record
	}
	var steps []step
	for id, evs := range events {
		last := int64(0)
		for i, r := range evs {
			last = max(last, r.At)
			steps = append(steps, step{last, id, i, r})
		}
	}
	sort.Slice(steps, func(i, j int) bool {
		a, b := steps[i], steps[j]
		if a.at != b.at {
			return a.at < b.at
		}
		if a.player != b.player {
			return a.player < b.player
		}
		return a.seq < b.seq
	})
	early := map[string]int{}
	for _, st := range steps {
		if tooEarly(st.at) {
			early[st.player]++
		}
	}
	for _, st := range steps {
		n := len(rp.feed)
		rp.step(st.player, st.at, st.r)
		if tooEarly(st.at) {
			if early[st.player]--; early[st.player] >= maxEarly {
				rp.feed = rp.feed[:min(n, len(rp.feed))]
			}
		}
	}
	s.rp = rp
	return rp
}

// webLink is a player's link to their build as the pages may show it: to a web page, as a server checks it.
func webLink(u string) string {
	if !strings.HasPrefix(u, "https://") || len(u) > 300 || strings.ContainsAny(u, " <>\"") {
		return ""
	}
	return u
}

// step applies one recorded event that counts at time at.
func (rp *replayed) step(player string, at int64, r Record) {
	rp.at, rp.playerAt[player] = max(rp.at, at), at
	var e Event
	err := r.Decode(&e)
	if err == nil && e.Type == "past" { // read from the log later: it says nothing about now
		if m := rp.game.Member(player); m != nil {
			rp.game.Past(m, e.past(), at)
		}
		return
	}
	rp.lastAt[player] = max(rp.lastAt[player], r.At)
	if err != nil {
		return
	}
	rp.afk[player] = e.Type == "afk" && e.Value == 1 // anything else the player does means they are back
	m := rp.game.Member(player)
	if m == nil {
		return
	}
	if e.Type == "stat" && e.Stat != "" {
		if rp.stats[player] == nil {
			rp.stats[player] = map[string]int64{}
		}
		rp.stats[player][e.Stat] = e.Value
	}
	for _, ce := range gameEvents(e) {
		if it := rp.game.Apply(m, ce, at, false, e.Cards); it != nil {
			rp.feed = append(rp.feed, *it)
		}
	}
	if e.Type == "test" { // a file tried on the media page: history only, it counts nowhere (as on a server)
		rp.feed = append(rp.feed, crewstate.FeedItem{At: at, Account: player, Kind: "test", Area: e.Area, Cards: e.Cards})
	}
	if len(rp.feed) > 2*crewstate.FeedMax {
		rp.feed = append([]crewstate.FeedItem(nil), rp.feed[len(rp.feed)-crewstate.FeedMax:]...)
	}
}

// replayAdded brings the kept replay up to date with a new event of player: on top if it is not older than
// everything applied so far, else the next reader's replay starts over. Events of two players in the same second may so
// count in another order than a full replay puts them; that only decides which of two equal best times was first.
// Caller holds s.mu.
func (s *Store) replayAdded(player string, r Record) {
	rp := s.rp
	if rp == nil {
		return
	}
	at := max(r.At, rp.playerAt[player])
	if rp.game.Member(player) == nil {
		s.rp = nil
		return
	}
	// Older than what others did: whoever reads next replays everything. Until then it stays on top for decide, or an
	// app that is started after hours of playing would replay the whole history for every line it finds.
	rp.late = rp.late || at < rp.at
	rp.step(player, at, r)
}

// gameEvents turns a recorded event into the game log events the rules take (package crewstate).
func gameEvents(e Event) []crewstate.Event {
	switch e.Type {
	case "death", "level":
		return []crewstate.Event{{Kind: e.Type, Character: e.Character, Class: e.Class, Level: e.Level, Area: e.Area,
			AreaID: e.AreaID}}
	case "area":
		var out []crewstate.Event
		if e.AreaID != "" {
			out = append(out, crewstate.Event{Kind: "area_gen", AreaID: e.AreaID, Seed: e.Seed})
		}
		return append(out, crewstate.Event{Kind: "area_name", Area: e.Area})
	case "stat":
		switch e.Stat {
		case "played", "deaths", "login":
			return []crewstate.Event{{Kind: e.Stat, Value: e.Value}}
		}
	case "act":
		return []crewstate.Event{{Kind: "act", AreaID: e.AreaID, Area: e.Area, Part: e.Part, N: e.N}}
	case "map": // a map event keeps the area level in Level
		return []crewstate.Event{{Kind: "map", AreaID: e.AreaID, Seed: e.Seed, Area: e.Area, AreaLevel: e.Level, Value: e.Value,
			Deaths: e.Deaths, Lost: e.Lost, Died: e.Died, LostBy: e.LostBy, Boss: e.Boss, BossDied: e.BossDied, Continued: e.Continued}}
	case "session_end":
		return []crewstate.Event{{Kind: "session_end"}}
	case "crash":
		return []crewstate.Event{{Kind: "crash", Reason: e.Reason}}
	case "counters":
		return []crewstate.Event{{Kind: "counters", Add: e.Add, Max: e.Max}}
	}
	return nil
}

// profileOf returns a player's current profile. Caller holds s.mu.
func (s *Store) profileOf(id string) (Profile, bool) {
	var p Profile
	r, ok := s.profiles[id]
	if !ok || r.Decode(&p) != nil {
		return p, false
	}
	return p, true
}

// ── The crew pages, as a server answers them ─────────────────────────────────
//
// The app's local dashboard serves these under the server's paths, so the pages work the same with and without a
// server. pic and file make the addresses of pictures and crew files (the app serves them from its own copy).

// APIStats is the answer of /api/v2/crew/stats.
func (s *Store) APIStats(q crewstate.StatsQuery) crewstate.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replay().game.StatsFor(q)
}

// APIMaps is the answer of /api/v2/crew/maps.
func (s *Store) APIMaps(q crewstate.MapQuery) crewstate.MapLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replay().game.MapLog(q)
}

// APIFeed is the answer of /api/v2/crew/feed ({"feed": …}): the crew's latest history, oldest first.
func (s *Store) APIFeed(viewer string) []crewstate.FeedEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	feed := s.replay().feed
	if len(feed) > crewstate.FeedMax {
		feed = feed[len(feed)-crewstate.FeedMax:]
	}
	return crewstate.FeedView(feed, s.nameOf, viewer)
}

// Suggested are the characters to ask the player self about (crewstate: suggest).
func (s *Store) Suggested(self string) []*crewstate.Character {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.replay().game
	if m := g.Member(self); m != nil {
		return crewstate.CloneChars(g.SuggestedTo(m))
	}
	return []*crewstate.Character{}
}

// APIMe is the answer of /api/v2/me for the player self.
func (s *Store) APIMe(self string, pic func(sum string) string) crewstate.Me {
	s.mu.Lock()
	defer s.mu.Unlock()
	rp := s.replay()
	out := crewstate.Me{ID: self, Name: s.nameOf(self), Characters: []*crewstate.Character{},
		Suggested: []*crewstate.Character{}, Session: "app"}
	if m := rp.game.Member(self); m != nil {
		out.Rank = m.P.ActBest
		out.Level = crewstate.MainLevel(m.Chars)
		out.Characters = crewstate.CloneChars(m.Chars)
		out.Suggested = crewstate.CloneChars(rp.game.SuggestedTo(m))
		out.Titles = maps.Clone(m.P.Titles)
		out.TitleChosen, out.Title = m.P.TitleChosen, titles.Shown(m.P.TitleChosen, m.P.Titles)
	}
	if out.Titles == nil {
		out.Titles = map[string]int64{}
	}
	out.SecretTitles = titles.OwnSecret(out.Titles)
	if pr, ok := s.profileOf(self); ok {
		if validSum(pr.Pic) && pic != nil {
			out.Avatar, out.OwnAvatar = pic(pr.Pic), pr.DiscordID == ""
		}
		out.Discord = pr.DiscordID != ""
		out.DiscordID = pr.DiscordID
	}
	if s.doc.CrewID != "" && s.isMember(self) {
		out.Crew = &crewstate.MeCrew{ID: s.doc.CrewID, Name: s.doc.Name, Role: s.roleOf(self)}
	}
	return out
}

// MaxMembers is how many players a crew without a server takes, as many as a server's crew.
const MaxMembers = 20

// LiveFor: a player whose newest event is at most this old counts as playing (a crew without a server has no
// heartbeat; the app records an event at least at every area change, and an "afk" event (value 1 away, 0 back)
// when the player leaves or comes back to the keyboard, as the server's heartbeat says it).
const LiveFor = 6 * 60

// APICrew is the crew in the answer of /api/v2/crew ({"crew": …}), nil before the crew exists. now: unix seconds.
func (s *Store) APICrew(self string, now int64, pic func(sum string) string) *crewstate.CrewInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc.CrewID == "" {
		return nil
	}
	rp := s.replay()
	out := &crewstate.CrewInfo{ID: s.doc.CrewID, Name: s.doc.Name, Created: s.created(), MyRole: s.roleOf(self),
		MaxMembers: MaxMembers, Members: []crewstate.MemberView{}, StdOff: s.doc.StdOff.List(), NoStandard: s.doc.NoStandard}
	for _, m := range rp.game.Members {
		if m.Gone {
			continue
		}
		v := crewstate.MemberView{ID: m.ID, Name: m.Name, Role: s.roleOf(m.ID), Joined: s.joinedAt(m.ID),
			LastSeen: rp.lastAt[m.ID], Status: "off", Area: m.P.LastArea, Rank: m.P.ActBest,
			Title: titles.Shown(m.P.TitleChosen, m.P.Titles)}
		v.Characters, v.Level = crewstate.CharacterViews(m.Chars, m.P.LastChar, m.P.CharSure)
		if pr, ok := s.profileOf(m.ID); ok {
			if validSum(pr.Pic) && pic != nil {
				v.Avatar = pic(pr.Pic)
			}
			if self == s.doc.Creator { // the creator's diagnosis, as admins see it on a server
				v.AppVersion = pr.Version
			}
		}
		if t := rp.lastAt[m.ID]; t > 0 && now-t < LiveFor {
			v.Status = "live"
			if rp.afk[m.ID] {
				v.Status = "afk"
			}
		}
		out.Members = append(out.Members, v)
	}
	crewstate.RoleOrder(out.Members)
	return out
}

// APIMedia is the answer of /api/v2/crew/media. A crew without a server has no drafts: what the creator places
// plays at once. file makes a file's address from its fingerprint and extension.
func (s *Store) APIMedia(file func(sum, ext string) string) crewstate.MediaList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := crewstate.MediaList{Media: []crewstate.MediaEntry{}, Usage: crewstate.NewUsage(), Quota: media.Default.QuotaBytes,
		Themes: media.Themes, Standard: map[string]string{}}
	maps.Copy(out.Standard, s.doc.Std)
	for _, key := range sortedKeys(s.doc.Media) {
		it := s.doc.Media[key]
		list := media.Now(ListOfKey(key))
		if list == "" { // a newer version's list
			continue
		}
		e := crewstate.MediaEntry{ID: key, Kind: it.Kind, Slot: list, Name: it.Name, Size: it.Size,
			Seconds: it.Seconds, By: s.nameOf(s.placedBy(it.Created)), Created: it.Created}
		if file != nil {
			e.URL = file(it.Sum, it.Ext)
		}
		out.Media = append(out.Media, e)
		if u := out.Usage[it.Kind]; u != nil {
			u["count"]++
			u["bytes"] += it.Size
		}
		out.Used += it.Size
	}
	out.GiphyEntries(s.doc.Giphy, func(g media.Giphy) string { return s.nameOf(s.placedBy(g.Created)) })
	crewstate.SortMedia(out.Media)
	return out
}

// placedBy is who placed a file at this time: only the creator does, so it is who that was then (a crew can be handed
// over). The first version of the document from then on has the file, and its author. Caller holds s.mu.
func (s *Store) placedBy(at int64) string {
	for _, r := range s.chain {
		if r.At >= at {
			return r.Author
		}
	}
	return s.doc.Creator
}

// roleOf is a player's role: creator or member. Caller holds s.mu.
func (s *Store) roleOf(id string) string {
	if id == s.doc.Creator {
		return RoleCreator
	}
	return RoleMember
}

// joinedAt is when the player joined: the time of their join, 0 if unknown (the creator). Caller holds s.mu.
func (s *Store) joinedAt(id string) int64 {
	if r, ok := s.joins[id]; ok {
		return r.At
	}
	return 0
}

// created is when the crew was made: the time of its first document version, 0 if unknown. Caller holds s.mu.
func (s *Store) created() int64 {
	if len(s.chain) > 0 {
		return s.chain[0].At
	}
	return 0
}

// APIObs is the answer of /api/v2/obs/<token> (the OBS page on this PC) for a crew without a server. avatar makes
// the address of a member's picture from their ID and its fingerprint.
func (s *Store) APIObs(now int64, only string, avatar func(id, sum string) string) crewstate.Obs {
	s.mu.Lock()
	defer s.mu.Unlock()
	rp := s.replay()
	return rp.game.Obs(s.doc.Name, rp.feed, now, only, func(m *crewstate.Member) string {
		if pr, ok := s.profileOf(m.ID); ok && validSum(pr.Pic) && avatar != nil {
			return avatar(m.ID, pr.Pic)
		}
		return ""
	})
}

// PicOf returns the fingerprint of a current member's picture, or "".
func (s *Store) PicOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pr, ok := s.profileOf(id); ok && s.isMember(id) && validSum(pr.Pic) {
		return pr.Pic
	}
	return ""
}

// APILines is the answer of /api/v2/crew/lines: the crew's lines, the standard ones in lang.
func (s *Store) APILines(lang string) crewstate.LinesView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return crewstate.Lines(s.doc.Lines, s.replay().game.Crew.RoastsUsed, lang, false)
}
