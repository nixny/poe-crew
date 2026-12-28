// Package report sends a player's problem report to the app's developer: into a Discord channel through a webhook
// (decided 21.12.: every crew, with a server, solo or without one, reaches the developer the same way), or as a
// prepared GitHub issue the player sends themself. No server keeps reports any more.
//
// The webhook's address comes into the app only at the release build (a GitHub secret), never into the source.
// Whoever pulls it out of the app could post into the channel; the developer then deletes the webhook and makes a
// new one for the next release. Nothing here can mention anyone (allowed_mentions is empty).
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Report is one problem report. It names nobody (nixny, 28.12.): no contact, no account, and the logs without names
// (Names). Who wants an answer writes to the developer themself.
type Report struct {
	Text    string // what happened, in the player's words
	Log     string // optional: the app's own diagnosis, which the player saw before sending
	GameLog string // optional: the game's log without chat (FilterGameLog), to compare with the app's
	Version string // app version
	Mode    string // server, solo, p2p
	OS      string // windows, darwin, linux
}

// Limits of what one report carries.
const (
	MinText = 10
	MaxText = 1500      // fits one Discord message with the header
	MaxLog  = 256 << 10 // the attached diagnosis
	MaxMeta = 100       // version, mode, system
)

// ErrInput: the report is too short or too long.
var ErrInput = errors.New("report: text too short or too long")

// Clean trims the report and checks its size.
func (r Report) Clean() (Report, error) {
	r.Text = strings.TrimSpace(r.Text)
	n := len([]rune(r.Text))
	if n < MinText || n > MaxText || len(r.Log) > MaxLog || len(r.GameLog) > MaxGameLog {
		return r, ErrInput
	}
	for _, s := range []*string{&r.Version, &r.Mode, &r.OS} {
		*s = strings.TrimSpace(*s)
		if rs := []rune(*s); len(rs) > MaxMeta {
			*s = string(rs[:MaxMeta])
		}
	}
	return r, nil
}

// header is the line above the text: version, mode, system.
func (r Report) header() string {
	return strings.Join([]string{"Crew " + orDash(r.Version), orDash(r.Mode), orDash(r.OS)}, " · ")
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

// maxMessage is the longest message Discord takes.
const maxMessage = 2000

// Send posts the report into the developer's Discord channel through the webhook; the diagnosis, if any, as a
// file. The text goes in a code block, so nothing in it formats, links or mentions.
func Send(ctx context.Context, client *http.Client, webhook string, r Report) error {
	if !strings.HasPrefix(webhook, "https://discord.com/api/webhooks/") && !strings.HasPrefix(webhook, "https://discordapp.com/api/webhooks/") {
		return errors.New("report: no webhook")
	}
	text := strings.ReplaceAll(r.Text, "```", "'''")
	head := r.header()
	if room := maxMessage - len([]rune(head)) - 9; room < len([]rune(text)) { // Discord refuses a longer message whole
		text = string([]rune(text)[:max(room, 0)])
	}
	msg := map[string]any{
		"username":         "Crew – Problem",
		"content":          head + "\n```\n" + text + "\n```",
		"allowed_mentions": map[string]any{"parse": []string{}},
	}
	payload, _ := json.Marshal(msg)
	var body bytes.Buffer
	ctype := "application/json"
	if r.Log == "" && r.GameLog == "" {
		body.Write(payload)
	} else {
		mw := multipart.NewWriter(&body)
		pw, _ := mw.CreateFormField("payload_json")
		pw.Write(payload)
		n := 0
		for _, f := range []struct{ name, text string }{{"diagnose.txt", r.Log}, {"spiel-log.txt", r.GameLog}} {
			if f.text == "" {
				continue
			}
			fw, _ := mw.CreateFormFile("files["+strconv.Itoa(n)+"]", f.name)
			io.WriteString(fw, f.text)
			n++
		}
		mw.Close()
		ctype = mw.FormDataContentType()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", ctype)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("report: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("report: discord answered %d", resp.StatusCode)
	}
	return nil
}

// IssueURL is the address of a new GitHub issue with the report filled in, for the player to look at and send
// themself (the diagnosis stays out: an issue is public).
func IssueURL(repo string, r Report) string {
	repo = strings.TrimSuffix(strings.TrimSpace(repo), "/")
	if !strings.HasPrefix(repo, "https://github.com/") {
		return ""
	}
	title := []rune(strings.Join(strings.Fields(r.Text), " "))
	if len(title) > 60 {
		title = append(title[:57], '…')
	}
	q := url.Values{"title": {string(title)}, "body": {r.header() + "\n\n" + r.Text}}
	return repo + "/issues/new?" + q.Encode()
}

var (
	logSecrets = []*regexp.Regexp{
		regexp.MustCompile(`tskey-[A-Za-z0-9_-]+`),                                                                          // Tailscale keys
		regexp.MustCompile(`(?i)(bearer|token|secret|key|password|code)([=: ]+)\S+`),                                        // anything named like a secret
		regexp.MustCompile(`https?://(?:discord(?:app)?\.com)/api/webhooks/\S+`),                                            // webhooks
		regexp.MustCompile(`POECREW(?:SRV)?1\.[A-Za-z0-9_-]+`),                                                              // invitation codes, access codes
		regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),                                                // e-mail addresses
		regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`),                                                                   // addresses of a device or a home
		regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){7}[0-9a-f]{1,4}\b|\b(?:[0-9a-f]{1,4}:){1,6}(?::[0-9a-f]{1,4}){1,6}\b`), // the same, IPv6
		regexp.MustCompile(`#[0-9A-Za-z_-]{16,}`),                                                                           // a key after # in an address (the app page's)
		regexp.MustCompile(`\b[0-9a-fA-F]{24,}\b`),                                                                          // long hex: keys, tokens, fingerprints
		regexp.MustCompile(`\b\d{17,20}\b`),                                                                                 // Discord's numbers for accounts and servers
		regexp.MustCompile(`\b[A-Za-z0-9_-]{32,}\b`),                                                                        // long random strings: tokens
		regexp.MustCompile(`(?i)\b[A-Z0-9]{4}(?:-[A-Z0-9]{4}){2,}\b`),                                                       // join codes of a crew at a server
	}
)

