package p2p

// Where a crew meets on Discord, and how it moves: to begin with, to another webhook, and away from someone who must
// not read along any more. A player who is removed knows the board and its key. So the creator's app opens a new board
// with a new key and leaves a note on the old one, in which each member finds the new place sealed for them alone.
// Everyone follows by themselves with their next look, however much later; the removed player finds nothing.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

// meetLeft is a board the crew moved away from. An app that was just writing may overwrite the note there, so the
// creator's app looks again until it stays.
type meetLeft struct {
	Cfg MeetConfig `json:"cfg"`
	At  int64      `json:"at"` // the note was written (unix)
}

const meetNoteStays = 10 * time.Second

// meetNoteDoc is the note: who wrote it, and per member (short name) the new place, sealed (Identity.between).
type meetNoteDoc struct {
	By  string            `json:"by"`
	To  map[string]string `json:"to"`
	Sig string            `json:"sig"`
}

// signed is what the creator signs. The old key opens the note, and the removed player has it: without a signature
// they could send the others away.
func (d *meetNoteDoc) signed(board string) []byte {
	to, _ := json.Marshal(d.To) // sorted by name
	return append([]byte("poecrew meet moved|"+board+"|"), to...)
}

const meetMoveUse = "meeting point"

// moving is what the crew document says until the creator's app has opened the new board: the same webhook, no key.
// So the document may still be read at the old board without giving the new place away.
func (c *MeetConfig) moving() *MeetConfig {
	if c == nil {
		return nil
	}
	return &MeetConfig{Hook: c.Hook}
}

// goTo makes m start at another board: what it knew of the old one does not count there.
func (m *Meet) goTo(cfg MeetConfig, docV int64) {
	next := Meet{Crew: m.Crew, DocV: docV, Cfg: cfg, Left: m.Left, HTTP: m.HTTP, Wait: m.Wait, Stats: m.Stats,
		waits: m.waits, pending: m.pending, pace: m.pace, heard: m.heard, noFile: m.noFile}
	if cfg.Hook == m.Cfg.Hook { // the files stay where they are; each has its own key
		next.Files, next.filesV = m.Files, len(m.Files) > 0
	}
	*m = next
}

// meetSettle brings m in line with the crew document. off: the crew has no meeting point any more.
func (n *Node) meetSettle(ctx context.Context, m *Meet) (off bool, err error) {
	if m.Crew != n.Store.CrewID() {
		*m = Meet{Crew: n.Store.CrewID(), HTTP: m.HTTP}
	}
	doc, v := n.Store.Doc()
	switch {
	case v == 0: // joining: nothing read yet
	case doc.Meet.newer(): // m stays as it is: after the update it goes on from there, with all the new version knows
		return false, ErrNewer
	case doc.Meet == nil:
		return v > m.DocV && m.Cfg.Board != "", nil
	case doc.Meet.Board == "":
		if doc.Creator == n.ID.ID() {
			err := n.MeetOpen(ctx, m, doc.Meet.Hook)
			if doc, _ := n.Store.Doc(); err == nil && doc.Meet == nil { // switched off meanwhile
				return m.Cfg.Board != "", nil
			}
			return false, err
		}
	case *doc.Meet == m.Cfg:
		m.DocV = v
	case v > m.DocV:
		m.goTo(*doc.Meet, v)
	}
	return false, nil
}

// MeetOpen opens a new board behind a webhook ("<id>/<token>", ParseHook) and writes it into the crew document. An
// earlier board gets the note. Only the creator can. Switched off while Discord was still answering, it stays off.
func (n *Node) MeetOpen(ctx context.Context, m *Meet, hook string) error {
	was, _ := n.Store.Doc()
	if was.Creator != n.ID.ID() {
		return errNotCreatr
	}
	if m.Crew != n.Store.CrewID() {
		*m = Meet{Crew: n.Store.CrewID(), HTTP: m.HTTP}
	}
	old := m.Cfg
	if old.Board != "" { // whoever comes to the old board finds everything up to now
		// Discord asking to wait is a reason to come back. Nothing else is: whoever was removed can spoil the old board,
		// and must not keep the crew there.
		if _, err := n.meetRounds(ctx, m, true); errors.Is(err, ErrMeetWait) || ctx.Err() != nil {
			return err
		}
	}
	at := &Meet{Cfg: MeetConfig{Hook: hook, Key: newMeetKey(), V: meetFormat}, HTTP: m.HTTP, waits: m.waits}
	text, err := at.sealText(map[string]meetEntry{})
	if err != nil {
		return err
	}
	msg, err := at.call(ctx, n.now(), http.MethodPost, "", text, nil, nil)
	if err != nil {
		m.Wait = at.Wait
		return err
	}
	at.Cfg.Board = msg.ID
	if _, err := n.UpdateCrew(func(d *CrewDoc) error {
		if was.Meet != nil && d.Meet == nil {
			return errMeetOff
		}
		d.Meet = &at.Cfg
		return nil
	}); errors.Is(err, errMeetOff) {
		at.delete(ctx, n.now(), msg.ID)
		return nil
	} else if err != nil {
		return err
	}
	_, v := n.Store.Doc()
	if old.Board != "" {
		m.Left = append(m.Left, meetLeft{Cfg: old})
	}
	m.goTo(at.Cfg, v)
	return nil
}

var errMeetOff = errors.New("p2p: the meeting point was switched off")

