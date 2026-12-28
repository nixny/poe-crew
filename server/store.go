// Data model and persistence.
//
// The prototype keeps everything in one JSON file (data/state.json) that is written atomically (temp file + rename)
// a moment after each change. All access goes through the Server's mutex, so the model itself needs no locking.
// The model is deliberately plain so it can move to SQLite later without changing the handlers: every function that
// touches it lives in this file or takes a *State.
//
// Crew isolation rule: a crew's data is only reachable through Account.CrewID of the logged-in account.
// No handler accepts a crew ID from the client for reading or writing crew data.
package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/triggers"
)

// Roles inside a crew, from most to least powerful.
const (
	RoleCreator = "creator" // exactly one per crew; can delete and hand over the crew
	RoleAdmin   = "admin"   // only in data files from before 21.12.: became a member (settleOld)
	RoleMember  = "member"
)

// State is everything the server stores.
type State struct {
	Version  int                 `json:"version"`
	Accounts map[string]*Account `json:"accounts"`
	Crews    map[string]*Crew    `json:"crews"`
	Sessions map[string]*Session `json:"sessions"` // key: sha256 of the token
	Media    map[string]*Media   `json:"media"`    // key: media ID (crew ID + content hash)
	Reports  []*Report           `json:"reports"`
}

// Account is one person, logged in with Discord (or, for local testing only, by name).
type Account struct {
	ID          string `json:"id"`
	DiscordID   string `json:"discord_id"` // "solo" in solo mode, "v1:<name>" for who came from version 1
	Name        string `json:"name"`
	NameChanged int64  `json:"name_changed,omitempty"`
	NameCustom  bool   `json:"name_custom,omitempty"` // set in the profile; otherwise the name follows Discord
	Avatar      string `json:"avatar,omitempty"`      // own picture: file name under data/avatars/
	DiscordPic  string `json:"discord_pic,omitempty"` // Discord avatar hash, used when there is no own picture
	Lang        string `json:"lang,omitempty"`
	CrewID      string `json:"crew_id,omitempty"` // an account is in at most one crew
	// CrewOut: why they are out of their last crew, until the player has seen it or is in a crew again.
	CrewOut    *crewstate.CrewOut `json:"crew_out,omitempty"`
	Characters []*Character       `json:"characters,omitempty"`
	Created    int64              `json:"created"`
	LastSeen   int64              `json:"last_seen"`
	AppVersion string             `json:"app_version,omitempty"` // last app version seen, for the crew's version list
	Suggested  []*Character       `json:"suggested,omitempty"`   // characters the app saw in the game log, not added yet
	// Lines: the lines of the game log that are in the characters' numbers, by name in lower case (past.go).
	Lines      map[string]*CharLines `json:"lines"`
	EventEpoch string                `json:"event_epoch,omitempty"` // app installation that numbers the events
	EventSeq   int64                 `json:"event_seq,omitempty"`   // last event number counted (duplicates are ignored)
	EventPast  []EventCount          `json:"event_past,omitempty"`  // the same of the player's other PCs, the last used at the end
	EventAt    int64                 `json:"event_at,omitempty"`    // when the last event happened: a player's events keep their order
	PlayingAt  int64                 `json:"playing_at,omitempty"`  // last heartbeat with the game running (crew bar: "spielt")
	AFK        bool                  `json:"afk,omitempty"`         // that heartbeat said: away from keyboard (crew bar: "afk")
	// What the game log told about the player (package crewstate: last area, streaks, campaign, endgame).
	crewstate.Player
	// V1: a player taken over from version 1 (importv1.go). On an unclaimed account (DiscordID "v1:…") it holds what
	// is needed to claim it; after the claim the Discord account keeps the 1.x data.
	V1 *V1Claim `json:"v1,omitempty"`
}

// Character is one in-game character of an account: what the player set in the profile and what the game log told
// (package crewstate).
type Character = crewstate.Character

