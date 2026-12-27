package server

import (
	"bytes"
	"fmt"
	"math/rand"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"poecrew/app/core"
)

// Managing a crew, case by case (the final acceptance of 23.12.).

// oneCreator fails unless every crew has exactly one creator, who is a player with an account of their own, and
// accounts and member lists agree.
func (ts *tserver) oneCreator() {
	ts.t.Helper()
	ts.s.mu.Lock()
	defer ts.s.mu.Unlock()
	for _, cr := range ts.s.st.Crews {
		n := 0
		for id, m := range cr.Members {
			a := ts.s.st.Accounts[id]
			if a == nil || a.CrewID != cr.ID {
				ts.t.Fatalf("%s: member %s has no account in it", cr.Name, id)
			}
			if m.Role == RoleCreator {
				n++
			}
		}
		if n != 1 {
			ts.t.Fatalf("%s has %d creators", cr.Name, n)
		}
	}
	for id, a := range ts.s.st.Accounts {
		if cr := ts.s.st.Crews[a.CrewID]; cr != nil && cr.Members[id] == nil {
			ts.t.Fatalf("%s thinks to be in %s, whose list says no", a.Name, cr.Name)
		}
	}
}

func codeOf(u *user) string {
	u.t.Helper()
	st, m := u.get("/api/v2/crew/code")
	if st != 200 {
		u.t.Fatalf("code: %d %v", st, m)
	}
	return m["code"].(string)
}

// Whoever manages the crew keeps doing so when they take over their player of version 1, whatever that one was.
func TestClaimKeepsTheCreator(t *testing.T) {
	ts := newTestServer(t)
	res, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now)
	if err != nil {
		t.Fatal(err)
	}
	anna := ts.login("Anna2")
	anna.must("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["Anna"]})
	ben := ts.login("Ben2")
	ben.must("/api/v2/crew/join", map[string]any{"code": codeOf(anna)}) // he joins first and takes over later
	anna.must("/api/v2/crew/transfer", map[string]any{"account": ben.id})
	ts.oneCreator()
	if m := ben.must("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["Ben"]}); m["role"] != RoleCreator {
		t.Fatalf("Ben managed the crew and lost it by taking over his old player: %v", m)
	}
	ts.oneCreator()
}

// A player of version 1 nobody has taken over yet cannot manage anything: the crew is not handed to one, neither by
// hand nor when the creator deletes the account.
func TestNoCrewForAnUnclaimedPlayer(t *testing.T) {
	ts := newTestServer(t)
	res, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now)
	if err != nil {
		t.Fatal(err)
	}
	anna := ts.login("Anna2")
	anna.must("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["Anna"]})
	var old string
	for _, x := range crewOf(anna)["members"].([]any) {
		if m := x.(map[string]any); m["unclaimed"] == true {
			old = m["id"].(string)
			break
		}
	}
	anna.wantErr("/api/v2/crew/transfer", map[string]any{"account": old}, "member.unclaimed")
	ts.now = ts.now.Add(time.Hour)
	carl := ts.login("Carl") // the newest member, but the only one who can do it
	carl.must("/api/v2/crew/join", map[string]any{"code": codeOf(anna)})
	anna.must("/api/v2/me/delete", map[string]any{"confirm": "Anna2"})
	if roleIn(carl, carl) != RoleCreator {
		t.Fatal("the crew went to a player nobody has taken over")
	}
	ts.oneCreator()
}

