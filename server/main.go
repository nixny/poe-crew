// Package server is the Crew server, version 2 (prototype).
//
// One installation serves many crews. It stores accounts, crews, roles, invites, profiles and uploaded media,
// and serves a plain HTML dashboard (web/) for managing them. The game-related parts (events from the app,
// feed, titles, sounds) are added on top of this base in later steps; see v2/FUNKTIONSPLAN.md.
//
// Not affiliated with or endorsed by Grinding Gear Games. Licensed under the AGPL; the source link is shown
// on every page and returned by /api/v2/info.
package server

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// serverVersion is the server's version. Release builds set it: go build -ldflags "-X poecrew/server.serverVersion=2.0.1".
var serverVersion = devVersion

// devVersion is what a server calls itself that somebody built for trying things out. Only such a one can switch the test
// login on (loadConfig): in a release anybody could log in as anybody with it.
const devVersion = "2.0.0-dev"

// apiVersion is the version of the HTTP API the apps talk to.
// Apps send their version in X-PoeCrew-App; the server answers with X-PoeCrew-Api.
const apiVersion = 2

//go:embed web
var webFS embed.FS

// Server holds the state and everything that works on it. One mutex guards the state;
// handlers are short, so contention is not an issue at the expected size (hundreds of players).
type Server struct {
	cfg   Config
	lim   Limits
	mu    sync.Mutex
	st    *State
	dirty bool
	later bool      // something changed that can wait a minute for the disk: when somebody was last seen
	saved time.Time // when the state was last written, and how long that took
	took  time.Duration
	soon  bool          // the next one is planned (saveSoon)
	loads chan struct{} // the files being uploaded right now (wrapBody)

	rl      *limiter // per-IP limits for sensitive actions
	oauth   *oauthStates
	handoff *handoffs
	soloKey string           // set in solo mode (solo.go)
	now     func() time.Time // replaceable in tests
}

func newServer(cfg Config) (*Server, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	for _, d := range []string{"avatars", "crews"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, d), 0o700); err != nil {
			return nil, err
		}
	}
	st, err := loadState(filepath.Join(cfg.DataDir, "state.json"))
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:     cfg,
		lim:     DefaultLimits,
		st:      st,
		rl:      newLimiter(),
		oauth:   newOAuthStates(),
		handoff: newHandoffs(),
		now:     time.Now,
		loads:   make(chan struct{}, uploadsAtOnce),
	}
	s.settleOld()
	return s, nil
}

// Main runs the server until it is stopped; the standalone program (cmd/poecrew-server) and the app's
// "--server" mode both start it this way. Settings come from POECREW_* environment variables.
func Main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-version") {
		os.Stdout.WriteString(serverVersion + "\n")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-v1" { // take over a version 1 crew (importv1.go)
		if err := importV1Main(os.Args[2:]); err != nil {
			log.Fatalf("import-v1: %v", err)
		}
		return
	}
	cfg := loadConfig()
	s, err := newServer(cfg)
	if err != nil {
		log.Fatalf("start: %v", err)
	}
	if cfg.Solo {
		if err := s.soloSetup(); err != nil {
			log.Fatalf("solo mode needs a loopback address (POECREW_LISTEN=127.0.0.1:<port>): %v", err)
		}
		log.Printf("solo mode: one local player, key in %s", filepath.Join(cfg.DataDir, "solo.key"))
	}
	if s.cfg.DevLogin && s.cfg.secureCookies() {
		log.Fatalf("POECREW_DEV_LOGIN is on for a public address (%s): anybody could log in as anybody. Switch it off.", s.cfg.PublicURL)
	}
	if s.cfg.DevLogin {
		log.Printf("WARNING: POECREW_DEV_LOGIN is on. Anyone who reaches this server can log in by name. Testing only.")
	}
	if !cfg.discordEnabled() && !cfg.Solo && !cfg.DevLogin {
		log.Printf("Discord login is off (POECREW_DISCORD_ID / POECREW_DISCORD_SECRET not set): nobody can log in yet.")
	}
	if !cfg.Solo && !cfg.OpenCrews && len(cfg.Operators) == 0 {
		log.Printf("Closed server (POECREW_CREW_CREATE=operators) without POECREW_OPERATORS: nobody can create a crew yet. " +
			"Log in, copy your Discord ID from the profile page and add it to POECREW_OPERATORS.")
	}

	handler := s.routes()
	srv := httpServer(handler)
	srv.Addr = cfg.Addr
	stop := make(chan struct{})
	go s.saver(stop)
	go s.janitor(stop)

	go func() {
		log.Printf("Crew server %s listening on %s (public: %s)", serverVersion, cfg.Addr, cfg.PublicURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stopTailnet, err := s.startTailnet(handler)
	if err != nil {
		log.Fatalf("tailnet: %v", err)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	if cfg.Solo && cfg.SoloStdin {
		go watchStdin(func() { sig <- syscall.SIGTERM })
	}
	<-sig
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	if stopTailnet != nil {
		stopTailnet()
	}
	close(stop)
	s.mu.Lock()
	s.dirty = s.dirty || s.later
	s.mu.Unlock()
	s.flush()
	log.Printf("stopped")
}

// httpServer answers with h and gives up on connections that stall: a request has to be here after two minutes, its
// answer taken after another five (a song over a slow line).
func httpServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute,
		WriteTimeout: 7 * time.Minute, IdleTimeout: 2 * time.Minute}
}

