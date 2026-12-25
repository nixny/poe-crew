package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"poecrew/p2p"
)

// A friend's app already has a newer version of the exchange: this one says that it is the old one, and goes on saying so
// when the friend is away. An older one there says nothing here: only its own player can do something about it.
func TestFriendsAppIsNewer(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	for version, want := range map[string]bool{"99": true, "1": false} {
		a := testApp(t)
		if _, err := a.p2pAction("create", p2pIn{Crew: "Testcrew", Name: "Anna", Consent: true}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.p2pStop)
		run := a.p2pNow()
		if a.syncAll(run, time.Second); a.p2pState()["outdated"] != false {
			t.Fatal("outdated from the start")
		}
		friend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-PoeCrew-P2P-Version", version)
			w.WriteHeader(http.StatusUpgradeRequired)
		}))
		a.mu.Lock()
		a.set.P2PPeers = []string{friend.URL}
		a.mu.Unlock()
		reached, refused, _ := a.syncAll(run, 5*time.Second)
		if st := a.p2pState(); reached != 0 || refused != 0 || st["outdated"] != want {
			t.Errorf("version %s: reached %d, refused %d, outdated %v", version, reached, refused, st["outdated"])
		}
		friend.Close()
		a.syncAll(run, 5*time.Second)
		if st := a.p2pState(); st["outdated"] != want {
			t.Errorf("version %s, friend away: outdated %v", version, st["outdated"])
		}
	}
	for err, want := range map[error]string{p2p.ErrNewer: "p2p.outdated", p2p.ErrOlder: "p2p.peer_outdated"} {
		if got := p2pErrCode(err); got != want {
			t.Errorf("%v: %s", err, got)
		}
	}
}

// Nobody of the crew is online. In a tailnet nothing refuses the connection then: the time just runs out, on the way
// there or while waiting for the answer. The page says that nobody is there, not only that it did not work.
func TestNobodyAnswers(t *testing.T) {
	id, err := p2p.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	n, err := p2p.CreateCrew(id, "Testcrew", "Anna", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	code, err := n.MakeInvite("Ben", time.Hour, []string{"http://100.64.0.9:47823"})
	if err != nil {
		t.Fatal(err)
	}
	never := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }}
	for _, limit := range [][2]time.Duration{{50 * time.Millisecond, time.Minute}, {time.Minute, 50 * time.Millisecond}} { // of one request, of all
		ctx, cancel := context.WithTimeout(t.Context(), limit[1])
		_, err := p2p.JoinCrew(ctx, id, code, "Ben", nil, &http.Client{Timeout: limit[0], Transport: never}, time.Now())
		cancel()
		if got := p2pErrCode(err); got != "p2p.unreachable" {
			t.Errorf("%v: %s", err, got)
		}
	}
	if got := p2pErrCode(errors.New("p2p: something else")); got != "p2p.failed" {
		t.Error(got)
	}
}
