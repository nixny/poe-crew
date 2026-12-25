package p2p

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestRemovedCannotComeBack covers the ways a removed player might try to get back in (code review 18.12.).
func TestRemovedCannotComeBack(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	oldCode, _ := a.n.MakeInvite("", 7*24*time.Hour, []string{a.srv.URL}) // an open invitation Cleo may know
	cfg := MeetConfig{Hook: "123456/abcdefghijklmnopqrstuvwxyz", Board: "1", Key: newMeetKey()}
	a.n.UpdateCrew(func(d *CrewDoc) error { d.Meet = &cfg; return nil })
	mustSync(t, a, c)
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)

	// (a) sending her old join again
	j := c.n.Store.joins[c.n.ID.ID()]
	if err := c.n.call(ctx, a.srv.URL, "join", map[string]any{"join": j}, nil); err == nil {
		t.Fatal("removed player let in again with her own join")
	}
	// (b) a new key with an invitation from before the removal
	if _, err := JoinCrew(ctx, newIdentity(t), oldCode, "Cleo2", nil, nil, t0); err == nil {
		t.Fatal("new key with an old invitation let in")
	}
	// (d) the crew moves away from the meeting point she knew
	if d, _ := a.n.Store.Doc(); d.Meet == nil || d.Meet.Key != "" || d.Meet.Board != "" {
		t.Fatal("the crew still meets where the removed player can read along")
	}
	// A fresh invitation still works for someone new.
	code, _ := a.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Dave", nil, nil, t0); err != nil {
		t.Fatalf("fresh invitation after removal: %v", err)
	}
	// Ben, who had joined with an invitation before the removal, is still in (put on the member list).
	if !a.n.Store.IsMember(b.n.ID.ID()) || !b.n.Store.IsMember(b.n.ID.ID()) {
		t.Fatal("Ben lost his place by the removal of Cleo")
	}
}

