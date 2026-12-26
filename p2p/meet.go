package p2p

// Meeting point on Discord (nixny, 23.12.): the creator makes a webhook in a Discord channel and pastes its address,
// the friends only paste the join code. No bot, no login. It serves a crew without a server in two ways:
//
//   - beside Tailscale it brings everyone up to date without two apps being awake at the same time, also a friend
//     who joins while nobody plays;
//   - without Tailscale it is the only way, a stopgap: news takes a few seconds, in a busy crew longer.
//
// A webhook can post messages and read, change and delete its own by their number, but not list them. So the crew
// knows one message, the board, and finds everything from there:
//
//   - the board: per member the number of their page and how far it goes, and in a file the newest records of
//     everyone ("news"). An app that looks regularly needs only this one request.
//   - a page per member: everything they have to say (events, profile, join; the creator's also has the crew
//     documents, everyone's joins and what removed players left). Its old part is one file that rarely changes,
//     the rest a small one. Who was away reads the pages that go further than their own copy.
//
// Two apps may write the board at once, and the later one wins. That is no loss: what the board says only ever
// grows, every app puts back what it knows and does not find there, and every record is signed and numbered.
// Discord sees only ciphertext. Whoever has the join code can read along and delete messages, not forge any.

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	mrand "math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailscale.com/util/testenv"
)

// MeetConfig is where a crew meets. It is part of the join code.
type MeetConfig struct {
	Hook  string `json:"h"` // the webhook: "<id>/<token>"
	Board string `json:"b"` // the board's message number
	Key   string `json:"k"` // 32 random bytes, base64: encrypts everything
	// V is the format of all that is written there (meetFormat). An app that does not know it reads and writes nothing:
	// it would take the board for spoilt and write its own over it. So a new format always comes with a new board. The
	// creator signs where that is, so nobody else can keep the others away with a high number.
	V int `json:"v,omitempty"`
}

// meetFormat is the newest format of the meeting point this app knows (MeetConfig.V).
const meetFormat = 0

// newer tells whether the crew meets in a way that only a newer version of the app understands.
func (c *MeetConfig) newer() bool { return c != nil && c.V > meetFormat }

var (
	// ErrMeetGone: the webhook or the board was deleted in Discord.
	ErrMeetGone = errors.New("p2p: the crew's meeting point is gone")
	// ErrMeetWait: Discord asked to slow down until Meet.Wait, or a file was replaced while it was fetched. What is
	// not out yet goes with the next round (Meet.Next).
	ErrMeetWait = errors.New("p2p: Discord asks to wait")
	// ErrMeetOut: the meeting point moved and this player was not told where to: the creator removed them.
	ErrMeetOut = errors.New("p2p: this player was removed from the crew")
	// ErrMeetHook: that is not a webhook address.
	ErrMeetHook = errors.New("p2p: not a Discord webhook address")
)

const (
	meetPrefix   = "pcb1:"
	meetTail     = 64 << 10           // a page's changing part; larger: folded into the old part
	meetPageRest = 3 * time.Minute    // pages are written at most this often; until then the news carry it
	meetNewsOld  = 60                 // records that stay in the news although their page has them
	meetNewsMax  = 1000               // hard limit of the news
	meetMaxFile  = 20 << 20           // Discord takes no larger one (10 MB until September 2026)
	meetMaxPlain = 64 << 20           // such a file unpacked: a page has a player's whole history
	meetMaxRecs  = MaxEventsPerPlayer // … and its records
	meetMaxV     = 1 << 40            // nobody writes a page that often
)

// errMeetSpoilt: somebody who knows the webhook, perhaps one the creator removed, wrote over a message of the crew. It
// counts as empty: whoever it belongs to writes it again.
var errMeetSpoilt = errors.New("p2p: an unreadable message on Discord")

const realDiscordAPI = "https://discord.com/api/v10"

// DiscordAPI is the base of Discord's HTTP API. Tests point it at a fake; one that forgets gets errTestDiscord and
// reaches nobody (realInTest: the one test that means the real one).
var (
	DiscordAPI     = realDiscordAPI
	errTestDiscord = errors.New("p2p: a test must name its own Discord")
	realInTest     bool
)

const maxPending = 5000

var kindOrder = map[string]int{KindCrew: 0, KindJoin: 1, KindProfile: 2, KindEvent: 3} // so what depends on it fits

var hookPath = regexp.MustCompile(`^\d{5,25}/[A-Za-z0-9_-]{20,200}$`)

