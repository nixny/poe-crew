package core

// Logging the app in with Discord, without the app ever seeing the Discord secret:
//
//  1. The app listens on 127.0.0.1:<random port> for exactly one request.
//  2. It opens <server>/auth/discord?for=app&port=<port>&state=<mark> in the user's browser. The mark is made for
//     this one login.
//  3. After Discord, the server redirects the browser to
//     http://127.0.0.1:<port>/callback?code=<handoff code>&state=<mark>.
//  4. The app takes the code only with its own mark and swaps it for its token (POST /api/v2/app/exchange). The
//     code is valid for 2 minutes. Without the mark a web page that guesses the port could end the login, or hand
//     the app a code of its own: the app would then be logged in to somebody else's account.
//
// If a firewall blocks step 3, the browser shows the handoff code instead and the user types it into the app;
// that path is ExchangeCode.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// LoginWithDiscord runs the whole browser flow and returns the app token. openBrowser opens a URL in the user's
// default browser (on Windows: rundll32 url.dll,FileProtocolHandler). It gives up after ctx ends.
func (c *Client) LoginWithDiscord(ctx context.Context, openBrowser func(string) error) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	mark := make([]byte, 16)
	if _, err := rand.Read(mark); err != nil {
		return "", err
	}
	state := hex.EncodeToString(mark)
	// What the browser brings back: a code to swap for the token, or why there is none (the server sends the browser
	// here in both cases, so the app does not wait for a login nobody will finish any more).
	type result struct{ code, fail string }
	results := make(chan result, 1)
	srv := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Only the way back of this login counts; anything else is not answered and ends nothing.
			if r.URL.Path != "/callback" || subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(state)) != 1 {
				http.NotFound(w, r)
				return
			}
			res := result{code: r.URL.Query().Get("code")}
			if res.code == "" {
				// Only the two reasons the server knows become a text of the app; anything else reads as the first.
				if res.fail = r.URL.Query().Get("error"); res.fail != "auth.discord" {
					res.fail = "auth.cancelled"
				}
			}
			// The app brings its own page, the one of the login without a server (LoginPage); the plain lines are for
			// everything else. Either way the user learns whether it worked and that they can go back to the app.
			switch {
			case c.LoginPage != nil:
				c.LoginPage(w, res.fail == "")
			case res.fail == "":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, "<!doctype html><meta charset=utf-8><title>Crew</title><p>OK – Crew is logged in. You can close this tab.</p>")
			default:
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, "<!doctype html><meta charset=utf-8><title>Crew</title><p>Not signed in. Nothing was changed. Close this tab and try again in the Crew app.</p>")
			}
			select {
			case results <- res:
			default:
			}
		}),
	}
	go srv.Serve(ln)
	// Shut down, not closed: closing can cut the connection before the page is out, and the browser then shows an
	// error instead of it (seen at the login without a server, app/desktop/discord.go). On its own, so that the app
	// has its answer at once: a browser may hold a second, unused connection open, and Shutdown waits for such a one
	// to the end of its limit (measured by the Mac session, 26.12.: three seconds).
	defer func() {
		go func() {
			end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if srv.Shutdown(end) != nil {
				srv.Close()
			}
		}()
	}()

	u := c.browserBase() + "/auth/discord?" + url.Values{"for": {"app"}, "port": {fmt.Sprint(port)}, "state": {state}}.Encode()
	if err := openBrowser(u); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-results:
		if res.fail != "" {
			return "", &APIError{Code: res.fail}
		}
		return c.ExchangeCode(res.code)
	}
}

// ExchangeCode swaps a handoff code (from the local redirect or typed in by the user) for the app token,
// and keeps the token in the client.
func (c *Client) ExchangeCode(code string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if err := c.Do("POST", "/api/v2/app/exchange", map[string]string{"code": code}, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("no token")
	}
	c.Token = out.Token
	return out.Token, nil
}

// Logout ends this app's session on the server and forgets the token.
func (c *Client) Logout() error {
	err := c.Do("POST", "/auth/logout", map[string]string{}, nil)
	c.Token = ""
	return err
}