// Crew is a group of friends. Members are listed here with their role; Account.CrewID points back.
type Crew struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Members    map[string]*Member `json:"members"`   // key: account ID
	JoinCode   string             `json:"join_code"` // secret code to join, shown to admins only; can be renewed
	Created    int64              `json:"created"`
	LastActive int64              `json:"last_active"`          // any request by a member (shown to the operator)
	LastPlayed int64              `json:"last_played"`          // last time a member's app reported the game running
	DeletedAt  int64              `json:"deleted_at,omitempty"` // only in data files from before 21.12. (settleOld)
	DeletedBy  string             `json:"deleted_by,omitempty"` // "creator" or "inactive"
	Blocked    bool               `json:"blocked,omitempty"`    // blocked by the server operator
	Edits      int64              `json:"edits,omitempty"`      // how often the creator changed something (crewRev)
	MediaBytes int64              `json:"media_bytes"`
	Uploads    []int64            `json:"uploads,omitempty"`     // upload times (rate limit)
	Feed       []FeedItem         `json:"feed,omitempty"`        // latest game events of the members (events.go)
	Obs        []*ObsLink         `json:"obs,omitempty"`         // read-only links for OBS (obs.go)
	Lines      triggers.LineSet   `json:"lines,omitempty"`       // the crew's choice of lines (lines.go)
	StdOff     media.StdOff       `json:"std_off,omitempty"`     // what it switched off of what the app brings along
	NoStandard bool               `json:"no_standard,omitempty"` // all of that: what a server until test.11 knows (setStdOff)
	Giphy      []media.Giphy      `json:"giphy,omitempty"`       // GIFs kept by their id on Giphy
	Std        map[string]string  `json:"std,omitempty"`         // what it changed about the app's own files (package media: std.go)
	// What the crew remembers between game events (package crewstate: roast lines, best times, milestones, picks).
	crewstate.Crew
}

// Member is one account's membership in a crew.
type Member struct {
	Role   string `json:"role"`
	Joined int64  `json:"joined"`
}

// MapStats sums up a player's endgame map runs (package crewstate).
type MapStats = crewstate.MapStats

// Session is a login of a browser ("web") or an app ("app").
type Session struct {
	AccountID string `json:"account_id"`
	Kind      string `json:"kind"`
	Created   int64  `json:"created"`
	Expires   int64  `json:"expires"`
}

// Media is an uploaded sound, song or animated picture of a crew.
type Media struct {
	ID         string  `json:"id"`
	CrewID     string  `json:"crew_id"`
	Hash       string  `json:"hash"` // sha256 of the content; also the file name
	Ext        string  `json:"ext"`
	Kind       string  `json:"kind"` // sound, song, gif
	Slot       string  `json:"slot"` // occasion it plays at, see mediaSlots
	Name       string  `json:"name"`
	Size       int64   `json:"size"`
	Seconds    float64 `json:"seconds,omitempty"`
	UploadedBy string  `json:"uploaded_by"`
	Created    int64   `json:"created"`
	Blocked    bool    `json:"blocked,omitempty"`
	// Draft until the admins release it (design: changes are a draft until "Freigeben und verteilen"):
	// Only in data files from before 21.12., when changes were drafts (settleDrafts puts them live at start).
	State    string `json:"state,omitempty"`
	Replaces string `json:"replaces,omitempty"`
}

// Report is a complaint about a crew's media, for the server operator.
type Report struct {
	ID      string `json:"id"`
	MediaID string `json:"media_id"`
	CrewID  string `json:"crew_id"`
	By      string `json:"by"`
	Reason  string `json:"reason"`
	Created int64  `json:"created"`
	Done    bool   `json:"done,omitempty"`
}

func newState() *State {
	return &State{
		Version:  1,
		Accounts: map[string]*Account{},
		Crews:    map[string]*Crew{},
		Sessions: map[string]*Session{},
		Media:    map[string]*Media{},
	}
}

// loadState reads data/state.json, or starts empty if there is none yet.
func loadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		return nil, err
	}
	st := newState()
	if err := json.Unmarshal(b, st); err != nil {
		return nil, err
	}
	// Maps can be missing in older or hand-edited files.
	fresh := newState()
	if st.Accounts == nil {
		st.Accounts = fresh.Accounts
	}
	if st.Crews == nil {
		st.Crews = fresh.Crews
	}
	if st.Sessions == nil {
		st.Sessions = fresh.Sessions
	}
	if st.Media == nil {
		st.Media = fresh.Media
	}
	return st, nil
}

