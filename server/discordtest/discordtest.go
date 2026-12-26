// Package discordtest stands in for Discord where tests need people. Whoever comes there says a name and is that person;
// the server behind it runs its real login. No program that is released contains this (the test here sees to it), and no
// setting points a server at it: only code can (server.DiscordURL), as tools/testserver does.
package discordtest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
)

var page = template.Must(template.New("").Parse(`<!DOCTYPE html><html lang="en"><meta charset="utf-8"><title>Stand-in for Discord</title>
<body style="font:16px system-ui;margin:15vh auto;max-width:22em"><h1>Stand-in for Discord</h1><p>For tests only. Who are you?</p>
<form><input type="hidden" name="state" value="{{.Get "state"}}"><input type="hidden" name="redirect_uri" value="{{.Get "redirect_uri"}}">
<input name="name" aria-label="Name" required autofocus> <button>Continue</button>
<p>Or see what happens when it goes wrong: <button name="end" value="cancelled" formnovalidate>Cancel</button> <button name="end" value="broken" formnovalidate>Discord fails</button></form>`))

// ID is what the stand-in calls somebody. It is no number like Discord's own, so nobody real is ever meant by it.
func ID(name string) string { return "dev:" + strings.ToLower(strings.TrimSpace(name)) }

// Handler answers what the server and a browser ask Discord during a login.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth2/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		to := back(q.Get("name"), q.Get("state"))
		switch {
		case q.Get("end") == "cancelled":
			to = url.Values{"error": {"access_denied"}, "state": q["state"]}.Encode()
		case q.Get("end") == "broken":
			to = url.Values{"code": {"?"}, "state": q["state"]}.Encode() // it knows nobody by this one
		case strings.TrimSpace(q.Get("name")) == "":
			page.Execute(w, q)
			return
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+to, http.StatusFound)
	})
	mux.HandleFunc("POST /api/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"access_token": r.PostFormValue("code")})
	})
	mux.HandleFunc("GET /api/users/@me", func(w http.ResponseWriter, r *http.Request) {
		name, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || len(name) == 0 {
			http.Error(w, "nobody", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": ID(string(name)), "username": string(name)})
	})
	return mux
}

// back is what Discord sends a browser back to the server with: here the code is the name itself.
func back(name, state string) string {
	return url.Values{"code": {base64.RawURLEncoding.EncodeToString([]byte(name))}, "state": {state}}.Encode()
}

// Browser logs hc in at the server as name. The session is in hc's cookies.
func Browser(hc *http.Client, server, name string) error {
	to, err := login(hc, server, "/auth/discord", name)
	if err == nil && to != "/" {
		err = errors.New("the login ended at " + to)
	}
	return err
}

// Code is what the server shows after a login for the app, to type in there.
func Code(hc *http.Client, server, name string) (string, error) {
	to, err := login(hc, server, "/auth/discord?for=app", name)
	if err != nil {
		return "", err
	}
	code, ok := strings.CutPrefix(to, "/app-code/")
	if !ok {
		return "", errors.New("the login ended at " + to)
	}
	return code, nil
}

// Token logs an app in at the server as name.
func Token(hc *http.Client, server, name string) (string, error) {
	code, err := Code(hc, server, name)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequest("POST", server+"/api/v2/app/exchange", strings.NewReader(`{"code":"`+code+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-PoeCrew", "1")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct{ Token string }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Token == "" {
		return "", fmt.Errorf("exchange: %s %v", resp.Status, err)
	}
	return out.Token, nil
}

// login goes the way of a browser and returns the page of the dashboard it ends at.
func login(hc *http.Client, server, path, name string) (string, error) {
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Jar == nil {
		c.Jar, _ = cookiejar.New(nil)
	}
	step := func(at string) (*url.URL, error) {
		resp, err := c.Get(at)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		to, err := resp.Location()
		if err != nil {
			return nil, fmt.Errorf("%s: %s", at, resp.Status)
		}
		return to, nil
	}
	to, err := step(server + path)
	if err == nil && to.Path == "/auth/discord" { // begin at the server's public address
		server = to.Scheme + "://" + to.Host
		to, err = step(to.String())
	}
	if err != nil {
		return "", err
	}
	if to.Hostname() == "discord.com" {
		return "", errors.New(server + " is a real server, with the real Discord")
	}
	if to, err = step(server + "/auth/callback?" + back(name, to.Query().Get("state"))); err != nil {
		return "", err
	}
	return to.Fragment, nil
}