// TestRemovedFormerCreator: the first creator hands over and is then removed. Their early events stay for
// everyone (also newcomers who get the crew chain first), and invitations they sign no longer count.
func TestRemovedFormerCreator(t *testing.T) {
	ctx := context.Background()
	a, b, _ := crewOfThree(t)
	lists(a.n, "AnnaSorc")
	a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc"})
	a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc"})
	if _, err := a.n.HandOver(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	if _, err := b.n.Remove(a.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	// A newcomer gets the chain first, then the events.
	code, _ := b.n.MakeInvite("Dave", time.Hour, []string{b.srv.URL})
	dn, err := JoinCrew(ctx, newIdentity(t), code, "Dave", nil, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	if got := deaths(dn, a.n.ID.ID()); got != 2 {
		t.Fatalf("newcomer sees %d deaths of the removed former creator, want 2", got)
	}
	// An invitation the removed former creator signs on her own does not get anyone in.
	evil := forge(t, a.n, InviteCode{Peers: []string{b.srv.URL}}, 0)
	if _, err := JoinCrew(ctx, newIdentity(t), evil, "Mallory", nil, nil, t0); err == nil {
		t.Fatal("invitation of a removed former creator counted")
	}
}

// TestShortMemberIDRefused: a crew document with a malformed member ID is refused (it used to crash the page).
func TestShortMemberIDRefused(t *testing.T) {
	a, _, _ := crewOfThree(t)
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error {
		d.Members = append(d.Members, Member{ID: "abc", Name: "x", Role: RoleMember})
		return nil
	}); err == nil {
		t.Fatal("short member ID accepted")
	}
	a.n.Store.Players() // must not panic
}

// TestNothingPushedToRemovedPlayer: an old address of a removed player still answers, but gets no new records,
// neither through Sync nor through Publish (code review 18.12., point 2).
func TestNothingPushedToRemovedPlayer(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	mustSync(t, a, c) // Anna has talked to Cleo before: her address is "known"
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	r, _ := a.n.AddEvent(Event{Type: "death", Character: "AnnaSorc"})
	a.n.Publish(ctx, []string{c.srv.URL}, r)
	if err := a.n.Sync(ctx, c.srv.URL); err == nil {
		t.Fatal("sync with a removed player's address succeeded")
	}
	if got := c.n.Store.Summary().Events[a.n.ID.ID()]; got != 0 {
		t.Fatalf("removed player received %d new events", got)
	}
}

// TestAnswersAreSigned: an answer without the member's signature (e.g. a fake server at a known address) is
// refused.
func TestAnswersAreSigned(t *testing.T) {
	a, _, _ := crewOfThree(t)
	fake := serve(t, &Node{ID: newIdentity(t), Store: a.n.Store}) // same data, but not a member's key
	if err := a.n.Sync(context.Background(), fake.srv.URL); err == nil {
		t.Fatal("answer from a non-member key accepted")
	}
}

// Second review (18.12.): an emoji name must not block the creator's tools.
func TestEmojiNameDoesNotBlockRemoval(t *testing.T) {
	a, b, c := crewOfThree(t)
	c.n.SetProfile(Profile{Name: "a" + strings.Repeat("💀", 31)})
	mustSync(t, a, c)
	mustSync(t, b, a)
	if _, err := a.n.Remove(b.n.ID.ID()); err != nil { // folds Cleo (emoji name) into the member list
		t.Fatalf("removal blocked by a name: %v", err)
	}
	if _, err := a.n.InvalidateInvites(); err != nil {
		t.Fatal(err)
	}
}

// Second review: whose clock is right must not matter. An invitation made by the old creator (with a clock far
// ahead) stops counting at the hand-over; a later removal locks the removed player out.
func TestInvitationsDoNotDependOnClocks(t *testing.T) {
	ctx := context.Background()
	a, b, c := crewOfThree(t)
	a.n.Now = func() time.Time { return t0.Add(time.Hour) } // Anna's clock is an hour ahead
	oldCode, _ := a.n.MakeInvite("", 7*24*time.Hour, []string{a.srv.URL, b.srv.URL})
	a.n.Now = func() time.Time { return t0 }
	mustSync(t, a, c)
	if _, err := a.n.HandOver(b.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	if _, err := b.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, b)
	if _, err := JoinCrew(ctx, newIdentity(t), oldCode, "Cleo2", nil, nil, t0); err == nil {
		t.Fatal("old invitation counted after hand-over and removal")
	}
}

// Second review: a removed player cannot keep changing their profile (name, links) after the removal.
func TestRemovedProfileFrozen(t *testing.T) {
	a, b, c := crewOfThree(t)
	c.n.SetProfile(Profile{Name: "Cleo"})
	mustSync(t, a, c)
	mustSync(t, b, c)
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	c.n.SetProfile(Profile{Name: "Cleo the Great", Characters: []Character{{Name: "X", BuildURL: "https://evil.example"}}})
	mustSync(t, b, c) // Ben has not heard of the removal yet and takes the new profile
	mustSync(t, b, a) // now he hears of it and drops the newer profile
	mustSync(t, b, a) // the next exchange brings back the version from before the removal
	if got := b.n.Store.Name(c.n.ID.ID()); got != "Cleo" {
		t.Fatalf("Ben shows %q after the removal, want the name from before", got)
	}
}

// Second review: a device at a member's announced address must be that member.
func TestAnswerMustComeFromAddressOwner(t *testing.T) {
	a, b, c := crewOfThree(t)
	b.n.SetProfile(Profile{Name: "Ben", Addrs: []string{b.srv.URL}})
	mustSync(t, a, b)
	// Cleo's node now sits at Ben's address (e.g. took over the IP) and answers with her own valid signature.
	b.srv.Config.Handler = c.n.Handler()
	if err := a.n.Sync(context.Background(), b.srv.URL); err == nil {
		t.Fatal("answer from another member at Ben's address accepted")
	}
}

// TestRemoveUnknownPlayer: removing someone who is not in the crew (a typo, or removed already) is refused and
// does not void the open invitations.
func TestRemoveUnknownPlayer(t *testing.T) {
	a, _, c := crewOfThree(t)
	mustSync(t, a, c)
	doc, _ := a.n.Store.Doc()
	if _, err := a.n.Remove("XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX"); err == nil {
		t.Fatal("removing an unknown player was accepted")
	}
	if _, err := a.n.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Remove(c.n.ID.ID()); err == nil {
		t.Fatal("removing twice was accepted")
	}
	if after, _ := a.n.Store.Doc(); after.InviteEpoch != doc.InviteEpoch+1 {
		t.Fatalf("invitation epoch %d, want %d (one real removal)", after.InviteEpoch, doc.InviteEpoch+1)
	}
}
