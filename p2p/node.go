package p2p

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"poecrew/media"
)

// Node is one app's part in the crew: its key, its copy of the crew, its files, and the exchange with the
// other members over HTTP (in the app: over the tailnet, see P2P-PLAN.md §5).
type Node struct {
	ID    *Identity
	Store *Store
	Blobs *Blobs
	HTTP  *http.Client
	Now   func() time.Time
	// Changed is called (outside any lock) after new records were added, so the app can save and refresh.
	Changed func()
	// Asked is called when a member's app fetches what is new here: it is on. level: it knows no event of this player
	// that is missing here, so for all it knows the next number is free.
	Asked func(level bool)

	mu sync.Mutex // serialises the node's own writes (sequence numbers, versions)

	vmu      sync.Mutex
	verified map[string]string      // peer address → member ID that answered there (checked signature)
	rate     map[string][]time.Time // recent requests per caller, against one member flooding the others
	missed   map[string]fileMiss    // peer address and fingerprint → a file that did not come from there (Files)
	loading  map[string]bool        // files that are on their way from a peer right now

	out atomic.Bool // the creator's app said that this player was removed (handleOut)
}

// Limits of the exchange.
const (
	batchEvents  = 500
	maxReqBody   = 8 << 20
	maxJoinBody  = 256 << 10 // from somebody who is no member: a join with its invitation and profile
	authWindow   = 5 * time.Minute
	headerAuth   = "X-PoeCrew-P2P"
	headerResp   = "X-PoeCrew-P2P-Answer"
	headerProto  = "X-PoeCrew-P2P-Version"
	headerBig    = "X-PoeCrew-P2P-Big" // the app that asks for a file takes one over smallBlob
	pathPrefix   = "/p2p/v1/"
	maxPushCount = 2000
)

// protocol is the version of the exchange. It goes up when an app with the number before can no longer take part
// (another signature, another shape of a request). Every request and every answer names it, so that the older of two
// apps learns that it is the older one, and does not take the others for being away.
const protocol = 2

// ErrOlder: the other app is the older one, and there is nothing this one can do about it.
var ErrOlder = errors.New("p2p: the other player's app is too old for this one")

// otherVersion reads the answer of an app that has another version of the exchange.
func otherVersion(resp *http.Response) error {
	if v, _ := strconv.Atoi(resp.Header.Get(headerProto)); v > protocol {
		return ErrNewer
	}
	return ErrOlder
}

func (n *Node) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

func (n *Node) changed() {
	if n.Changed != nil {
		n.Changed()
	}
}

// ── Own actions ──────────────────────────────────────────────────────────────

// CreateCrew starts a new crew with this node's player as creator and returns the node for it.
func CreateCrew(id *Identity, name, playerName string, blobs *Blobs, now time.Time) (*Node, error) {
	crewID := randomID()
	st := NewStore(crewID, id.ID())
	doc := CrewDoc{CrewID: crewID, Name: name, Creator: id.ID(),
		Members: []Member{{ID: id.ID(), Name: playerName, Role: RoleCreator}}}
	r, err := NewRecord(id, KindCrew, 1, now.Unix(), doc)
	if err != nil {
		return nil, err
	}
	if _, err := st.Add(r); err != nil {
		return nil, err
	}
	return &Node{ID: id, Store: st, Blobs: blobs}, nil
}

// UpdateCrew lets the creator change the crew document; edit gets a copy of the current one.
func (n *Node) UpdateCrew(edit func(*CrewDoc) error) (Record, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	doc, v := n.Store.Doc()
	if doc.Creator != n.ID.ID() {
		return Record{}, errNotCreatr
	}
	doc.Members = append([]Member(nil), doc.Members...)
	doc.Removed = append([]Removal(nil), doc.Removed...)
	doc.RevokedInvites = append([]string(nil), doc.RevokedInvites...)
	files := map[string]MediaItem{}
	for k, v := range doc.Media {
		files[k] = v
	}
	doc.Media = files
	if err := edit(&doc); err != nil {
		return Record{}, err
	}
	doc.settle()
	r, err := NewRecord(n.ID, KindCrew, v+1, n.now().Unix(), doc)
	if err != nil {
		return Record{}, err
	}
	if _, err := n.Store.Add(r); errors.Is(err, ErrNewer) {
		return Record{}, errBadRecord // this app's own word: nothing newer about it
	} else if err != nil {
		return Record{}, err
	}
	n.changed()
	return r, nil
}

// CrewSince returns the crew document if this player, the creator, changed it after version v: something to send right
// away (Publish). A crew handed over or deleted is told by the exchange alone, where the app sees who knows it.
func (n *Node) CrewSince(v int64) (Record, bool) {
	r, d := n.Store.newestDoc()
	return r, r.Seq > v && r.Author == n.ID.ID() && d.Creator == r.Author && !d.Ended
}

// settle puts the files of lists from before where they belong now: those until 24.12. in their pool, or gone if the list
// has none, so nothing counts as space that no page shows; the GIFs of the two pools until 27.12. in the stages; and
// standard files out of lists the crew's own have filled. Every app reads the document so and comes to the same answer,
// and the creator's next version of it is written so.
func (d *CrewDoc) settle() {
	files, gifs := make(map[string]MediaItem, len(d.Media)), []media.GifAt{}
	for _, key := range sortedKeys(d.Media) {
		it, list := d.Media[key], ListOfKey(key)
		switch now := media.Now(list); now {
		case list:
			files[key] = it
		case "":
			if media.KindThen(list) == "" { // not gone but unknown: a newer version put it there (validMedia)
				files[key] = it
			}
		default:
			key = now + "#" + it.Sum[:12]
			if _, there := files[key]; !there { // the same song was in two of the lists
				files[key] = it
			}
		}
	}
	for _, key := range sortedKeys(files) {
		if files[key].Kind == "gif" {
			gifs = append(gifs, media.GifAt{Key: key, Slot: ListOfKey(key), Created: files[key].Created})
		}
	}
	for _, g := range d.Giphy {
		gifs = append(gifs, media.GifAt{Key: g.ID(), Slot: g.Slot, Created: g.Created})
	}
	to := media.SettleGifs(gifs)
	for _, g := range gifs {
		slot, moves := to[g.Key]
		if !moves {
			continue
		}
		if it, ok := files[g.Key]; ok {
			delete(files, g.Key)
			files[slot+"#"+it.Sum[:12]] = it
		} else {
			d.Giphy, _ = media.MoveGiphy(d.Giphy, g.Key, slot, 1)
		}
	}
	d.Media = files
	d.StdOff = d.StdOff.Settled(d.NoStandard)
	d.NoStandard = d.StdOff.All()
	if !d.StdOff.Has(media.StdGifs) { // switched off they are in nobody's way
		d.Std = media.SettleStd(d.Std, d.OwnIn())
	}
}

