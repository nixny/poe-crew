package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// Two characters, each with a build of its own: the overview and the status in Discord follow the one that plays.
func TestBuildPerCharacter(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir = true, t.TempDir()
	write := func(file, body string) { os.WriteFile(filepath.Join(a.set.BuildDir, file), []byte(body), 0o600) }
	write("Act 1 - Swords.build", `{"name":"Act 1 - Swords","passives":["p1"]}`)
	write("Act 2 - Swords.build", `{"name":"Act 2 - Swords","ascendancy":"Warrior1","passives":["p1","p2"]}`)
	write("Frost.build", `{"name":"Frost","ascendancy":"Sorceress1","passives":["p3"]}`)
	profile := func(s string) {
		t.Helper()
		a.me = nil
		if err := json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[`+s+`],"suggested":[{"name":"Fresh"}]}`), &a.me); err != nil {
			t.Fatal(err)
		}
	}
	two := `{"name":"FrostOne","class":"Stormweaver","level":31},{"name":"HammerOne","class":"Titan","level":87,"main":true}`
	say := func(e core.LogEvent) {
		if e.Kind == "level" {
			a.set.LastChar = &core.CharSeen{Name: e.Character, Class: e.Class, Level: e.Level}
		}
		a.statusSeen(&e)
		a.playedSeen(&e)
	}
	shows := func(when, who, build string, level int) {
		t.Helper()
		v := a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=build", nil)).(map[string]any)
		name, _ := v["name"].(string)
		if v["who"] != who || !strings.Contains(name, build) || (build == "") != (name == "") || build != "" && v["own"] != level {
			t.Errorf("%s: %v, %q, level %v; want %s, %q, level %d", when, v["who"], name, v["own"], who, build, level)
		}
	}
	line := func(when, want string) {
		t.Helper()
		if l := a.statusLines(); l[0] != want {
			t.Errorf("%s: Discord shows %q, want %q", when, l[0], want)
		}
	}
	add := func(char string, bodies ...string) string { // as the pages do it: each into the folder, then all are given
		files := []string{}
		for _, body := range bodies {
			b, _ := json.Marshal(map[string]string{"text": body})
			v, _ := a.handleBuildImport(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b)))).(map[string]any)
			files = append(files, v["files"].([]string)...)
		}
		b, _ := json.Marshal(map[string]any{"files": files, "char": char})
		v, _ := a.handleBuildGive(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b)))).(map[string]any)
		return strings.Join(v["chars"].([]string), ",")
	}
	chosen := func(char, file string) string { // picked in the assistant out of several
		b, _ := json.Marshal(map[string]any{"files": []string{file}, "char": char, "chosen": true})
		a.handleBuildGive(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
		return a.set.BuildOf[strings.ToLower(char)]
	}
	give := func(char, file string) bool {
		b, _ := json.Marshal(map[string]string{"char": char, "file": file})
		_, ok := a.handleBuildFor(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b)))).(map[string]bool)
		return ok
	}

	// One character: as ever the build looked at last, whatever its class, and nothing to choose.
	profile(`{"name":"HammerOne","class":"Titan","level":87,"main":true}`)
	a.set.BuildOpen = "Frost.build"
	shows("one character", "HammerOne", "Frost", 87)
	if of := a.buildShown(); len(of) != 1 || of["HammerOne"] != "Frost.build" {
		t.Errorf("in the profile, one character: %v", of)
	}

	a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?file=Frost.build", nil))
	if len(a.set.BuildOf) != 0 { // of another class: for one still to come
		t.Errorf("a Titan's for good: %v", a.set.BuildOf)
	}
	a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?file=Act+1+-+Swords.build", nil))
	if a.set.BuildOf["hammerone"] != "Act 1 - Swords.build" { // it keeps it when a second character comes
		t.Errorf("the only character's build: %v", a.set.BuildOf)
	}
	a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?peek=1&file=Act+2+-+Swords.build", nil))
	if a.set.BuildOf["hammerone"] != "Act 1 - Swords.build" {
		t.Error("a look at another part gave it away")
	}
	a.set.BuildOf, a.set.BuildOpen = nil, "Frost.build"

	profile(two)
	for _, who := range []string{"HammerOne", "FrostOne", "OnItsWay"} { // of another class, and before the profile has it
		if got := chosen(who, "Frost.build"); got != "Frost.build" {
			t.Errorf("chosen for %s: %q", who, got)
		}
	}
	// Two of one kind in a package, for a character of another class: whoever has one of their own keeps it.
	write("Starter.build", `{"name":"Starter","ascendancy":"Sorceress1","passives":["p3"]}`)
	a.set.BuildOf = map[string]string{"frostone": "Frost.build"}
	b, _ := json.Marshal(map[string]any{"files": []string{"Starter.build", "Frost.build"}, "char": "HammerOne", "chosen": true})
	a.handleBuildGive(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
	if a.set.BuildOf["hammerone"] != "Starter.build" || a.set.BuildOf["frostone"] != "Frost.build" {
		t.Errorf("a package for the one chosen: %v", a.set.BuildOf)
	}
	os.Remove(filepath.Join(a.set.BuildDir, "Starter.build"))
	a.set.BuildOf, a.set.BuildOpen = nil, "Frost.build"

	// Two, and the log has named none: the main one, with a build of its class, not the one looked at last.
	profile(two)
	shows("nobody named", "HammerOne", "Swords", 87)
	line("nobody named", "Titan, Level 87")
	say(core.LogEvent{Kind: "level", Character: "FrostOne", Class: "Stormweaver", Level: 32})
	shows("levelled up", "FrostOne", "Frost", 32)
	line("levelled up", "Stormweaver, Level 32")
	say(core.LogEvent{Kind: "death", Character: "HammerOne"})
	shows("died", "HammerOne", "Swords", 87)
	line("died", "Titan, Level 87")
	say(core.LogEvent{Kind: "level", Character: "Stranger", Class: "Lich", Level: 3}) // somebody nearby
	shows("somebody nearby", "HammerOne", "Swords", 87)
	line("somebody nearby", "Titan, Level 87")
	// A new one of the player, not in the profile yet. After one level-up it could be a stranger who stood there before.
	a.logFile = filepath.Join(t.TempDir(), "Client.txt")
	level := func(n int) string {
		return fmt.Sprintf("2026/12/30 00:00:0%d 1 a [INFO Client 1] : Fresh (Monk) is now level %d\r\n", n, n)
	}
	os.WriteFile(a.logFile, []byte(level(3)), 0o600)
	say(core.LogEvent{Kind: "level", Character: "Fresh", Class: "Monk", Level: 3})
	line("once", "Titan, Level 87")
	shows("once", "HammerOne", "Swords", 87)
	os.WriteFile(a.logFile, []byte(level(3)+level(4)), 0o600)
	say(core.LogEvent{Kind: "level", Character: "Fresh", Class: "Monk", Level: 4})
	line("a new one", "") // nobody can tell it from a stranger, and everybody sees this: not its class, nor an older one's
	say(core.LogEvent{Kind: "death", Character: "Bystander"})
	line("somebody died next to it", "")
	if v := a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=head", nil)).(map[string]any); v["char"] != "" || v["level"] != 4 {
		t.Errorf("a new one: %v", v)
	}
	if v := a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=build", nil)).(map[string]any); v["who"] != "" || v["who_class"] != "Monk" {
		t.Errorf("the overview names no class for it: %v", v)
	}

	for i := range 12 { // the names of others go, that of the new one does not
		say(core.LogEvent{Kind: "death", Character: fmt.Sprint("Next", i)})
	}
	if who, _ := a.whoPlays(); who.Level != 4 || len(a.set.Played) > 8 {
		t.Errorf("the new one after many deaths nearby: %+v %v", who, a.set.Played)
	}
	line("the new one after many deaths nearby", "")
	was := a.me
	profile(`{"name":"FrostOne","class":"Stormweaver","level":31,"hidden":true},{"name":"HammerOne","class":"Titan","level":87,"main":true}`)
	say(core.LogEvent{Kind: "death", Character: "FrostOne"})
	line("hidden from the crew", "")
	shows("hidden from the crew", "FrostOne", "Frost", 31) // the player's own overlay
	a.me, a.set.Token = nil, "t"
	line("the profile is still on its way", "") // whoever is hidden, nobody knows yet
	a.set.Token = ""
	a.me = was
	for i := range 40 { // a busy evening with others: whose turn it is stays known, and the settings do not collect names
		say(core.LogEvent{Kind: "death", Character: fmt.Sprint("Near", i)})
	}
	shows("after many deaths nearby", "FrostOne", "Frost", 31)
	if len(a.set.Played) > 4 {
		t.Errorf("kept: %v", a.set.Played)
	}
	say(core.LogEvent{Kind: "death", Character: "HammerOne"})

	// Its own: chosen in the window, any part of it, and only what is there.
	if give("Nobody", "Frost.build") || give("HammerOne", "gone.build") || !give("hammerone", "Frost.build") {
		t.Error("whose build it is was not checked")
	}
	say(core.LogEvent{Kind: "death", Character: "HammerOne"})
	shows("its own, of another class", "HammerOne", "Frost", 87)
	say(core.LogEvent{Kind: "death", Character: "FrostOne"})
	shows("the only one that fits is the other's", "FrostOne", "", 0)
	if of := a.buildShown(); len(of) != 2 || of["HammerOne"] != "Frost.build" || of["FrostOne"] != "" {
		t.Errorf("in the profile: %v", of)
	}
	if a.ownerLevel("Frost.build") != 87 || a.ownerLevel("Act 1 - Swords.build") != 0 {
		t.Error("the window's level is not the owner's")
	}
	// Taken away: none, also none that would fit, and it does not turn up at the other one.
	if give("HammerOne", ""); a.buildShown()["HammerOne"] != "" || a.buildShown()["FrostOne"] != "" {
		t.Errorf("not taken away: %v", a.buildShown())
	}

	// Added: to the character of its class, one of no class to nobody.
	if c := add("", `{"name":"New Frost","ascendancy":"Sorceress1","passives":["p9"]}`); c != "FrostOne" {
		t.Errorf("added: %v", c)
	}
	if c := add("", `{"name":"Any","passives":["p9"]}`); c != "" {
		t.Errorf("of no class: %v", c)
	}
	shows("added", "FrostOne", "New Frost", 31) // the profile's level: the last level-up was another's
	// Several at once: acts are one build, the first of a class stays, and the assistant's character gets what fits it.
	a.set.BuildOf = nil
	acts := []string{`{"name":"Act 1 - Ice","passives":["p1"]}`, `{"name":"Act 2 - Ice","ascendancy":"Sorceress1","passives":["p1"]}`}
	if c := add("HammerOne", append(acts, `{"name":"Best","ascendancy":"Warrior1","passives":["p1"]}`, `{"name":"Other","ascendancy":"Warrior1","passives":["p1"]}`)...); c != "FrostOne,HammerOne" ||
		a.set.BuildOf["frostone"] != "Act 1 - Ice.build" || a.set.BuildOf["hammerone"] != "Best.build" {
		t.Errorf("several: %v %v", c, a.set.BuildOf)
	}
	a.set.BuildOf = nil
	if add("HammerOne", acts...); len(a.set.BuildOf) != 1 || a.set.BuildOf["frostone"] == "" {
		t.Errorf("one of the other's class: %v", a.set.BuildOf)
	}
	a.set.BuildOf = nil
	if add("HammerOne", `{"name":"Any","passives":["p9"]}`); a.set.BuildOf["hammerone"] != "Any.build" {
		t.Errorf("the assistant's, of no class: %v", a.set.BuildOf)
	}
	// A copy with a number, and files somebody named themselves, are still the other character's build.
	write("Act 1 - Swords (2).build", `{"name":"Act 1 - Swords","passives":["p1","p5"]}`)
	write("mine-7.build", `{"name":"Act 3 - Swords","ascendancy":"Warrior1","passives":["p1"]}`)
	for _, f := range []string{"New Frost.build", "Frost.build", "Act 1 - Ice.build", "Act 2 - Ice.build", "Best.build", "Other.build", "Any.build"} {
		os.Remove(filepath.Join(a.set.BuildDir, f))
	}
	a.set.BuildOf = map[string]string{"hammerone": "Act 2 - Swords.build"}
	say(core.LogEvent{Kind: "death", Character: "FrostOne"})
	shows("copies of the other's", "FrostOne", "", 0)
	if a.ownerLevel("mine-7.build") != 87 || a.ownerLevel("Act 1 - Swords (2).build") != 87 {
		t.Error("the owner of a copy")
	}
	a.set.BuildOf["frostone"] = "mine-7.build" // one part each
	if a.ownerLevel("mine-7.build") != 31 || a.ownerLevel("Act 2 - Swords.build") != 87 || a.ownerLevel("Act 1 - Swords (2).build") != 0 {
		t.Error("a build two of them share")
	}
	delete(a.set.BuildOf, "frostone")
	write("Frost.build", `{"name":"Frost","ascendancy":"Sorceress1","passives":["p3"]}`)
	a.set.BuildOf["frostone"] = "gone.build"
	was = a.me
	a.me = nil // the assistant: the profile is still on its way
	if add("HammerOne", `{"name":"Early","passives":["p9"]}`); a.set.BuildOf["hammerone"] != "Early.build" {
		t.Errorf("the assistant's build: %v", a.set.BuildOf)
	}
	a.me, a.set.BuildOpen = was, ""
	a.set.BuildOf["hammerone"] = "Act 1 - Swords.build"
	os.Remove(filepath.Join(a.set.BuildDir, "Act 1 - Swords.build"))
	say(core.LogEvent{Kind: "death", Character: "HammerOne"})
	shows("one act is gone", "HammerOne", "- Swords", 87)
	if of := a.buildShown(); of["HammerOne"] == "" || of["HammerOne"] == "Act 1 - Swords.build" || a.readBuildOf(of["HammerOne"]) == nil {
		t.Errorf("the profile after an act is gone: %v", of)
	}
	// Without parts in its name a build is one by itself, as in the window: the copy is the other's, this one is free.
	set := buildsOf([]buildRow{{File: "Slam.build", Name: "Slam", asc: "Warrior1"}, {File: "Slam (2).build", Name: "Slam", asc: "Warrior1"}, {File: "Act 1 - S.build", Name: "Act 1 - S"}, {File: "x.build", Name: "Act 2 - S", asc: "Warrior1"}})
	if set.same("Slam.build", "Slam (2).build") || !set.same("Act 1 - S.build", "x.build") || !set.same("Act 9 - S.build", "x.build") || set["Act 1 - S.build"].asc != "Warrior1" {
		t.Errorf("which files are one build: %v", set)
	}
	say(core.LogEvent{Kind: "death", Character: "FrostOne"})
	shows("its file is gone", "FrostOne", "Frost", 31)
}

// What a character shows stays theirs, whatever happens to the others or to their name.
func TestBuildStaysWithCharacter(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	for name, asc := range map[string]string{"Ax": "Warrior1", "Best": "Warrior1", "Early": "Warrior1", "Ice": "Sorceress1"} {
		os.WriteFile(filepath.Join(a.set.BuildDir, name+".build"), []byte(`{"name":"`+name+`","ascendancy":"`+asc+`","passives":["p1"]}`), 0o600)
	}
	profile := func(chars string) {
		a.me = nil
		json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[`+chars+`]}`), &a.me)
	}
	post := func(h func(http.ResponseWriter, *http.Request) any, body string) any {
		return h(nil, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	}
	is := func(when string, want map[string]string) {
		t.Helper()
		if got := a.buildShown(); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	one, two := `{"id":"1","name":"One","class":"Titan","level":87,"main":true}`, `{"id":"2","name":"Two","class":"Titan","level":20}`
	a.set.BuildOpen = "Early.build" // looked at, never given to anybody
	profile(one + "," + two)
	was := a.buildShown()["One"]
	post(a.handleBuildGive, `{"files":["Best.build"],"char":"Two","chosen":true}`)
	is("another one got a build", map[string]string{"One": was, "Two": "Best.build"})
	if v := a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?peek=1&file=Best.build&char=two", nil)).(map[string]any); v["level"] != 20 {
		t.Errorf("not at the level of who has it: %v", v["level"])
	}
	profile(one + "," + strings.Replace(two, "Two", "Deux", 1))
	is("renamed", map[string]string{"One": was, "Deux": "Best.build"})
	profile(strings.Replace(one, "One", "Deux", 1) + "," + strings.Replace(two, "Two", "One", 1))
	is("names swapped", map[string]string{"Deux": was, "One": "Best.build"})
	profile(one)
	is("before", map[string]string{"One": was})
	profile(one + "," + two)
	post(a.handleBuildFor, `{"char":"Two","file":"Best.build"}`)
	profile(one)
	is("the other one is gone", map[string]string{"One": was})
	// A package for several classes: the only character shows the one of theirs, not the first of the package.
	if v := post(a.handleBuildGive, `{"files":["Ice.build","Ax.build"],"char":"One","chosen":true}`).(map[string]any); v["open"] != "Ax.build" {
		t.Errorf("opened: %v", v)
	}
	is("a package", map[string]string{"One": "Ax.build"})
}