// saveState writes the state atomically: a crash never leaves a half-written file.
func saveState(path string, st *State) error {
	b, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync() // on disk before the rename, so a backup or a power cut never sees half a file
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ── IDs, tokens and codes ────────────────────────────────────────────────────

// randToken returns n random bytes, URL-safe encoded. Used for session tokens and invite codes.
func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the OS random source failing is not recoverable
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// newID returns a short random ID for accounts, crews, characters and reports.
func newID() string { return randToken(9) }

// codeAlphabet avoids look-alike characters (0/O, 1/I/L) so codes can be read out over voice chat.
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// newCode returns a human-friendly random code in groups of four, like "K7PQ-M3XT-9ZRA" for n=12.
// The tiny modulo bias of 256 % 31 is irrelevant at these lengths.
func newCode(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	var sb strings.Builder
	for i, v := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(codeAlphabet[int(v)%len(codeAlphabet)])
	}
	return sb.String()
}

// normCode makes typed codes comparable: upper case, without spaces and dashes.
func normCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

// hashSecret is used for everything secret that is only ever compared (session tokens, access codes).
func hashSecret(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// ── Queries used by several handlers ─────────────────────────────────────────

// crewOf returns the account's crew, or nil if it has none or the crew is gone.
func (st *State) crewOf(a *Account) *Crew {
	if a == nil || a.CrewID == "" {
		return nil
	}
	return st.Crews[a.CrewID]
}

// roleOf returns the account's role in its crew, or "" if it is in none.
func (st *State) roleOf(a *Account) string {
	c := st.crewOf(a)
	if c == nil {
		return ""
	}
	if m := c.Members[a.ID]; m != nil {
		return m.Role
	}
	return ""
}

// unclaimed tells whether a is a player of version 1 nobody has taken over yet (importv1.go).
func (a *Account) unclaimed() bool { return a.V1 != nil && strings.HasPrefix(a.DiscordID, "v1:") }

// successor picks who becomes creator when the creator disappears: the longest-standing member, a player of version 1
// nobody has taken over only if there is no one else. Returns "" if nobody else is left.
func (st *State) successor(c *Crew, except string) string {
	type cand struct {
		id     string
		idle   bool // nobody has taken this player over
		joined int64
	}
	var cs []cand
	for id, m := range c.Members {
		if id != except {
			a := st.Accounts[id]
			cs = append(cs, cand{id, a == nil || a.unclaimed(), m.Joined})
		}
	}
	if len(cs) == 0 {
		return ""
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].idle != cs[j].idle {
			return cs[j].idle
		}
		if cs[i].joined != cs[j].joined {
			return cs[i].joined < cs[j].joined
		}
		return cs[i].id < cs[j].id // stable result for equal join times
	})
	return cs[0].id
}

// within returns the entries of ts newer than d, so rate-limit lists never grow without bound.
func within(ts []int64, d time.Duration, now int64) []int64 {
	cut := now - int64(d/time.Second)
	out := ts[:0]
	for _, t := range ts {
		if t > cut {
			out = append(out, t)
		}
	}
	return out
}

// dataPath joins parts below the data directory and refuses anything that would escape it.
func dataPath(base string, parts ...string) (string, error) {
	p := filepath.Join(append([]string{base}, parts...)...)
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("bad path")
	}
	return p, nil
}

// settleOld brings data from before 21.12. in line with what was decided then (simple and the same for every
// crew): no media drafts; only the creator manages, so admins are members; a deleted crew is gone at once; problem
// reports go to the developer, so the server keeps none (the old ones and their logs go). And from before 24.12.: the
// lists the crews' files are in, and from before 28.12. the two GIF pools (settleLists).
func (s *Server) settleOld() {
	for _, cr := range s.st.Crews { // from before 28.12.: one switch for everything the app brings along
		cr.StdOff = cr.StdOff.Settled(cr.NoStandard)
		cr.NoStandard = cr.StdOff.All()
	}
	s.settleDrafts()
	s.settleLists()
	if p, err := dataPath(s.cfg.DataDir, "bugs"); err == nil {
		os.RemoveAll(p)
	}
	for _, cr := range s.st.Crews {
		if cr.DeletedAt != 0 { // was waiting to be restored: deleting is final now
			s.purgeCrew(cr, "", "")
			continue
		}
		for _, m := range cr.Members {
			if m.Role == RoleAdmin {
				m.Role = RoleMember
			}
		}
	}
	for _, a := range s.st.Accounts { // imported before 24.12.
		a.settleLines(s.now().Unix())
		if a.V1 != nil {
			if raw := withoutPins(a.V1.Raw); len(raw) != len(a.V1.Raw) {
				a.V1.Raw, s.dirty = raw, true
			}
		}
	}
}
