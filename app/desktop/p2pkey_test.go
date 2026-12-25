package main

import (
	"os"
	"path/filepath"
	"testing"

	"poecrew/p2p"
)

// A damaged player.key: the crew does not start and says so, and nothing touches the file, since a new key would make
// the player a stranger in their own crew. Once they left, it is no hindrance any more: they create or join a crew, the
// same one too (found by the Mac session, 24.12.).
func TestDamagedKey(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna, ben := player(t), player(t)
	anna.do(t, "create", p2pIn{Crew: "Schlüssel", Name: "Anna", Consent: true})
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	was := ben.p2pNow().node.ID.ID()
	key, _, _ := ben.p2pPaths()
	const bad = "nonsense"
	aside := func() []string { l, _ := filepath.Glob(key + ".damaged-*"); return l }

	ben.p2pStop()
	os.WriteFile(key, []byte(bad), 0o600)
	ben.resumeP2P()
	if ben.p2pNow() != nil || ben.lastErr != "p2p.start" {
		t.Fatalf("the crew started with a damaged key (%q)", ben.lastErr)
	}
	for action, in := range map[string]p2pIn{"create": {Crew: "Neu", Name: "Ben", Consent: true}, "join": {Code: anna.code(t), Name: "Ben", Consent: true}} {
		if _, err := ben.p2pAction(action, in); err == nil {
			t.Fatalf("%s without leaving the crew", action)
		}
	}
	if b, _ := os.ReadFile(key); string(b) != bad || len(aside()) != 0 {
		t.Fatalf("the key was touched while the player is in a crew: %q, %v", b, aside())
	}

	says := func() string { ben.mu.Lock(); defer ben.mu.Unlock(); return ben.lastErr }
	ben.do(t, "leave", p2pIn{})
	if e := says(); e != "" {
		t.Fatalf("the crew is left, and the page still says %q", e)
	}
	ben.lastErr = "p2p.crew_ended" // the crew before was deleted: with the new one that is over
	ben.do(t, "join", p2pIn{Code: anna.code(t), Name: "Ben", Consent: true})
	if e := says(); e != "" {
		t.Fatalf("in a new crew, and the page still says %q", e)
	}
	run := ben.p2pNow()
	if run == nil || run.node.ID.ID() == was || run.node.Store.CrewID() != anna.p2pNow().node.Store.CrewID() {
		t.Fatal("not back in the crew with a new key")
	}
	if l := aside(); len(l) != 1 {
		t.Fatalf("put aside: %v", l)
	} else if b, _ := os.ReadFile(l[0]); string(b) != bad {
		t.Fatalf("put aside as %q", b)
	}
	id, err := p2p.LoadIdentity(key)
	if err != nil || id.ID() != run.node.ID.ID() {
		t.Fatalf("the new key is not on disk: %v", err)
	}
	waitFor(t, "Anna sees the new Ben", func() bool {
		_, ok := anna.p2pNow().node.Store.Profile(run.node.ID.ID())
		return ok
	})
	ben.p2pStop()
	ben.resumeP2P()
	if run := ben.p2pNow(); run == nil || run.node.ID.ID() != id.ID() {
		t.Fatal("the crew does not start with the new key")
	}
}
