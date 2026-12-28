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
	"strconv"
	"strings"
)

// Report is one problem report.
type Report struct {
	Text    string // what happened, in the player's words
	Log     string // optional: the app's own diagnosis, which the player saw before sending
	GameLog string // optional: the game's log without chat (FilterGameLog), to compare with the app's
	Version string // app version
	Mode    string // server, solo, p2p
	OS      string // windows, darwin, linux
	Contact string // optional: how the developer can reach the player (e.g. their Discord name)
	// DiscordID: optional, the player's own Discord user ID, set only when the contact they left is the name of
	// their Discord sign-in. The message then links the name to that profile, one click for the developer
	// (nixny, 25.12.). It never goes into a GitHub issue: that one is public.
	DiscordID string
}

// Limits of what one report carries.
const (
	MinText = 10
	MaxText = 1500      // fits one Discord message with the header
	MaxLog  = 256 << 10 // the attached diagnosis
	MaxMeta = 100       // version, mode, system, contact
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
	for _, s := range []*string{&r.Version, &r.Mode, &r.OS, &r.Contact} {
		*s = strings.TrimSpace(*s)
		if rs := []rune(*s); len(rs) > MaxMeta {
			*s = string(rs[:MaxMeta])
		}
	}
	if n := len(r.DiscordID); n < 15 || n > 20 || strings.Trim(r.DiscordID, "0123456789") != "" || r.Contact == "" {
		r.DiscordID = "" // Discord's IDs are numbers; without a contact the player wanted no name on the report
	}
	return r, nil
}

// header is the line above the text: version, mode, system, contact. For the public issue: plain, without a profile.
func (r Report) header() string {
	return r.headerWith(r.Contact)
}

func (r Report) headerWith(contact string) string {
	parts := []string{"Crew " + orDash(r.Version), orDash(r.Mode), orDash(r.OS)}
	if contact != "" {
		parts = append(parts, "Kontakt: "+contact)
	}
	return strings.Join(parts, " · ")
}

// noMarkdown takes Discord's formatting out of a text the player typed (it stands outside the code block): no
// hidden link, no bold, no mention. An address written out (https://…) still shows as what it is.
var noMarkdown = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "]", `\]`,
	"(", `\(`, ")", `\)`, "<", `\<`, ">", `\>`)

// discordHeader is the header for the developer's channel: the contact as typed, and with a Discord ID as a link
// to that profile (https://discord.com/users/<id> opens it in Discord). Other contacts stay text: Discord makes no
// link of an e-mail address or a name.
func (r Report) discordHeader() string {
	contact := noMarkdown.Replace(r.Contact)
	if r.DiscordID != "" {
		contact = "[" + contact + "](https://discord.com/users/" + r.DiscordID + ")"
	}
	return r.headerWith(contact)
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
	head := r.discordHeader()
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
		regexp.MustCompile(`tskey-[A-Za-z0-9_-]+`),                                   // Tailscale keys
		regexp.MustCompile(`(?i)(bearer|token|secret|key|password|code)([=: ]+)\S+`), // anything named like a secret
		regexp.MustCompile(`https?://(?:discord(?:app)?\.com)/api/webhooks/\S+`),     // webhooks
		regexp.MustCompile(`POECREW(?:SRV)?1\.[A-Za-z0-9_-]+`),                       // invitation codes, access codes
		regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),         // e-mail addresses
		regexp.MustCompile(`\b100\.(?:\d{1,3}\.){2}\d{1,3}\b`),                       // tailnet addresses
		regexp.MustCompile(`#[0-9A-Za-z_-]{16,}`),                                    // a key after # in an address (the app page's)
		regexp.MustCompile(`\b[0-9a-fA-F]{24,}\b`),                                   // long hex: keys, tokens, fingerprints
		regexp.MustCompile(`\b[A-Za-z0-9_-]{32,}\b`),                                 // long random strings: tokens
	}
)

// CleanLog makes the app's own log fit to send: only its last MaxLog bytes, the player's home folder and user
// name replaced, and everything that looks like a key, token, invitation, webhook, e-mail or tailnet address cut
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
		s = re.ReplaceAllString(s, "<hidden>")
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

// chatLine: a line someone wrote in the game's chat (local, # global, % party, & guild, $ trade, @ whisper), as
// the game logs it after its "[… Client n] " prefix: a name (maybe with a guild tag) and a colon. The game's own
// messages begin with ": " or a bracket instead.
var chatLine = regexp.MustCompile(`^[^\[]*\[[A-Z]+ Client \d+\] [#%&$@]?(?:(?:From|To) )?(?:<[^>]*> ?)?[^:\s\[][^:]*: `)

// FilterGameLog makes the game's log fit to send: its newest MaxGameLog bytes without any chat line (they hold
// what players wrote), then cleaned like the app's log (CleanLog).
func FilterGameLog(s, home, user string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if !chatLine.MatchString(line) {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	out := b.String()
	if len(out) > MaxGameLog {
		out = out[len(out)-MaxGameLog:]
		if i := strings.IndexByte(out, '\n'); i >= 0 {
			out = out[i+1:]
		}
	}
	return CleanLog(out, home, user)
}