// CleanLog makes the app's own log fit to send: only its last MaxLog bytes, the player's home folder and user
// name replaced, and everything that looks like a key, token, invitation, webhook, Discord number, e-mail or network address cut
// out. The game's log is never part of it (it holds the chat).
func CleanLog(s, home, user string) string {
	if len(s) > MaxLog {
		s = s[len(s)-MaxLog:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	for i, re := range logSecrets {
		if i == 1 {
			s = re.ReplaceAllString(s, "$1$2<hidden>")
			continue
		}
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			if strings.HasPrefix(m, "127.0.0.") { // this computer itself
				return m
			}
			return "<hidden>"
		})
	}
	if home != "" && len(home) > 3 {
		s = strings.ReplaceAll(s, home, "~")
		s = strings.ReplaceAll(s, strings.ReplaceAll(home, `\`, `/`), "~")
	}
	if user != "" && len(user) > 2 {
		s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(user)).ReplaceAllString(s, "<user>")
	}
	return s
}

// MaxGameLog is how much of the game's log a report carries (its newest part).
const MaxGameLog = 512 << 10

// Names replaces names in the logs of one report by numbers: "<me1>" for the player's own, "<player1>" for anybody
// else, the same number for the same name, so a reader still sees who is who.
type Names struct {
	tag map[string]string // name in lower case → what stands for it
	n   map[string]int
}

// NewNames knows the player's own names (account, characters) and others (crew, members, a server's address).
func NewNames(own, others []string) *Names {
	n := &Names{tag: map[string]string{}, n: map[string]int{}}
	for _, s := range own {
		n.of(s, "me")
	}
	for _, s := range others {
		n.of(s, "player")
	}
	return n
}

func (n *Names) of(name, kind string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	if k == "" {
		return name
	}
	if n.tag[k] == "" {
		n.n[kind]++
		n.tag[k] = "<" + kind + strconv.Itoa(n.n[kind]) + ">"
	}
	return n.tag[k]
}

// Hide replaces every name known by now, wherever it stands as a word of its own. Names of one or two letters stay:
// they would cut up the text, and the lines that name a player are done by FilterGameLog.
func (n *Names) Hide(s string) string {
	var known []string
	for k := range n.tag {
		if len([]rune(k)) > 2 {
			known = append(known, regexp.QuoteMeta(k))
		}
	}
	if len(known) == 0 {
		return s
	}
	slices.SortFunc(known, func(a, b string) int { return len(b) - len(a) }) // "Kai Ito" before "Kai"
	re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_<])(` + strings.Join(known, "|") + `)($|[^\p{L}\p{N}_>])`)
	for range 2 { // two names with one sign between them share it: the second round finds the second
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			g := re.FindStringSubmatch(m)
			return g[1] + n.tag[strings.ToLower(g[2])] + g[3]
		})
	}
	return s
}