// Removing somebody makes a new join code: they know the old one.
func TestKick(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	ben.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceBen"}}})
	death := func(seq int) map[string]any {
		return map[string]any{"epoch": "b", "events": []map[string]any{{"seq": seq, "kind": "death", "character": "IceBen"}}}
	}
	ben.must("/api/v2/app/events", death(1))
	was := codeOf(anna)
	anna.must("/api/v2/crew/kick", map[string]any{"account": ben.id})
	ts.oneCreator()

	// What the removed player sees: no crew. What he reports from then on is his own business.
	if crewOf(ben) != nil {
		t.Fatal("still in the crew")
	}
	if st, _ := ben.get("/api/v2/crew/feed"); st == 200 {
		t.Fatal("reads the crew's history")
	}
	ben.must("/api/v2/app/events", death(2))
	_, f := anna.get("/api/v2/crew/feed")
	if n := len(f["feed"].([]any)); n != 1 {
		t.Fatalf("the crew has %d entries, want his one from before", n)
	}
	ben.wantErr("/api/v2/crew/kick", map[string]any{"account": cleo.id}, "crew.none")
	anna.wantErr("/api/v2/crew/kick", map[string]any{"account": ben.id}, "not_found")

	// Back only with the new code.
	ben.wantErr("/api/v2/crew/join", map[string]any{"code": was}, "crew.code_invalid")
	now := codeOf(anna)
	if now == was {
		t.Fatal("the code the removed player knows still counts")
	}
	ben.must("/api/v2/crew/join", map[string]any{"code": now})
	_, me := ben.get("/api/v2/me")
	if ch := me["characters"].([]any)[0].(map[string]any); ch["deaths"].(float64) != 2 {
		t.Fatalf("his own numbers: %v", ch)
	}
}

// Old and new creator after a handover: the rights change sides at once, and the old one may leave.
func TestHandOverRights(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	was := codeOf(anna)
	anna.must("/api/v2/crew/transfer", map[string]any{"account": ben.id}) // Ben is not online: nobody has to be
	ts.oneCreator()
	for path, in := range map[string]map[string]any{
		"/api/v2/crew/kick": {"account": cleo.id}, "/api/v2/crew/transfer": {"account": anna.id}, "/api/v2/crew/rename": {"name": "X"},
		"/api/v2/crew/delete": {"confirm": "Annas Crew"}, "/api/v2/crew/code/renew": {},
	} {
		anna.wantErr(path, in, "auth.forbidden")
	}
	if st, _ := anna.get("/api/v2/crew/code"); st != http.StatusForbidden {
		t.Fatal("the old creator still sees the code")
	}
	if codeOf(ben) != was {
		t.Fatal("a handover changes the code, though nobody left")
	}
	ben.must("/api/v2/crew/rename", map[string]any{"name": "Bens Crew"})
	ben.must("/api/v2/crew/kick", map[string]any{"account": cleo.id})
	anna.must("/api/v2/crew/leave", map[string]any{})
	ts.oneCreator()
	ben.must("/api/v2/crew/delete", map[string]any{"confirm": "Bens Crew"})
	ben.must("/api/v2/crews", map[string]any{"name": "Neu"}) // a new one right after
	ts.oneCreator()
}

// What the creator decides is on disk when the page says so: a server that is switched off right after keeps it.
func TestManagingIsKeptAtOnce(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	anna.must("/api/v2/crew/kick", map[string]any{"account": cleo.id})
	anna.must("/api/v2/crew/transfer", map[string]any{"account": ben.id})
	st, err := loadState(filepath.Join(ts.s.cfg.DataDir, "state.json")) // as after a power cut
	if err != nil {
		t.Fatal(err)
	}
	cr := st.Crews[st.Accounts[ben.id].CrewID]
	if cr == nil || cr.Members[ben.id].Role != RoleCreator || cr.Members[cleo.id] != nil || st.Accounts[cleo.id].CrewID != "" {
		t.Fatalf("after a power cut: %+v", cr)
	}
}

// The same for what counts in the game: the app forgets an event once it was accepted.
func TestEventIsKeptAtOnce(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	anna.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Heldin", "class": "Witch", "main": true}}})
	for i := range 20 { // in a row: also those that come while the server just wrote
		anna.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": i + 1, "kind": "death", "character": "Heldin"}}})
	}
	for t0 := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		st, err := loadState(filepath.Join(ts.s.cfg.DataDir, "state.json"))
		if err == nil && st.Accounts[anna.id].EventSeq == 20 {
			break
		}
		if time.Since(t0) > time.Second { // well before the saver's two seconds
			t.Fatalf("after a power cut: %v", err)
		}
	}
}