// OwnIn counts the crew's own files in a list.
func (d *CrewDoc) OwnIn() func(slot string) int {
	n := map[string]int{}
	for key := range d.Media {
		n[ListOfKey(key)]++
	}
	for _, g := range d.Giphy {
		n[g.Slot]++
	}
	return func(slot string) int { return n[slot] }
}

// GifRoom is how many GIFs a list of the crew still takes (package media).
func (d *CrewDoc) GifRoom(slot string) int {
	return media.GifRoom(slot, d.OwnIn()(slot), d.Std, d.StdOff.Has(media.StdGifs))
}

// SetStdOff switches a part of what the app brings along off or on for the crew; "" is all of it (package media).
func (d *CrewDoc) SetStdOff(part string, off bool) error {
	to, err := d.StdOff.Set(part, off)
	if err == nil {
		d.StdOff, d.NoStandard = to, to.All()
	}
	return err
}

// Remove takes a player out of the crew. Their events up to now stay. All open invitations stop counting (so the
// player cannot come back with one, only with a new one), the other joined players are put on the member list so they stay, and the crew's
// meeting point on Discord moves away from the player (meet.go).
func (n *Node) Remove(id string) (Record, error) {
	if !n.Store.IsMember(id) {
		return Record{}, errNotMember // unknown or already removed: nothing to do, and no invitations are voided
	}
	upto := n.Store.NextSeq(id) - 1
	profUpTo := n.Store.ProfileVersion(id)
	joined := n.Store.joinedNow()
	return n.UpdateCrew(func(d *CrewDoc) error {
		if id == d.Creator {
			return errors.New("p2p: the creator cannot remove themselves; hand the crew over first")
		}
		foldJoined(d, joined)
		kept := d.Members[:0]
		for _, m := range d.Members {
			if m.ID != id {
				kept = append(kept, m)
			}
		}
		d.Members = kept
		d.Removed = append(d.Removed, Removal{ID: id, UpTo: upto, ProfileUpTo: profUpTo})
		d.InviteEpoch++
		d.Meet = d.Meet.moving()
		return nil
	})
}

// InvalidateInvites makes all invitations made so far stop counting (players already in stay).
func (n *Node) InvalidateInvites() (Record, error) {
	joined := n.Store.joinedNow()
	return n.UpdateCrew(func(d *CrewDoc) error {
		foldJoined(d, joined)
		d.InviteEpoch++
		d.Meet = d.Meet.moving() // whoever has one of the old codes could still read along there
		return nil
	})
}

// foldJoined puts players who came in with an invitation on the member list, and notes who is back after a removal.
func foldJoined(d *CrewDoc, joined map[string]joined) {
	for _, id := range sortedKeys(joined) {
		if !hasMember(d.Members, id) {
			d.Members = append(d.Members, Member{ID: id, Name: joined[id].name, Role: RoleMember})
		}
		for i, rm := range d.Removed {
			if rm.ID == id && rm.Back == 0 {
				d.Removed[i].Back = joined[id].at
			}
		}
	}
}

// HandOver makes another member the creator.
func (n *Node) HandOver(id string) (Record, error) {
	if !n.Store.Here(id) {
		return Record{}, errNotMember
	}
	name := n.Store.Name(id)
	joined := n.Store.joinedNow()
	return n.UpdateCrew(func(d *CrewDoc) error {
		foldJoined(d, joined)
		d.InviteEpoch++ // only the current creator's invitations count; the old ones end with the hand-over
		d.Meet = d.Meet.moving()
		for i := range d.Members {
			if d.Members[i].Role == RoleCreator {
				d.Members[i].Role = RoleMember
			}
		}
		if !hasMember(d.Members, id) {
			d.Members = append(d.Members, Member{ID: id, Name: name})
		}
		for i := range d.Members {
			if d.Members[i].ID == id {
				d.Members[i].Role = RoleCreator
			}
		}
		d.Creator = id
		return nil
	})
}

// HandBack passes the crew on when it was handed to this player just as they left: to the one who handed it over, or to
// the first of the others who is still there. It returns whether there was anything to pass on.
func (n *Node) HandBack() (bool, error) {
	doc, _ := n.Store.Doc()
	others := n.Store.MemberIDs() // without this player, who left
	if doc.Creator != n.ID.ID() || n.Store.Here(n.ID.ID()) || len(others) == 0 {
		return false, nil
	}
	to := others[0]
	if last := n.Store.signer(); slices.Contains(others, last) {
		to = last
	}
	_, err := n.HandOver(to)
	return err == nil, err
}

// MakeInvite creates an invitation (creator only). The returned text is what the creator passes on, e.g. on
// Discord; peers are addresses where the joiner can reach a member.
func (n *Node) MakeInvite(forName string, valid time.Duration, peers []string) (string, error) {
	return n.MakeInviteWith(forName, valid, peers, nil)
}