var hookURL = regexp.MustCompile(`^https://(?:(?:ptb|canary)\.)?discord(?:app)?\.com/api/(?:v\d+/)?webhooks/(\d{5,25})/([A-Za-z0-9_-]{20,200})/?$`)

// ParseHook reads a webhook address as Discord's "Copy Webhook URL" gives it.
func ParseHook(s string) (string, error) {
	m := hookURL.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", ErrMeetHook
	}
	return m[1] + "/" + m[2], nil
}

// Meet is one app's side of the meeting point. The exported part is kept between starts.
type Meet struct {
	Crew  string               `json:"crew"`  // of which crew
	DocV  int64                `json:"doc_v"` // the crew document's version Cfg goes with
	Cfg   MeetConfig           `json:"cfg"`
	Mine  string               `json:"mine"`   // the own page's message number
	Old   string               `json:"old"`    // … and its old part's attachment
	OldTo meetHas              `json:"old_to"` // how far that goes
	Known map[string]meetEntry `json:"known"`  // what any board said, the furthest of each
	// Every page of this board was read once. The creator's also has what others said, which its entry does not tell.
	Through bool                   `json:"through,omitempty"`
	Files   map[string]meetFileRef `json:"files,omitempty"` // the crew's files this player put there (meetfiles.go)
	Left    []meetLeft             `json:"left,omitempty"`  // boards the crew moved away from (meetmove.go)
	More    bool                   `json:"-"`               // files are under way: go on soon
	HTTP    *http.Client           `json:"-"`
	Wait    time.Time              `json:"-"`
	Stats   MeetStats              `json:"-"`

	// Per method, although Discord counts all of a webhook's requests together (measured): reading must not keep
	// an app from writing.
	waits    map[string]time.Time
	news     []Record
	board    map[string]meetEntry // the last board as it was
	edited   string
	read     map[string]meetEntry // pages read, as announced then
	pending  []Record
	wrote    time.Time
	askMine  bool                // the own page is to be read (meetKnow)
	filesV   bool                // Files changed since the page was written
	lists    map[string]meetList // others' files, as their page said
	bringing bool                // own files are left to put there
	noFile   map[string]bool     // files that are gone there or wrong
	heard    time.Time           // the last news of someone else (Next)
	pace     time.Duration       // Next
	crowded  bool                // Discord refused, or is about to (meetRoom)
	refused  bool                // it did
}

// MeetStats counts what the meeting point costs.
type MeetStats struct {
	API, Files, Limited, BoardWrites, PageWrites int
	Bytes                                        int64
}

// meetHas says how far someone's records go: events, crew documents, profile version, join.
type meetHas struct {
	E int64 `json:"e,omitempty"`
	C int64 `json:"c,omitempty"`
	P int64 `json:"p,omitempty"`
	J bool  `json:"j,omitempty"`
}

// meetEntry is a member's line on the board: their page's message, how often it was written, how far it goes.
type meetEntry struct {
	M string `json:"m"`
	V int64  `json:"v"`
	meetHas
}

func (a meetHas) with(b meetHas) meetHas {
	return meetHas{max(a.E, b.E), max(a.C, b.C), max(a.P, b.P), a.J || b.J}
}

// beyond tells whether a has something b lacks.
func (a meetHas) beyond(b meetHas) bool { return a.with(b) != b }

func meetName(id string) string { return id[:min(len(id), 10)] }

// ── Talking to Discord ───────────────────────────────────────────────────────

type meetMsg struct {
	ID          string    `json:"id"`
	Content     string    `json:"content"`
	Edited      string    `json:"edited_timestamp"`
	Attachments []meetAtt `json:"attachments"`
}

type meetAtt struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
}

func (g *meetMsg) file(name string) (id, link string) {
	for _, a := range g.Attachments {
		if a.Filename == name {
			return a.ID, a.URL
		}
	}
	return "", ""
}

type meetFile struct {
	name string
	data []byte
}

// client is what asks Discord. size: how much goes or comes, a large file takes longer than an answer.
func (m *Meet) client(size int64) *http.Client {
	hc := http.Client{Timeout: 30 * time.Second}
	if m.HTTP != nil {
		hc = *m.HTTP
	}
	if hc.Timeout > 0 {
		hc.Timeout = max(hc.Timeout, FileTime(size))
	}
	return &hc
}

