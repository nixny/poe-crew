// Configuration of the Crew server.
//
// Everything that differs between installations (the public hosted server, a crew's own server, a developer's
// laptop) comes from environment variables. Nothing is hard-coded: no address, no secret, no operator.
// A config file (poecrew.toml) can be layered on top later; see infra/PLAN.md.
//
// Variables (all optional except where noted):
//
//	POECREW_LISTEN          listen address, default 127.0.0.1:8090 (put Caddy or another proxy in front);
//	                        POECREW_ADDR is accepted as an older name
//	POECREW_PUBLIC_URL      address users reach the server at, e.g. https://crew.example.org (needed for Discord);
//	                        default for a tailnet-only server: the app's local dashboard, http://127.0.0.1:47822
//	POECREW_DATA            data directory, default ./data
//	POECREW_DISCORD_ID      Discord OAuth client ID     } both needed for "Log in with Discord"
//	POECREW_DISCORD_SECRET  Discord OAuth client secret } or POECREW_DISCORD_SECRET_FILE (Docker secrets)
//	POECREW_OPERATORS       comma-separated Discord IDs (or account IDs) that may use the operator backend
//	POECREW_DEV_LOGIN       "1" enables login by name without Discord. For local testing only: a release ignores it.
//	POECREW_TRUSTED_PROXIES set (any value) if a proxy such as Caddy sets X-Forwarded-For; otherwise the
//	                        connection's address is used. POECREW_TRUST_PROXY=1 is accepted as an older name
//	POECREW_INACTIVE_DAYS   days in which nobody of a crew played before it is deleted, default 90 (0 = never)
//	POECREW_CREW_CREATE     who may create crews: "operators" (default, a closed server for one's own crew) or
//	                        "anyone" (an open server). With dev login on, the default is "anyone"
//	POECREW_MAX_CREWS       most crews this server accepts, default 5000 (set it to what the machine can carry)
//	POECREW_MIN_APP         oldest app version the server still accepts, default 2.0.0
//	POECREW_SOLO            "1": solo mode for one player on their own PC (started by the app, see solo.go)
//	POECREW_SOLO_STDIN      "1": in solo mode, stop when standard input closes (the app that started it ended)
//	POECREW_SOURCE_URL      link to this server's source code (AGPL), default the official repository
//	POECREW_ISSUES_URL      where users can open a public bug report (GitHub issues), default <source>/issues
//	POECREW_SUPPORT_URL     where users can ask questions (e.g. a Discord invite), default empty
package server

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"poecrew/tailnet"
	"strconv"
	"strings"
	"time"
)

// Config holds the settings read at start.
type Config struct {
	Addr          string
	PublicURL     string
	DataDir       string
	DiscordID     string
	DiscordSecret string
	Operators     map[string]bool
	DevLogin      bool
	TrustProxy    bool
	InactiveDays  int
	MaxCrews      int
	MinApp        string
	SourceURL     string
	IssuesURL     string
	SupportURL    string
	OpenCrews     bool // anyone may create a crew, not only operators
	Solo          bool
	SoloStdin     bool
}

// Limits are the fixed quotas and rate limits (see infra/PLAN.md, sections 5 and 6).
// They are values, not code, so an operator could later make them configurable without touching the logic.
type Limits struct {
	MaxMembers      int           // members per crew
	MediaQuotaBytes int64         // total upload space per crew
	UploadsPerHour  int           // uploads per crew and hour
	SoundMaxBytes   int64         // a short sound
	SoundMaxSeconds float64       //
	SongMaxBytes    int64         // a song (level song, death song …)
	SongMaxSeconds  float64       //
	GifMaxBytes     int64         // an animated picture
	AvatarMaxBytes  int64         // profile picture
	ReportKeep      time.Duration // how long handled complaints about media are kept
	SessionTTL      time.Duration // browser sessions, unused
	AppSessionTTL   time.Duration // app sessions, unused: the app asks only while the game runs (23.12.)
	NameChangeEvery time.Duration // display name can change once per this period
	MaxCharacters   int
}

// DefaultLimits are the starting values proposed in infra/PLAN.md.
var DefaultLimits = Limits{
	MaxMembers:      20,
	MediaQuotaBytes: 100 << 20,
	UploadsPerHour:  200, // several playlists at once; how much there may be in all is the quota's business
	SoundMaxBytes:   2 << 20,
	SoundMaxSeconds: 45, // 45 since 22.12.: a 1.x streak clip ran 35 s
	SongMaxBytes:    4 << 20,
	SongMaxSeconds:  45, // 45 since 22.12.: the overlay plays a song for at most 45 s, as in 1.x
	GifMaxBytes:     10 << 20,
	AvatarMaxBytes:  512 << 10,
	ReportKeep:      30 * 24 * time.Hour,
	SessionTTL:      60 * 24 * time.Hour,
	AppSessionTTL:   180 * 24 * time.Hour, // a break between leagues, and longer than an unused crew lives
	NameChangeEvery: 7 * 24 * time.Hour,
	MaxCharacters:   20,
}