// MeetAt points this app at the meeting point in a new join code of its own crew: the way back after the old one was
// deleted in Discord. If the code comes from someone else than the creator this app knows, the board there has to tell
// of the hand-over first: it is only read until then.
func (n *Node) MeetAt(ctx context.Context, m *Meet, c InviteCode, inv Invite) error {
	if inv.CrewID != n.Store.CrewID() {
		return errOtherCrew
	}
	if c.Meet == nil {
		return errNoMeet
	}
	if c.Meet.newer() {
		return ErrNewer
	}
	err := n.InviteCounts(c, inv)
	if errors.Is(err, ErrInviteAuthor) {
		look := &Meet{Crew: inv.CrewID, Cfg: *c.Meet, HTTP: m.HTTP, waits: m.waits}
		if _, _, err = n.meetHear(ctx, look); err != nil {
			m.Wait = look.Wait
			return err
		}
		err = n.InviteCounts(c, inv)
	}
	if err != nil {
		return err
	}
	_, v := n.Store.Doc()
	m.Crew = inv.CrewID
	if *c.Meet != m.Cfg {
		m.goTo(*c.Meet, v)
	}
	return nil
}

var errNoMeet = errors.New("p2p: no meeting point in the invitation")

// meetNote leaves the note on boards the crew moved away from, until it stays there. A failure only means another try
// with the next round.
func (n *Node) meetNote(ctx context.Context, m *Meet) {
	if len(m.Left) == 0 || m.Cfg.Board == "" {
		return
	}
	i := max(slices.IndexFunc(m.Left, func(l meetLeft) bool { return l.At == 0 }), 0) // one without a note first
	l := m.Left[i]
	if l.At != 0 && n.now().Sub(time.Unix(l.At, 0)) < meetNoteStays {
		return
	}
	at := &Meet{Cfg: l.Cfg, HTTP: m.HTTP, waits: m.waits}
	msg, err := at.call(ctx, n.now(), http.MethodGet, l.Cfg.Board, "", nil, nil)
	if err != nil {
		if errors.Is(err, ErrMeetGone) {
			m.Left = slices.Delete(m.Left, i, i+1)
		}
		return
	}
	if _, link := msg.file("moved"); link != "" && l.At != 0 {
		m.Left = slices.Delete(m.Left, i, i+1)
		return
	}
	if _, link := msg.file("news"); link != "" { // what came since the last look there; its author may not come again
		var news []Record
		b, err := at.fetch(ctx, n.now(), link)
		if err != nil || at.open(b, &news) != nil {
			return
		}
		if n.meetTake(m, news) > 0 {
			n.changed()
		}
	}
	note := meetNoteDoc{By: n.ID.ID(), To: map[string]string{}}
	plain, _ := json.Marshal(m.Cfg)
	for _, id := range n.Store.MemberIDs() {
		if g, err := n.ID.between(id, meetMoveUse); err == nil {
			note.To[meetName(id)] = base64.StdEncoding.EncodeToString(sealWith(g, plain, l.Cfg.Board))
		}
	}
	note.Sig = n.ID.sign(note.signed(l.Cfg.Board))
	b, err := at.seal(note)
	if err != nil {
		return
	}
	var keep []string
	if id, _ := msg.file("news"); id != "" {
		keep = append(keep, id)
	}
	if _, err := at.call(ctx, n.now(), http.MethodPatch, l.Cfg.Board, msg.Content, keep, []meetFile{{"moved", b}}); err == nil {
		m.Left[i].At = n.now().Unix()
	}
}

var errMeetForged = errors.New("p2p: a note that is not the creator's")

// meetFollow reads the note on the board m is at and goes where it says.
func (n *Node) meetFollow(ctx context.Context, m *Meet, link string) error {
	b, err := m.fetch(ctx, n.now(), link)
	if err != nil {
		return err
	}
	var note meetNoteDoc
	if err := m.open(b, &note); err != nil {
		return errMeetForged
	}
	doc, v := n.Store.Doc()
	if note.By != doc.Creator || !verifySig(note.By, note.signed(m.Cfg.Board), note.Sig) {
		return errMeetForged
	}
	text, ok := note.To[meetName(n.ID.ID())]
	if !ok {
		return ErrMeetOut
	}
	g, err := n.ID.between(note.By, meetMoveUse)
	if err != nil {
		return err
	}
	sealed, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return errBadRecord
	}
	plain, err := openWith(g, sealed, m.Cfg.Board)
	if err != nil {
		return err
	}
	var cfg MeetConfig
	if json.Unmarshal(plain, &cfg) == nil && cfg.newer() { // it stays here, and reads the note again after the update
		n.Store.fallBehind()
		return ErrNewer
	}
	if json.Unmarshal(plain, &cfg) != nil || cfg.Board == "" || !validMeet(&cfg) {
		return errBadRecord
	}
	if cfg != m.Cfg {
		m.goTo(cfg, v)
	}
	m.Wait = n.now()
	return ErrMeetWait // go on there at once
}

// MeetOnly tells whether some member can be met on Discord only: this player or another one has no address in the
// tailnet. Then the meeting point is the way for the news too, not just for whoever comes later.
func (n *Node) MeetOnly() bool {
	for _, id := range n.Store.MemberIDs() {
		if p, _ := n.Store.Profile(id); len(p.Addrs) == 0 {
			return true
		}
	}
	return false
}
