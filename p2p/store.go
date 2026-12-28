package p2p

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"poecrew/media"
	"poecrew/triggers"
)

// Store is one app's full copy of the crew. Every record is checked on the way in; the rules below depend only
// on the records themselves, never on the order they arrive in or on the local clock, so all copies that have
// seen the same records agree.
//
// Rules (all judged against the latest crew document, and re-applied whenever it changes):
//   - crew documents form a chain 1, 2, 3, …; version 1 is signed by the root, every later one by the creator
//     named in the version before it (that is how the creator role is handed over);
//   - a join counts while its invitation is signed by the current creator, carries the document's current
//     InviteEpoch, is not withdrawn, and the player was not removed; removal, hand-over and "void invitations"
//     raise the epoch, and the creator first lists the joined players he knows, so they stay members (someone
//     joining at that very moment through another member needs a new invitation). Numbers, not clocks, so it
//     does not depend on whose clock is right;
//   - a member is someone in the member list or with a join that counts;
//   - a removed player keeps their profile and their events up to the removal's UpTo, nothing after. An invitation made
//     since then lets them in again, as with a server; what they made in between does not count (Removal.Back);
//   - who left by themselves (Profile.Left) is no longer shown or counted, until a new invitation brings them back;
//   - everything else from non-members is dropped; events must come in order without gaps.
type Store struct {
	mu       sync.Mutex
	saveMu   sync.Mutex // one save at a time
	crewID   string
	root     string
	chain    []Record // the crew documents it takes to check the latest: the first, every hand-over, the latest
	doc      CrewDoc  // the latest one, decoded
	joins    map[string]Record
	profiles map[string]Record
	events   map[string][]Record
	held     []Record  // this player's own events that have no number yet (held.go): shown here, told to nobody
	rp       *replayed // the history replayed (replay.go); nil: replay again when needed
	behind   bool      // the others have a crew document this app does not understand (Behind)
}

// Limits against one member filling everyone's disk.
const (
	MaxEventsPerPlayer = 200_000 // a very long league is ~10 000
	maxEventBody       = 2 << 10
	maxPeople          = 200 // on the member list and joined, also those who left (their numbers stay)
)

var (
	errOtherCrew = errors.New("p2p: record of another crew")
	errNotMember = errors.New("p2p: author is not a member")
	errGap       = errors.New("p2p: record out of order")
	errNotCreatr = errors.New("p2p: not signed by the creator")
	errRemoved   = errors.New("p2p: author was removed")
	// ErrNewer: the creator signed this crew document, but this app does not understand it; or another app has a newer
	// version of the exchange (protocol).
	ErrNewer = errors.New("p2p: the crew uses a newer version of the app")
)

// NewStore makes an empty store for the crew crewID whose first version is signed by root.
func NewStore(crewID, root string) *Store {
	return &Store{crewID: crewID, root: root,
		joins: map[string]Record{}, profiles: map[string]Record{}, events: map[string][]Record{}}
}

// CrewID returns the crew's ID.
func (s *Store) CrewID() string { return s.crewID }

// Root returns the creator of the crew's first version.
func (s *Store) Root() string { return s.root }

// Doc returns the latest crew document and its version (0 if none yet).
func (s *Store) Doc() (CrewDoc, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc, s.docV()
}

// docV is the version of the latest crew document, 0 if there is none yet. Caller holds s.mu.
func (s *Store) docV() int64 {
	if len(s.chain) == 0 {
		return 0
	}
	return s.chain[len(s.chain)-1].Seq
}