// loadConfig reads the environment. It never fails: missing values fall back to safe defaults.
func loadConfig() Config {
	c := Config{
		Addr:      env("POECREW_LISTEN", env("POECREW_ADDR", "127.0.0.1:8090")),
		PublicURL: strings.TrimRight(env("POECREW_PUBLIC_URL", ""), "/"),
		DataDir:   env("POECREW_DATA", "data"),
		DiscordID: env("POECREW_DISCORD_ID", ""),
		// The secret is read once and never logged or sent to a browser.
		DiscordSecret: secretEnv("POECREW_DISCORD_SECRET"),
		Operators:     map[string]bool{},
		DevLogin:      env("POECREW_DEV_LOGIN", "") == "1",
		TrustProxy:    env("POECREW_TRUST_PROXY", "") == "1" || env("POECREW_TRUSTED_PROXIES", "") != "",
		InactiveDays:  90,
		MinApp:        env("POECREW_MIN_APP", "2.0.0"),
		SourceURL:     env("POECREW_SOURCE_URL", "https://github.com/nixny/poe-crew"),
	}
	if c.DevLogin && serverVersion != devVersion {
		c.DevLogin = false
		log.Printf("POECREW_DEV_LOGIN is ignored: only a server built from the source code for testing has the test login.")
	}
	c.IssuesURL = env("POECREW_ISSUES_URL", c.SourceURL+"/issues")
	c.SupportURL = env("POECREW_SUPPORT_URL", "")
	c.Solo = env("POECREW_SOLO", "") == "1"
	c.SoloStdin = env("POECREW_SOLO_STDIN", "") == "1"
	if c.PublicURL == "" {
		c.PublicURL = "http://" + c.Addr
		if tailnetMode(c.DataDir) { // browsers reach it only through the app's local dashboard
			c.PublicURL = tailnet.LocalDashboard
		}
	}
	for _, o := range strings.Split(env("POECREW_OPERATORS", ""), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.Operators[o] = true
		}
	}
	switch v := env("POECREW_CREW_CREATE", ""); v {
	case "anyone":
		c.OpenCrews = true
	case "operators":
		c.OpenCrews = false
	default:
		if v != "" {
			log.Printf("POECREW_CREW_CREATE=%q is unknown (use anyone or operators); using the default", v)
		}
		c.OpenCrews = c.DevLogin // a test server is open, a real one closed unless chosen
	}
	c.MaxCrews = 5000
	if n, err := strconv.Atoi(env("POECREW_MAX_CREWS", "5000")); err == nil && n > 0 {
		c.MaxCrews = n
	}
	if n, err := strconv.Atoi(env("POECREW_INACTIVE_DAYS", "90")); err == nil && n >= 0 {
		c.InactiveDays = n
	}
	return c
}

// discordEnabled tells whether "Log in with Discord" can be offered.
func (c Config) discordEnabled() bool { return c.DiscordID != "" && c.DiscordSecret != "" }

// secureCookies: cookies get the Secure flag whenever users reach the server over HTTPS.
func (c Config) secureCookies() bool { return strings.HasPrefix(c.PublicURL, "https://") }

// secretEnv reads a secret from K, from the file named in K_FILE (Docker secrets), or from systemd's credential of that
// name (POECREW_TAILNET_KEY: tailnet_key, see install/install.sh). Never logged; that a file named for it cannot be read
// is: a wrong permission looked as if nothing had been set.
func secretEnv(k string) string {
	if v := env(k, ""); v != "" {
		return v
	}
	f := env(k+"_FILE", "")
	if dir := env("CREDENTIALS_DIRECTORY", ""); f == "" && dir != "" {
		f = filepath.Join(dir, strings.ToLower(strings.TrimPrefix(k, "POECREW_")))
	}
	if f != "" {
		b, err := os.ReadFile(f)
		if err == nil {
			return strings.TrimSpace(string(b))
		}
		if env(k+"_FILE", "") != "" || !errors.Is(err, fs.ErrNotExist) {
			log.Printf("%s: %v", k, err)
		}
	}
	return ""
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}