// call sends one request about the webhook's messages. keep: attachments the message keeps when it is changed.
func (m *Meet) call(ctx context.Context, now time.Time, method, msg, content string, keep []string, files []meetFile) (*meetMsg, error) {
	for _, k := range []string{method, "all"} {
		if w := m.waits[k]; now.Before(w) {
			m.Wait = w
			return nil, ErrMeetWait
		}
	}
	hold := func(k string, d time.Duration) {
		if m.waits == nil {
			m.waits = map[string]time.Time{}
		}
		m.waits[k] = now.Add(d)
	}
	// Asked here and not when the package starts: the first answer is kept for every package, and that early it is "no".
	if DiscordAPI == realDiscordAPI && !realInTest && testenv.InTest() {
		return nil, errTestDiscord
	}
	path := "/webhooks/" + m.Cfg.Hook
	if msg != "" {
		path += "/messages/" + url.PathEscape(msg)
	} else {
		path += "?wait=true"
	}
	var body bytes.Buffer
	ctype := ""
	if method != http.MethodGet && method != http.MethodDelete {
		att := []map[string]any{}
		for _, id := range keep {
			att = append(att, map[string]any{"id": id})
		}
		for i, f := range files {
			att = append(att, map[string]any{"id": i, "filename": f.name})
		}
		j, _ := json.Marshal(map[string]any{"content": content, "attachments": att, "allowed_mentions": map[string]any{"parse": []string{}}})
		w := multipart.NewWriter(&body)
		w.WriteField("payload_json", string(j))
		for i, f := range files {
			p, _ := w.CreateFormFile("files["+strconv.Itoa(i)+"]", f.name)
			p.Write(f.data)
		}
		w.Close()
		ctype = w.FormDataContentType()
	}
	m.Stats.API++
	m.Stats.Bytes += int64(body.Len())
	req, err := http.NewRequestWithContext(ctx, method, DiscordAPI+path, &body)
	if err != nil {
		return nil, errors.New("p2p: Discord request")
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("User-Agent", "DiscordBot (https://github.com/nixny/poe-crew, 2)")
	resp, err := m.client(int64(body.Len())).Do(req)
	if err != nil {
		var ue *url.Error // its text has the address, and that is the secret
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("p2p: Discord not reached: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	m.Stats.Bytes += int64(len(b))
	secs := func(s string) time.Duration {
		f, _ := strconv.ParseFloat(s, 64)
		return time.Duration(f * float64(time.Second))
	}
	left, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining"))
	m.crowded = m.crowded || err == nil && left <= meetRoom
	if err == nil && left == 0 {
		hold(method, secs(resp.Header.Get("X-RateLimit-Reset-After")))
	}
	switch {
	case resp.StatusCode == http.StatusNoContent:
		return &meetMsg{}, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		m.Stats.Limited++
		m.crowded, m.refused = true, true
		var e struct {
			After  float64 `json:"retry_after"`
			Global bool    `json:"global"`
		}
		json.Unmarshal(b, &e)
		k := method
		if e.Global {
			k = "all"
		}
		hold(k, max(time.Duration(e.After*float64(time.Second)), secs(resp.Header.Get("Retry-After")), 200*time.Millisecond))
		m.Wait = m.waits[k]
		return nil, ErrMeetWait
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized:
		return nil, ErrMeetGone
	case resp.StatusCode/100 != 2:
		return nil, fmt.Errorf("p2p: Discord answered %s", resp.Status)
	}
	var out meetMsg
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("p2p: Discord's answer: %w", err)
	}
	return &out, nil
}

func (m *Meet) delete(ctx context.Context, now time.Time, msg string) error {
	_, err := m.call(ctx, now, http.MethodDelete, msg, "", nil, nil)
	return err
}

// fetch downloads an attachment (Discord's file server; it does not count towards the webhook's limits).
func (m *Meet) fetch(ctx context.Context, now time.Time, link string) ([]byte, error) {
	return m.fetchLarge(ctx, now, link, 0)
}

func (m *Meet) fetchLarge(ctx context.Context, now time.Time, link string, size int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("p2p: Discord file")
	}
	m.Stats.Files++
	resp, err := m.client(size).Do(req)
	if err != nil {
		return nil, errors.New("p2p: Discord file not reached")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, meetMaxFile+1))
	m.Stats.Bytes += int64(len(b))
	if resp.StatusCode == http.StatusNotFound { // replaced since the message was read: look again
		m.Wait = now.Add(time.Second)
		return nil, ErrMeetWait
	}
	if err != nil || resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("p2p: Discord file: %s", resp.Status)
	}
	return b, nil
}