// MakeInviteWith is MakeInvite with tailnet access for the joiner's built-in Tailscale.
func (n *Node) MakeInviteWith(forName string, valid time.Duration, peers []string, ts *TailnetAccess) (string, error) {
	doc, _ := n.Store.Doc()
	if doc.Creator != n.ID.ID() {
		return "", errNotCreatr
	}
	c := InviteCode{Peers: peers, Tailnet: ts}
	if doc.Meet != nil && doc.Meet.Board != "" {
		c.Meet = doc.Meet
	}
	inv := Invite{CrewID: n.Store.CrewID(), Root: n.Store.Root(), ID: randomID(), Name: forName,
		Expires: n.now().Add(valid).Unix(), Epoch: doc.InviteEpoch, Way: c.way()}
	r, err := NewRecord(n.ID, KindInvite, 1, n.now().Unix(), inv)
	if err != nil {
		return "", err
	}
	c.Invite = r
	return EncodeInvite(c)
}

// AddEvent records one of the player's own game events and returns it (to be sent to the others).
func (n *Node) AddEvent(e Event) (Record, error) { return n.AddEventAt(e, n.now()) }

// decided is an own event as it is recorded: in order, and with its cards, which are rolled here and now.
func (n *Node) decided(e Event, at time.Time) (Event, int64) {
	t := max(at.Unix(), n.Store.notBefore(n.ID.ID())) // a player's events keep their order, as in a replay
	if e.Cards == nil {                               // this player's own death or level-up (package triggers)
		e.Cards = n.Store.decide(n.ID.ID(), e, t)
	}
	return e, t
}

// AddEventAt is AddEvent for an event that happened at a given time, e.g. one held back for a while.
func (n *Node) AddEventAt(e Event, at time.Time) (Record, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if r, ok := n.Store.fromLine(n.ID.ID(), e); ok {
		return r, nil // the log line was read again: it is recorded already, perhaps the others gave it back
	}
	e, t := n.decided(e, at)
	r, err := NewRecord(n.ID, KindEvent, n.Store.NextSeq(n.ID.ID()), t, e)
	if err != nil {
		return Record{}, err
	}
	if _, err := n.Store.Add(r); err != nil {
		return Record{}, err
	}
	n.changed()
	return r, nil
}

// SetProfile publishes the player's profile as a new version.
func (n *Node) SetProfile(p Profile) (Record, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r, err := NewRecord(n.ID, KindProfile, n.Store.ProfileVersion(n.ID.ID())+1, n.now().Unix(), p)
	if err != nil {
		return Record{}, err
	}
	if _, err := n.Store.Add(r); err != nil {
		return Record{}, err
	}
	n.changed()
	return r, nil
}

// ── Invitation codes ─────────────────────────────────────────────────────────

// InviteCode is what a joiner pastes into the app.
type InviteCode struct {
	Invite  Record         `json:"i"`
	Peers   []string       `json:"p,omitempty"`
	Tailnet *TailnetAccess `json:"ts,omitempty"`
	Meet    *MeetConfig    `json:"m,omitempty"` // a meeting point instead of addresses (meet.go)
}

// TailnetAccess lets the joiner's app join the crew's tailnet by itself (Tailscale built into the app). The key
// is a tagged key the creator made; the tailnet's policy lets such devices reach only the crew port.
type TailnetAccess struct {
	Key     string `json:"k"`
	Control string `json:"c,omitempty"` // empty = Tailscale's own control server
	// Lent: the creator's app made the key for this invitation and withdraws it with it. Not to be passed on.
	Lent bool `json:"l,omitempty"`
}

// way is the fingerprint of where the code leads: addresses, tailnet, meeting point. The creator's signature covers it,
// so that nobody can send a player somewhere else with a code that is otherwise right. The places themselves stay out
// of the signed invitation, because that travels on in the join.
func (c InviteCode) way() string {
	c.Invite = Record{}
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return b64.EncodeToString(sum[:])
}

const invitePrefix = "POECREW1."

var inviteKind = regexp.MustCompile(`^POECREW[1-9]\d{0,3}\.`) // of this version or a later one

// EncodeInvite turns an invitation into one line of text.
func EncodeInvite(c InviteCode) (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return invitePrefix + b64.EncodeToString(b), nil
}

// DecodeInvite reads an invitation line and checks its signature.
func DecodeInvite(s string) (InviteCode, Invite, error) {
	var c InviteCode
	var inv Invite
	s = strings.TrimSpace(s)
	if m := inviteKind.FindStringSubmatch(s); m != nil && m[0] != invitePrefix {
		return c, inv, ErrNewer
	}
	if !strings.HasPrefix(s, invitePrefix) {
		return c, inv, errors.New("p2p: not an invitation code")
	}
	b, err := b64.DecodeString(strings.TrimPrefix(s, invitePrefix))
	if err != nil || json.Unmarshal(b, &c) != nil || c.Invite.Kind != KindInvite {
		return c, inv, errors.New("p2p: damaged invitation code")
	}
	if err := c.Invite.Verify(); err != nil {
		return c, inv, err
	}
	if err := c.Invite.Decode(&inv); err != nil {
		return c, inv, err
	}
	if inv.Way != c.way() {
		if c.Meet.newer() { // it says more than this app reads
			return c, inv, ErrNewer
		}
		return c, inv, errors.New("p2p: damaged invitation code")
	}
	return c, inv, nil
}

// ErrInviteAuthor: for all this app knows somebody else is the creator. It may not have heard of a hand-over yet.
var ErrInviteAuthor = errors.New("p2p: the code is not from the one who manages the crew")

// InviteCounts checks a new code of the own crew before the app follows it: it comes from the creator, who has not
// withdrawn it since. A code from before somebody was removed leads to where that player still reads along.
func (n *Node) InviteCounts(c InviteCode, inv Invite) error {
	doc, _ := n.Store.Doc()
	switch {
	case inv.Epoch < doc.InviteEpoch || n.Store.InviteRevoked(inv.ID):
		return errors.New("p2p: the invitation does not count any more")
	case c.Invite.Author != doc.Creator:
		return ErrInviteAuthor
	}
	return nil
}