var (
	// gameLine: a line the game wrote, with its date; systemLine: one of its messages to the player.
	gameLine   = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)
	systemLine = regexp.MustCompile(`^: (.*)$`)
	// clientLine: what stands before the text of every line of the game's client.
	clientLine = regexp.MustCompile(`^([^\[]*\[[A-Z]+ Client \d+\] )(.*)$`)
	// techLine: the engine's own lines that help to understand an error, by how they begin. Taken from a real log of
	// 8,700 lines (28.12.); the marks and beginnings missing here on purpose name a guild or a file of the player's.
	techLine = regexp.MustCompile(`^(?:\[SCENE\] Set Source \[|\[(?:ENGINE|STREAMLINE|RENDER|D3D1[12]|VULKAN|WINDOW|TEXTURE|STARTUP|MAT|JOB|SOUND|FMOD|LOADING SCREEN|GRAPH|MESH|` +
		`STORAGE|BUNDLE|RESOURCE|SHADER|DXC|PARTICLE|TRAILS|ENTITY2|HTTP2|LMDB|MEMORY|VIDEO|EXCEPTION)\] |` +
		`Generating level \d+ area "|(?:Tile|Doodad) hash: \d|Client-Safe Instance ID = \d|Got Instance Details from |Connecting to instance server at |` +
		`Connect time to instance server was |Async connecting to |Connected to \S+ in \d|Abnormal disconnect: |Enumerated (?:adapter: |device for adapter|output for adapter )|` +
		`Failed to (?:resize swapchain|create effect graph node|preload UI assets)|Tried to issue a MoveTo |Matching object found for InstanceClient|` +
		`Atlas input suspension |Closing game gracefully|Deadlock detected|Unable to load steam stats)`)
	// namedLine: the messages that begin with a character's name.
	namedLine = regexp.MustCompile(`^(\S+)( (?:has been slain|has committed suicide|has joined the area|has left the area)\.| \([^)]+\) is now level \d+)\s*$`)
	// plainLine: the messages without a name that the app reads or that help to understand it.
	plainLine = regexp.MustCompile(`^(?:You have entered [^:]+\.|You have played for [\d a-z,]+\.|(?:You have died|Deaths?|Total deaths)[: ]*\d+(?: times?)?\.?|` +
		`\d+ Items? identified|Collected an? .+ Key|Trade accepted\.|Failed to apply item:.*|Not enough room for item\.|Error: You can only Respawn at Checkpoint.*|` +
		`.* in your inventory has been consumed.*)\s*$`)
)

// FilterGameLog makes the game's log fit to send: its newest MaxGameLog bytes, the characters' names replaced (names) and
// then cleaned like the app's log (CleanLog). Only what is known goes along: the game's messages to the player and the
// engine's lines named above. Of everything else, all chat among it whatever its form, only the time stays. It is not
// looked for chat: a form of it nobody has thought of would get through (proposed by the Infra session, 28.12.).
func FilterGameLog(s, home, user string, names *Names) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		if !gameLine.MatchString(line) {
			continue
		}
		if m := clientLine.FindStringSubmatch(line); m == nil {
			if !strings.HasSuffix(line, " ***** LOG FILE OPENING *****") { // the game was started
				continue
			}
		} else if said := systemLine.FindStringSubmatch(m[2]); said != nil {
			if who := namedLine.FindStringSubmatch(said[1]); who != nil {
				line = m[1] + ": " + names.of(who[1], "player") + who[2]
			} else if !plainLine.MatchString(said[1]) {
				line = m[1] + ": <left out>"
			}
		} else if !techLine.MatchString(m[2]) {
			line = m[1] + "<left out>"
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	out := b.String()
	if len(out) > MaxGameLog {
		out = out[len(out)-MaxGameLog:]
		if i := strings.IndexByte(out, '\n'); i >= 0 {
			out = out[i+1:]
		}
	}
	return CleanLog(names.Hide(out), home, user)
}