func (m *Meet) aead() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(m.Cfg.Key)
	if err != nil || len(key) != 32 {
		return nil, errors.New("p2p: bad meeting point key")
	}
	return newGCM(key)
}

func newMeetKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func (m *Meet) seal(v any) ([]byte, error) {
	g, err := m.aead()
	if err != nil {
		return nil, err
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return nil, err
	}
	w.Close()
	return sealWith(g, z.Bytes(), meetPrefix), nil
}

func (m *Meet) open(b []byte, v any) error {
	g, err := m.aead()
	if err != nil {
		return err
	}
	plain, err := openWith(g, b, meetPrefix)
	if err != nil {
		return err
	}
	z, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return errBadRecord
	}
	if recs, ok := v.(*[]Record); ok {
		return readRecords(io.LimitReader(z, meetMaxPlain), recs)
	}
	return json.NewDecoder(io.LimitReader(z, 4<<20)).Decode(v)
}

// readRecords reads a list of records one by one, so that a small file cannot fill the memory: only what is a record is
// kept.
func readRecords(from io.Reader, to *[]Record) error {
	dec := json.NewDecoder(from)
	if t, err := dec.Token(); t == nil && err == nil {
		return nil // null: no records
	} else if t != json.Delim('[') {
		return errBadRecord
	}
	for n := 0; dec.More(); n++ {
		var r Record
		if n >= meetMaxRecs || dec.Decode(&r) != nil {
			return errBadRecord
		}
		if r.checkShape() == nil {
			*to = append(*to, r)
		}
	}
	return nil
}

func (m *Meet) sealText(v any) (string, error) {
	b, err := m.seal(v)
	return meetPrefix + base64.RawStdEncoding.EncodeToString(b), err
}

func (m *Meet) openText(s string, v any) error {
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(s, meetPrefix))
	if err != nil || !strings.HasPrefix(s, meetPrefix) {
		return errBadRecord
	}
	return m.open(b, v)
}

// ── The exchange ─────────────────────────────────────────────────────────────

// MeetSync looks at the board, takes in what is new and puts there what the others lack from this player. last: the
// app goes to rest, so the own page is written now and the board is checked once more. It returns how many records
// were new. The crew document says where the crew meets; without a meeting point it does nothing.
func (n *Node) MeetSync(ctx context.Context, m *Meet, last bool) (added int, err error) {
	if n.Store.removed(n.ID.ID()) { // learned from a code someone passed on: nobody takes anything of this player's
		return 0, ErrMeetOut
	}
	off, err := n.meetSettle(ctx, m)
	if err != nil || m.Cfg.Board == "" {
		return 0, err
	}
	if off { // switched off: the others hear of it there, a last time
		if added, err = n.meetRounds(ctx, m, true); err == nil || errors.Is(err, ErrMeetGone) {
			*m, err = Meet{HTTP: m.HTTP}, nil
		}
		return added, err
	}
	n.meetNote(ctx, m)
	added, err = n.meetRounds(ctx, m, last)
	if n.Store.removed(n.ID.ID()) {
		return added, ErrMeetOut
	}
	if err == nil {
		err = n.meetFiles(ctx, m)
	}
	return added, err
}

func (n *Node) meetRounds(ctx context.Context, m *Meet, last bool) (added int, err error) {
	added, err = n.meetOnce(ctx, m, last)
	for try := 0; last && try < 6 && (err == nil || errors.Is(err, ErrMeetWait)); try++ {
		pause := 1200 * time.Millisecond // longer than another app's reading and writing takes
		if err != nil {
			pause = m.pause(n.now())
		}
		select {
		case <-ctx.Done():
			return added, ctx.Err()
		case <-time.After(pause):
		}
		before := m.Stats.BoardWrites
		more, e := n.meetOnce(ctx, m, last)
		added, err = added+more, e
		if err == nil && m.Stats.BoardWrites == before { // all of it was still there
			break
		}
	}
	return added, err
}

// How often an app looks. Discord allows a webhook about 2.5 requests a second, all apps together (measured).
const (
	meetLook     = 5 * time.Second
	meetLookSlow = 10 * time.Second
	meetLookFull = 30 * time.Second // when Discord refuses nevertheless: from about twelve players at once
	meetLookIdle = 20 * time.Second // when nobody else had any news for meetQuiet
	meetQuiet    = 3 * time.Minute
	meetRoom     = 2 // fewer requests left than this and one: crowded
)