// A crew the operator blocked cannot be managed; its creator still gets out by deleting the account, members by leaving.
func TestBlockedCrew(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	code := codeOf(anna)
	ts.s.mu.Lock()
	ts.s.st.crewOf(ts.s.st.Accounts[anna.id]).Blocked = true
	ts.s.mu.Unlock()
	anna.wantErr("/api/v2/crew/transfer", map[string]any{"account": ben.id}, "crew.blocked")
	anna.wantErr("/api/v2/crew/delete", map[string]any{"confirm": "Annas Crew"}, "crew.blocked")
	ts.login("Dave").wantErr("/api/v2/crew/join", map[string]any{"code": code}, "crew.code_invalid")
	ben.must("/api/v2/crew/leave", map[string]any{})
	anna.must("/api/v2/me/delete", map[string]any{"confirm": "Anna"})
	ts.oneCreator()
	if roleIn(cleo, cleo) != RoleCreator {
		t.Fatal("nobody manages the crew any more")
	}
}

// Eight players do everything at once: whatever comes first, each crew keeps exactly one creator.
func TestManagingAtOnce(t *testing.T) {
	ts := newTestServer(t)
	names := []string{"Anna", "Ben", "Cleo", "Dave", "Emma", "Finn", "Gerd", "Hans"}
	us := ts.crewWith(names...)
	for _, u := range us {
		u.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "Ice" + u.name}}})
	}
	var wg sync.WaitGroup
	for i, u := range us {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(i)))
			for n := 1; n <= 60; n++ {
				other := us[r.Intn(len(us))]
				switch r.Intn(7) {
				case 0:
					u.post("/api/v2/crew/transfer", map[string]any{"account": other.id})
				case 1:
					u.post("/api/v2/crew/kick", map[string]any{"account": other.id})
				case 2:
					u.post("/api/v2/crew/leave", map[string]any{})
				case 3:
					if st, _ := u.post("/api/v2/crews", map[string]any{"name": fmt.Sprintf("%s%d", u.name, n)}); st != 200 {
						break
					}
				case 4:
					ts.s.mu.Lock()
					code := ""
					if cr := ts.s.st.crewOf(ts.s.st.Accounts[other.id]); cr != nil {
						code = cr.JoinCode
					}
					ts.s.mu.Unlock()
					u.post("/api/v2/crew/join", map[string]any{"code": code})
				default:
					u.post("/api/v2/app/events", map[string]any{"epoch": u.name, "events": []map[string]any{{"seq": n, "kind": "death", "character": "Ice" + u.name}}})
				}
			}
		}()
	}
	wg.Wait()
	ts.oneCreator()
	for _, u := range us { // each one's own deaths are complete, whatever crew they were in
		_, me := u.get("/api/v2/me")
		if me["characters"] == nil {
			t.Fatalf("%s: %v", u.name, me)
		}
	}
}