// saver writes the state to disk at most every 2 seconds when something changed, and at most every minute when it was
// only that somebody looked.
func (s *Server) saver(stop chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.flush()
		}
	}
}

// flush saves now if there are unsaved changes.
func (s *Server) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dirty = s.dirty || s.later && time.Since(s.saved) >= time.Minute
	s.save()
}

// save writes the state now if there are unsaved changes. The caller holds s.mu.
func (s *Server) save() {
	if !s.dirty {
		return
	}
	from := time.Now()
	if err := saveState(filepath.Join(s.cfg.DataDir, "state.json"), s.st); err != nil {
		log.Printf("save: %v", err)
		return
	}
	s.dirty, s.later = false, false
	s.saved, s.took = time.Now(), time.Since(from)
}

// saveSoon writes the state now, unless that would keep the server busy: at most a fifth of the time goes into it, and
// what comes in between is written right after. The caller holds s.mu.
func (s *Server) saveSoon() {
	wait := 4*s.took - time.Since(s.saved)
	if wait <= 0 {
		s.save()
	} else if !s.soon {
		s.soon = true
		time.AfterFunc(wait, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.soon = false
			s.save()
		})
	}
}

// routes registers every endpoint. The access level in wrap() is the single place that decides who may call what.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Health check for monitoring, Docker and the install script; says nothing about users.
	// 503 if the data directory cannot be written, because then nothing would be saved.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		probe := filepath.Join(s.cfg.DataDir, ".healthz")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("data directory not writable\n"))
			return
		}
		os.Remove(probe)
		w.Write([]byte("ok " + serverVersion + "\n"))
	})

	// Static dashboard (look: crew.css from the design session), see StaticHandler.
	mux.Handle("GET /", StaticHandler())

	// Server info: version, what login methods exist, source link. Public.
	mux.HandleFunc("GET /api/v2/info", s.wrap(open, s.handleInfo))
	mux.HandleFunc("GET /auth/solo", s.handleSoloLogin)
	mux.HandleFunc("POST /auth/solo", s.handleSoloLogin)

	s.authRoutes(mux)
	s.crewRoutes(mux)
	s.profileRoutes(mux)
	s.mediaRoutes(mux)
	s.lineRoutes(mux)
	s.operatorRoutes(mux)
	s.appRoutes(mux)
	s.eventRoutes(mux)
	s.obsRoutes(mux)
	return mux
}

// handleInfo tells clients what this server offers. Apps use min_app to decide whether they must update.
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":        "Crew",
		"version":     serverVersion,
		"api":         apiVersion,
		"min_app":     s.cfg.MinApp,
		"discord":     s.cfg.discordEnabled(),
		"dev_login":   s.cfg.DevLogin,
		"solo":        s.soloKey != "",
		"open_crews":  s.cfg.OpenCrews,
		"source_url":  s.cfg.SourceURL,
		"issues_url":  s.cfg.IssuesURL,
		"support_url": s.cfg.SupportURL,
		"notice":      "Not affiliated with or endorsed by Grinding Gear Games.",
		"limits": map[string]any{
			"members":       s.lim.MaxMembers,
			"media_quota":   s.lim.MediaQuotaBytes,
			"sound_bytes":   s.lim.SoundMaxBytes,
			"sound_seconds": s.lim.SoundMaxSeconds,
			"song_bytes":    s.lim.SongMaxBytes,
			"song_seconds":  s.lim.SongMaxSeconds,
			"gif_bytes":     s.lim.GifMaxBytes,
			"avatar_bytes":  s.lim.AvatarMaxBytes,
		},
	})
	return nil
}

// webETags hashes every embedded web file once at start: its ETag changes exactly when the file does.
// StaticHandler serves the dashboard's files. The app uses it too: it shows the dashboard on the player's own PC
// (app/desktop/dash.go), so pages and app always have the same version. Every file carries an ETag from its
// content, so a browser asks again on each load (no-cache) and gets the new file right after an update, or a cheap
// 304.
func StaticHandler() http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	static := http.FileServer(http.FS(sub))
	tags := webETags(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		// youtube-nocookie.com: the trailer behind the logo, loaded only when somebody plays it.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https://cdn.discordapp.com data:; media-src 'self'; "+
			"frame-src https://www.youtube-nocookie.com; frame-ancestors 'none'")
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		if tag, ok := tags[name]; ok {
			w.Header().Set("ETag", tag) // http.FileServer answers If-None-Match with 304
		}
		static.ServeHTTP(w, r)
	})
}

func webETags(root fs.FS) map[string]string {
	tags := map[string]string{}
	fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(root, path)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		tags[path] = `"` + hex.EncodeToString(sum[:8]) + `"`
		return nil
	})
	return tags
}