// JoinCrew is the joiner's side: it asks the member at peer to let it in with the invitation and returns the
// node with the crew's data so far. It looks at the crew first: an app that does not understand it stays out, and the
// others do not list a member who never comes (found by the Mac session, 24.12.).
func JoinCrew(ctx context.Context, id *Identity, code string, playerName string, blobs *Blobs, hc *http.Client, now time.Time) (*Node, error) {
	c, inv, err := DecodeInvite(code)
	if err != nil {
		return nil, err
	}
	if now.Unix() > inv.Expires {
		return nil, errors.New("p2p: the invitation has expired")
	}
	j, err := NewRecord(id, KindJoin, 1, now.Unix(), Join{CrewID: inv.CrewID, Name: playerName, Invite: c.Invite})
	if err != nil {
		return nil, err
	}
	n := &Node{ID: id, Store: NewStore(inv.CrewID, inv.Root), Blobs: blobs, HTTP: hc}
	var why error = errors.New("p2p: no address in the invitation")
	for i, peer := range c.Peers {
		// Whoever is away does not answer at all, and must not use up the time of those after them.
		lctx, cancel := ctx, context.CancelFunc(func() {})
		if end, ok := ctx.Deadline(); ok {
			lctx, cancel = context.WithTimeout(ctx, max(lookTime, time.Until(end)/time.Duration(len(c.Peers)-i)))
		}
		who, err, final := n.askIn(lctx, peer, j, true)
		cancel()
		if err == nil {
			who, err, final = n.askIn(ctx, peer, j, false)
		}
		if final != nil {
			return nil, final
		}
		if err != nil {
			if !saysWhy(why) { // what an app answered says more than that the next one is away
				why = err
			}
			continue
		}
		if _, err := n.Store.Add(j); err != nil && !errors.Is(err, errGap) {
			return nil, err
		}
		if !n.Store.IsMember(id.ID()) {
			return nil, errors.New("p2p: the member did not let us in")
		}
		if !n.Store.IsMember(who) {
			return nil, errPeerNotMember // the answer came from someone outside the crew it claims to be
		}
		return n, n.records(ctx, peer) // the files come with the first round: nobody waits for them to be in the crew
	}
	return nil, why
}

// lookTime is how long the app at one address has at least to answer somebody who joins.
var lookTime = 5 * time.Second

// saysWhy tells whether an app said why it does not let this player in: another version, or the crew is full, say.
func saysWhy(err error) bool {
	return errors.Is(err, ErrOlder) || errors.Is(err, ErrNewer) || strings.Contains(err.Error(), ": 403 ")
}

