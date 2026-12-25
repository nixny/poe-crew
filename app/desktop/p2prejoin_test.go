package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/p2p"
)

// The own crew's code entered once more: the player is in the crew and stays, and the answer is not "leave your crew
// first". If the creator does not answer at the code's addresses, the app says so: friends may well be there.
func TestOwnCrewsCodeOnceMore(t *testing.T) {
	as := crewOf(t, "Anna", "Ben")
	anna, ben := as[0], as[1]
	code := anna.code(t)
	if _, err := ben.p2pAction("join", p2pIn{Code: code}); err != nil || ben.members() != 2 {
		t.Fatalf("the own crew's code once more: %v, members %d", err, ben.members())
	}
	if ben.p2pNow() == nil || ben.p2pState()["on"] != true {
		t.Fatal("Ben is out of his crew")
	}
	anna.p2pStop()
	if _, err := ben.p2pAction("join", p2pIn{Code: code}); err == nil || p2pErrCode(err) != "p2p.code_no_answer" {
		t.Fatalf("the creator does not answer: %v", err)
	}
	if ben.members() != 2 {
		t.Fatalf("members %d", ben.members())
	}
}

// A code a member made, not the creator, with nothing but the member's own address: the app does not take the address.
// Entering the own crew's code again takes the code's addresses, and that must not let anyone point an app at theirs.
func TestMembersCodeBringsNoAddresses(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 20 s for a hand-over that does not come")
	}
	as := crewOf(t, "Anna", "Ben", "Cleo")
	ben, cleo := as[1], as[2]
	waitFor(t, "Cleo's way is open", func() bool { return cleo.p2pState()["addr"] != "" })
	run := cleo.p2pNow()
	c := p2p.InviteCode{Peers: []string{cleo.p2pState()["addr"].(string)}}
	b, _ := json.Marshal(c)
	way := sha256.Sum256(b)
	doc, _ := run.node.Store.Doc()
	inv, err := p2p.NewRecord(run.node.ID, p2p.KindInvite, 1, time.Now().Unix(), p2p.Invite{CrewID: run.node.Store.CrewID(), Root: run.node.Store.Root(),
		ID: "x", Expires: time.Now().Unix() + 3600, Epoch: doc.InviteEpoch, Way: base64.RawURLEncoding.EncodeToString(way[:])})
	if err != nil {
		t.Fatal(err)
	}
	c.Invite = inv
	code, _ := p2p.EncodeInvite(c)
	if _, _, err := p2p.DecodeInvite(code); err != nil {
		t.Fatal(err)
	}
	if _, err := ben.p2pAction("join", p2pIn{Code: code}); p2pErrCode(err) != "p2p.invite_author" {
		t.Fatalf("Cleo's code: %v", err)
	}
	ben.mu.Lock()
	got := slices.Clone(ben.set.P2PPeers)
	ben.mu.Unlock()
	if slices.Equal(got, c.Peers) || ben.members() != 3 {
		t.Fatalf("Ben took %v from a member's code, members %d", got, ben.members())
	}
}

// The same code once more leads nowhere new only while the app's device in that network runs. If it does not come up
// (its folder is damaged, the device was removed), the same code is the way back, and the app moves: a new device.
func TestAlreadyThere(t *testing.T) {
	code := p2p.InviteCode{Tailnet: &p2p.TailnetAccess{Key: "tskey-auth-a", Control: "https://control.example"}}
	for _, x := range []struct {
		what         string
		c            p2p.InviteCode
		key, control string
		up           bool
		addr         string
		want         bool
	}{
		{"the same access, the device runs", code, "tskey-auth-a", "https://control.example", true, "http://100.64.0.3:47823", true},
		{"the device does not come up", code, "tskey-auth-a", "https://control.example", false, "http://100.64.0.3:47823", false},
		{"up, but without an address", code, "tskey-auth-a", "https://control.example", true, "", false},
		{"another key", code, "tskey-auth-b", "https://control.example", true, "http://100.64.0.3:47823", false},
		{"another control server", code, "tskey-auth-a", "", true, "http://100.64.0.3:47823", false},
		{"a code without the crew's network", p2p.InviteCode{Peers: []string{"http://100.64.0.1:47823"}}, "", "", true, "http://100.64.0.3:47823", false},
	} {
		if got := alreadyThere(x.c, x.key, x.control, x.up, x.addr); got != x.want {
			t.Errorf("%s: %v, want %v", x.what, got, x.want)
		}
	}
}

