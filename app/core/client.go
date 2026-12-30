// Package core is the platform-independent heart of the Crew app (version 2): talking to the server,
// logging in, the heartbeat and the settings file. The Windows program (and later the Mac program) wraps it
// with a window, a tray icon, the game-log reader and the overlay.
//
// Every request carries X-PoeCrew: 1 (the server's CSRF guard) and X-PoeCrew-App: <version>, so the server can
// refuse apps that are too old with a clear "please update" (ErrOutdated) instead of failing in odd ways.
package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"poecrew/media"
	"poecrew/triggers"
)

// ErrOutdated means the server no longer accepts this app version. The app should offer the update.
var ErrOutdated = errors.New("app outdated")

// ErrAuth means the login is missing or expired. The app should offer to log in again.
var ErrAuth = errors.New("login required")

// APIError is an error answer from the server with its code (translated by the app from its language files).
type APIError struct {
	Status int
	Code   string
}

func (e *APIError) Error() string { return fmt.Sprintf("server: %d %s", e.Status, e.Code) }

// Client talks to one Crew server.
type Client struct {
	Server     string // e.g. https://crew.example.org, without trailing slash
	Token      string // app session token; empty until logged in
	AppVersion string
	HTTP       *http.Client
	// BrowserBase, if set, is the address a browser uses instead of Server (the app's local dashboard for a
	// server that is only in the tailnet).
	BrowserBase string
	// LoginPage, if set, writes what the browser shows when it comes back from the login (ok: signed in or not).
	// Without it the answer is one plain line, which is all a test needs.
	LoginPage func(w http.ResponseWriter, ok bool)
}

// NewClient prepares a client with sensible timeouts.
// browserBase is where a browser reaches the server: the server itself, or the app's local dashboard when the
// server is only in the tailnet (BrowserBase set).
func (c *Client) browserBase() string {
	if c.BrowserBase != "" {
		return c.BrowserBase
	}
	return c.Server
}

func NewClient(server, token, appVersion string) *Client {
	return &Client{
		Server:     strings.TrimRight(server, "/"),
		Token:      token,
		AppVersion: appVersion,
		HTTP:       &http.Client{Timeout: 20 * time.Second},
	}
}

// Do sends a JSON request and decodes the JSON answer into out (if not nil).
func (c *Client) Do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Server+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-PoeCrew", "1")
	req.Header.Set("X-PoeCrew-App", c.AppVersion)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUpgradeRequired:
		return ErrOutdated
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrAuth
	case resp.StatusCode >= 300:
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(data, &e)
		return &APIError{resp.StatusCode, e.Error}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// PostFile sends a file as the raw request body (uploads such as the profile picture).
func (c *Client) PostFile(path string, body []byte) error {
	req, err := http.NewRequest("POST", c.Server+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-PoeCrew", "1")
	req.Header.Set("X-PoeCrew-App", c.AppVersion)
	req.Header.Set("Content-Type", "application/octet-stream")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		return &APIError{resp.StatusCode, e.Error}
	}
	return nil
}

// Info is what the server says about itself (GET /api/v2/info).
type Info struct {
	Version   string `json:"version"`
	API       int    `json:"api"`
	MinApp    string `json:"min_app"`
	Discord   bool   `json:"discord"`
	SourceURL string `json:"source_url"`
}

// Info asks the server what it offers. Used when a server address is entered, to check it really is one.
func (c *Client) Info() (*Info, error) {
	var i Info
	if err := c.Do("GET", "/api/v2/info", nil, &i); err != nil {
		return nil, err
	}
	if i.API == 0 {
		return nil, errors.New("not a Crew server")
	}
	return &i, nil
}

// Heartbeat tells the server the app is alive and whether the game runs. Only "playing" keeps a crew from
// being cleaned up after 90 days. Sent every few minutes.
// afk (game running, nothing touched for AFKAfter) goes along only when true, and a server older than it, which
// refuses the field, gets the beat again without it.
func (c *Client) Heartbeat(playing, afk bool) error {
	in := map[string]bool{"playing": playing}
	if !afk {
		return c.Do("POST", "/api/v2/app/heartbeat", in, nil)
	}
	in["afk"] = true
	err := c.Do("POST", "/api/v2/app/heartbeat", in, nil)
	if err != nil && err != ErrAuth && err != ErrOutdated {
		delete(in, "afk")
		return c.Do("POST", "/api/v2/app/heartbeat", in, nil)
	}
	return err
}

// Found is a character of the game log that is not in the profile.
type Found struct {
	Name   string `json:"name"`
	Class  string `json:"class,omitempty"`
	Level  int    `json:"level,omitempty"`
	Deaths int    `json:"deaths,omitempty"`
}