// Asked for in the overlay, the page takes it up at once or not at all.
func TestBuildsAsked(t *testing.T) {
	a := testApp(t)
	asks := func() any {
		return a.handleChanges(nil, httptest.NewRequest("GET", "/api/changes", nil)).(map[string]any)["builds"]
	}
	if asks() != false {
		t.Error("nobody asked")
	}
	a.buildsAsked = time.Now()
	if asks() != true {
		t.Error("asked and not said")
	}
	a.buildsAsked = time.Now().Add(-time.Minute)
	if asks() != false {
		t.Error("long ago: the page would jump out of the blue")
	}
	a.buildsAsked = time.Now()
	if a.handleBuildsAsked(nil, nil); asks() != false {
		t.Error("taken up and still there")
	}
}

// The window "Builds" shows the character it was opened for, also when it is open already.
func TestBuildWindowWhose(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	a.buildLook, a.buildLooks = "FrostNix", 3
	d := a.handleBuilds(nil, nil).(map[string]any)
	if look := d["look"].(map[string]any); look["char"] != "FrostNix" || look["n"] != 3 {
		t.Errorf("look = %v", look)
	}
	if chars := d["chars"].([]map[string]any); chars == nil || len(chars) != 0 {
		t.Errorf("without a profile: %v", chars)
	}
}

