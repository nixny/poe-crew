package p2p

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"poecrew/media"
	"poecrew/triggers"
)

// Proto names the format; it is part of every signature, so entries of another format can never be mistaken.
const Proto = "poecrew-p2p/1"

// Kinds of records.
const (
	KindCrew    = "crew"    // the crew document, signed by the creator; Seq is its version
	KindInvite  = "invite"  // an invitation, signed by the creator; travels inside a join record
	KindJoin    = "join"    // a player's membership proof: the invitation plus the player's own signature
	KindProfile = "profile" // a player's name and characters; Seq is its version, the highest wins
	KindEvent   = "event"   // a game event; Seq numbers the player's events 1, 2, 3, … without gaps
)

// Limits of one record. Records are small; files travel as blobs. Only the crew document is larger: it lists every file
// of the crew (about 200 bytes each), and one that is full would keep the creator from removing anybody.
const (
	MaxBody     = 16 << 10
	maxCrewBody = 512 << 10
	maxAt       = 1 << 33 // the year 2242: whoever says later made it up
)

// Record is one signed entry. Body is JSON kept as text, so the signed bytes survive any number of
// round trips through JSON unchanged.
type Record struct {
	Kind   string `json:"k"`
	Author string `json:"a"`
	Seq    int64  `json:"n"`
	At     int64  `json:"t"` // author's clock, unix seconds; for display only, never for ordering
	Body   string `json:"b"`
	Sig    string `json:"s"`
}

var (
	errBadRecord = errors.New("p2p: malformed record")
	errBadSig    = errors.New("p2p: bad signature")
)

func (r *Record) signedBytes() []byte {
	b := make([]byte, 0, len(Proto)+len(r.Kind)+len(r.Author)+len(r.Body)+48)
	b = append(b, Proto...)
	b = append(b, 0)
	b = append(b, r.Kind...)
	b = append(b, 0)
	b = append(b, r.Author...)
	b = append(b, 0)
	b = strconv.AppendInt(b, r.Seq, 10)
	b = append(b, 0)
	b = strconv.AppendInt(b, r.At, 10)
	b = append(b, 0)
	return append(b, r.Body...)
}

// NewRecord makes a record of kind with body, signed by id.
func NewRecord(id *Identity, kind string, seq, at int64, body any) (Record, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return Record{}, err
	}
	r := Record{Kind: kind, Author: id.ID(), Seq: seq, At: at, Body: string(b)}
	if err := r.checkShape(); err != nil {
		return Record{}, err
	}
	r.Sig = id.sign(r.signedBytes())
	return r, nil
}

func (r *Record) checkShape() error {
	switch r.Kind {
	case KindCrew, KindInvite, KindJoin, KindProfile, KindEvent:
	default:
		return errBadRecord
	}
	size := MaxBody
	if r.Kind == KindCrew {
		size = maxCrewBody
	}
	if r.Seq < 1 || r.At < 0 || r.At > maxAt || len(r.Body) > size || len(r.Author) != 43 || !json.Valid([]byte(r.Body)) {
		return errBadRecord
	}
	return nil
}

// Verify checks the record's shape and its author's signature.
func (r *Record) Verify() error {
	if err := r.checkShape(); err != nil {
		return err
	}
	if !verifySig(r.Author, r.signedBytes(), r.Sig) {
		return errBadSig
	}
	return nil
}

// Decode reads the body into v.
func (r *Record) Decode(v any) error {
	if err := json.Unmarshal([]byte(r.Body), v); err != nil {
		return errBadRecord
	}
	return nil
}

// ── Bodies ───────────────────────────────────────────────────────────────────

// Roles in a crew without server. Only the creator manages the crew (P2P-PLAN.md, question 2).
const (
	RoleCreator = "creator"
	RoleMember  = "member"
)

// Member is one entry of the crew document's member list.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// Removal takes a player out of the crew. Their events up to UpTo stay (they happened); later ones are refused
// everywhere. Fixing the number makes every copy of the crew end up with exactly the same events.
type Removal struct {
	ID          string `json:"id"`
	UpTo        int64  `json:"upto"`
	ProfileUpTo int64  `json:"profile_upto,omitempty"` // last profile version kept
	// Back: the player came back with a later invitation, at this time (unix). What they made between the removal and
	// then does not count: some copies may have it, others not.
	Back int64 `json:"back,omitempty"`
}

// CrewDoc is the crew's shared state that only the creator changes.
type CrewDoc struct {
	CrewID         string               `json:"crew"`
	Name           string               `json:"name"`
	Creator        string               `json:"creator"`
	Members        []Member             `json:"members"`
	Removed        []Removal            `json:"removed,omitempty"`
	RevokedInvites []string             `json:"revoked_invites,omitempty"`
	InviteEpoch    int64                `json:"invite_epoch,omitempty"` // invitations of an older epoch no longer count
	Media          map[string]MediaItem `json:"media,omitempty"`        // "<list>#<id>" (or a list alone) → file (blobs.go)
	Meet           *MeetConfig          `json:"meet,omitempty"`         // meeting point on Discord, if the crew has one (meet.go)
	Lines          *triggers.LineSet    `json:"lines,omitempty"`        // the crew's choice of lines (package triggers)
	StdOff         media.StdOff         `json:"std_off,omitempty"`      // what the crew switched off of what the app brings along (SetStdOff)
	NoStandard     bool                 `json:"no_standard,omitempty"`  // all of that: what test.10 and test.11 know
	Giphy          []media.Giphy        `json:"giphy,omitempty"`        // GIFs kept by their id on Giphy: no files, so not in Media
	Std            map[string]string    `json:"std,omitempty"`          // what the crew changed about the app's own files (package media: std.go)
	// Ended: the creator deleted the crew. Every app that sees it leaves; there is no way back (decided 21.12.).
	Ended bool `json:"ended,omitempty"`
}

