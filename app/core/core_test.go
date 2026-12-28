package core

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeServer imitates the parts of the Crew server the app core uses.
func fakeServer(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/discord", func(w http.ResponseWriter, r *http.Request) {
		// The real server goes through Discord first; the end result is this redirect to the app.
		// Before it, a page that guessed the port tries its own code, and tries to end the login: neither counts
		// without the mark of this login.
		for _, q := range []string{"code=THEIRS", "code=", "code=THEIRS&state=guess"} {
			if resp, err := http.Get("http://127.0.0.1:" + r.URL.Query().Get("port") + "/callback?" + q); err == nil {
				resp.Body.Close()
				if resp.StatusCode != http.StatusNotFound {
					t.Errorf("the app answered a way back without its mark (%s): %d", q, resp.StatusCode)
				}
			}
		}
		http.Redirect(w, r, "http://127.0.0.1:"+r.URL.Query().Get("port")+"/callback?code=HANDOFF1&state="+
			url.QueryEscape(r.URL.Query().Get("state")), http.StatusFound)
	})
	mux.HandleFunc("POST /api/v2/app/exchange", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.Code != "HANDOFF1" || r.Header.Get("X-PoeCrew") != "1" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"code.invalid"}`))
			return
		}
		w.Write([]byte(`{"ok":true,"token":"TOKEN1"}`))
	})
	mux.HandleFunc("POST /api/v2/app/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-PoeCrew-App") == "1.0.0":
			w.WriteHeader(http.StatusUpgradeRequired)
		case r.Header.Get("Authorization") != "Bearer TOKEN1":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestDiscordLoginFlow(t *testing.T) {
	srv := fakeServer(t)
	c := NewClient(srv.URL, "", "2.0.0")
	// The "browser" just follows the redirects, like a real one would after Discord.
	browser := func(u string) error {
		go func() {
			resp, err := http.Get(u)
			if err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tok, err := c.LoginWithDiscord(ctx, browser)
	if err != nil || tok != "TOKEN1" || c.Token != "TOKEN1" {
		t.Fatalf("login: %q %v", tok, err)
	}
	// A browser may hold a second connection open that never asks anything: the app has its answer all the same,
	// it does not wait for the little server to let go of that one.
	idle := func(u string) error {
		q, _ := url.Parse(u)
		conn, err := net.Dial("tcp", "127.0.0.1:"+q.Query().Get("port"))
		if err != nil {
			return err
		}
		t.Cleanup(func() { conn.Close() })
		return browser(u)
	}
	start := time.Now()
	if _, err := NewClient(srv.URL, "", "2.0.0").LoginWithDiscord(ctx, idle); err != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("with an idle connection: %v after %v", err, time.Since(start))
	}
	if err := c.Heartbeat(true, false); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
}

// A login that Discord did not confirm comes back to the app with its reason: the app stops waiting and can say why,
// and the browser does not claim that it worked. A call with another mark ends nothing.
func TestDiscordLoginThatFails(t *testing.T) {
	for back, want := range map[string]string{"error=auth.cancelled": "auth.cancelled", "error=auth.discord": "auth.discord", "error=whatever": "auth.cancelled", "": "auth.cancelled"} {
		c := NewClient("http://127.0.0.1:1", "", "2.0.0")
		page := make(chan string, 1)
		browser := func(u string) error {
			q, _ := url.Parse(u)
			to := "http://127.0.0.1:" + q.Query().Get("port") + "/callback?"
			go func() {
				if resp, err := http.Get(to + back + "&state=someoneelse"); err == nil {
					resp.Body.Close()
				}
				resp, err := http.Get(to + back + "&state=" + q.Query().Get("state"))
				if err != nil {
					page <- err.Error()
					return
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				page <- string(b)
			}()
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		tok, err := c.LoginWithDiscord(ctx, browser)
		cancel()
		if ae, ok := err.(*APIError); !ok || ae.Code != want || tok != "" || c.Token != "" {
			t.Fatalf("%q: token %q, error %v, want %s", back, tok, err, want)
		}
		if p := <-page; !strings.Contains(p, "Not signed in") {
			t.Fatalf("%q: the browser page says %q", back, p)
		}
	}
}

func TestErrors(t *testing.T) {
	srv := fakeServer(t)
	if err := NewClient(srv.URL, "", "2.0.0").Heartbeat(false, false); err != ErrAuth {
		t.Fatalf("no token: %v", err)
	}
	if err := NewClient(srv.URL, "TOKEN1", "1.0.0").Heartbeat(false, false); err != ErrOutdated {
		t.Fatalf("old app: %v", err)
	}
	_, err := NewClient(srv.URL, "", "2.0.0").ExchangeCode("WRONG")
	if ae, ok := err.(*APIError); !ok || ae.Code != "code.invalid" {
		t.Fatalf("wrong code: %v", err)
	}
}

func TestSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PoE Crew", "settings.json")
	s, err := LoadSettings(p)
	if err != nil || !s.Overlay || s.UpdateMode != "auto" {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	s.Server, s.Token = "https://crew.example.org", "T"
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	s2, _ := LoadSettings(p)
	if s2.Server != s.Server || s2.Token != "T" {
		t.Fatalf("reload: %+v", s2)
	}
}

// The app's profile carries what its pages decide on: a crew from version 1 waiting to be taken over (the
// assistant's third choice), whether this account may found a crew, the characters' class and level, and the picture.
func TestMeCarriesV1AndCrewRights(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"a1","name":"nixny","avatar":"/avatars/a1.png","crew":null,"v1_open":true,"can_create_crew":false,
			"characters":[{"name":"NixnyRonin","class":"Invoker","level":92,"main":true}]}`))
	}))
	defer srv.Close()
	m, err := NewClient(srv.URL, "T", "2.0.0").Me()
	if err != nil {
		t.Fatal(err)
	}
	if !m.V1Open || m.CanCreateCrew || len(m.Characters) != 1 || m.Characters[0].Class != "Invoker" || m.Characters[0].Level != 92 {
		t.Fatalf("me %+v", m)
	}
	b, _ := json.Marshal(m) // as the app page gets it in its state
	if !strings.Contains(string(b), `"v1_open":true`) || !strings.Contains(string(b), `"can_create_crew":false`) || !strings.Contains(string(b), `"avatar":"/avatars/a1.png"`) {
		t.Fatalf("state %s", b)
	}
}

// AFK goes along with the heartbeat only when true; a server older than it refuses the unknown field, and then the
// beat comes again without it.
func TestHeartbeatAFK(t *testing.T) {
	var bodies []string
	old := false // the server knows no afk
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]bool
		json.NewDecoder(r.Body).Decode(&in)
		b, _ := json.Marshal(in)
		bodies = append(bodies, string(b))
		if _, has := in["afk"]; has && old {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"input.invalid"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "T", "2.0.0")
	if err := c.Heartbeat(true, false); err != nil || bodies[0] != `{"playing":true}` {
		t.Fatalf("not away: %v %v", err, bodies)
	}
	if err := c.Heartbeat(true, true); err != nil || bodies[1] != `{"afk":true,"playing":true}` {
		t.Fatalf("away: %v %v", err, bodies)
	}
	old, bodies = true, nil
	if err := c.Heartbeat(true, true); err != nil || len(bodies) != 2 || bodies[1] != `{"playing":true}` {
		t.Fatalf("older server: %v %v", err, bodies)
	}
}