// Add checks a record and keeps it. It reports whether the record was new.
func (s *Store) Add(r Record) (bool, error) {
	if err := r.Verify(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(r)
}

func (s *Store) add(r Record) (bool, error) {
	switch r.Kind {
	case KindCrew:
		return s.addCrew(r)
	case KindJoin:
		return s.addJoin(r)
	case KindProfile:
		if !s.wasMember(r.Author) { // also from removed players, so every copy keeps the same profiles
			return false, errNotMember
		}
		var p Profile
		if err := r.Decode(&p); err != nil {
			return false, err
		}
		if old, ok := s.profiles[r.Author]; ok && old.Seq >= r.Seq {
			return false, nil
		}
		if s.meanwhile(r) {
			return false, errRemoved
		}
		s.profiles[r.Author] = r
		s.rp = nil // names and character lists
		return true, nil
	case KindEvent:
		if !s.wasMember(r.Author) {
			return false, errNotMember
		}
		if s.meanwhile(r) {
			return false, errRemoved
		}
		if len(r.Body) > maxEventBody || r.Seq > MaxEventsPerPlayer {
			return false, errBadRecord
		}
		var e Event
		if err := r.Decode(&e); err != nil {
			return false, err
		}
		have := int64(len(s.events[r.Author]))
		if r.Seq <= have {
			return false, nil
		}
		if r.Seq != have+1 {
			return false, errGap
		}
		s.events[r.Author] = append(s.events[r.Author], r)
		if len(s.held) > 0 && s.held[0].Author == r.Author {
			s.gaveBack(e)
		} else {
			s.replayAdded(r.Author, r)
		}
		return true, nil
	}
	return false, errBadRecord // invitations only travel inside joins
}

func (s *Store) addCrew(r Record) (bool, error) {
	have := s.docV()
	if r.Seq <= have {
		return false, nil
	}
	signer := s.root
	if have > 0 {
		signer = s.doc.Creator
	} else if r.Seq != 1 {
		return false, errGap // the first one says since when there is the crew
	}
	// Every document says everything, so those between do not have to come as well, unless the crew was handed over in
	// one of them: that one names who signs from then on.
	if r.Author != signer {
		if r.Seq > have+1 {
			return false, errGap
		}
		return false, errNotCreatr
	}
	var d CrewDoc
	if err := r.Decode(&d); err != nil {
		return false, ErrNewer
	}
	if d.CrewID != s.crewID {
		return false, errOtherCrew
	}
	if len(d.Creator) != 43 || !hasMember(d.Members, d.Creator) || !validMembers(d.Members) || !validMedia(d.Media) || !media.ValidGiphy(d.Giphy) || !validMeet(d.Meet) ||
		!triggers.ValidLineSet(d.Lines) || !media.ValidStd(d.Std) || !media.ValidStdOff(d.StdOff) {
		return false, ErrNewer // the creator's own app checked it before it signed: its rules are newer than these
	}
	if last := len(s.chain) - 1; last > 0 && s.chain[last].Author == s.doc.Creator { // no hand-over: has done its part
		s.chain = s.chain[:last:last]
	}
	s.chain = append(s.chain, r)
	d.settle()
	s.doc, s.behind = d, false
	s.reapply()
	s.rp = nil
	return true, nil
}

// reapply brings the stored records in line with a new crew document, so a copy that got the records before the
// document ends up exactly like one that got them after it.
func (s *Store) reapply() {
	for id, j := range s.joins {
		if !s.joinCounts(j) {
			delete(s.joins, id)
		}
	}
	for id, p := range s.profiles {
		if !s.wasMember(id) {
			delete(s.profiles, id)
		} else if s.meanwhile(p) {
			delete(s.profiles, id) // changed after the removal; the kept version comes back with the next exchange
		}
	}
	for id, evs := range s.events {
		if !s.wasMember(id) {
			delete(s.events, id)
			continue
		}
		// A removed player may have sent events to some copies before they heard of the removal.
		for i, r := range evs {
			if s.meanwhile(r) {
				if s.events[id] = evs[:i:i]; i == 0 {
					delete(s.events, id)
				}
				break
			}
		}
	}
}

// joinCounts applies the join rule (see Store) to a stored or arriving join record.
func (s *Store) joinCounts(r Record) bool {
	if hasMember(s.doc.Members, r.Author) {
		return false // listed by the creator: the join is not needed any more (and not kept anywhere)
	}
	var j Join // a removed player's too: only an invitation made after the removal has the current epoch
	if r.Decode(&j) != nil || j.CrewID != s.crewID {
		return false
	}
	inv, err := s.checkInvite(j.Invite)
	if err != nil || inv.CrewID != s.crewID || inv.Epoch != s.doc.InviteEpoch {
		return false
	}
	for _, v := range s.doc.RevokedInvites {
		if v == inv.ID {
			return false
		}
	}
	return true
}

func (s *Store) addJoin(r Record) (bool, error) {
	if _, ok := s.joins[r.Author]; ok {
		return false, nil // the first join of a player counts
	}
	if hasMember(s.doc.Members, r.Author) {
		return false, nil // already on the member list: nothing to keep
	}
	var j Join
	if err := r.Decode(&j); err != nil {
		return false, err
	}
	if j.CrewID != s.crewID {
		return false, errOtherCrew
	}
	if err := j.Invite.Verify(); err != nil {
		return false, err // a forged invitation is an error, not just "not yet"
	}
	if !s.joinCounts(r) {
		return false, errNotMember // perhaps the crew document that makes it count comes later
	}
	// Soft: a flood of joins is ended by the creator (new epoch), not by breaking the exchange. It must never be more
	// than the crew document takes, or the creator could not change anything any more, not even remove who did it.
	if n := len(s.doc.Members) + len(s.joins); n >= maxPeople || n >= MaxMembers && len(s.memberIDs()) >= MaxMembers {
		return false, errNotMember
	}
	s.joins[r.Author] = r
	s.rp = nil // a new player
	return true, nil
}

// checkInvite verifies an invitation record against the chain (not its expiry: that is checked once, by the
// member who lets the player in, because clocks differ).
func (s *Store) checkInvite(ir Record) (Invite, error) {
	var inv Invite
	if ir.Kind != KindInvite {
		return inv, errBadRecord
	}
	if err := ir.Verify(); err != nil {
		return inv, err
	}
	if ir.Author != s.doc.Creator {
		return inv, errNotCreatr // only the current creator invites
	}
	if err := ir.Decode(&inv); err != nil {
		return inv, err
	}
	return inv, nil
}

// validMedia checks the crew's file list: the right kind for the list (also for those until 24.12.), real fingerprints,
// within the quota. A list this version does not know is no reason to refuse the document: a newer version has more
// lists, and an app that refused it would not hear of any later change either, not even of a new crew name (found by the
// Mac session, 24.12., with the lists that changed that day). Such files are neither fetched nor shown nor played here.
func validMedia(m map[string]MediaItem) bool {
	var total int64
	for slot, it := range m {
		if kind := media.KindThen(ListOfKey(slot)); kind != it.Kind && kind != "" {
			return false
		}
		if !validSum(it.Sum) || it.Size <= 0 || len(it.Name) > media.MaxNameBytes || len(slot) > 80 || len(it.Kind) > 20 {
			return false
		}
		total += it.Size
	}
	return total <= media.Default.QuotaBytes
}

func validMeet(m *MeetConfig) bool {
	if m == nil {
		return true
	}
	if !hookPath.MatchString(m.Hook) {
		return false
	}
	if m.Board == "" { // the creator's app opens it with its next exchange (Node.meetSettle)
		return m.Key == ""
	}
	key, err := base64.StdEncoding.DecodeString(m.Key)
	_, idErr := strconv.ParseUint(m.Board, 10, 64)
	return err == nil && len(key) == 32 && idErr == nil
}

func validMembers(ms []Member) bool {
	if len(ms) > maxPeople {
		return false
	}
	for _, m := range ms {
		if len(m.ID) != 43 || utf8.RuneCountInString(m.Name) > 64 || len(m.Name) > 256 || (m.Role != RoleCreator && m.Role != RoleMember) {
			return false
		}
	}
	return true
}

func hasMember(ms []Member, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}

// isMember: listed by the creator or joined with an invitation that counts, and not removed.
func (s *Store) isMember(id string) bool {
	if s.removedAt(id) >= 0 {
		return false
	}
	if hasMember(s.doc.Members, id) {
		return true
	}
	_, ok := s.joins[id] // stored joins always count (reapply drops the others)
	return ok
}

// wasMember: a member now, or removed (whose profile and early events stay).
func (s *Store) wasMember(id string) bool {
	return s.isMember(id) || s.removedAt(id) >= 0
}

// back is when a removed player came back after rm (unix), 0 if they did not: the creator wrote it down, or the join
// says it, which is only kept while it counts.
func (s *Store) back(rm Removal) int64 {
	if j, ok := s.joins[rm.ID]; ok && rm.Back == 0 {
		return j.At
	}
	return rm.Back
}

// meanwhile tells whether an event or a profile is from after a removal of its author and before they came back.
func (s *Store) meanwhile(r Record) bool {
	for _, rm := range s.doc.Removed {
		upto := rm.UpTo
		if r.Kind == KindProfile {
			upto = rm.ProfileUpTo
		}
		if back := s.back(rm); rm.ID == r.Author && r.Seq > upto && (back == 0 || r.At < back) {
			return true
		}
	}
	return false
}

// removedAt returns the last event number kept from a removed player, or -1 if they were not removed or are back.
func (s *Store) removedAt(id string) int64 {
	for _, rm := range s.doc.Removed {
		if rm.ID == id && s.back(rm) == 0 {
			return rm.UpTo
		}
	}
	return -1
}

// here tells whether a member is one the crew still counts: not one who left by themselves.
func (s *Store) here(id string) bool {
	if !s.isMember(id) {
		return false
	}
	p, _ := s.profileOf(id)
	return !p.Left
}

// Here is the current members' question about id: IsMember, and not left. Who left may still exchange: that is how
// the others learn of it.
func (s *Store) Here(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.here(id)
}

// letIn tells whether a join brought the player in: a member, and one who had left only with an invitation that counts.
func (s *Store) letIn(id string, invite Record) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.isMember(id) || s.here(id) {
		return s.isMember(id)
	}
	inv, err := s.checkInvite(invite)
	return err == nil && inv.Epoch == s.doc.InviteEpoch
}