// MediaItem is a crew file placed on a slot. Only the creator places files (like admins on a server).
type MediaItem struct {
	Sum     string  `json:"sum"` // sha256 of the content
	Name    string  `json:"name"`
	Kind    string  `json:"kind"` // sound, song, gif (package media)
	Ext     string  `json:"ext"`
	Size    int64   `json:"size"`
	Seconds float64 `json:"seconds,omitempty"`
	Created int64   `json:"created,omitempty"` // when it was placed (the newest of a one-file list plays)
}

// ListOfKey is the media list of a key in CrewDoc.Media ("streak:CS#1a2b" → "streak:CS"). A document from before 24.12.
// has lists that are none any more: media.Now says where their files belong.
func ListOfKey(key string) string {
	list, _, _ := strings.Cut(key, "#")
	return list
}

// Invite lets one player join. Root is the creator of the crew's first version: a joiner starts trusting the
// crew from there.
type Invite struct {
	CrewID  string `json:"crew"`
	Root    string `json:"root"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"` // meant for this player (shown to the creator; not enforced)
	Expires int64  `json:"expires"`
	Epoch   int64  `json:"epoch,omitempty"` // the crew document's InviteEpoch when it was made
	Way     string `json:"way,omitempty"`   // fingerprint of the rest of the code (InviteCode.way)
}

// Join is a player's proof of membership: the creator's invitation, signed again by the player.
type Join struct {
	CrewID string `json:"crew"`
	Name   string `json:"name"`
	Invite Record `json:"invite"`
}

// Character is one in-game character in a profile.
type Character struct {
	Name     string `json:"name"`
	Class    string `json:"class,omitempty"`
	Main     bool   `json:"main,omitempty"`
	BuildURL string `json:"build_url,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"` // not shown to the crew (its numbers still count)
	// Level is a quiet start value from the game log, read when the app's assistant finishes: the level the
	// character starts with before any event (no feed entry, no card). Level events count over it.
	Level int `json:"level,omitempty"`
}

// Profile is what a player tells the crew about themselves.
type Profile struct {
	Name       string      `json:"name"`
	DiscordID  string      `json:"discord_id,omitempty"` // when the name and picture come from Discord
	Pic        string      `json:"pic,omitempty"`        // picture: SHA-256 of the file, fetched like crew media
	Characters []Character `json:"characters,omitempty"`
	Title      string      `json:"title,omitempty"`   // the title shown at the name (package titles), "" = the rarest
	Addrs      []string    `json:"addrs,omitempty"`   // where the player's app can be reached in the tailnet
	Version    string      `json:"version,omitempty"` // the player's app version (the creator's diagnosis)
	Left       bool        `json:"left,omitempty"`    // the player left the crew by themselves; a new invitation brings them back
}

// Event is one thing that happened in the game, read from the player's own log.
type Event struct {
	Type      string `json:"type"` // death, level, area, stat (a value from a chat command such as /kills)
	Character string `json:"character,omitempty"`
	Class     string `json:"class,omitempty"`
	Level     int    `json:"level,omitempty"`
	Area      string `json:"area,omitempty"`
	Stat      string `json:"stat,omitempty"`  // played, deaths; login (no value): crewstate.Event has them as kinds
	Value     int64  `json:"value,omitempty"` // stat: its value; map: the run's seconds
	// act, map, crash (found in the player's log, package gameplay)
	AreaID    string         `json:"area_id,omitempty"`
	Seed      string         `json:"seed,omitempty"` // area, map: with the area the instance, the same for everybody in it
	Part      string         `json:"part,omitempty"`
	N         int            `json:"n,omitempty"`
	Deaths    int            `json:"deaths,omitempty"` // map: deaths and lost of the player, from apps before died and lost_by
	Lost      bool           `json:"lost,omitempty"`
	Died      map[string]int `json:"died,omitempty"` // map: as in crewstate.Event
	LostBy    []string       `json:"lost_by,omitempty"`
	Boss      string         `json:"boss,omitempty"` // map: as in crewstate.Event
	BossDied  []string       `json:"boss_died,omitempty"`
	Continued bool           `json:"continued,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	// counters (package crewstate: count)
	Add map[string]int64 `json:"add,omitempty"`
	Max map[string]int64 `json:"max,omitempty"`
	// Line marks the line of the player's game log this was found in (core.LineMark). An app that ended hard may read
	// lines again: one event of a type per line (Node.AddEventAt). None: not from the log.
	Line string `json:"line,omitempty"`
	// Past (type "past"): lines of the log from before the app was there, of Character (past.go).
	Past []PastLine `json:"past,omitempty"`
	// Cards: what the crew sees and hears for a death or level-up, rolled by the app of the player it happened to
	// (package triggers); the others play exactly that. None: no card.
	Cards []triggers.Card `json:"cards,omitempty"`
}