// Next is how long to wait after MeetSync answered err before calling it again: soon after a refusal, else the usual
// pace. When it gets crowded every app looks less often, before Discord refuses, and slowly more often again; if it
// refuses nevertheless, still less often, and those it refused do not all come back in the same second. That
// leaves room for writing, which needs two requests in a row. When eight players never pause, single news can still
// take half a minute, sometimes longer. An app with something new of its own does not wait for Next, only for
// Meet.Wait.
func (m *Meet) Next(now time.Time, err error) time.Duration {
	m.pace = max(m.pace, meetLook)
	if m.crowded {
		top := meetLookSlow
		if m.refused {
			top = meetLookFull
		}
		m.pace = max(m.pace, min(m.pace*3/2, top))
	} else {
		m.pace = max(m.pace*19/20, meetLook)
	}
	m.crowded, m.refused = false, false
	if errors.Is(err, ErrMeetWait) {
		return m.pause(now) + mrand.N(max(time.Second, m.pace-meetLookSlow))
	}
	if m.More && err == nil {
		return 2*time.Second + mrand.N(time.Second)
	}
	if m.heard.IsZero() {
		m.heard = now
	}
	pace := m.pace
	if now.Sub(m.heard) > meetQuiet {
		pace = max(pace, meetLookIdle)
	}
	return pace*9/10 + mrand.N(pace/5) // not all at once
}

// pause is how long to wait after ErrMeetWait.
func (m *Meet) pause(now time.Time) time.Duration {
	return min(max(m.Wait.Sub(now), 0)+50*time.Millisecond, 20*time.Second)
}

func (n *Node) meetOnce(ctx context.Context, m *Meet, last bool) (added int, err error) {
	msg, added, err := n.meetHear(ctx, m)
	if err != nil {
		return added, err
	}
	if _, link := msg.file("moved"); link != "" { // the crew meets elsewhere now
		if err := n.meetFollow(ctx, m, link); !errors.Is(err, errMeetForged) {
			return added, err
		} // a forged note does not count, and the next writing takes it away
	}
	return added, n.meetGive(ctx, m, last)
}

// meetHear takes what is new on the board.
func (n *Node) meetHear(ctx context.Context, m *Meet) (msg *meetMsg, added int, err error) {
	if m.Known == nil {
		m.Known = map[string]meetEntry{}
	}
	if m.read == nil {
		m.read = map[string]meetEntry{}
	}
	msg, err = m.call(ctx, n.now(), http.MethodGet, m.Cfg.Board, "", nil, nil)
	if err != nil {
		return nil, 0, err
	}
	if mark := msg.Edited + "|" + msg.ID; mark != m.edited {
		board := map[string]meetEntry{}
		if m.openText(msg.Content, &board) != nil { // spoilt: every app puts back what it knows (meetGive)
			board = map[string]meetEntry{}
		}
		var news []Record
		if _, link := msg.file("news"); link != "" {
			b, err := m.fetch(ctx, n.now(), link)
			if err != nil {
				return nil, 0, err
			}
			if m.open(b, &news) != nil {
				news = nil
			}
		}
		m.board, m.news, m.edited = board, news, mark
		for k, e := range board {
			n.meetKnow(m, k, e)
		}
		added += n.meetTake(m, news)
	}
	if m.askMine { // the own page is said to go further than this copy: true if the copy is an older one
		recs, err := n.meetRead(ctx, m, meetName(n.ID.ID()), m.Mine)
		if err != nil && !errors.Is(err, ErrMeetGone) && !errors.Is(err, errMeetSpoilt) {
			return msg, added, err
		}
		m.askMine = false
		added += n.meetTake(m, recs)
	}
	// Whoever's page goes further than this copy is read.
	for _, k := range sortedKeys(m.Known) {
		e := m.Known[k]
		if e.M == "" || e.M == m.Mine || m.read[k] == e || m.Through && !e.beyond(n.Store.meetHas(k)) {
			continue
		}
		recs, err := n.meetRead(ctx, m, k, e.M)
		if err != nil {
			if errors.Is(err, ErrMeetGone) || errors.Is(err, errMeetSpoilt) { // its owner makes a new one, or writes it again
				m.read[k] = e
				continue
			}
			return msg, added, err
		}
		added += n.meetTake(m, recs)
		m.read[k] = e
	}
	m.Through = true
	if added > 0 {
		m.heard = n.now()
		n.changed()
	}
	return msg, added, nil
}