// wouldLetIn tells whether Add and letIn would let the player in with this join, and leaves everything as it is.
func (s *Store) wouldLetIn(j, invite Record) bool {
	if j.Verify() != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &Store{crewID: s.crewID, root: s.root, chain: s.chain, doc: s.doc, joins: maps.Clone(s.joins), profiles: s.profiles, events: s.events}
	_, err := t.add(j)
	return err == nil && t.letIn(j.Author, invite)
}

// docs are the crew documents, from the first.
func (s *Store) docs() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.chain)
}

// newestDoc is the crew document as it was signed, and what it says.
func (s *Store) newestDoc() (Record, CrewDoc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.chain) == 0 {
		return Record{}, s.doc
	}
	return s.chain[len(s.chain)-1], s.doc
}

// IsMember tells whether id belongs to the crew now (listed or joined, and not removed).
func (s *Store) IsMember(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isMember(id)
}

// joinOf is the join of a player who is not yet in the crew document.
func (s *Store) joinOf(id string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.joins[id]
	return j, ok
}

// removed tells whether the creator took the player out of the crew and has not let them in again.
func (s *Store) removed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.removedAt(id) >= 0
}

// signer is who signed the crew document: the creator, or the one before if the crew was just handed over.
func (s *Store) signer() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chain[len(s.chain)-1].Author
}

