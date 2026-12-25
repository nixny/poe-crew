// Package titles is the list of titles a player earns (as in version 1: 111 titles in 16 groups, rarity G S E L M)
// and the rule when one is reached. It only knows numbers by name (Stat); package crewstate counts them, the same
// on a server, in solo and in a crew without one, and remembers when each title was first reached.
package titles

// Group is a title category.
type Group struct {
	ID   string `json:"id"`
	V1   string `json:"v1"`   // its name in version 1 (German)
	Icon string `json:"icon"` // version 1's icon name
	Text string `json:"text"` // version 1's description (German); the apps translate by the ID
}

// Title is one title: reached when its number (Stat) is at least Target, or for the "fastest" ones at most Target.
type Title struct {
	ID     string `json:"id"`           // fixed for good: a changed Target leaves it (it is what players have)
	V1     string `json:"v1,omitempty"` // its name in version 1 (German), also the key of version 1's title_at
	Group  string `json:"group"`
	Rarity string `json:"rarity"` // G common, S rare, E epic, L legendary, M mythic
	Icon   string `json:"icon"`
	Text   string `json:"text,omitempty"` // what it takes (German, version 1)
	Stat   string `json:"stat,omitempty"`
	Target int    `json:"target,omitempty"`
	// Secret (design: "wirklich geheim", the 44 titles not in its public list): only its holder ever sees it, in
	// their own profile; never others, never a condition or progress, not choosable as the shown title, and its
	// card plays only for its holder. The public list (Public) leaves out everything but id, group, rarity, icon.
	Secret bool   `json:"secret,omitempty"`
	Hint   string `json:"hint,omitempty"` // version 1's teaser text (German)
	// English for the secret titles, which are in no language file (only their holder gets them, OwnSecret).
	NameEN string `json:"name_en,omitempty"`
	TextEN string `json:"text_en,omitempty"`
	HintEN string `json:"hint_en,omitempty"`
	// Counted: the number is counted in 2.0 so far. The others come only from version 1's data until the app
	// reports what they need (craft fails, trades, time in town …).
	Counted bool `json:"counted,omitempty"`
}

// Lower lists the numbers where less is better (a time): 0 means "none yet".
var Lower = map[string]bool{"map_fastest": true}

// Counted are the numbers package crewstate counts.
var Counted = map[string]bool{
	"deaths": true, "death_streak": true, "area_deaths": true, "play_h": true, "level": true,
	"maps": true, "map_fastest": true, "map_slowest": true, "map_clean_streak": true, "map_death_streak": true,
	"maps_lost": true, "maps_lost_streak": true, "map_ahead": true,
	"crashes": true, "crash_hour": true, "crash_desync": true, "crash_graphics": true,
	// from the app's counters (package crewstate: count)
	"identified": true, "trades": true, "craft_fails": true, "inventory_full": true, "locked_doors": true,
	"respawn_early": true, "omens": true, "achievements": true, "disconnects": true, "loads": true, "alt_tab": true,
	"fun_sounds": true, "hideout_h": true, "town_h": true, "camp_h": true, "afk_longest": true, "afk_total": true,
	"controller": true,
	"fun_kinds":  true, "streak_playlists": true, "all_playlists": true, "map_playlists": true,
	// played together (package crewstate: together.go)
	"together_h": true, "together_one_h": true, "bosses_helped_by": true, "bosses_helped": true, "bosses_alone": true,
}

func init() {
	for i := range All {
		All[i].Counted = Counted[All[i].Stat]
	}
}

// rarity orders G < S < E < L < M.
var rarity = map[string]int{"G": 1, "S": 2, "E": 3, "L": 4, "M": 5}

// Rank is a title's rarity as a number (G 1 … M 5).
func (t Title) Rank() int { return rarity[t.Rarity] }

// ByID finds a title.
func ByID(id string) (Title, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return Title{}, false
}

// Public is the list as everyone may see it: secret titles only with id, group, rarity and icon.
func Public() []Title {
	out := make([]Title, len(All))
	for i, t := range All {
		if t.Secret {
			t = Title{ID: t.ID, Group: t.Group, Rarity: t.Rarity, Icon: t.Icon, Secret: true}
		}
		out[i] = t
	}
	return out
}

// OwnSecret are the full entries of the secret titles a player has, for that player only (/api/v2/me).
func OwnSecret(have map[string]int64) []Title {
	out := []Title{}
	for _, t := range All {
		if _, got := have[t.ID]; got && t.Secret {
			out = append(out, t)
		}
	}
	return out
}

// SecretStat lists the numbers only secret titles use: they are not shown to anyone (not even as progress).
var SecretStat = func() map[string]bool {
	open, secret := map[string]bool{}, map[string]bool{}
	for _, t := range All {
		if t.Secret {
			secret[t.Stat] = true
		} else {
			open[t.Stat] = true
		}
	}
	for s := range open {
		delete(secret, s)
	}
	return secret
}()

// None is the choice "no title at the name" (the design's first row, "Kein Titel").
const None = "none"

// Shown is the title shown at a player's name: none if they chose None, the chosen one if it is reached and not
// secret, else the rarest reached one that is not secret (the first in list order among equals, as version 1
// showed it); "" for none.
func Shown(chosen string, have map[string]int64) string {
	if chosen == None {
		return ""
	}
	if t, ok := ByID(chosen); ok && !t.Secret {
		if _, got := have[chosen]; got {
			return chosen
		}
	}
	best := Title{}
	for _, t := range All {
		if _, got := have[t.ID]; got && !t.Secret && t.Rank() > best.Rank() {
			best = t
		}
	}
	return best.ID
}

// Choosable checks a title the player wants shown at the name: "" (the rarest), None, or one they have that is
// not secret. It returns an error code for the language files, or "".
func Choosable(id string, have map[string]int64) string {
	if id == "" || id == None {
		return ""
	}
	t, ok := ByID(id)
	if _, got := have[id]; !ok || !got {
		return "title.not_reached"
	} else if t.Secret {
		return "title.secret"
	}
	return ""
}

// Met tells whether a number reaches a title.
func (t Title) Met(v int) bool {
	if Lower[t.Stat] {
		return v > 0 && v <= t.Target
	}
	return v >= t.Target
}

// ByV1 finds the titles of a version 1 name. Version 1 used one name twice ("Kettenreaktion") and showed both as
// reached when it had that name, so both come back.
func ByV1(name string) []Title {
	var out []Title
	for _, t := range All {
		if t.V1 == name {
			out = append(out, t)
		}
	}
	return out
}

// Reached returns the IDs of the titles the numbers reach that are not in have yet, in list order.
func Reached(values map[string]int, have map[string]int64) []string {
	var out []string
	for _, t := range All {
		if _, ok := have[t.ID]; ok {
			continue
		}
		if v, ok := values[t.Stat]; ok && t.Met(v) {
			out = append(out, t.ID)
		}
	}
	return out
}
