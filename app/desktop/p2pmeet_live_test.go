package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"poecrew/p2p"
)

// Two apps meet at the real Discord. It runs only with a webhook of a test channel, whose address lies in a file
// outside the repository (POECREW_DISCORD_HOOK_FILE); the address is never printed. The requests go through a relay
// that notes the messages made, to delete them at the end.
func TestAppsMeetLive(t *testing.T) {
	path := os.Getenv("POECREW_DISCORD_HOOK_FILE")
	if path == "" {
		t.Skip("needs a webhook of a test channel")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hook := strings.TrimSpace(string(raw))
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	const real = "https://discord.com/api/v10"
	var mu sync.Mutex
	made, answers := map[string]bool{}, map[string]int{}
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), r.Method, real+r.URL.RequestURI(), r.Body)
		req.Header, req.ContentLength = r.Header.Clone(), r.ContentLength
		req.Header.Del("Accept-Encoding") // else the answer stays packed, and the message's number unread
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, "relay", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		mu.Lock()
		answers[r.Method+" "+resp.Status]++
		if r.Method == http.MethodPost {
			var m struct {
				ID string `json:"id"`
			}
			if json.NewDecoder(bytes.NewReader(b)).Decode(&m) == nil && m.ID != "" {
				made[m.ID] = true
			}
		}
		mu.Unlock()
		for k, v := range resp.Header {
			if strings.HasPrefix(k, "X-Ratelimit") || k == "Retry-After" {
				w.Header()[k] = v
			}
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(b)
	}))
	old := p2p.DiscordAPI
	p2p.DiscordAPI = relay.URL
	name, err := p2p.ParseHook(hook)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // after the apps have stopped
		p2p.DiscordAPI = old
		relay.Close()
		left := 0
		for id := range made {
			for try := 0; ; try++ {
				req, _ := http.NewRequest(http.MethodDelete, real+"/webhooks/"+name+"/messages/"+id, nil)
				resp, err := http.DefaultClient.Do(req)
				if err == nil {
					resp.Body.Close()
					if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound {
						break
					}
				}
				if try == 5 {
					left++
					break
				}
				time.Sleep(2 * time.Second)
			}
		}
		t.Logf("deleted %d messages, %d left; answers %v", len(made)-left, left, answers)
	})

	start := time.Now()
	step := func(what string) { t.Logf("%5.1f s  %s", time.Since(start).Seconds(), what) }
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Probe", Name: "P0", Consent: true, Channel: hook})
	step("created")
	code := anna.code(t)
	anna.rests()
	ben.do(t, "join", p2pIn{Code: code, Name: "P1", Consent: true})
	step("joined while the creator rests")
	anna.wakes()
	waitFor(t, "the creator knows the friend", func() bool { return anna.deathsOf(ben) == 0 && len(anna.p2pNow().node.Store.Players()) == 2 })
	step("the creator sees the friend")
	for i := range 3 {
		from, to := ben, anna
		if i == 1 {
			from, to = anna, ben
		}
		had, at := to.deathsOf(from), time.Now()
		from.dies()
		waitFor(t, "a death arrives", func() bool { return to.deathsOf(from) == had+1 })
		t.Logf("         a death arrives after %.1f s", time.Since(at).Seconds())
	}
	anna.do(t, "remove", p2pIn{ID: ben.p2pNow().node.ID.ID()})
	waitFor(t, "the friend's app says it was removed", func() bool { return ben.p2pState()["refused"] == 1 })
	step("removed, and the friend's app says so")
	for _, a := range []*app{anna, ben} {
		if b, _ := json.Marshal(a.p2pState()); strings.Contains(string(b), name[strings.Index(name, "/")+1:]) {
			t.Fatal("the state has the webhook")
		}
	}
}