// Me is the logged-in account as the app needs it.
type Me struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Lang string `json:"lang"`
	// Avatar: the player's own picture on the server, else the address of their Discord picture. The setup guide
	// shows it; without the field here the page never saw it.
	Avatar string `json:"avatar,omitempty"`
	// Discord: the account signed in with Discord (not solo). The app page says so.
	Discord bool `json:"discord,omitempty"`
	// DiscordID: that account's Discord user ID (only the account itself gets it).
	DiscordID string `json:"discord_id,omitempty"`
	Crew      *struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Role     string `json:"role"`
		Deleting bool   `json:"deleting"`
		// Rev changes when the crew does (members, roles, names, the join code), not by playing. The feed has the
		// same one: another text there means the profile and the crew are to be loaded again.
		Rev string `json:"rev,omitempty"`
	} `json:"crew"`
	// CrewOut: out of the last crew without having left it (why: removed, deleted, inactive), until the player has
	// seen it or is in a crew again. The app page says so where the crew was.
	CrewOut *struct {
		Name string `json:"name"`
		Why  string `json:"why"`
		At   int64  `json:"at"`
	} `json:"crew_out,omitempty"`
	Characters []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Class  string `json:"class,omitempty"`
		Level  int    `json:"level,omitempty"`
		Main   bool   `json:"main"`
		Hidden bool   `json:"hidden"`
	} `json:"characters"`
	// Suggested: characters found in the game log that the player has not taken into the profile (and nobody else of
	// the crew has). The app tells of each once and the profile offers it with a switch.
	Suggested []Found `json:"suggested,omitempty"`
	// No crew yet: may this account found one (a closed server lets only its operator), and does a crew moved from
	// version 1 wait for the player to take over the old one.
	CanCreateCrew bool `json:"can_create_crew"`
	V1Open        bool `json:"v1_open"`
}

// Me returns the logged-in account.
// History sends deaths and level-ups from the part of the game log that the app did not read along (the log read
// again, app/desktop/logread.go): at most 500 at a time, each with its line's mark and time. The server counts what
// it does not have yet, quietly, and says how much that was; a batch may be sent as often as one likes.
func (c *Client) History(now int64, events []*LogEvent) (deaths, levels int, err error) {
	var out struct {
		Deaths int `json:"deaths"`
		Levels int `json:"levels"`
	}
	err = c.Do("POST", "/api/v2/app/events/history", map[string]any{"now": now, "events": events}, &out)
	return out.Deaths, out.Levels, err
}

func (c *Client) Me() (*Me, error) {
	var m Me
	if err := c.Do("GET", "/api/v2/me", nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SeqEvent is a game-log event with its running number. The number (with the installation's epoch) lets the
// server ignore events it already has when a batch is sent twice after a network error.
type SeqEvent struct {
	Seq int64 `json:"seq"`
	LogEvent
}

// SendEvents sends a batch of game events. Returns how many the server had not seen yet and the number it has
// counted up to for this installation (0 from a server that does not say). "now" is this PC's clock at sending:
// the server takes only its difference to an event's own time, so an event that waited counts when it happened.
func (c *Client) SendEvents(epoch string, events []SeqEvent) (accepted int, seq int64, err error) {
	var out struct {
		Accepted int   `json:"accepted"`
		Seq      int64 `json:"seq"`
	}
	err = c.Do("POST", "/api/v2/app/events", map[string]any{"epoch": epoch, "events": events, "now": time.Now().Unix()}, &out)
	return out.Accepted, out.Seq, err
}

// FeedItem is one entry of the crew's feed (GET /api/v2/crew/feed).
type FeedItem struct {
	At        int64           `json:"at"`
	Name      string          `json:"name"`
	Character string          `json:"character"`
	Kind      string          `json:"kind"`
	Account   string          `json:"account"`
	Level     int             `json:"level"`
	Class     string          `json:"class"`
	Area      string          `json:"area"`
	Cards     []triggers.Card `json:"cards"` // what the crew sees and hears for it; none = no card (history only)
}

// Feed returns the crew's latest events, oldest first.
func (c *Client) Feed() (items []FeedItem, rev string, err error) {
	items, rev, _, err = c.FeedAll()
	return items, rev, err
}

// FeedAll is Feed with the crew's setting that comes with it: off, the parts it switched off of what the app brings along.
// A server from before there were three switches knows only all of it or nothing.
func (c *Client) FeedAll() (items []FeedItem, rev string, off media.StdOff, err error) {
	var out struct {
		Feed       []FeedItem   `json:"feed"`
		Rev        string       `json:"rev"`
		StdOff     media.StdOff `json:"std_off"`
		NoStandard bool         `json:"no_standard"`
		Levels     bool         `json:"levels"` // a hidden character's is not among them
	}
	err = c.Do("GET", "/api/v2/crew/feed", nil, &out)
	for i := range out.Feed { // a server until 2.0 tells it with a death, and now the cards would show it
		if it := &out.Feed[i]; !out.Levels && it.Kind == "death" {
			it.Level = 0
		}
	}
	return out.Feed, out.Rev, out.StdOff.Settled(out.NoStandard), err
}

// MediaItem is one of the crew's files on the server.
type MediaItem struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Slot    string  `json:"slot"`
	Name    string  `json:"name"`
	Size    int64   `json:"size"`
	Seconds float64 `json:"seconds"`
	URL     string  `json:"url"` // /media/<crew>/<sha256>.<ext>
	Blocked bool    `json:"blocked"`
	State   string  `json:"state"` // "new": not released yet (does not play)
}

// Media lists the crew's files, newest first.
func (c *Client) Media() ([]MediaItem, error) {
	var out struct {
		Media []MediaItem `json:"media"`
	}
	err := c.Do("GET", "/api/v2/crew/media", nil, &out)
	return out.Media, err
}

// Fetch downloads a file of the crew (path as the server gave it), at most max bytes.
func (c *Client) Fetch(path string, max int64) ([]byte, error) {
	if !strings.HasPrefix(path, "/media/") {
		return nil, fmt.Errorf("fetch: unexpected path %q", path)
	}
	req, err := http.NewRequest("GET", c.Server+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-PoeCrew-App", c.AppVersion)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", path, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("fetch %s: too large", path)
	}
	return b, nil
}