// MemberIDs lists everyone who belongs to the crew now, without those who left.
func (s *Store) MemberIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memberIDs()
}

func (s *Store) memberIDs() []string {
	ids := map[string]bool{}
	for _, m := range s.doc.Members {
		ids[m.ID] = true
	}
	for id := range s.joins {
		ids[id] = true
	}
	var out []string
	for _, id := range sortedKeys(ids) {
		if s.here(id) {
			out = append(out, id)
		}
	}
	return out
}

// notBefore is the earliest time a new event of the player can have: that of the newest one, or of their return after a
// removal.
func (s *Store) notBefore(id string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := int64(0)
	if ev := s.shown()[id]; len(ev) > 0 {
		at = ev[len(ev)-1].At
	}
	for _, rm := range s.doc.Removed {
		if rm.ID == id {
			at = max(at, s.back(rm))
		}
	}
	return at
}

// fromLine finds the player's event of this type from the same line of the game log.
func (s *Store) fromLine(id string, e Event) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return lineIn(s.shown()[id], e)
}

func lineIn(ev []Record, e Event) (Record, bool) {
	if e.Line == "" {
		return Record{}, false
	}
	mark, _ := json.Marshal(e.Line)
	for i := len(ev) - 1; i >= 0; i-- {
		if !strings.Contains(ev[i].Body, string(mark)) { // cheap: hardly any body is ever decoded
			continue
		}
		var old Event
		if ev[i].Decode(&old) != nil {
			continue
		}
		if old.Line == e.Line && old.Type == e.Type ||
			slices.ContainsFunc(old.Past, func(l PastLine) bool { return l.Line == e.Line && l.kind() == e.Type }) {
			return ev[i], true
		}
	}
	return Record{}, false
}

// NextSeq is the number for id's next event.
func (s *Store) NextSeq(id string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.events[id])) + 1
}

// ProfileVersion is the version of the player's newest profile, 0 if they have none. A copy may have dropped one from
// after a removal and not have the kept one yet: that one counts too, so its number is not used twice.
func (s *Store) ProfileVersion(id string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.profiles[id].Seq
	for _, rm := range s.doc.Removed {
		if rm.ID == id {
			v = max(v, rm.ProfileUpTo)
		}
	}
	return v
}

// InviteRevoked tells whether the creator has withdrawn an invitation.
func (s *Store) InviteRevoked(inviteID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.doc.RevokedInvites {
		if v == inviteID {
			return true
		}
	}
	return false
}

// ── Exchange ─────────────────────────────────────────────────────────────────

// Summary says what a store holds, so a peer can send exactly what is missing.
type Summary struct {
	CrewID   string           `json:"crew"`
	Crew     int64            `json:"crew_v"`
	Joins    []string         `json:"joins"`
	Profiles map[string]int64 `json:"profiles"`
	Events   map[string]int64 `json:"events"`
}