// An open page asks for the crew again when rev is another one: after everything it shows, and only then. The feed,
// asked every few seconds, says the same as the profile.
func TestCrewRev(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo")
	anna, ben, cleo := us[0], us[1], us[2]
	rev := func(u *user) string {
		t.Helper()
		_, me := u.get("/api/v2/me")
		_, f := u.get("/api/v2/crew/feed")
		r := me["crew"].(map[string]any)["rev"].(string)
		if r == "" || f["rev"] != r {
			t.Fatalf("rev %q in the profile, %v in the feed", r, f["rev"])
		}
		return r
	}
	was := rev(anna)
	ben.must("/api/v2/app/events", map[string]any{"epoch": "b", "events": []map[string]any{{"seq": 1, "kind": "area_name", "area": "Clearfell"}}})
	ben.must("/api/v2/app/heartbeat", map[string]any{"playing": true})
	if rev(anna) != was || rev(ben) != was {
		t.Fatal("another rev although nothing about the crew changed, or not the same for everybody")
	}
	step := func(what string, do func()) {
		t.Helper()
		do()
		now := rev(anna)
		if now == was {
			t.Errorf("%s: the same rev", what)
		}
		was = now
	}
	step("a player's name", func() { ben.must("/api/v2/me", map[string]any{"name": "Benny"}) })
	step("the crew's name", func() { anna.must("/api/v2/crew/rename", map[string]any{"name": "Others"}) })
	step("a new code", func() { anna.must("/api/v2/crew/code/renew", nil) })
	// What lies in the lists, too (found by the Mac session, 28.12.: a member's open page kept showing what was taken out).
	const stage = "gif:tod100"
	edit := func(what, path string, in map[string]any) {
		t.Helper()
		step(what, func() { anna.must("/api/v2/crew/"+path, in) })
	}
	step("a file", func() {
		if st, out := anna.do("POST", "/api/v2/crew/media?kind=sound&slot=death_random&name=Boom", bytes.NewReader(fakeMP3(100)), nil); st != 200 {
			t.Fatalf("upload: %d %v", st, out)
		}
	})
	_, l := anna.get("/api/v2/crew/media")
	id := l["media"].([]any)[0].(map[string]any)["id"]
	edit("a file's name", "media/update", map[string]any{"id": id, "name": "Bang"})
	step("a file the operator blocked", func() {
		op := ts.login("Olga") // in no crew
		ts.s.cfg.Operators[op.id] = true
		op.must("/api/v2/op/media/block", map[string]any{"id": id, "blocked": true})
	})
	edit("a file less", "media/delete", map[string]any{"id": id})
	edit("the app's own out", "media/standard", map[string]any{"ids": []string{"song-trauer"}, "out": true})
	edit("the app's own back", "media/standard", map[string]any{"ids": []string{"song-trauer"}})
	edit("the app's own off", "standard", map[string]any{"off": true})
	edit("a GIF on Giphy", "media/giphy", map[string]any{"slot": stage, "items": []map[string]any{{"giphy": "o14YPU6vooy0o"}}})
	edit("a line", "lines/add", map[string]any{"group": "roast", "text": "Ouch."})
	if ben.wantErr("/api/v2/crew/media/standard", map[string]any{"ids": []string{"song-trauer"}, "out": true}, "auth.forbidden"); rev(ben) != was {
		t.Error("another rev after a request that was refused")
	}
	if anna.wantErr("/api/v2/crew/media/delete", map[string]any{"id": id}, "not_found"); rev(anna) != was {
		t.Error("another rev after a request that failed")
	}
	step("somebody joins", func() { ts.login("Dave").must("/api/v2/crew/join", map[string]any{"code": codeOf(anna)}) })
	step("somebody leaves", func() { cleo.must("/api/v2/crew/leave", nil) })
	step("handed over", func() { anna.must("/api/v2/crew/transfer", map[string]any{"account": ben.id}) })
	step("somebody is removed", func() {
		_, c := ben.get("/api/v2/crew")
		for _, m := range c["crew"].(map[string]any)["members"].([]any) {
			if m := m.(map[string]any); m["name"] == "Dave" {
				ben.must("/api/v2/crew/kick", map[string]any{"account": m["id"]})
			}
		}
	})
}

