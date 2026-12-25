package server

// A server that lives only in the crew's tailnet (TECHNIK-PLAN.md §7): with POECREW_TAILNET_KEY the server joins
// the tailnet with Tailscale built in and serves there, without any public address. Apps join the same tailnet
// with the access code the server writes to <data>/app-access.txt, and show the dashboard locally.
//
//	POECREW_TAILNET_KEY      tagged Tailscale key (or POECREW_TAILNET_KEY_FILE); once joined, the device stays
//	POECREW_TAILNET_CONTROL  control server, only for Headscale; empty = Tailscale's own
//	POECREW_TAILNET_NAME     device name, default poecrew-server
//	POECREW_TAILNET_APP_KEY  key handed to apps in the access code (default: the server's own key)

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"poecrew/tailnet"
)

// tailnetMode tells whether the server lives in a tailnet: a key is set, or it joined one before.
func tailnetMode(dataDir string) bool {
	if secretEnv("POECREW_TAILNET_KEY") != "" {
		return true
	}
	st, err := os.Stat(filepath.Join(dataDir, "tailnet"))
	return err == nil && st.IsDir()
}

// startTailnet joins the tailnet if configured and serves handler there. It returns a stop function, or nil
// when the server is not meant to be in a tailnet.
func (s *Server) startTailnet(handler http.Handler) (func(), error) {
	if !tailnetMode(s.cfg.DataDir) {
		return nil, nil
	}
	dir := filepath.Join(s.cfg.DataDir, "tailnet")
	key := secretEnv("POECREW_TAILNET_KEY")
	name := env("POECREW_TAILNET_NAME", "poecrew-server")
	control := env("POECREW_TAILNET_CONTROL", "")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tn, err := tailnet.Start(ctx, tailnet.Options{Dir: dir, Hostname: name, AuthKey: key, ControlURL: control})
	if err != nil {
		return nil, err
	}
	ln, err := tn.Listen(80)
	if err != nil {
		tn.Close()
		return nil, err
	}
	srv := httpServer(viaTailnet(handler))
	go srv.Serve(ln)
	addr := tn.Addr(80)
	log.Printf("in the tailnet as %s at %s", name, addr)
	if appKey := env("POECREW_TAILNET_APP_KEY", key); appKey != "" {
		code := tailnet.EncodeServerAccess(tailnet.ServerAccess{Server: trimPort80(addr), Key: appKey, Control: control})
		p := filepath.Join(s.cfg.DataDir, "app-access.txt")
		if err := os.WriteFile(p, []byte(code+"\n"), 0o600); err != nil {
			log.Printf("tailnet: access code: %v", err)
		} else {
			log.Printf("access code for the apps written to %s (contains the key: pass it on privately)", p)
		}
	}
	return func() { srv.Close(); tn.Close() }, nil
}

func trimPort80(u string) string {
	if len(u) > 3 && u[len(u)-3:] == ":80" {
		return u[:len(u)-3]
	}
	return u
}