// A removed player's new code needs their yes when it brings Tailscale, and not when they chose Discord only for a
// code that has both: the join leaves the code's Tailscale aside then.
func TestOutNeedsYes(t *testing.T) {
	net, meet, peers := &p2p.TailnetAccess{}, &p2p.MeetConfig{}, []string{"100.64.0.7:8123"}
	for _, c := range []struct {
		name string
		code p2p.InviteCode
		way  string
		want bool
	}{
		{"the crew's own network", p2p.InviteCode{Tailnet: net, Peers: peers}, "", true},
		{"addresses in a Tailscale the player installed", p2p.InviteCode{Peers: peers}, "", true},
		{"Discord only", p2p.InviteCode{Meet: meet}, "", false},
		{"both, and the player goes with Tailscale", p2p.InviteCode{Tailnet: net, Peers: peers, Meet: meet}, "", true},
		{"both, and the player chose Discord only", p2p.InviteCode{Tailnet: net, Peers: peers, Meet: meet}, "discord", false},
		{"no Discord in the code: the choice changes nothing", p2p.InviteCode{Peers: peers}, "discord", true},
	} {
		if got := outNeedsYes(c.code, c.way); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A removed player comes back with all they said about themselves: the character everybody knew, one entered just
// before the removal that the crew never heard of, and one entered while out. Before, the last two were gone after
// the return, at the player's and at the creator's. Each case alone as well: the one change nobody heard of is a
// single step ahead of what the crew knows.
func TestRemovedComesBackWithTheirProfile(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, while bool // a character entered just before the removal, one while out
		want          string
	}{
		{"both", true, true, "BenOne* BenTwo BenThree"},
		{"just before the removal", true, false, "BenOne* BenTwo"},
		{"while out", false, true, "BenOne* BenThree"},
	} {
		t.Run(c.name, func(t *testing.T) {
			as := crewOf(t, "Anna", "Ben")
			anna, ben := as[0], as[1]
			benID := ben.id()
			chars := func(at *app) string {
				run := at.p2pNow()
				if run == nil {
					return ""
				}
				prof, _ := run.node.Store.Profile(benID)
				var names []string
				for _, c := range prof.Characters {
					name := c.Name
					if c.Main {
						name += "*"
					}
					names = append(names, name)
				}
				return strings.Join(names, " ")
			}
			ben.do(t, "profile", p2pIn{Name: "Ben", Rows: []charRow{{Name: "BenOne", Main: true}}})
			waitFor(t, "Anna knows Ben's character", func() bool { return chars(anna) == "BenOne*" })
			ben.rests()
			waitFor(t, "Ben rests", resting(ben))
			if c.before {
				ben.do(t, "profile", p2pIn{Name: "Ben", Rows: []charRow{{Name: "BenTwo"}}}) // nobody hears of it
			}
			anna.do(t, "remove", p2pIn{ID: benID})
			ben.wakes()
			waitFor(t, "Ben's app says so", func() bool {
				ben.p2pNudge()
				st := ben.p2pState()
				return st["refused"] == 1 && st["reached"] == 0
			})
			if c.while {
				ben.do(t, "profile", p2pIn{Name: "Ben", Rows: []charRow{{Name: "BenThree"}}}) // out
			}
			if got := chars(anna); got != "BenOne*" {
				t.Fatalf("Anna heard of it: %q", got)
			}
			time.Sleep(1100 * time.Millisecond) // records tell seconds apart
			ben.do(t, "join", p2pIn{Code: anna.code(t), Consent: true})
			if got := chars(ben); got != c.want {
				t.Fatalf("Ben is back with %q, want %q", got, c.want)
			}
			waitFor(t, "Anna has them all", func() bool { return chars(anna) == c.want })
		})
	}
}

// The copy on this PC can also be older than what the crew knows: a backup, or a second PC the player left the crew on
// long ago. Then it is the crew that has their last word: what they have hidden since stays hidden.
func TestOlderCopyDoesNotSpeak(t *testing.T) {
	a := player(t)
	a.do(t, "create", p2pIn{Crew: "Funk", Name: "Anna", Consent: true})
	run := a.p2pNow()
	n := run.node
	say := func(p p2p.Profile) {
		t.Helper()
		if _, err := n.SetProfile(p); err != nil {
			t.Fatal(err)
		}
	}
	say(p2p.Profile{Name: "Anna", Title: "old", Characters: []p2p.Character{{Name: "One", Main: true}, {Name: "Typo"}}})
	path := filepath.Join(t.TempDir(), "old.json")
	if err := n.Store.Save(path); err != nil {
		t.Fatal(err)
	}
	old, err := p2p.LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	say(p2p.Profile{Name: "Anna", Title: "new", Characters: []p2p.Character{{Name: "One", Main: true, Hidden: true, BuildURL: "https://example.org/b"}}})
	want, _ := n.Store.Profile(n.ID.ID())
	ownProfileBack(n, old)
	if got, _ := n.Store.Profile(n.ID.ID()); !reflect.DeepEqual(got, want) {
		t.Fatalf("the older copy spoke:\n%+v, want\n%+v", got, want)
	}
}

// A removed player who leaves the crew instead of coming back, while nobody can be reached: the crew knows already,
// so the app keeps nothing to pass on and does not say that it will. Who leaves by themselves and is not heard is
// passed on as before.
func TestRemovedLeavesWithoutAGhost(t *testing.T) {
	for _, removed := range []bool{true, false} {
		as := crewOf(t, "Anna", "Ben")
		anna, ben := as[0], as[1]
		anna.rests()
		waitFor(t, "Anna rests", resting(anna))
		if removed { // as the app notes it when the crew's network shuts its device out (p2pLoop)
			run := ben.p2pNow()
			run.mu.Lock()
			run.removed = true
			run.mu.Unlock()
		}
		out := ben.do(t, "leave", p2pIn{})
		ben.mu.Lock()
		ghost := ben.ghost != nil
		ben.mu.Unlock()
		if ben.p2pNow() != nil || (out["untold"] == true) == removed || ghost == removed {
			t.Fatalf("removed %v: answer %v, a crew kept to pass on: %v", removed, out, ghost)
		}
		ben.ghostStop()
	}
}