// meetKnow keeps the newest anyone said of a member; an older board may have been written over a newer one. How far the
// own page goes nobody else can say: a wrong word of it would keep this player's events from the others for good.
func (n *Node) meetKnow(m *Meet, k string, e meetEntry) {
	was := m.Known[k]
	if e.V <= was.V || e.V > meetMaxV {
		return
	}
	if k == meetName(n.ID.ID()) && m.Mine != "" {
		if was.M == m.Mine && e != (meetEntry{was.M, e.V, was.meetHas}) {
			was.V = e.V + 1 // the right one counts again
			m.Known[k] = was
			m.askMine = m.askMine || e.M == m.Mine && e.beyond(n.Store.meetHas(k))
			return
		}
	}
	m.Known[k] = e
}

type meetPage struct {
	Old meetHas `json:"old"`
}

func (n *Node) meetRead(ctx context.Context, m *Meet, k, id string) ([]Record, error) {
	msg, err := m.call(ctx, n.now(), http.MethodGet, id, "", nil, nil)
	if err != nil {
		return nil, err
	}
	var head meetPage
	if m.openText(msg.Content, &head) != nil {
		return nil, errMeetSpoilt
	}
	names := []string{"new"}
	if head.Old.beyond(n.Store.meetHas(k)) {
		names = []string{"old", "new"}
	}
	var all []Record
	for _, name := range names {
		_, link := msg.file(name)
		if link == "" {
			continue
		}
		b, err := m.fetch(ctx, n.now(), link)
		if err != nil {
			return nil, err
		}
		var recs []Record
		if m.open(b, &recs) != nil {
			return nil, errMeetSpoilt
		}
		all = append(all, recs...)
	}
	return all, nil
}

// meetTake adds records in the order they fit; what does not fit yet waits for the next round.
func (n *Node) meetTake(m *Meet, recs []Record) (added int) {
	recs = append(m.pending, recs...)
	m.pending = nil
	slices.SortStableFunc(recs, func(a, b Record) int {
		if a.Kind == KindCrew && b.Kind == KindCrew {
			return cmp.Compare(a.Seq, b.Seq) // one chain, whoever managed the crew at the time
		}
		return cmp.Or(cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), cmp.Compare(a.Author, b.Author), cmp.Compare(a.Seq, b.Seq))
	})
	for _, r := range recs {
		ok, err := n.Store.Add(r)
		if ok {
			added++
		} else if errors.Is(err, ErrNewer) {
			n.Store.fallBehind()
		} else if (errors.Is(err, errGap) || errors.Is(err, errNotMember)) && len(m.pending) < maxPending {
			m.pending = append(m.pending, r)
		}
	}
	return added
}

// meetGive puts this player's new records on the board, and from time to time on their page.
func (n *Node) meetGive(ctx context.Context, m *Meet, last bool) error {
	id := n.ID.ID()
	me := meetName(id)
	own := n.Store.meetOwn(id, m.Known)
	have := meetReach(own, id)
	page := m.Known[me]
	inNews := map[string]bool{}
	for _, r := range m.news {
		inNews[meetKey(r)] = true
	}
	news, dirty := slices.Clone(m.news), false
	size := 0
	for _, r := range own {
		if page.covers(r) || r.Author != id && r.Kind != KindCrew { // others' records the creator keeps: only on the page
			continue
		}
		if size += len(r.Body) + 200; !inNews[meetKey(r)] {
			news, dirty = append(news, r), true
		}
	}
	if m.filesV && (!m.bringing || last) || have.beyond(page.meetHas) && (page.M == "" || last || size > meetTail || n.now().Sub(m.wrote) > meetPageRest) {
		if err := n.meetWrite(ctx, m, own, have); err != nil {
			return err
		}
		dirty = true
	}
	for k, e := range m.Known { // put back what another app's writing lost
		dirty = dirty || m.board[k].V < e.V
	}
	if !dirty {
		return nil
	}
	news = m.trim(n, news)
	text, err := m.sealText(m.Known)
	if err != nil {
		return err
	}
	file, err := m.seal(news)
	if err != nil {
		return err
	}
	msg, err := m.call(ctx, n.now(), http.MethodPatch, m.Cfg.Board, text, nil, []meetFile{{"news", file}})
	if err != nil {
		return err
	}
	m.Stats.BoardWrites++
	m.news, m.board, m.edited = news, maps.Clone(m.Known), msg.Edited+"|"+msg.ID
	return nil
}

