package main

// Who plays, and with which build. A profile can have several characters, and each can have a build of its own (nixny,
// 30.12.). The game's log names a character only when it levels up or dies, never when it is chosen: so the last one it
// named counts as the one that plays, until the player says otherwise in the overview (its row "Character").

import (
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"poecrew/app/core"
	"poecrew/crewstate"
)

// ownChars are the characters of the profile, the main one first, with class and level as the log knows them.
func (a *app) ownChars() []core.CharSeen {
	all, _ := a.profileChars()
	return all
}

// profileChars are ownChars, and the names (lower case) of those hidden from the crew.
func (a *app) profileChars() (out []core.CharSeen, hidden []string) {
	ids := map[string]string{}
	a.mu.Lock()
	run, me, file, last := a.p2p, a.me, a.logFile, a.set.LastChar
	a.mu.Unlock()
	add := func(name, class string, level int, main, hide bool) {
		at := len(out)
		if main {
			at = 0
		}
		if out = slices.Insert(out, at, core.CharSeen{Name: name, Class: class, Level: level}); hide {
			hidden = append(hidden, strings.ToLower(name))
		}
	}
	if run != nil { // as the crew's events have made them: the profile itself only knows the level they were added with
		for _, c := range run.node.Store.APIMe(run.node.ID.ID(), nil).Characters {
			add(c.Name, c.Class, c.Level, c.Main, c.Hidden)
			ids[c.ID] = strings.ToLower(c.Name)
		}
	} else if me != nil && me.Crew != nil {
		for _, c := range me.Characters {
			add(c.Name, c.Class, c.Level, c.Main, c.Hidden)
			ids[c.ID] = strings.ToLower(c.Name)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	a.renamedChars(ids)
	seen := []core.CharSeen{}
	if last != nil {
		seen = append(seen, *last)
	}
	if file != "" {
		chars, _ := scanLogChars(file)
		for _, c := range chars {
			seen = append(seen, core.CharSeen{Name: c.Name, Class: c.Class, Level: c.Level})
		}
	}
	for i := range out {
		for _, s := range seen {
			if strings.EqualFold(s.Name, out[i].Name) && s.Level >= out[i].Level {
				out[i].Level = s.Level
				if s.Class != "" {
					out[i].Class = s.Class
				}
			}
		}
	}
	return out, hidden
}

// renamedChars lets a character keep its build under a new name: builds are given by name, and the profile knows by the id
// (ids: id to name, lower case) that it is the same one.
func (a *app) renamedChars(ids map[string]string) {
	delete(ids, "")
	a.mu.Lock()
	defer a.mu.Unlock()
	if maps.Equal(ids, a.set.CharIDs) {
		return
	}
	of, moved := maps.Clone(a.set.BuildOf), map[string]string{}
	for id, name := range ids {
		if was := a.set.CharIDs[id]; was != "" && was != name && of[was] != "" {
			moved[name] = of[was]
		}
	}
	for id, name := range ids {
		if was := a.set.CharIDs[id]; was != "" && was != name {
			delete(of, was)
		}
	}
	maps.Copy(of, moved)
	worn := maps.Clone(a.set.Worn)
	for id, name := range ids { // two may have swapped their names: only what was there before counts
		if was := a.set.CharIDs[id]; was != "" && was != name {
			delete(worn, was)
		}
	}
	for id, name := range ids {
		if was := a.set.CharIDs[id]; was != "" && was != name && a.set.Worn[was] != nil {
			worn[name] = a.set.Worn[was]
		}
	}
	a.set.BuildOf, a.set.CharIDs, a.set.Worn = of, ids, worn
	a.save()
}

// whoPlays is the character that plays, as far as anybody can tell, and all of the profile's. Without a profile it is the
// one that levelled up last.
func (a *app) whoPlays() (who core.CharSeen, all []core.CharSeen) {
	all = a.ownChars()
	a.mu.Lock()
	named, last, file := slices.Clone(a.set.Played), a.set.LastChar, a.logFile
	a.mu.Unlock()
	if len(all) == 0 {
		if last != nil {
			who = *last
		}
		return who, nil
	}
	if len(named) > 8 && file != "" { // the names of others are forgotten here, where the player's own are known: they never push one out
		own := slices.DeleteFunc(slices.Clone(named), func(n string) bool { return n != named[0] && charIn(all, n) < 0 && newChar(n).Level == 0 })
		a.mu.Lock()
		if len(a.set.Played) > 0 && a.set.Played[0] == named[0] {
			a.set.Played = own
		}
		a.mu.Unlock()
	}
	for _, n := range a.namedLast() {
		if i := charIn(all, n); i >= 0 {
			return all[i], all
		}
		// A new one that is not in the profile yet: its level counts, not that of an older character. It has no name here,
		// because a stranger nearby would look the same (nixny, 29.12.: only the player's own are named).
		if c := newChar(n); c.Level > 0 && a.offered(n) {
			return core.CharSeen{Class: c.Class, Level: c.Level}, all
		}
	}
	return all[0], all
}

// namedLast are the characters the log named or the player chose, the last one first.
func (a *app) namedLast() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	named := slices.Clone(a.set.Played)
	if a.set.LastChar != nil {
		named = append(named, a.set.LastChar.Name)
	}
	return named
}

// newChar is a character the log knows from two level-ups or more. One is not enough: a stranger who stood there before
// the player came looks the same.
func newChar(name string) (c core.CharSeen) {
	if isFellow(name) {
		return c
	}
	logChars.mu.Lock()
	defer logChars.mu.Unlock()
	if s := logChars.by[strings.ToLower(name)]; s != nil && s.lines >= 2 {
		c = core.CharSeen{Name: s.Name, Class: s.Class, Level: s.Level}
	}
	return c
}

// offered tells whether a character is in nobody's profile of the crew: the ones the profile offers to add.
func (a *app) offered(name string) bool {
	a.mu.Lock()
	run, me := a.p2p, a.me
	a.mu.Unlock()
	if run != nil {
		return slices.ContainsFunc(run.node.Store.Suggested(run.node.ID.ID()), func(c *crewstate.Character) bool { return strings.EqualFold(c.Name, name) })
	}
	return me != nil && slices.ContainsFunc(me.Suggested, func(c core.Found) bool { return strings.EqualFold(c.Name, name) })
}

// publicChar is the character everybody may see in Discord: one of the profile that is not hidden. nil: none, and that
// also if a new one that is not in the profile may be playing: nobody else's class is shown, and no wrong one either.
func (a *app) publicChar() (who *core.CharSeen, profile bool) {
	all, hidden := a.profileChars()
	if len(all) == 0 { // the profile can still be on its way: until it says who is hidden, nobody is shown
		a.mu.Lock()
		defer a.mu.Unlock()
		return nil, a.p2p == nil && a.me == nil && (a.set.Token != "" || a.set.P2P || a.set.Solo)
	}
	at := 0
	for _, n := range a.namedLast() {
		if i := charIn(all, n); i >= 0 {
			at = i
			break
		}
		if newChar(n).Level > 0 {
			return nil, true
		}
	}
	if slices.Contains(hidden, strings.ToLower(all[at].Name)) {
		return nil, true
	}
	return &all[at], true
}

func charIn(all []core.CharSeen, name string) int {
	return slices.IndexFunc(all, func(c core.CharSeen) bool { return strings.EqualFold(c.Name, name) })
}

// played puts a character first among those named last. The log also names people nearby; who is the player's own shows
// when it is asked (whoPlays). a.mu is held.
func (a *app) played(name string) {
	if name == "" || len(a.set.Played) > 0 && strings.EqualFold(a.set.Played[0], name) {
		return
	}
	rest := slices.DeleteFunc(slices.Clone(a.set.Played), func(n string) bool { return strings.EqualFold(n, name) })
	a.set.Played = append([]string{name}, rest[:min(len(rest), 63)]...)
}

// playedSeen notes whom a line of the log names, and whose act the player is in. a.mu is held (readLine).
func (a *app) playedSeen(e *core.LogEvent) {
	if (e.Kind == "level" || e.Kind == "death") && e.Character != "" && !isFellow(e.Character) {
		a.played(e.Character)
	}
}

// switchChar goes on to another character by hand. The act the log told last was the other one's. a.mu is held.
func (a *app) switchChar(step int) {
	all := a.glanceKeys.chars
	if len(all) < 2 {
		return
	}
	i := max(charIn(all, a.glanceKeys.who), 0)
	next := all[(i+step+len(all))%len(all)]
	a.played(next.Name)
	a.glanceKeys = glanceSteps{chars: all, who: next.Name, level: next.Level}
	a.set.LastAct, a.set.ActFrom = 0, nil
	a.menu.Level, a.menu.Act, a.menu.Set, a.menu.Page, a.menu.Who = 0, 0, 0, [6]int{}, next.Name
}

// buildNow is the build the overview shows: of the character that plays, if there are several. One without a build of
// its own gets the one looked at last or one for its class, but none that is another character's. nil: there is none.
func (a *app) buildNow() (file string, f *buildFile, who core.CharSeen, all []core.CharSeen) {
	who, all = a.whoPlays()
	file, f = a.buildOf(who, all)
	return file, f, who, all
}

// noBuild stands in the settings (BuildOf) for a character whose build was taken away, "" while there is no character: none
// is suggested either, until one is added. Under noGuess it means that for all without a build of their own: what was taken
// from one is not to turn up at another.
const noBuild, noGuess = "-", "*"

// buildOf is that build for any of the characters: the profile says of each which one it is.
func (a *app) buildOf(who core.CharSeen, all []core.CharSeen) (file string, f *buildFile) {
	a.mu.Lock()
	open, of := a.set.BuildOpen, maps.Clone(a.set.BuildOf)
	a.mu.Unlock()
	own := ""
	if len(all) > 0 {
		own = of[strings.ToLower(who.Name)]
	}
	if own == noBuild {
		return "", nil
	}
	if len(all) == 0 && (of[""] != "" || of[strings.ToLower(who.Name)] == noBuild) { // the profile may only be out of reach
		return "", nil
	}
	if f = a.readBuildOf(own); f != nil {
		return own, f
	}
	if len(all) < 2 {
		if f = a.readBuildOf(open); f != nil {
			return open, f
		}
	}
	rows, _ := a.buildRows()
	set := buildsOf(rows)
	if own != "" {
		for _, r := range rows { // that act is gone, the others are there
			if !r.Broken && set.same(r.File, own) {
				if f = a.readBuildOf(r.File); f != nil {
					return r.File, f
				}
			}
		}
	}
	if of[noGuess] != "" {
		return "", nil
	}
	free := func(file string) bool {
		return !slices.ContainsFunc(all, func(c core.CharSeen) bool {
			own := of[strings.ToLower(c.Name)]
			return own != "" && !strings.EqualFold(c.Name, who.Name) && set.same(own, file)
		})
	}
	if len(all) >= 2 && free(open) && classFits(who.Class, set[open].asc, false) {
		if f = a.readBuildOf(open); f != nil {
			return open, f
		}
	}
	for _, sure := range []bool{true, false} { // one of its class before one that names none
		for _, r := range rows {
			if r.Broken || len(all) >= 2 && (!free(r.File) || !classFits(who.Class, set[r.File].asc, sure)) {
				continue
			}
			if f = a.readBuildOf(r.File); f != nil {
				return r.File, f
			}
		}
	}
	return "", nil
}

// buildSet says of the files of a folder which build each is a part of, as the window groups them (tools.js buildGroups):
// by the name inside, for a copy has a number in its file's name and others call theirs as they like.
type buildSet map[string]buildOne

type buildOne struct{ title, asc, file string } // two classes under one name are two builds; file: it has no parts

func buildsOf(rows []buildRow) buildSet {
	out, asc := buildSet{}, map[string][]string{}
	for _, r := range rows {
		if title := buildTitle(r.Name); title != r.Name && r.asc != "" && !slices.Contains(asc[title], r.asc) {
			asc[title] = append(asc[title], r.asc)
		}
	}
	for _, r := range rows {
		p := buildOne{title: buildTitle(r.Name), asc: r.asc}
		if p.title == r.Name {
			p.file = r.File
		} else if of := asc[p.title]; p.asc == "" && len(of) == 1 { // the first acts of one often name none
			p.asc = of[0]
		}
		if !r.Broken {
			out[r.File] = p
		}
	}
	return out
}

// same tells whether two files are parts of one build. Of one that is gone only the file's name is left.
func (s buildSet) same(x, y string) bool {
	p, okP := s[x]
	q, okQ := s[y]
	if okP && okQ || x == y {
		return p == q
	}
	title := func(file string, p buildOne, ok bool) string {
		if ok {
			return buildFileName(p.title)
		}
		return buildTitle(strings.TrimSuffix(buildCopy.ReplaceAllString(file, buildExt), buildExt))
	}
	return title(x, p, okP) == title(y, q, okQ)
}

// classFits tells whether a build with an ascendancy ("Warrior1") is one for a character of a class as the log writes it:
// "Titan", or "Warrior" before the ascendancy. sure: it must be known to fit, not only possible.
func classFits(class, asc string, sure bool) bool {
	n := gameNames().id[asc]
	if class == "" || n == nil {
		return !sure
	}
	return slices.ContainsFunc(buildClasses(asc), func(c string) bool { return strings.EqualFold(c, class) })
}

// buildClasses are the classes a build with an ascendancy is for, as the log writes them; nil if the game's data has none.
func buildClasses(asc string) []string {
	n := gameNames().id[asc]
	if n == nil {
		return nil
	}
	return []string{n.En, strings.TrimRight(asc, "0123456789abc")}
}

// buildForClass is the one character of the profile a new build is for, by its class; "" if that is not certain.
func (a *app) buildForClass(asc string) string {
	who, all := a.whoPlays()
	if len(all) < 2 || asc == "" {
		return ""
	}
	fit := slices.DeleteFunc(slices.Clone(all), func(c core.CharSeen) bool { return !classFits(c.Class, asc, true) })
	if len(fit) == 1 {
		return fit[0].Name
	}
	if charIn(fit, who.Name) >= 0 {
		return who.Name
	}
	return ""
}

// handleBuildGive gives new builds to the characters they were made for: each to the one of its class. given (the
// assistant's character) gets the first one that its class does not speak against, or else the first that is nobody's.
// Nobody gets two: the first one stays. It answers who got one.
func (a *app) handleBuildGive(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Files []string `json:"files"`
		Char  string   `json:"char"`
		// The player picked the character out of several: one build is theirs, whatever its class.
		Chosen bool `json:"chosen"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	rows, _ := a.buildRows()
	set, all := buildsOf(rows), a.ownChars()
	builds := []string{} // one file of each build
	for _, file := range in.Files {
		if _, ok := set[file]; ok && !slices.ContainsFunc(builds, func(f string) bool { return set.same(f, file) }) {
			builds = append(builds, file)
		}
	}
	given := in.Char
	if len(all) > 0 && !in.Chosen { // none: right after the assistant the profile can still be on its way
		if i := charIn(all, given); i >= 0 {
			given = all[i].Name
		} else {
			given = ""
		}
	}
	if in.Chosen {
		a.keepShown(given, builds...)
	}
	gets, left := map[string]string{}, []string{}
	if in.Chosen && given != "" && len(builds) > 0 { // of several the one of their class; the others of its kind are nobody's
		n := 0
		if i := charIn(all, given); i >= 0 {
			n = max(slices.IndexFunc(builds, func(f string) bool { return classFits(all[i].Class, set[f].asc, true) }), 0)
		}
		gets[given] = builds[n]
		builds = slices.DeleteFunc(builds, func(f string) bool { return set[f].asc == set[gets[given]].asc || set[f].asc == "" })
	}
	for _, file := range builds {
		asc, char := set[file].asc, ""
		if i := charIn(all, given); i >= 0 && gets[given] == "" && classFits(all[i].Class, asc, true) {
			char = given
		} else {
			char = a.buildForClass(asc)
		}
		if in.Chosen && char != "" && a.decided(char) { // the package was for the one chosen: for nobody else anything changes
			char = ""
		}
		if char == "" {
			left = append(left, file)
		} else if gets[char] == "" {
			gets[char] = file
		}
	}
	if given != "" && gets[given] == "" && len(left) > 0 {
		gets[given] = left[0]
	}
	open := gets[given]
	if len(all) == 1 && open == "" {
		open = gets[all[0].Name]
	}
	names := []string{}
	a.mu.Lock()
	for char, file := range gets {
		a.giveBuild(char, file)
		names = append(names, char)
	}
	if open != "" { // the one just added is looked at next
		a.set.BuildOpen, a.menu.Page = open, [6]int{}
		a.save()
	}
	a.mu.Unlock()
	if slices.Sort(names); len(all) < 2 {
		names = []string{} // nothing to tell apart: the page need not name it
	}
	a.bump()
	return map[string]any{"chars": names, "open": open}
}

// keepShown makes the builds the overview shows of the other characters their own: one that was only the best guess for
// them would change with the next build somebody else gets. What that one gets now (files) is theirs alone.
func (a *app) keepShown(but string, files ...string) {
	rows, _ := a.buildRows()
	set, all, keep := buildsOf(rows), a.ownChars(), map[string]string{}
	for _, c := range all { // all are looked at before one gets theirs: two can show the same
		if strings.EqualFold(c.Name, but) || a.hasOwnBuild(c.Name) {
			continue
		}
		if file, _ := a.buildOf(c, all); file != "" && !slices.ContainsFunc(files, func(f string) bool { return set.same(f, file) }) {
			keep[c.Name] = file
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for name, file := range keep {
		a.giveBuild(name, file)
	}
}

// decided: this character was given a build, or it was taken away.
func (a *app) decided(char string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.set.BuildOf[strings.ToLower(char)] != ""
}

func (a *app) hasOwnBuild(char string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	own := a.set.BuildOf[strings.ToLower(char)]
	return own != "" && own != noBuild
}

// giveBuild makes a build a character's own, or noBuild. a.mu is held.
func (a *app) giveBuild(char, file string) {
	if a.set.BuildOf = maps.Clone(a.set.BuildOf); a.set.BuildOf == nil {
		a.set.BuildOf = map[string]string{}
	}
	if file != noBuild {
		delete(a.set.BuildOf, "")
	}
	a.set.BuildOf[strings.ToLower(char)] = file
	a.save()
}

// buildShown says for the profile which file the overview shows of each character, "" for none; without a character it is
// that of "".
func (a *app) buildShown() map[string]string {
	all, shown := a.ownChars(), map[string]string{}
	for _, c := range all {
		shown[c.Name], _ = a.buildOf(c, all)
	}
	if len(all) == 0 {
		who, _ := a.whoPlays()
		shown[""], _ = a.buildOf(who, nil)
	}
	return shown
}

// ownerLevel is the level of the one character a build belongs to; 0: of none or of several. Whoever has just this file
// comes first: "Leveling" can be one's and "Endgame" another's.
func (a *app) ownerLevel(file string) int {
	all := a.ownChars()
	if len(all) < 2 {
		return 0
	}
	rows, _ := a.buildRows()
	set := buildsOf(rows)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, just := range []bool{true, false} {
		level, n := 0, 0
		for _, c := range all {
			if own := a.set.BuildOf[strings.ToLower(c.Name)]; own != "" && (own == file || !just && set.same(own, file)) {
				level, n = c.Level, n+1
			}
		}
		if n == 1 {
			return level
		} else if n > 1 {
			return 0
		}
	}
	return 0
}

// handleBuildFor gives a build to a character of the profile, or takes it away; the file stays where it is.
func (a *app) handleBuildFor(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Char string `json:"char"`
		File string `json:"file"` // "": none
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		return map[string]string{"error": "input.invalid"}
	}
	if in.File != "" && a.readBuildOf(in.File) == nil {
		return map[string]string{"error": "build.gone"}
	}
	all := a.ownChars()
	if charIn(all, in.Char) < 0 && (len(all) > 0 || in.Char != "" || in.File != "") { // without a character one can only be taken away
		return map[string]string{"error": "input.invalid"}
	}
	was, _, who, _ := a.buildNow()
	rows, _ := a.buildRows()
	gone := ""
	if in.File != "" {
		a.keepShown(in.Char, in.File)
	} else {
		a.keepShown(in.Char)
		for name, file := range a.buildShown() {
			if strings.EqualFold(name, in.Char) {
				gone = file
			}
		}
	}
	a.mu.Lock()
	if a.giveBuild(in.Char, cmp.Or(in.File, noBuild)); in.File == "" {
		a.giveBuild(noGuess, noBuild)
		if buildsOf(rows).same(a.set.BuildOpen, gone) { // nor is it the one looked at last, while nobody knows who plays
			a.set.BuildOpen = ""
			a.save()
		}
	}
	if (strings.EqualFold(in.Char, who.Name) || len(all) == 0) && !buildsOf(rows).same(was, in.File) { // another build in the overview: it starts at its first thing
		a.menu.Page = [6]int{}
	}
	if len(all) == 1 && in.File != "" { // alone it is the one looked at last (buildOf)
		a.set.BuildOpen = in.File
		a.save()
	}
	a.mu.Unlock()
	a.bump()
	return map[string]bool{"ok": true}
}