// askIn asks one member to let this player in (look: only to show the crew) and takes in what they answer. who answered;
// err: this member did not help, another may; final: no other has to be asked.
func (n *Node) askIn(ctx context.Context, peer string, j Record, look bool) (who string, err, final error) {
	in := map[string]any{"join": j}
	if look {
		in["look"] = true
	}
	body, _ := json.Marshal(in)
	b, who, err := n.doRaw(ctx, http.MethodPost, peer, "join", body)
	if err != nil {
		if strings.Contains(err.Error(), ": 410 ") {
			return "", err, err // the creator refuses: a friend who has not heard of it yet is not asked
		}
		return "", err, nil
	}
	var out struct {
		Records []Record `json:"records"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err, nil
	}
	if _, err := n.Store.AddAll(out.Records); err != nil {
		return "", err, err
	}
	if n.Store.Behind() {
		return "", ErrNewer, ErrNewer
	}
	return who, nil, nil
}

// Recall adds what this PC's old copy still knows to a crew this player just came back to (an old copy of another crew
// is left alone). The player's newest events may have reached only some of the others: numbered anew, two different
// ones would have the same number, and the copies would stay different for good.
func (n *Node) Recall(old *Store) error {
	for {
		recs, more := old.Missing(n.Store.Summary(), batchEvents)
		added, err := n.Store.AddAll(recs)
		if err != nil {
			return err
		}
		if !more || added == 0 {
			break
		}
	}
	if old.crewID == n.Store.crewID {
		n.Store.takeHeld(old)
	}
	return nil
}

// ── Exchange: client side ────────────────────────────────────────────────────

// Sync exchanges everything with one peer: first fetch what is missing here, then send what is missing there, then the
// crew's files. Its error is about the records alone: whoever exchanged those was reached, whatever becomes of a file.
func (n *Node) Sync(ctx context.Context, peer string) error {
	err := n.records(ctx, peer)
	if err == nil {
		n.Files(ctx, peer)
	}
	return err
}

// records is Sync without the files.
func (n *Node) records(ctx context.Context, peer string) error {
	err := n.sync(ctx, peer)
	if !Refused(err) {
		return err
	}
	// The other app does not know this player: whoever joined over the meeting point (meet.go) may be here before the
	// word of it. The own join says it, with the invitation; a removed player's does not count there any more.
	j, ok := n.Store.joinOf(n.ID.ID())
	if !ok {
		return err
	}
	if n.call(ctx, peer, "join", map[string]any{"join": j}, nil) != nil {
		return err
	}
	return n.sync(ctx, peer)
}

func (n *Node) sync(ctx context.Context, peer string) error {
	var theirs Summary
	var who string
	for range 1000 { // bounded: each round brings at most batchEvents events
		var out struct {
			Records []Record `json:"records"`
			More    bool     `json:"more"`
			Summary Summary  `json:"summary"`
		}
		body, _ := json.Marshal(n.Store.Summary())
		b, answerer, err := n.doRaw(ctx, http.MethodPost, peer, "pull", body)
		if err != nil {
			return err
		}
		who = answerer
		if err := json.Unmarshal(b, &out); err != nil {
			return err
		}
		// Records check themselves (signatures, membership), so they are taken from anyone; whether the answerer
		// may also receive ours is decided below, once their own join may have arrived with these records.
		added, err := n.Store.AddAll(out.Records)
		if err != nil {
			return err
		}
		if added > 0 {
			n.changed()
		}
		theirs = out.Summary
		if !out.More || added == 0 {
			break
		}
	}
	if !n.answererFits(peer, who) {
		return errPeerNotMember // a stale address of a removed player, or someone else: send nothing
	}
	n.vmu.Lock()
	if n.verified == nil {
		n.verified = map[string]string{}
	}
	n.verified[peer] = who
	n.vmu.Unlock()
	for range 1000 {
		recs, more := n.Store.Missing(theirs, batchEvents)
		if len(recs) == 0 {
			break
		}
		var out struct {
			Summary Summary `json:"summary"`
		}
		if err := n.call(ctx, peer, "push", map[string]any{"records": recs}, &out); err != nil {
			return err
		}
		if !more {
			break
		}
		theirs = out.Summary
	}
	return nil
}

// SyncWho exchanges the records alone and tells who answered. The files take their time (Files).
func (n *Node) SyncWho(ctx context.Context, peer string) (string, error) {
	if err := n.records(ctx, peer); err != nil {
		return "", err
	}
	n.vmu.Lock()
	defer n.vmu.Unlock()
	return n.verified[peer], nil
}

// Publish sends fresh records of this player straight to the peers, e.g. a death for their overlays: to all at once, so
// that nobody waits for one who does not answer. Failures are ignored: the next Sync brings the records anyway.
func (n *Node) Publish(ctx context.Context, peers []string, recs ...Record) {
	var wg sync.WaitGroup
	for _, p := range peers {
		wg.Go(func() { n.publish(ctx, p, recs) })
	}
	wg.Wait()
}

func (n *Node) publish(ctx context.Context, peer string, recs []Record) {
	n.vmu.Lock()
	who, ok := n.verified[peer]
	n.vmu.Unlock()
	if ok && n.Store.IsMember(who) && len(recs) <= batchEvents {
		var out struct {
			Added int `json:"added"`
		}
		if err := n.call(ctx, peer, "push", map[string]any{"records": recs}, &out); err != nil || out.Added == len(recs) {
			return
		}
	}
	// Not proven to be a member yet (Sync pulls first), or records before these are missing there.
	_ = n.records(ctx, peer)
}

// fileMiss is a file that did not come from a peer: when that was, and whether what came was refused.
type fileMiss struct {
	at      time.Time
	refused bool
}

const (
	missesRound = 20               // so many files a peer does not have are asked for in one round
	refusedWait = time.Hour        // what was refused is not loaded again before that
	filesRound  = 45 * time.Second // after that no further file is begun: the next round goes on
)

// Files downloads the crew's files and its players' pictures that are not here yet from a peer that just answered. One
// that does not come holds up none of the others: what failed before is asked for last. It may run for several peers at
// once; no file is loaded twice then. ctx has to have an end.
func (n *Node) Files(ctx context.Context, peer string) {
	if n.Blobs == nil {
		return
	}
	n.vmu.Lock()
	missed := map[string]fileMiss{}
	lacking := n.lacking()
	for sum := range lacking {
		if m := n.missed[peer+" "+sum]; !m.refused || n.now().Sub(m.at) >= refusedWait {
			missed[sum] = m
		}
	}
	n.vmu.Unlock()
	order := sortedKeys(missed)
	slices.SortStableFunc(order, func(a, b string) int { return missed[a].at.Compare(missed[b].at) })
	misses, busyInRow, got, began := 0, 0, false, time.Now()
	defer func() {
		if got {
			n.changed() // the page can show them, and the next round goes on at once
		}
	}()
	for len(order) > 0 && time.Since(began) < filesRound {
		sum := order[0]
		order = order[1:]
		n.vmu.Lock()
		busy, here := n.loading[sum], n.Blobs.Has(sum)
		if !busy && !here {
			if n.loading == nil {
				n.loading = map[string]bool{}
			}
			n.loading[sum] = true
		}
		n.vmu.Unlock()
		if here {
			continue
		}
		if busy { // somebody else may not have it, or take too long: looked at again after the others
			order = append(order, sum)
			if busyInRow++; busyInRow < len(order) {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		busyInRow = 0
		if busy {
			continue
		}
		fctx, cancel := context.WithTimeout(ctx, FileTime(lacking[sum]))
		data, err := n.get(fctx, peer, "blob/"+sum)
		cancel()
		if err == nil {
			err = n.keepFile(data, sum)
		}
		refused := errors.Is(err, errRefused) || errors.Is(err, errBlobSum)
		n.vmu.Lock()
		delete(n.loading, sum)
		if err == nil {
			delete(n.missed, peer+" "+sum)
		} else {
			if n.missed == nil {
				n.missed = map[string]fileMiss{}
			}
			n.missed[peer+" "+sum] = fileMiss{n.now(), refused}
		}
		n.vmu.Unlock()
		got = got || err == nil
		if err == nil || refused {
			continue
		}
		if misses++; !errors.Is(err, errNoFile) || misses == missesRound {
			return // the peer is gone, or too slow for this one: the others go first the next time
		}
	}
}

// lacking lists the files of the crew and the pictures of its players that are not here, with their sizes, as far as this
// app would ever play or show them.
func (n *Node) lacking() map[string]int64 {
	need := map[string]int64{}
	doc, _ := n.Store.Doc()
	for key, it := range doc.Media {
		if media.Now(ListOfKey(key)) != "" && it.Size <= MaxBlob { // the key's list says the kind
			need[it.Sum] = it.Size
		}
	}
	for _, sum := range n.Store.ProfilePics() {
		need[sum] = media.PictureMax
	}
	maps.DeleteFunc(need, func(sum string, _ int64) bool { return n.Blobs.Has(sum) })
	return need
}

// tidyAfter is how long a file nobody names stays: one that was just added is not in the crew document yet.
const tidyAfter = time.Hour

// TidyFiles removes the files the crew has no use for any more, on every member's PC: what is deleted is gone (decided
// 21.12.). keep: fingerprints this app needs besides the crew's files and its players' pictures. It returns how many went.
func (n *Node) TidyFiles(keep ...string) int {
	if n.Blobs == nil {
		return 0
	}
	need := map[string]bool{}
	for _, sum := range append(n.Store.ProfilePics(), keep...) {
		need[sum] = true
	}
	doc, _ := n.Store.Doc()
	for _, it := range doc.Media {
		need[it.Sum] = true
	}
	return n.Blobs.Tidy(need, n.now().Add(-tidyAfter))
}

// SetMedia lets the creator place a file on a slot (the file must be in Blobs already); an empty sum clears it.
func (n *Node) SetMedia(slot string, it *MediaItem) (Record, error) {
	return n.UpdateCrew(func(d *CrewDoc) error {
		if it == nil {
			delete(d.Media, slot)
			return nil
		}
		if n.Blobs == nil || !n.Blobs.Has(it.Sum) {
			return errors.New("p2p: file not stored")
		}
		d.Media[slot] = *it
		if !validMedia(d.Media) {
			return errors.New("p2p: media.quota")
		}
		return nil
	})
}

// call POSTs in to peer's endpoint, signed by this node, and reads the JSON answer into out.
func (n *Node) call(ctx context.Context, peer, what string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	b, err := n.do(ctx, http.MethodPost, peer, what, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func (n *Node) get(ctx context.Context, peer, what string) ([]byte, error) {
	return n.do(ctx, http.MethodGet, peer, what, nil)
}

var errPeerNotMember = errors.New("p2p: the answer does not come from a member")

// answererFits: the answer comes from a current member, and, if a member announced this address in their
// profile, from exactly that member (so a device at someone else's address cannot relay our requests to a real
// member and then collect our pushes).
func (n *Node) answererFits(peer, who string) bool {
	if !n.Store.IsMember(who) {
		return false
	}
	owner := n.Store.AddrOwner(peer)
	return owner == "" || owner == who
}

// do sends a signed request and checks the answer's signature: it must come from a current member (for "join"
// the joiner checks that after taking in the crew's data). Nothing is ever pushed to an address before its
// answerer proved membership in an earlier exchange (see Publish), so a stale address of a removed player gets
// nothing.
func (n *Node) do(ctx context.Context, method, peer, what string, body []byte) ([]byte, error) {
	b, who, err := n.doRaw(ctx, method, peer, what, body)
	if err != nil {
		return nil, err
	}
	if what != "join" && !n.answererFits(peer, who) {
		return nil, errPeerNotMember
	}
	n.vmu.Lock()
	if n.verified == nil {
		n.verified = map[string]string{}
	}
	n.verified[peer] = who
	n.vmu.Unlock()
	return b, nil
}

// doRaw signs the request for the one it is meant for, or whoever got it could show it to somebody else as their own.
// Where nobody has answered yet, the first answer says who is there.
func (n *Node) doRaw(ctx context.Context, method, peer, what string, body []byte) ([]byte, string, error) {
	to := n.Store.AddrOwner(peer)
	if to == "" {
		n.vmu.Lock()
		to = n.verified[peer]
		n.vmu.Unlock()
	}
	b, who, err := n.ask(ctx, method, peer, what, to, body)
	var other notMe
	if errors.As(err, &other) && other.id != to {
		return n.ask(ctx, method, peer, what, other.id, body)
	}
	return b, who, err
}

// notMe is the answer of an app the request was not meant for: id is whose it is.
type notMe struct {
	error
	id string
}

const saysNotMe = "not meant for me"

// noFileHere is the answer of an app that does not have a file either.
const noFileHere = "not here"

var errNoFile = errors.New("p2p: the other app does not have this file")

func (n *Node) ask(ctx context.Context, method, peer, what, to string, body []byte) ([]byte, string, error) {
	path := pathPrefix + what
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(peer, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	auth := n.authHeader(method, path, to, body)
	req.Header.Set(headerAuth, auth)
	req.Header.Set(headerProto, strconv.Itoa(protocol))
	hc := http.Client{Timeout: 30 * time.Second}
	if n.HTTP != nil {
		hc = *n.HTTP
	}
	most := int64(maxReqBody)
	if strings.HasPrefix(what, "blob/") {
		hc.Timeout = 0 // a file over a slow line takes longer than an answer: ctx says how long (Files)
		most = MaxBlob
		req.Header.Set(headerBig, "1")
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // no app sends one
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode == http.StatusUpgradeRequired {
		return nil, "", fmt.Errorf("p2p: %s %s: %w", method, what, otherVersion(resp))
	}
	parts := strings.Fields(resp.Header.Get(headerResp))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(b))
		err := fmt.Errorf("p2p: %s %s: %s %s", method, what, resp.Status, msg)
		if resp.StatusCode == http.StatusForbidden && len(parts) == 2 && n.Store.IsMember(parts[0]) &&
			verifySig(parts[0], refusalBytes(auth, n.Store.CrewID(), msg), parts[1]) {
			err = refusal{err, msg}
		}
		if resp.StatusCode == http.StatusMisdirectedRequest && len(parts) == 2 &&
			verifySig(parts[0], refusalBytes(auth, n.Store.CrewID(), saysNotMe), parts[1]) {
			err = notMe{err, parts[0]}
		}
		if resp.StatusCode == http.StatusNotFound && msg == noFileHere {
			err = errNoFile
		}
		return nil, "", err
	}
	if len(parts) != 2 || !verifySig(parts[0], answerBytes(auth, b), parts[1]) {
		return nil, "", errors.New("p2p: unsigned answer")
	}
	return b, parts[0], nil
}

// answerBytes binds an answer to the request it answers (its signed auth header) and to its body.
func answerBytes(reqAuth string, body []byte) []byte {
	h := sha256.Sum256(body)
	return []byte(Proto + "\x00answer\x00" + reqAuth + "\x00" + hex.EncodeToString(h[:]))
}

// refusalBytes binds a refusal to the request, and to the crew it speaks for (without telling a stranger which one).
func refusalBytes(reqAuth, crew, msg string) []byte {
	return []byte(Proto + "\x00refused\x00" + reqAuth + "\x00" + crew + "\x00" + msg)
}

// authHeader proves that this request comes from this node's key and whom it is for: "<id> <unix> <to> <signature>". An
// app that does not know yet who is there says "-".
func (n *Node) authHeader(method, path, to string, body []byte) string {
	if to == "" {
		to = "-"
	}
	ts := strconv.FormatInt(n.now().Unix(), 10)
	return n.ID.ID() + " " + ts + " " + to + " " + n.ID.sign(authBytes(method, path, ts, to, body))
}

func authBytes(method, path, ts, to string, body []byte) []byte {
	h := sha256.Sum256(body)
	return []byte(Proto + "\x00req\x00" + method + "\x00" + path + "\x00" + ts + "\x00" + to + "\x00" + hex.EncodeToString(h[:]))
}

// ── Exchange: server side ────────────────────────────────────────────────────

// Handler serves the exchange. Only members get answers; non-members can only ask to join with an invitation.
// Nothing else of the app (dashboard, settings) is reachable through it.
func (n *Node) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+pathPrefix+"pull", n.serve(true, n.handlePull))
	mux.HandleFunc("POST "+pathPrefix+"push", n.serve(true, n.handlePush))
	mux.HandleFunc("POST "+pathPrefix+"join", n.serve(false, n.handleJoin))
	mux.HandleFunc("POST "+pathPrefix+"out", n.serve(true, n.handleOut))
	mux.HandleFunc("GET "+pathPrefix+"blob/{sum}", n.serve(true, n.handleBlob))
	return mux
}

type p2pHandler func(w http.ResponseWriter, r *http.Request, caller string, body []byte) error

type httpErr struct {
	code int
	msg  string
}

func (e httpErr) Error() string { return e.msg }

// wasRemoved is the answer to a player the creator removed. "not a member" may also be somebody this app has not heard
// of yet.
const wasRemoved = "was removed"

// refusal is the answer of a member's app that does not take this player for a member.
type refusal struct {
	error
	msg string
}

// Refused tells whether an exchange failed because a member of this crew does not take this player for one. Whatever
// else may answer at a member's old address does not count, such as the app of a friend who is in another crew by now.
func Refused(err error) bool {
	var r refusal
	return errors.As(err, &r)
}

// SaysRemoved tells whether an exchange failed because the other app says that the creator removed this player.
func SaysRemoved(err error) bool {
	var r refusal
	return errors.As(err, &r) && r.msg == wasRemoved
}

// outNotice goes from the creator's app to a player it just removed: who is meant, so that they cannot pass the signed
// request on to somebody else, and the crew's invitation epoch, which every removal raises. The player does not know the
// new one yet; once they are back they do, and a copy of the request sent again says nothing any more.
type outNotice struct {
	Crew  string `json:"crew"`
	ID    string `json:"id"`
	Epoch int64  `json:"epoch"`
}

// TellRemoved tells the app of a removed player, if it is on. Else it hears of it when it asks the others the next time.
func (n *Node) TellRemoved(ctx context.Context, peer, id string) error {
	doc, _ := n.Store.Doc()
	body, err := json.Marshal(outNotice{doc.CrewID, id, doc.InviteEpoch})
	if err != nil {
		return err
	}
	_, _, err = n.doRaw(ctx, http.MethodPost, peer, "out", body) // the answer comes from somebody who is no member now
	return err
}

func (n *Node) handleOut(w http.ResponseWriter, r *http.Request, caller string, body []byte) error {
	var in outNotice
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	if doc, _ := n.Store.Doc(); caller != doc.Creator || in.Crew != doc.CrewID || in.ID != n.ID.ID() || in.Epoch <= doc.InviteEpoch {
		return httpErr{http.StatusForbidden, "only the creator removes players"}
	}
	n.out.Store(true)
	n.changed()
	return writeJSON(w, struct{}{})
}

// ToldRemoved tells whether the creator's app said that it removed this player. With a new invitation they join as a new
// node.
func (n *Node) ToldRemoved() bool { return n.out.Load() }

func (n *Node) serve(membersOnly bool, h p2pHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerProto, strconv.Itoa(protocol))
		if r.Header.Get(headerProto) != strconv.Itoa(protocol) { // before anything else: all the rest may look different there
			http.Error(w, "another version of the app", http.StatusUpgradeRequired)
			return
		}
		// The signature covers what was sent, so that is read first: only as much as there can be from whoever it says it
		// is from (somebody joining sends their invitation), and nothing if the rest is wrong anyway.
		caller, _, _, ok := n.authHead(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		limit := int64(maxJoinBody)
		if n.Store.IsMember(caller) {
			limit = maxReqBody
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if err != nil || int64(len(body)) > limit {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		caller, to, ok := n.checkAuth(r, body)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		refuse := func(code int, msg string) {
			w.Header().Set(headerResp, n.ID.ID()+" "+n.ID.sign(refusalBytes(r.Header.Get(headerAuth), n.Store.CrewID(), msg)))
			http.Error(w, msg, code)
		}
		if to != n.ID.ID() {
			refuse(http.StatusMisdirectedRequest, saysNotMe)
			return
		}
		if membersOnly && !n.Store.IsMember(caller) {
			msg := "not a member"
			if n.Store.removed(caller) {
				msg = wasRemoved
			}
			refuse(http.StatusForbidden, msg)
			return
		}
		if !n.allow(caller) {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		buf := &answerBuffer{header: http.Header{}}
		if err := h(buf, r, caller, body); err != nil {
			code := http.StatusBadRequest
			var he httpErr
			if errors.As(err, &he) {
				code = he.code
			}
			http.Error(w, err.Error(), code)
			return
		}
		for k, v := range buf.header {
			w.Header()[k] = v
		}
		w.Header().Set(headerResp, n.ID.ID()+" "+n.ID.sign(answerBytes(r.Header.Get(headerAuth), buf.body.Bytes())))
		w.WriteHeader(http.StatusOK)
		w.Write(buf.body.Bytes())
	}
}

// allow lets each caller make at most 300 requests per minute (a normal app makes a few).
func (n *Node) allow(caller string) bool {
	now := n.now()
	n.vmu.Lock()
	defer n.vmu.Unlock()
	if n.rate == nil {
		n.rate = map[string][]time.Time{}
	}
	recent := n.rate[caller][:0]
	for _, t := range n.rate[caller] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= 300 {
		n.rate[caller] = recent
		return false
	}
	n.rate[caller] = append(recent, now)
	if len(n.rate) > 1000 { // forget everyone when the table grows (outsiders with made-up keys)
		n.rate = map[string][]time.Time{caller: n.rate[caller]}
	}
	return true
}

// answerBuffer collects a handler's answer so it can be signed before it is sent.
type answerBuffer struct {
	header http.Header
	body   bytes.Buffer
}

func (a *answerBuffer) Header() http.Header         { return a.header }
func (a *answerBuffer) Write(p []byte) (int, error) { return a.body.Write(p) }
func (a *answerBuffer) WriteHeader(int)             {}

func (n *Node) checkAuth(r *http.Request, body []byte) (caller, to string, ok bool) {
	caller, to, sig, ok := n.authHead(r)
	return caller, to, ok && verifySig(caller, authBytes(r.Method, r.URL.Path, strings.Fields(r.Header.Get(headerAuth))[1], to, body), sig)
}

// authHead reads what a request says about itself, before the signature is checked: who sends it to whom, just now.
func (n *Node) authHead(r *http.Request) (caller, to, sig string, ok bool) {
	parts := strings.Fields(r.Header.Get(headerAuth))
	if len(parts) != 4 {
		return "", "", "", false
	}
	ts, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", "", "", false
	}
	d := n.now().Sub(time.Unix(ts, 0))
	return parts[0], parts[2], parts[3], d <= authWindow && d >= -authWindow
}

func writeJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func (n *Node) handlePull(w http.ResponseWriter, r *http.Request, caller string, body []byte) error {
	var theirs Summary
	if err := json.Unmarshal(body, &theirs); err != nil {
		return err
	}
	if me := n.ID.ID(); n.Asked != nil {
		n.Asked(theirs.CrewID == n.Store.CrewID() && theirs.Events[me] < n.Store.NextSeq(me))
	}
	recs, more := n.Store.Missing(theirs, batchEvents)
	return writeJSON(w, map[string]any{"records": nonNil(recs), "more": more, "summary": n.Store.Summary()})
}

func (n *Node) handlePush(w http.ResponseWriter, r *http.Request, caller string, body []byte) error {
	var in struct {
		Records []Record `json:"records"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	if len(in.Records) > maxPushCount {
		return httpErr{http.StatusRequestEntityTooLarge, "too many records"}
	}
	added, err := n.Store.AddAll(in.Records)
	if added > 0 {
		n.changed()
	}
	if err != nil {
		return httpErr{http.StatusForbidden, err.Error()}
	}
	return writeJSON(w, map[string]any{"added": added, "summary": n.Store.Summary()})
}

// handleJoin lets a player in who brings a valid, unexpired, not withdrawn invitation. The caller must be the
// player named in the join record (proved by the request's signature). With "look" they are not in yet: they get the
// crew documents, to see whether their app understands them.
func (n *Node) handleJoin(w http.ResponseWriter, r *http.Request, caller string, body []byte) error {
	var in struct {
		Join Record `json:"join"`
		Look bool   `json:"look"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return err
	}
	j := in.Join
	if j.Kind != KindJoin || j.Author != caller {
		return httpErr{http.StatusForbidden, "join must be signed by the caller"}
	}
	var jb Join
	if err := j.Decode(&jb); err != nil {
		return err
	}
	var inv Invite
	if err := jb.Invite.Decode(&inv); err != nil {
		return err
	}
	if n.now().Unix() > inv.Expires {
		return httpErr{http.StatusForbidden, "invitation expired"}
	}
	if n.Store.InviteRevoked(inv.ID) {
		return httpErr{http.StatusForbidden, "invitation withdrawn"}
	}
	if !n.Store.Here(caller) && len(n.Store.MemberIDs()) >= MaxMembers {
		return httpErr{http.StatusForbidden, "the crew is full"}
	}
	added, ok := false, false
	if in.Look {
		ok = n.Store.wouldLetIn(j, jb.Invite)
	} else {
		var err error
		added, err = n.Store.Add(j)
		ok = err == nil && n.Store.letIn(caller, jb.Invite)
	}
	if !ok {
		if doc, _ := n.Store.Doc(); doc.Creator == n.ID.ID() { // the creator knows best
			return httpErr{http.StatusGone, "the invitation does not count any more"}
		}
		return httpErr{http.StatusForbidden, "not let in"}
	}
	if in.Look {
		return writeJSON(w, map[string]any{"records": n.Store.docs()})
	}
	if added {
		n.changed()
	}
	recs, _ := n.Store.Missing(Summary{CrewID: n.Store.CrewID()}, batchEvents)
	return writeJSON(w, map[string]any{"records": nonNil(recs)})
}

func (n *Node) handleBlob(w http.ResponseWriter, r *http.Request, caller string, body []byte) error {
	if n.Blobs == nil {
		return httpErr{http.StatusNotFound, "no files"}
	}
	data, err := n.Blobs.Get(r.PathValue("sum"))
	if err != nil {
		return httpErr{http.StatusNotFound, noFileHere}
	}
	if len(data) > smallBlob && r.Header.Get(headerBig) == "" { // it would refuse the file, and load it again and again
		return httpErr{http.StatusNotFound, noFileHere}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, err = w.Write(data)
	return err
}

func nonNil(r []Record) []Record {
	if r == nil {
		return []Record{}
	}
	return r
}

func randomID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system's random source failing is not recoverable
	}
	return b64.EncodeToString(b)
}