// trim drops the oldest of what the authors' pages already have, and crew documents that a later one replaced.
func (m *Meet) trim(n *Node, news []Record) []Record {
	docs := map[int64]bool{}
	_, v := n.Store.Doc()
	for _, r := range n.Store.docs() {
		docs[r.Seq] = true
	}
	news = slices.DeleteFunc(slices.Clone(news), func(r Record) bool { return r.Kind == KindCrew && r.Seq < v && !docs[r.Seq] })
	done := 0
	for _, r := range news {
		if m.Known[meetName(r.Author)].covers(r) {
			done++
		}
	}
	drop := max(done-meetNewsOld, 0)
	out := news[:0:0]
	for _, r := range news {
		if drop > 0 && m.Known[meetName(r.Author)].covers(r) {
			drop--
			continue
		}
		out = append(out, r)
	}
	return out[max(len(out)-meetNewsMax, 0):]
}

// meetWrite writes the own page: its changing part, and the old part when that grew too large.
func (n *Node) meetWrite(ctx context.Context, m *Meet, own []Record, have meetHas) error {
	me := meetName(n.ID.ID())
	if m.Mine == "" { // this app's place was lost, but the board still knows the page (and it was read): no second one
		m.Mine, m.Old, m.OldTo = m.Known[me].M, "", meetHas{}
	}
	oldTo := m.OldTo
	split := func() (old, rest []Record) {
		for _, r := range own {
			if (r.Kind == KindEvent && r.Author == n.ID.ID() && r.Seq <= oldTo.E) || (r.Kind == KindCrew && r.Seq <= oldTo.C) {
				old = append(old, r)
			} else {
				rest = append(rest, r)
			}
		}
		return old, rest
	}
	var files []meetFile
	var keep []string
	if m.Mine == "" {
		oldTo = meetHas{}
	}
	_, rest := split()
	tail, err := m.seal(rest)
	if err != nil {
		return err
	}
	if len(tail) > meetTail {
		oldTo = meetHas{E: have.E, C: have.C}
		old, rest := split()
		b, err := m.seal(old)
		if err != nil {
			return err
		}
		if tail, err = m.seal(rest); err != nil {
			return err
		}
		files = append(files, meetFile{"old", b})
	} else if m.Mine != "" && m.Old != "" {
		keep = append(keep, m.Old)
	}
	files = append(files, meetFile{"new", tail})
	if len(m.Files) > 0 {
		b, err := m.seal(m.Files)
		if err != nil {
			return err
		}
		files = append(files, meetFile{"files", b})
	}
	text, err := m.sealText(meetPage{Old: oldTo})
	if err != nil {
		return err
	}
	method := http.MethodPatch
	if m.Mine == "" {
		method = http.MethodPost
	}
	msg, err := m.call(ctx, n.now(), method, m.Mine, text, keep, files)
	if errors.Is(err, ErrMeetGone) && m.Mine != "" { // deleted by someone: a new one with everything
		m.Mine = ""
		m.Known[me] = meetEntry{V: m.Known[me].V}
		return n.meetWrite(ctx, m, own, have)
	}
	if err != nil {
		return err
	}
	m.Stats.PageWrites++
	m.Mine, m.OldTo, m.wrote, m.filesV = msg.ID, oldTo, n.now(), false
	m.Old, _ = msg.file("old")
	m.Known[me] = meetEntry{msg.ID, m.Known[me].V + 1, have}
	return nil
}

func meetKey(r Record) string { return r.Kind + "|" + r.Author + "|" + strconv.FormatInt(r.Seq, 10) }

// covers tells whether a page that goes this far has the record.
func (e meetEntry) covers(r Record) bool {
	switch r.Kind {
	case KindEvent:
		return r.Seq <= e.E
	case KindCrew:
		return r.Seq <= e.C
	case KindProfile:
		return r.Seq <= e.P
	case KindJoin:
		return e.J
	}
	return true
}

// meetReach says how far the page of player me goes with these records.
func meetReach(own []Record, me string) (h meetHas) {
	for _, r := range own {
		switch {
		case r.Kind == KindCrew:
			h.C = max(h.C, r.Seq)
		case r.Author != me:
		case r.Kind == KindEvent:
			h.E = max(h.E, r.Seq)
		case r.Kind == KindProfile:
			h.P = max(h.P, r.Seq)
		case r.Kind == KindJoin:
			h.J = true
		}
	}
	return h
}