// Whoever is out of the crew without having left reads why, until they have seen it or are in a crew again.
func TestWhyOutOfTheCrew(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben", "Cleo", "Dave")
	anna, ben, cleo, dave := us[0], us[1], us[2], us[3]
	why := func(u *user) string {
		t.Helper()
		_, me := u.get("/api/v2/me")
		o, _ := me["crew_out"].(map[string]any)
		if o == nil {
			return ""
		}
		if o["name"] == "" || o["at"].(float64) == 0 {
			t.Fatalf("incomplete: %v", o)
		}
		return o["why"].(string)
	}
	anna.must("/api/v2/crew/kick", map[string]any{"account": ben.id})
	cleo.must("/api/v2/crew/leave", nil)
	if why(ben) != "removed" || why(cleo) != "" || why(anna) != "" {
		t.Fatalf("removed: %q, left: %q, creator: %q", why(ben), why(cleo), why(anna))
	}
	ben.must("/api/v2/me", map[string]any{"lang": "de"})
	if why(ben) != "removed" {
		t.Fatal("gone before he has seen it")
	}
	ben.must("/api/v2/me", map[string]any{"crew_out_seen": true})
	if why(ben) != "" {
		t.Fatal("still there after he has seen it")
	}
	ben.must("/api/v2/crew/join", map[string]any{"code": codeOf(anna)})
	_, c := anna.get("/api/v2/crew")
	anna.must("/api/v2/crew/delete", map[string]any{"confirm": c["crew"].(map[string]any)["name"]})
	if why(ben) != "deleted" || why(dave) != "deleted" || why(anna) != "" {
		t.Fatalf("deleted: %q, %q; who deleted it: %q", why(ben), why(dave), why(anna))
	}
	dave.must("/api/v2/crews", map[string]any{"name": "New"})
	if why(dave) != "" {
		t.Fatal("still there although he is in a crew again")
	}
}

// Time together on a server: from the area and seed the apps send, also what one tells an hour later.
func TestTogetherOnAServer(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	anna, ben := us[0], us[1]
	start := ts.now.Unix() - 7200
	for _, id := range us { // the accounts are older than what they tell
		ts.s.st.Accounts[id.id].Created = start - 1
	}
	tell := func(u *user, from int64) {
		u.must("/api/v2/app/events", map[string]any{"epoch": "e", "now": ts.now.Unix(), "events": []map[string]any{
			{"seq": 1, "kind": "area_gen", "area_id": "MapHive", "seed": "42", "at": from},
			{"seq": 2, "kind": "counters", "add": map[string]any{"play_s": 180}, "at": from + 500},
			{"seq": 3, "kind": "counters", "add": map[string]any{"play_s": 180}, "at": from + 1000},
			{"seq": 4, "kind": "session_end", "at": from + 1500}}})
	}
	tell(anna, start)
	tell(ben, start+300)
	a, b := ts.s.st.Accounts[anna.id], ts.s.st.Accounts[ben.id]
	if a.Together[ben.id] != 1200 || b.Together[anna.id] != 1200 {
		t.Fatalf("together: %v and %v, want 1200 s", a.Together, b.Together)
	}
}

// A map played together, as both apps tell it: each log has everybody's deaths, and on each player's run count those of
// their own characters. (A friend's death made the own run a lost one and ended the clean streak, found 23.12.)
func TestMapDeathsOfOthers(t *testing.T) {
	ts := newTestServer(t)
	us := ts.crewWith("Anna", "Ben")
	first := core.LogEvent{Kind: "map", AreaID: "MapHive", Area: "Hive", AreaLevel: 70, Seed: "42", Value: 40} // then a way to the hideout
	run := core.LogEvent{Kind: "map", AreaID: "MapHive", Area: "Hive", AreaLevel: 70, Seed: "42", Value: 300, Continued: true,
		Died: map[string]int{"BENHERO": 2, "Stranger": 1}, LostBy: []string{"BENHERO", "Stranger"}}
	for i, u := range us {
		u.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": []string{"AnnaHero", "BenHero"}[i]}}})
		u.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []core.SeqEvent{{Seq: 1, LogEvent: first}, {Seq: 2, LogEvent: run}}})
	}
	a, b := ts.s.st.Accounts[us[0].id].Maps, ts.s.st.Accounts[us[1].id].Maps
	if a.Total != 1 || a.Deaths != 0 || a.Lost != 0 || a.Clean != 1 || a.Fastest != 340 {
		t.Errorf("Anna did not die: %+v", a)
	}
	if b.Total != 1 || b.Deaths != 2 || b.Lost != 1 || b.Clean != 0 {
		t.Errorf("Ben died twice and lost the map: %+v", b)
	}
}
