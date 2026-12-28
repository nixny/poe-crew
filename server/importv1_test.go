package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/crewstate"
)

// v1Fixture writes a 1.x state.json like the friends' crew has: two people, one with a second character, PINs,
// death and level history and act splits, plus fields the import keeps but does not read.
func v1Fixture(t *testing.T) string {
	t.Helper()
	pin := func(salt, p string) string {
		h := sha256.Sum256([]byte(salt + ":" + p))
		return hex.EncodeToString(h[:])
	}
	st := map[string]any{
		"version": 3,
		"players": map[string]any{
			"Anna": map[string]any{"name": "Anna", "display": "Anna die Große", "class": "Monk", "level": 62, "deaths": 3,
				"playtime_s": 36000, "build": "https://pobb.in/abc", "pin_salt": "s1", "pin_hash": pin("s1", "4711"),
				"splits":   []map[string]any{{"stage": "act1", "ts": 1000}, {"stage": "act2", "ts": 2000, "playtime_s": 7200}},
				"map_best": 5, "title": "Unkaputtbar", "characters": []string{"IceAnna"}, "act_best_rank": 1000, "ascended": []string{"Invoker"},
				"title_at": map[string]any{"Frischfleisch": 1200, "Kettenreaktion": -900, "Gibt es nicht mehr": 5},
				"pl_hits":  3, "pl_got": map[string]any{"CS 1.6": 2, "Arena": 1},
				"fun_got": map[string]any{"fart": 9, "goofy1.mp3": 1, "goofy2.mp3": 1, "up:horn-2.mp3": 4},
				"boss_help": map[string]any{"Akt 1": map[string]any{"ts": 10, "help": []string{"Ben"}}, "Akt 2": map[string]any{"ts": 20, "gave": []string{"Ben", "Ben"}},
					"Akt 3": map[string]any{"ts": 30}, "Akt 4": map[string]any{"ts": 0, "gave": []string{"Ben"}}},
				"deaths_by_area": map[string]any{"Clearfell": 12, "(unbekannt)": 50},
				"crashes":        []map[string]any{{"t": 100, "r": "Desync"}, {"t": 200, "r": "Grafik"}, {"t": 300, "r": "Datei fehlt"}}},
			"AnnaAlt": map[string]any{"name": "AnnaAlt", "owner": "Anna", "class": "Witch", "level": 12, "deaths": 1, "playtime_s": 900, "characters": []string{"AltAnna"},
				"title_at": map[string]any{"Saubere Arbeit": 1300}},
			"Ben": map[string]any{"name": "Ben", "class": "Ranger", "level": 30, "deaths": 0, "act_best_rank": 4},
		},
		"death_log": map[string]any{"anna": []map[string]any{{"t": 1500, "a": "Clearfell"}, {"t": 2500, "a": "Vastiri"}, {"t": 900, "a": "Riverbank"}}},
		"level_log": map[string]any{"anna": []map[string]any{{"t": 1100, "l": 2}, {"t": 1200, "l": 3}}},
		"map_runs": map[string]any{
			"anna": []map[string]any{{"id": "MapHive", "name": "Hive", "lvl": 70, "s": 300, "ts": 3000, "e": 1},
				{"id": "MapUniqueZiggurat", "name": "Ziggurat", "lvl": 75, "s": 200, "d": 1, "ts": 3100}},
			"annaalt": []map[string]any{{"id": "MapBluff", "name": "Bluff", "lvl": 68, "s": 120, "ts": 3050}},
			"ben":     []map[string]any{{"id": "MapHive", "name": "Hive", "lvl": 71, "s": 250, "ts": 3200}},
		},
		"together": map[string]any{"anna|ben": 7200, "annaalt|ben": 3600, "anna|annaalt": 50},
	}
	dir := t.TempDir()
	b, _ := json.Marshal(st)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestImportV1(t *testing.T) {
	st := newState()
	res, err := ImportV1(v1Fixture(t), st, "Alte Crew", "anna", time.Unix(5000, 0))
	if err != nil {
		t.Fatal(err)
	}
	cr := st.Crews[res.CrewID]
	if cr == nil || cr.Name != "Alte Crew" || len(cr.Members) != 2 || len(res.Codes) != 2 {
		t.Fatalf("crew %+v, result %+v", cr, res)
	}
	var anna *Account
	for _, a := range st.Accounts {
		if a.V1 != nil && a.V1.Name == "Anna" {
			anna = a
		}
	}
	if anna == nil || anna.Name != "Anna die Große" || cr.Members[anna.ID].Role != RoleCreator || anna.DiscordID != "v1:anna" {
		t.Fatalf("Anna: %+v", anna)
	}
	if len(anna.Characters) != 2 {
		t.Fatalf("characters: %+v", anna.Characters)
	}
	main, alt := anna.Characters[0], anna.Characters[1]
	if main.Name != "IceAnna" || !main.Main || main.Level != 62 || main.Played != 36000 || main.BuildURL != "https://pobb.in/abc" || alt.Name != "AltAnna" || alt.Main {
		t.Fatalf("main %+v alt %+v", main, alt)
	}
	// Deaths per act from the splits: 900 before act 1 → other, 1500 act 1, 2500 act 2.
	if main.DeathsBy["a1"] != 1 || main.DeathsBy["a2"] != 1 || main.DeathsBy["other"] != 1 || main.LevelAt[1] != 1100 {
		t.Fatalf("deaths by part %v, level at %v", main.DeathsBy, main.LevelAt)
	}
	// Nothing lost: maps, together and unread fields stay with the account.
	raw := string(anna.V1.Raw)
	for _, want := range []string{`"Hive"`, `"ben":7200`, `"map_best":5`, `"Unkaputtbar"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("kept data lacks %s", want)
		}
	}
	if strings.Contains(raw, "4711") {
		t.Fatal("the PIN itself is stored")
	}
	// Campaign and endgame in 2.0 numbers: the map runs went through the 2.0 rules, the second character's runs
	// count for its owner, Ben's faster Hive is the crew's best time.
	if anna.ActBest != 1000 || len(anna.Ascended) != 1 {
		t.Fatalf("campaign: %d %v", anna.ActBest, anna.Ascended)
	}
	if m := anna.Maps; m.Total != 3 || m.CleanRuns != 2 || m.Deaths != 1 || m.FastRuns != 2 || m.BestTier == 0 || len(m.Uniques) != 1 {
		t.Fatalf("Anna's maps: %+v", m)
	}
	if cr.MapBest["Hive"] != 250 || st.Accounts[cr.MapBestBy["Hive"]].V1.Name != "Ben" || cr.MapBest["Bluff"] != 120 {
		t.Fatalf("best times %v %v", cr.MapBest, cr.MapBestBy)
	}
	if len(cr.Feed) != 0 {
		t.Fatalf("the import made feed entries: %v", cr.Feed)
	}
	// Titles: what 1.x noted, with its times (both "Kettenreaktion" titles, the second character's for its
	// owner), and what the 1.x numbers reach that 1.x had not noted, "at the latest" the import.
	tt := anna.Titles
	want := map[string]int64{"deaths_10": 1200, "death_streak_15": -900, "crash_hour_3": -900, "map_clean_streak_5": 1300,
		"area_deaths_10": -5000, "crashes_1": -5000, "crash_desync_1": -5000, "crash_graphics_1": -5000}
	for id, at := range want {
		if tt[id] != at {
			t.Errorf("title %s: %d, want %d (all %v)", id, tt[id], at, tt)
		}
	}
	if _, ok := tt["crashes_5"]; ok {
		t.Errorf("3 crashes gave crashes_5")
	}
	// The history for the pages: deaths in time order, the campaign progress with play time, the map runs.
	h := cr.History
	if len(h.Deaths) != 3 || h.Deaths[0].At != 900 || h.Deaths[0].Acc != anna.ID || len(h.Acts) != 3 || h.Acts[1].Rank != 2 || h.Acts[2] != (crewstate.ActRec{At: 3000, Acc: anna.ID, Rank: 1000}) || len(h.Runs) != 4 {
		t.Errorf("history: %+v", h)
	}
	if anna.Counters["play_s"] != 36000+900 || anna.CrashParts["campaign"] != 3 {
		t.Errorf("counters %v, crashes %v", anna.Counters, anna.CrashParts)
	}
	for v1, want := range map[string]string{"Desync": "desync", "Hänger": "hang", "Speicher": "memory", "Grafik": "graphics", "Datei fehlt": "file", "Fehler": "error"} {
		p := &crewstate.Player{} // every reason version 1's companion knew
		if v1Numbers(p, &v1Player{Crashes: []v1Crash{{T: 1, R: v1}}}, nil); p.CrashReasons[want] != 1 {
			t.Errorf("crash reason %s: %v", v1, p.CrashReasons)
		}
	}
	// Playlists, fun sounds and playing together, the second character's too.
	v := (&crewstate.Member{P: &anna.Player}).TitleValues()
	for k, n := range map[string]int{"streak_playlists": 3, "fun_kinds": 4, "together_h": 3, "together_one_h": 3, "bosses_helped_by": 1,
		"bosses_helped": 3, "bosses_alone": 0} {
		if v[k] != n {
			t.Errorf("%s: %d, want %d", k, v[k], n)
		}
	}
	if !slices.Equal(anna.ListsGot, []string{"streak:Arena", "streak:CS 1.6"}) || !slices.Contains(anna.FunGot, "horn-2") || len(anna.Bosses) != 3 {
		t.Errorf("playlists %v, sounds %v, bosses %v", anna.ListsGot, anna.FunGot, anna.Bosses)
	}
	if _, err := ImportV1(v1Fixture(t), st, "Nochmal", "", time.Now()); err == nil {
		t.Fatal("a second import went through")
	}
}

func TestClaimV1(t *testing.T) {
	ts := newTestServer(t)
	res, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now)
	if err != nil {
		t.Fatal(err)
	}
	// Ben is in a crew of his own already: he cannot take a profile over into the old crew.
	other := ts.crewWith("Bernd")[0]
	other.wantErr("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["Ben"]}, "crew.already")

	lena := ts.login("Lena")
	lena.wantErr("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "0000"}, "v1.wrong")
	lena.wantErr("/api/v2/me/claim-v1", map[string]any{"name": "Niemand", "pin": "4711"}, "v1.wrong")
	if m := lena.must("/api/v2/me/claim-v1", map[string]any{"name": "anna", "pin": "4711"}); m["role"] != RoleCreator || m["crew"] != "Alte Crew" {
		t.Fatalf("claim: %v", m)
	}
	_, me := lena.get("/api/v2/me")
	if me["crew"].(map[string]any)["role"] != RoleCreator || len(me["characters"].([]any)) != 2 {
		t.Fatalf("after claim: %v", me)
	}
	// The app's assistant then sends the characters it found in the game log: the 1.x values stay, because the
	// imported character carries the game's name.
	lena.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "iceanna", "class": "Monk", "main": true, "level": 50}}})
	_, me = lena.get("/api/v2/me")
	if ch := me["characters"].([]any)[0].(map[string]any); ch["level"].(float64) != 62 || ch["deaths"].(float64) != 3 || ch["level_at"] == nil {
		t.Fatalf("1.x values lost after the assistant: %v", ch)
	}
	// The old account is gone; the same PIN or a second claim does not work again.
	for _, a := range ts.s.st.Accounts {
		if a.DiscordID == "v1:anna" {
			t.Fatal("unclaimed account still there")
		}
	}
	// The campaign place, the map numbers and the crew's best times go along.
	_, stats := lena.get("/api/v2/crew/stats")
	var annaRank float64
	for _, p := range stats["players"].([]any) {
		if p := p.(map[string]any); p["name"] == "Lena" {
			annaRank = p["rank"].(float64)
			if p["maps"].(map[string]any)["total"].(float64) != 3 {
				t.Fatalf("maps after claim: %v", p)
			}
		}
	}
	// The history and counters too: the pages show Anna's campaign, deaths and streaks under the new account.
	for _, p := range stats["players"].([]any) {
		if p := p.(map[string]any); p["name"] == "Lena" {
			camp := p["camp"].(map[string]any)
			dp := p["deaths_part"].(map[string]any)
			if len(camp["acts"].(map[string]any)) == 0 || dp["campaign"].(float64) != 3 || p["play_secs"].(float64) == 0 ||
				p["crashes"].(map[string]any)["campaign"].(float64) != 3 {
				t.Fatalf("pages after claim: %v", p)
			}
		}
	}
	for _, r := range ts.s.st.Crews[res.CrewID].History.Deaths {
		if ts.s.st.Accounts[r.Acc] == nil {
			t.Fatalf("a death still belongs to the old account: %+v", r)
		}
	}
	if annaRank != 1000 || len(stats["map_best"].([]any)) != 2 || len(stats["crowns"].(map[string]any)) == 0 {
		t.Fatalf("stats after claim: %v", stats)
	}
	lena.wantErr("/api/v2/me/claim-v1", map[string]any{"code": res.Codes["Ben"]}, "v1.claimed")
	ben := ts.login("Ben2")
	ben.wantErr("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "4711"}, "v1.wrong")
	// Ben has no PIN: he takes over with the one-time code (any case, with dashes).
	if m := ben.must("/api/v2/me/claim-v1", map[string]any{"code": strings.ToLower(res.Codes["Ben"])}); m["role"] != RoleMember {
		t.Fatalf("code claim: %v", m)
	}
	// Who played with whom points at the new accounts.
	acc := func(u *user) *Account { return ts.s.st.Accounts[u.id] }
	if a, b := acc(lena), acc(ben); a.Together[ben.id] != 10800 || b.Together[lena.id] != 10800 || len(a.Together) != 1 || a.Bosses[1].Help[0] != ben.id {
		t.Fatalf("together after claim: %v, %v, bosses %v", a.Together, b.Together, a.Bosses)
	}
	// The crew shows nobody unclaimed any more.
	_, crew := lena.get("/api/v2/crew")
	for _, m := range crew["crew"].(map[string]any)["members"].([]any) {
		if m.(map[string]any)["unclaimed"] == true {
			t.Fatalf("still unclaimed: %v", m)
		}
	}
}

// Guessing a PIN is limited per old player, not only per account.
func TestClaimV1RateLimit(t *testing.T) {
	ts := newTestServer(t)
	if _, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		ts.login("Rater"+string(rune('A'+i))).wantErr("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "1111"}, "v1.wrong")
	}
	ts.login("RaterZ").wantErr("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "4711"}, "rate.limited")
	ts.now = ts.now.Add(2 * time.Hour)
	ts.login("RaterY").must("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "4711"})
}

// The pictures and the crew's songs and sounds of a 1.x copy: each 1.x pot lands in its 2.0 list, playlists keep
// their names, files that fail the upload checks are listed and left out, links and other files are not read.
// The built-in 1.x sounds come only when asked for, and the crew's own 69th song wins over the built-in one.
// Claiming moves the picture and the uploads to the claiming account.
func TestImportV1Files(t *testing.T) {
	ts := newTestServer(t)
	src := v1Fixture(t)
	write := func(rel string, b []byte) {
		p := filepath.Join(src, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := sha256.Sum256([]byte("anna"))
	var pic bytes.Buffer
	jpeg.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
	write("avatars/"+hex.EncodeToString(h[:8])+".jpg", pic.Bytes())
	hb := sha256.Sum256([]byte("ben"))
	write("avatars/"+hex.EncodeToString(hb[:8])+".jpg", []byte("not a picture"))
	write("sounds/fun/furz1.mp3", fakeMP3(20))
	write("sounds/fun/lang.mp3", fakeMP3(1750)) // over 45 s
	write("sounds/songs/tod/rick.mp3", fakeMP3(30))
	write("sounds/songs/level/hoch.mp3", fakeMP3(31))
	write("sounds/songs/crew/fail.mp3", fakeMP3(32))
	write("sounds/songs/tod-69.mp3", fakeMP3(33))
	write("sounds/songs/durchsage.mp3", fakeMP3(34)) // stays behind: the 35th death has the app's own sound
	write("sounds/streak/Meine/01-a.mp3", fakeMP3(35))
	write("sounds/streak/Meine/02-b.mp3", fakeMP3(36))
	write("sounds/mapserie/Lauf/01-x.mp3", fakeMP3(37))
	write("sounds/mapserie/Lauf/02-a.mp3", fakeMP3(35)) // the same clip as in the death streak playlist
	write("token.txt", []byte("secret"))
	os.Symlink(filepath.Join(src, "token.txt"), filepath.Join(src, "sounds", "fun", "link.mp3"))
	builtin := t.TempDir()
	for rel, n := range map[string]int{"fun/chika.mp3": 40, "streak/01-headshot.mp3": 41, "69.mp3": 42, "100.mp3": 43} {
		p := filepath.Join(builtin, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, fakeMP3(n), 0o600)
	}

	res, err := ImportV1(src, ts.s.st, "Alte Crew", "Anna", ts.now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ImportV1Files(src, builtin, ts.s.cfg.DataDir, ts.s.st, res, ts.s.lim, ts.now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	if got.Pictures != 1 || got.Media != 12 || len(got.Skipped) != 2 {
		t.Fatalf("result %+v", got)
	}
	if !strings.Contains(strings.Join(got.Skipped, "|"), "sounds/fun/lang.mp3: media.too_long") {
		t.Fatalf("skipped %v", got.Skipped)
	}
	slots := map[string][]string{}
	for _, m := range ts.s.st.Media {
		slots[m.Slot] = append(slots[m.Slot], m.Name)
	}
	want := map[string]int{"death_random": 2, "song_death": 3, "song_good": 1, "song_milestone": 1,
		"streak:Meine": 2, "streak:CS 1.6": 1, "mapserie:Lauf": 2}
	for slot, n := range want {
		if len(slots[slot]) != n {
			t.Fatalf("%s: %v (all %v)", slot, slots[slot], slots)
		}
	}
	if slots["song_milestone"][0] != "tod-69" {
		t.Fatalf("the crew's own 69th song does not win: %s", slots["song_milestone"])
	}
	cr := ts.s.st.Crews[res.CrewID]
	if cr.MediaBytes != got.Bytes {
		t.Fatalf("quota %d, files %d", cr.MediaBytes, got.Bytes)
	}
	ents, _ := os.ReadDir(filepath.Join(ts.s.cfg.DataDir, "crews", cr.ID, "media"))
	if len(ents) != 11 { // the shared clip once
		t.Fatalf("media files on disk: %d", len(ents))
	}
	filepath.Walk(ts.s.cfg.DataDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			if b, _ := os.ReadFile(p); string(b) == "secret" {
				t.Fatalf("a secret was copied: %s", p)
			}
		}
		return nil
	})

	// Without a 69th song of its own the crew gets the built-in one.
	other := newTestServer(t)
	os.Remove(filepath.Join(src, "sounds", "songs", "tod-69.mp3"))
	if res, err = ImportV1(src, other.s.st, "Alte Crew", "Anna", other.now); err != nil {
		t.Fatal(err)
	}
	if got, err = ImportV1Files(src, builtin, other.s.cfg.DataDir, other.s.st, res, other.s.lim, other.now.Unix()); err != nil || got.Media != 12 {
		t.Fatalf("without its own 69th song: %+v %v", got, err)
	}
	song := ""
	for _, m := range other.s.st.Media {
		if m.Slot == "song_milestone" {
			song += m.Name
		}
	}
	if song != "69" {
		t.Fatalf("the built-in 69th song: %q", song)
	}
	write("sounds/songs/tod-69.mp3", fakeMP3(33))

	// Claiming Anna: the picture and the crew's uploads (the creator's) move to the Discord account.
	lena := ts.login("Lena")
	lena.must("/api/v2/me/claim-v1", map[string]any{"name": "anna", "pin": "4711"})
	_, me := lena.get("/api/v2/me")
	if me["own_avatar"] != true {
		t.Fatalf("picture not taken over: %v", me)
	}
	for _, m := range ts.s.st.Media {
		if ts.s.st.Accounts[m.UploadedBy] == nil || ts.s.st.Accounts[m.UploadedBy].Name != "Lena" {
			t.Fatalf("upload still in the old account's name: %+v", m)
		}
	}

	// Without the flag the built-in sounds stay out.
	ts2 := newTestServer(t)
	res2, _ := ImportV1(src, ts2.s.st, "Alte Crew", "Anna", ts2.now)
	got2, err := ImportV1Files(src, "", ts2.s.cfg.DataDir, ts2.s.st, res2, ts2.s.lim, ts2.now.Unix())
	if err != nil || got2.Media != 9 {
		t.Fatalf("without built-in sounds: %+v %v", got2, err)
	}
}

// Taking over after the assistant already listed the game character: the 1.x numbers are added, not dropped.
func TestClaimV1AfterAssistant(t *testing.T) {
	ts := newTestServer(t)
	if _, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now); err != nil {
		t.Fatal(err)
	}
	nora := ts.login("Nora")
	nora.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "class": "Monk", "main": true, "level": 70}}})
	nora.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "death", "character": "IceAnna"}}})
	nora.must("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "4711"})
	_, me := nora.get("/api/v2/me")
	chars := me["characters"].([]any)
	ch := chars[0].(map[string]any)
	if len(chars) != 2 || ch["name"] != "IceAnna" || ch["level"].(float64) != 70 || ch["deaths"].(float64) != 4 || ch["level_at"] == nil || ch["played"].(float64) != 36000 {
		t.Fatalf("merged: %v", chars)
	}
}

// The game's own numbers (/deaths, /played) have 1.x's in them already: taking over after them does not count twice.
func TestClaimV1AfterDeathsTold(t *testing.T) {
	ts := newTestServer(t)
	if _, err := ImportV1(v1Fixture(t), ts.s.st, "Alte Crew", "Anna", ts.now); err != nil {
		t.Fatal(err)
	}
	nora := ts.login("Nora")
	nora.must("/api/v2/me/characters", map[string]any{"characters": []map[string]any{{"name": "IceAnna", "main": true}}})
	nora.must("/api/v2/app/events", map[string]any{"epoch": "e", "events": []map[string]any{{"seq": 1, "kind": "deaths", "value": 12},
		{"seq": 2, "kind": "played", "value": 40000}, {"seq": 3, "kind": "death", "character": "IceAnna"}, {"seq": 4, "kind": "login"}, {"seq": 5, "kind": "deaths", "value": 99}}})
	nora.must("/api/v2/me/claim-v1", map[string]any{"name": "Anna", "pin": "4711"})
	_, me := nora.get("/api/v2/me")
	if ch := me["characters"].([]any)[0].(map[string]any); ch["name"] != "IceAnna" || ch["deaths"].(float64) != 13 || ch["played"].(float64) != 40000 {
		t.Fatalf("merged: %v", ch)
	}
}

// Where 1.x's deaths belong and whether a campaign is done, in the cases its notes leave open: the first act is
// never noted (the second one is the first note), a second character came to 1.x in the endgame, 1.x was off for a
// while (an act and twenty levels missing), and a low character was only taken into a map.
func TestImportV1Way(t *testing.T) {
	split := func(stage string, ts, play int) map[string]any {
		return map[string]any{"stage": stage, "ts": ts, "playtime_s": play}
	}
	death := func(ts int, area string) map[string]any { return map[string]any{"t": ts, "a": area} }
	run := func(ts int, name string) map[string]any {
		return map[string]any{"id": "Map" + name, "name": name, "lvl": 76, "s": 120, "ts": ts}
	}
	b, _ := json.Marshal(map[string]any{
		"players": map[string]any{
			"Cleo": map[string]any{"name": "Cleo", "level": 84, "playtime_s": 90000, "act_best_rank": 1000, "splits": []any{
				split("Akt 2", 1000, 7000), split("Akt 3", 2000, 16000), split("Akt 4", 3000, 30000), split("Akt 6", 4000, 32000), split("Endgame", 5000, 59000)}},
			"CleoAlt": map[string]any{"name": "CleoAlt", "owner": "Cleo", "level": 94, "act_best_rank": 1000, "splits": []any{split("Akt 6", 7000, 900)}},
			"Dina":    map[string]any{"name": "Dina", "level": 20, "playtime_s": 52000, "act_best_rank": 1000, "splits": []any{split("Akt 2", 1000, 26000), split("Endgame", 9000, 51000)}},
		},
		"level_log": map[string]any{
			"cleo":    []any{map[string]any{"t": 2900, "l": 44}, map[string]any{"t": 6000, "l": 66}},
			"cleoalt": []any{map[string]any{"t": 8100, "l": 66}},
			"dina":    []any{map[string]any{"t": 800, "l": 17}, map[string]any{"t": 1500, "l": 20}},
		},
		"death_log": map[string]any{
			"cleo":    []any{death(500, "Clearfell"), death(1500, "Vastiri"), death(4500, "Nexus"), death(5500, "Trial")},
			"cleoalt": []any{death(8500, "Crypt"), death(8600, "The Well of Souls")},
			"dina":    []any{death(600, "Clearfell"), death(9100, "Crypt"), death(9500, "Vastiri")},
		},
		"map_runs": map[string]any{"cleo": []any{run(5000, "Crypt")}, "cleoalt": []any{run(8000, "Crypt")}, "dina": []any{run(8800, "Forge")}},
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	st := newState()
	res, err := ImportV1(dir, st, "Alte Crew", "Cleo", time.Unix(20000, 0))
	if err != nil {
		t.Fatal(err)
	}
	cr := st.Crews[res.CrewID]
	by := map[string]crewstate.StatsPlayer{}
	accs := map[string]*Account{}
	for _, p := range (&Server{st: st}).game(cr, nil).StatsFor(crewstate.StatsQuery{Now: 20000}).Players {
		by[p.Name], accs[p.Name] = p, st.Accounts[p.Account]
	}
	want := func(what string, got, want any) {
		t.Helper()
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Errorf("%s: %s, want %s", what, g, w)
		}
	}
	want("Cleo's deaths", accs["Cleo"].Characters[0].DeathsBy, map[string]int{"a1": 1, "a2": 1, "a6": 1, "maps": 1})
	want("the second character's deaths", accs["Cleo"].Characters[1].DeathsBy, map[string]int{"maps": 2})
	want("Cleo's deaths in the history", by["Cleo"].DeathsBy, map[string]int{"a1": 1, "a2": 1, "a6": 1, "maps": 3})
	want("Cleo's parts", by["Cleo"].DeathsPart, crewstate.Parts{Campaign: 3, Endgame: 3})
	// Done in spite of the missing act; the times next to the gap are nobody's.
	want("Cleo's campaign", by["Cleo"].Camp, crewstate.Camp{Secs: 59000, Done: true, Acts: map[string]int64{"1": 7000, "2": 9000, "3": 14000}, Level: 65, Deaths: 3})
	want("Dina's deaths", accs["Dina"].Characters[0].DeathsBy, map[string]int{"a1": 1, "a2": 1, "maps": 1})
	want("Dina's campaign", by["Dina"].Camp, crewstate.Camp{Secs: 52000, Acts: map[string]int64{"1": 26000}, Deaths: 2})
	// How far a map was above the character: by the level noted next, not the old one before the gap.
	want("above the character", []int{by["Cleo"].Maps.AheadBest, by["Dina"].Maps.AheadBest}, []int{76 - 65, 76 - 20})
	want("the places", []int{by["Cleo"].Rank, by["Dina"].Rank}, []int{1000, 2})
}

// The clean map streaks with a playlist, as version 1's page worked them out (its hash01 of "name|time|mp" below 12 %).
func TestV1MapLists(t *testing.T) {
	var runs []v1Run
	for i := range 700 { // a hundred streaks of six, each ended by a death
		r := v1Run{TS: int64(1000 + i)}
		if i%7 == 6 {
			r.Deaths = 1
		}
		runs = append(runs, r)
	}
	if n := v1MapLists("Anna", runs); n != 11 {
		t.Fatalf("%d of 100 streaks", n)
	}
	if n := v1MapLists("Anna", runs[:4]); n != 0 {
		t.Fatalf("%d for a streak of four", n)
	}
}