// meetOwn is what player id has to say to the crew: their join, profile and events, and as a former creator the crew
// documents they signed (the last one hands the crew over). The creator speaks for the crew too: all its documents,
// everyone's joins, what removed players left, and what members said who have no page on this board yet (known): the
// crew just moved, and someone new must not wait for their next evening.
func (s *Store) meetOwn(id string, known map[string]meetEntry) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Record
	if s.doc.Creator != id {
		for _, r := range s.chain {
			if r.Author == id {
				out = append(out, r)
			}
		}
	} else {
		out = append(out, s.chain...)
		for _, k := range sortedKeys(s.joins) {
			if k != id {
				out = append(out, s.joins[k])
			}
		}
		seen := map[string]bool{}
		for _, rm := range s.doc.Removed {
			if s.removedAt(rm.ID) < 0 || seen[rm.ID] {
				continue
			}
			seen[rm.ID] = true
			if r, ok := s.profiles[rm.ID]; ok {
				out = append(out, r)
			}
			out = append(out, s.events[rm.ID]...)
		}
		for _, k := range sortedKeys(s.profiles) {
			if k != id && s.isMember(k) && known[meetName(k)].M == "" {
				out = append(out, s.profiles[k])
			}
		}
		for _, k := range sortedKeys(s.events) {
			if k != id && s.isMember(k) && known[meetName(k)].M == "" {
				out = append(out, s.events[k]...)
			}
		}
	}
	if r, ok := s.joins[id]; ok {
		out = append(out, r)
	}
	if r, ok := s.profiles[id]; ok {
		out = append(out, r)
	}
	return append(out, s.events[id]...)
}

// meetHas says how far this copy goes for the member with that short name.
func (s *Store) meetHas(name string) meetHas {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := meetHas{C: s.docV()}
	for id, evs := range s.events {
		if meetName(id) == name {
			h.E = int64(len(evs))
		}
	}
	for id, r := range s.profiles {
		if meetName(id) == name {
			h.P = r.Seq
		}
	}
	for _, mb := range s.doc.Members {
		h.J = h.J || meetName(mb.ID) == name
	}
	for id := range s.joins {
		h.J = h.J || meetName(id) == name
	}
	return h
}

// JoinMeet is JoinCrew for a crew with a meeting point: the friend's app reads the crew there and leaves its join.
func JoinMeet(ctx context.Context, id *Identity, code, playerName string, blobs *Blobs, hc *http.Client, now func() time.Time) (*Node, *Meet, error) {
	c, inv, err := DecodeInvite(code)
	if err != nil {
		return nil, nil, err
	}
	if c.Meet.newer() {
		return nil, nil, ErrNewer
	}
	if c.Meet == nil {
		return nil, nil, errors.New("p2p: no meeting point in the invitation")
	}
	if now().Unix() > inv.Expires {
		return nil, nil, errors.New("p2p: the invitation has expired")
	}
	j, err := NewRecord(id, KindJoin, 1, now().Unix(), Join{CrewID: inv.CrewID, Name: playerName, Invite: c.Invite})
	if err != nil {
		return nil, nil, err
	}
	n := &Node{ID: id, Store: NewStore(inv.CrewID, inv.Root), Blobs: blobs, Now: now}
	m := &Meet{Crew: inv.CrewID, Cfg: *c.Meet, HTTP: hc}
	for { // the others may be playing right now: it waits for its turn until ctx ends
		if _, err = n.MeetSync(ctx, m, false); err == nil || errors.Is(err, ErrMeetOut) && n.Store.removed(id.ID()) {
			break // removed before: the new invitation decides
		}
		if !errors.Is(err, ErrMeetWait) {
			return nil, nil, err
		}
		select {
		case <-ctx.Done():
			return nil, nil, err
		case <-time.After(m.pause(now()) + mrand.N(500*time.Millisecond)): // not all who wait at once
		}
	}
	if n.Store.Behind() {
		return nil, nil, ErrNewer
	}
	if !n.Store.Here(id.ID()) && len(n.Store.MemberIDs()) >= MaxMembers {
		return nil, nil, errors.New("p2p: the crew is full")
	}
	if _, err := n.Store.Add(j); err != nil && !errors.Is(err, errNotMember) {
		return nil, nil, err
	}
	if !n.Store.letIn(id.ID(), c.Invite) {
		return nil, nil, errors.New("p2p: the invitation does not count any more")
	}
	if _, err = n.MeetSync(ctx, m, true); errors.Is(err, ErrMeetWait) { // joined; the others hear of it next round
		err = nil
	}
	return n, m, err
}