// Summary describes the store's contents.
func (s *Store) Summary() Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := Summary{CrewID: s.crewID, Crew: s.docV(), Joins: []string{},
		Profiles: map[string]int64{}, Events: map[string]int64{}}
	for id := range s.joins {
		sum.Joins = append(sum.Joins, id)
	}
	sort.Strings(sum.Joins)
	for id, r := range s.profiles {
		sum.Profiles[id] = r.Seq
	}
	for id, evs := range s.events {
		sum.Events[id] = int64(len(evs))
	}
	return sum
}

// Missing returns the records this store has and other lacks, in an order the other side can add them in:
// crew documents, joins, profiles, then events (each player's in order). At most limit events are returned;
// more reports that there are further ones.
func (s *Store) Missing(other Summary, limit int) (recs []Record, more bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if other.CrewID != s.crewID {
		return nil, false
	}
	for _, r := range s.chain {
		if r.Seq > other.Crew {
			recs = append(recs, r)
		}
	}
	known := map[string]bool{}
	for _, id := range other.Joins {
		known[id] = true
	}
	for _, id := range sortedKeys(s.joins) {
		if !known[id] {
			recs = append(recs, s.joins[id])
		}
	}
	for _, id := range sortedKeys(s.profiles) {
		if r := s.profiles[id]; other.Profiles[id] < r.Seq {
			recs = append(recs, r)
		}
	}
	n := 0
	for _, id := range sortedKeys(s.events) {
		evs := s.events[id]
		from := max(other.Events[id], 0)
		for _, r := range evs[min(from, int64(len(evs))):] {
			if n == limit {
				return recs, true
			}
			recs = append(recs, r)
			n++
		}
	}
	return recs, false
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// AddAll adds records in order and returns how many were new. Records that do not fit yet (a gap, an unknown
// member) are skipped; they come again with the next exchange. So is a crew document by somebody who does not manage the
// crew (any more): it does not count, and must not end the exchange of everything else. The first hard error (forgery,
// wrong crew) is returned after the rest were tried.
func (s *Store) AddAll(recs []Record) (int, error) {
	added := 0
	var firstErr error
	for _, r := range recs {
		ok, err := s.Add(r)
		if ok {
			added++
		}
		if errors.Is(err, ErrNewer) { // the rest of the exchange goes on without it, this player's own events above all
			s.fallBehind()
			continue
		}
		if err != nil && firstErr == nil && !errors.Is(err, errGap) && !errors.Is(err, errNotMember) && !errors.Is(err, errRemoved) && !errors.Is(err, errNotCreatr) {
			firstErr = err
		}
	}
	return added, firstErr
}

// fallBehind notes that a crew document came which only a newer version of the app understands.
func (s *Store) fallBehind() {
	s.mu.Lock()
	s.behind = true
	s.mu.Unlock()
}

// Behind tells whether the crew has moved on without this app: its creator uses a newer version, and what they change
// (names, members, files) does not arrive here until this app is updated too.
func (s *Store) Behind() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.behind || s.doc.Meet.newer()
}

// ── Saving ───────────────────────────────────────────────────────────────────

type storeFile struct {
	CrewID   string              `json:"crew"`
	Root     string              `json:"root"`
	Chain    []Record            `json:"chain"`
	Joins    map[string]Record   `json:"joins"`
	Profiles map[string]Record   `json:"profiles"`
	Events   map[string][]Record `json:"events"`
	Held     []Record            `json:"held,omitempty"`
}

// Save writes the store to path.
func (s *Store) Save(path string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	b, err := json.Marshal(storeFile{s.crewID, s.root, s.chain, s.joins, s.profiles, s.events, s.held})
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b, 0o600)
}

// LoadStore reads a store and checks every record again, so a damaged or edited file cannot smuggle anything in.
func LoadStore(path string) (*Store, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f storeFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	s := NewStore(f.CrewID, f.Root)
	all := append([]Record{}, f.Chain...)
	for _, id := range sortedKeys(f.Joins) {
		all = append(all, f.Joins[id])
	}
	for _, id := range sortedKeys(f.Profiles) {
		all = append(all, f.Profiles[id])
	}
	for _, id := range sortedKeys(f.Events) {
		all = append(all, f.Events[id]...)
	}
	if _, err := s.AddAll(all); err != nil {
		return nil, err
	}
	if s.behind { // a newer version of the app wrote this copy: opened and saved by this one, part of it would be gone
		return nil, ErrNewer
	}
	s.held = f.Held
	return s, nil
}