// Looking through a build in its window leaves the overview alone: it opens at the act that character is in, another part of
// the same build does not turn the overview back, and what others get does not either.
func TestBuildWindowActs(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	for _, f := range [][3]string{{"a1.build", "Act 1 - Swords", "1"}, {"a2.build", "Act 2 - Swords", "20"}, {"a3.build", "Act 3 - Swords", "40"},
		{"l.build", "Leveling - Bow", "1"}, {"e.build", "Endgame - Bow", "1"}} {
		os.WriteFile(filepath.Join(a.set.BuildDir, f[0]), []byte(`{"name":"`+f[1]+`","skills":[{"id":"y/One","level_interval":[`+f[2]+`,100]}]}`), 0o600)
	}
	json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"name":"One","class":"Titan","level":35,"main":true},{"name":"Two","class":"Lich","level":12}]}`), &a.me)
	a.set.Played = []string{"One"}
	open := func(char, file string) any {
		return a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?peek=1&now=1&char="+char+"&file="+file, nil)).(map[string]any)["file"]
	}
	give := func(char, file string) {
		t.Helper()
		if r, ok := a.handleBuildFor(nil, httptest.NewRequest("POST", "/", strings.NewReader(`{"char":"`+char+`","file":"`+file+`"}`))).(map[string]bool); !ok || !r["ok"] {
			t.Fatalf("%s for %s: not taken", file, char)
		}
	}
	a.set.LastAct = 2
	if one, two, bow := open("One", "a1.build"), open("Two", "a1.build"), open("One", "e.build"); one != "a2.build" || two != "a2.build" || bow != "e.build" {
		t.Errorf("opened at %v, %v, %v", one, two, bow)
	}
	if a.set.LastAct = 1; open("One", "a3.build") != "a1.build" || open("Two", "a3.build") != "a2.build" { // the game's word is for the one that plays
		t.Error("the game's act is not the one that opens, or it counts for the other one as well")
	}
	if a.set.LastAct = 0; open("One", "a1.build") != "a3.build" {
		t.Errorf("by the level: %v", open("One", "a1.build"))
	}
	give("One", "l.build")
	a.menu.Page = [6]int{0, 0, 2}
	if give("One", "e.build"); a.menu.Page[2] != 2 {
		t.Error("another part of the same build turned the overview back")
	}
	if give("Two", "a1.build"); a.menu.Page[2] != 2 {
		t.Error("a build for the one who does not play turned the overview back")
	}
	if give("One", "a1.build"); a.menu.Page[2] != 0 {
		t.Error("another build starts where the old one was left")
	}
}

// The overview's row "Character" goes through them; with one it is not there.
func TestGlanceCharacter(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir = true, t.TempDir()
	os.WriteFile(filepath.Join(a.set.BuildDir, "x.build"), []byte(`{"name":"x","passives":["p1"]}`), 0o600)
	row := func() string { return a.menu.rows()[a.menu.Row] }
	json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"name":"One","level":87,"main":true}]}`), &a.me)
	a.hotkey(hotkeyGlanceID)
	for range 6 {
		if a.menuKey("up"); row() == "char" {
			t.Fatal("one character, and a row to choose it")
		}
	}
	a.menuKey("esc")
	a.me = nil
	json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"name":"One","class":"Titan","level":87,"main":true},{"name":"Two","class":"Lich","level":12}]}`), &a.me)
	a.set.LastAct = actOver
	a.hotkey(hotkeyGlanceID)
	if a.menu.Chars != 2 || a.menu.Who != "One" || row() == "char" {
		t.Fatalf("opened: %+v", a.menu)
	}
	for range 6 {
		if a.menuKey("up"); row() == "char" {
			break
		}
	}
	a.menu.Level, a.menu.Page[2] = 40, 3
	if a.menuKey("right"); a.menu.Who != "Two" || a.menu.Level != 0 || a.menu.Page[2] != 0 || a.set.LastAct != 0 || a.set.Played[0] != "Two" {
		t.Errorf("the next one: %+v, act %d, %v", a.menu, a.set.LastAct, a.set.Played)
	}
	if a.menuKey("down"); row() != "level" {
		t.Errorf("below it: %s", row())
	}
	if a.menuKey("right"); a.menu.Level != 13 { // from the level of the one chosen just now
		t.Errorf("its level: %d", a.menu.Level)
	}
	a.menuKey("up")
	if a.menuKey("left"); a.menu.Who != "One" {
		t.Errorf("and back: %+v", a.menu)
	}
	// The log names the other one meanwhile: a level chosen for this one does not stay for it.
	ask := func() map[string]any {
		return a.handleGlance(nil, httptest.NewRequest("GET", fmt.Sprintf("/api/glance?what=build&level=%d&act=%d", a.menu.Level, a.menu.Act), nil)).(map[string]any)
	}
	a.menu.Level = 85
	if v := ask(); v["who"] != "One" || v["level"] != 85 || a.menu.Level != 85 {
		t.Errorf("chosen: %v on %v, %+v", v["who"], v["level"], a.menu)
	}
	a.mu.Lock()
	a.played("Two")
	a.mu.Unlock()
	if v := ask(); v["who"] != "Two" || v["level"] != 12 || a.menu.Level != 0 {
		t.Errorf("the other one plays: %v on %v, %+v", v["who"], v["level"], a.menu)
	}
	a.mu.Lock()
	a.played("One")
	a.mu.Unlock()
	ask()
	a.set.BuildDir = t.TempDir() // no build: the row is there as well
	a.menuKey("esc")
	if a.hotkey(hotkeyGlanceID); !a.menu.None || row() != "add" {
		t.Errorf("without a build: %+v", a.menu)
	}
	if a.menuKey("up"); row() != "char" {
		t.Errorf("without a build: %s", row())
	}
	if a.menuKey("enter"); a.menu.Who != "Two" || !a.menu.Open {
		t.Errorf("without a build, the next one: %+v", a.menu)
	}
}

func TestClassFits(t *testing.T) {
	for _, c := range []struct {
		class, asc string
		sure, want bool
	}{{"Titan", "Warrior1", true, true}, {"Warrior", "Warrior1", true, true}, {"Warbringer", "Warrior1", false, false}, {"Witch", "Witch3b", true, true},
		{"", "Warrior1", true, false}, {"", "Warrior1", false, true}, {"Titan", "", true, false}, {"Titan", "", false, true}} {
		if got := classFits(c.class, c.asc, c.sure); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// In a crew without a server the profile only knows the level a character was added with; the crew's events count over it.
// A stranger who levels up nearby is in the suggestions there as well, and stays out of Discord.
func TestTwoCharactersP2P(t *testing.T) {
	a := testApp(t)
	id, err := p2p.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_, _, blobs := a.p2pPaths()
	n, err := p2p.CreateCrew(id, "Ohne Server", "Anna", blobs, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.p2p = a.p2pRunOf(n, false)
	t.Cleanup(a.p2pStop)
	if _, err := a.p2pAction("profile", p2pIn{Name: "Anna", Characters: []p2p.Character{{Name: "HammerOne", Class: "Titan", Level: 60, Main: true}, {Name: "FrostOne", Class: "Sorceress", Level: 31}, {Name: "Quiet", Class: "Lich", Level: 12, Hidden: true}}}); err != nil {
		t.Fatal(err)
	}
	a.logFile = filepath.Join(t.TempDir(), "Client.txt") // a new one: it does not know the old level-ups
	log := ""
	for i, step := range []struct {
		line, who, discord string
	}{
		{"", "HammerOne", "Titan, Level 60"},
		{"FrostOne (Stormweaver) is now level 90", "FrostOne", "Stormweaver, Level 90"},
		{"HammerOne (Titan) is now level 61", "HammerOne", "Titan, Level 61"},
		{"FrostOne has been slain.", "FrostOne", "Stormweaver, Level 90"},
		{"Passer (Lich) is now level 3", "FrostOne", "Stormweaver, Level 90"},
		{"Quiet has been slain.", "Quiet", ""},
	} {
		if step.line != "" {
			parser, _ := core.NewLogParser(core.EnglishLogPatterns)
			line := fmt.Sprintf("2026/12/30 00:00:0%d 1 a [INFO Client 1] : %s", i, step.line)
			if i != 1 { // the log was made anew after it
				log += line + "\r\n"
			}
			os.WriteFile(a.logFile, []byte(log), 0o600)
			e := parser.Parse(line)
			a.mu.Lock()
			if e.Kind == "level" {
				a.set.LastChar = &core.CharSeen{Name: e.Character, Class: e.Class, Level: e.Level}
			}
			a.playedSeen(e)
			a.mu.Unlock()
			a.statusSeen(e)
			a.p2pEvent(e)
		}
		if who, all := a.whoPlays(); who.Name != step.who || len(all) != 3 || a.statusLines()[0] != step.discord {
			t.Errorf("%q: %+v plays, Discord shows %q; want %s, %q", step.line, who, a.statusLines()[0], step.who, step.discord)
		}
	}
}

// A build taken away stays away, with one character and with none; the file is still there and can be taken again.
func TestBuildTakenAway(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	os.WriteFile(filepath.Join(a.set.BuildDir, "Any.build"), []byte(`{"name":"Any","passives":["p1"]}`), 0o600)
	give := func(char, file string) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"char": char, "file": file})
		if _, ok := a.handleBuildFor(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b)))).(map[string]bool); !ok {
			t.Fatalf("%q: %q refused", char, file)
		}
	}
	shows := func(what, char, file string) {
		t.Helper()
		if s := a.buildShown(); s[char] != file {
			t.Errorf("%s: %v", what, s)
		}
	}
	shows("no character", "", "Any.build")
	give("", "")
	shows("taken away", "", "")
	if v := a.glanceBuild(0, 0).(map[string]any); v["name"] != "" || v["other"] != false {
		t.Errorf("the overview without a character: %v", v)
	}
	one := func() { a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?file=Any.build", nil)) }
	one()
	shows("taken again", "", "Any.build")
	give("", "")
	json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"id":"1","name":"One","class":"Titan","main":true}]}`), &a.me)
	a.renamedChars(map[string]string{"1": "one"})
	shows("the first character", "One", "")
	give("One", "Any.build")
	shows("given", "One", "Any.build")
	give("One", "")
	shows("taken from it", "One", "")
	a.renamedChars(map[string]string{"1": "two"})
	json.Unmarshal([]byte(`{"characters":[{"id":"1","name":"Two","class":"Titan","main":true}]}`), &a.me)
	shows("under another name", "Two", "")
	if _, err := os.Stat(filepath.Join(a.set.BuildDir, "Any.build")); err != nil {
		t.Error("the file is gone")
	}
	// The profile is out of reach: it does not come back either.
	me := a.me
	a.me, a.set.LastChar = nil, &core.CharSeen{Name: "Two", Class: "Titan", Level: 9}
	shows("without the profile", "", "")
	for _, last := range []*core.CharSeen{a.set.LastChar, {Name: "Stranger", Class: "Lich", Level: 3}, nil} {
		if a.set.LastChar = last; a.buildShown()[""] != "" {
			t.Errorf("without the profile, %v: %v", last, a.buildShown())
		}
	}
	a.me = me
	one()
	shows("taken again", "Two", "Any.build")

	// Of several: what is taken from one turns up at nobody else, and nobody else loses theirs, not even one whose file
	// cannot be read just then.
	other := filepath.Join(a.set.BuildDir, "Other.build")
	os.WriteFile(other, []byte(`{"name":"Other","passives":["p1"]}`), 0o600)
	json.Unmarshal([]byte(`{"characters":[{"id":"1","name":"Two","class":"Titan","main":true},{"id":"2","name":"Ice","class":"Stormweaver"},{"id":"3","name":"Bow","class":"Deadeye"}]}`), &a.me)
	give("Two", "Any.build")
	give("Ice", "Other.build")
	os.Rename(other, other+"x")
	give("Two", "")
	shows("whose file is away", "Ice", "")
	os.Rename(other+"x", other)
	shows("whose file was away", "Ice", "Other.build")
	shows("without one", "Bow", "")
	give("Ice", "Any.build")
	shows("another's change", "Bow", "")
	shows("another's change", "Two", "")

	// A package for one of them: who had theirs taken away does not get one with it.
	b := `{"files":["Frost.build","Hammer.build"],"char":"Two","chosen":true}`
	for _, f := range [][2]string{{"Hammer", "Warrior1"}, {"Frost", "Sorceress1"}} {
		os.WriteFile(filepath.Join(a.set.BuildDir, f[0]+".build"), []byte(`{"name":"`+f[0]+`","ascendancy":"`+f[1]+`","passives":["p1"]}`), 0o600)
	}
	give("Ice", "")
	a.handleBuildGive(nil, httptest.NewRequest("POST", "/", strings.NewReader(b)))
	shows("a package", "Two", "Hammer.build")
	shows("a package for another", "Ice", "")
}

// Two characters that show the same build, given to neither by name, both keep it when a third gets one of its own.
func TestBuildKeptByBoth(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	for _, f := range [][2]string{{"Hammer", "Warrior1"}, {"Swords", "Warrior1"}, {"Zap", "Sorceress1"}} {
		os.WriteFile(filepath.Join(a.set.BuildDir, f[0]+".build"), []byte(`{"name":"`+f[0]+`","ascendancy":"`+f[1]+`","passives":["p1"]}`), 0o600)
	}
	json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"name":"One","class":"Titan","main":true},{"name":"Two","class":"Titan"},{"name":"Ice","class":"Stormweaver"}]}`), &a.me)
	was := a.buildShown()
	if was["One"] == "" || was["One"] != was["Two"] {
		t.Fatalf("both are to show the same one: %v", was)
	}
	a.keepShown("Ice", "Zap.build")
	if now := a.buildShown(); now["One"] != was["One"] || now["Two"] != was["Two"] {
		t.Errorf("shown before %v, then %v", was, now)
	}
}
