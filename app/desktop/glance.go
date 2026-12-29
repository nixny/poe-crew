package main

// The glance, a card of its own over the game (windows.go menuKey): the build looked at last, piece by piece, and the item checked
// last. So the player sees them over the game, without leaving it.

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"poecrew/app/core"
	"poecrew/gameplay"
)

func (a *app) handleGlance(w http.ResponseWriter, r *http.Request) any {
	switch r.URL.Query().Get("what") {
	case "head":
		return a.glanceHead()
	case "item":
		st := &a.tools.item
		st.mu.Lock()
		defer st.mu.Unlock()
		return map[string]any{"item": st.last}
	case "build":
		level, _ := strconv.Atoi(r.URL.Query().Get("level"))
		act, _ := strconv.Atoi(r.URL.Query().Get("act"))
		return a.glanceBuild(level, act)
	}
	return map[string]string{"error": "input.invalid"}
}

// glanceHead is what stands beside the rows: the player's level and what the item checked last is worth.
func (a *app) glanceHead() any {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return map[string]any{"level": a.charLevel(), "item": st.last}
}

// charLevel is the level of the character played last; 0: not known.
func (a *app) charLevel() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.set.LastChar; c != nil {
		return c.Level
	}
	return 0
}

// actSeen notes the act the player is in; towns count, a hideout says nothing. a.mu is held (readLine).
func (a *app) actSeen(e *core.LogEvent) {
	if e.Kind != "area_gen" {
		return
	}
	switch part, n, _ := gameplay.Part(e.AreaID); part {
	case "":
	case "act":
		a.set.LastAct = n
	default:
		a.set.LastAct = actOver
	}
}

const actOver = 100 // the campaign is behind the player: the build's last act counts

// actPart is one of the files a build of the campaign has, one per act ("Act 3 - Titan Swords").
type actPart struct {
	n    int
	file string
	f    *buildFile
}

var actName = regexp.MustCompile(`(?i)^(act|akt) (\d+)$`)

// buildActs are the parts of the build that the file belongs to, by act; none if it has no acts. They have one name after
// the first " - " and one ascendancy; the first acts often name none (as the window groups them, tools.js buildGroups).
// Of two files for one act the chosen one counts, else the one added last.
func (a *app) buildActs(file string, f *buildFile) []actPart {
	cut := func(name string) (n int, rest string) {
		part, rest, _ := strings.Cut(name, " - ")
		if m := actName.FindStringSubmatch(strings.TrimSpace(part)); m != nil && rest != "" {
			n, _ = strconv.Atoi(m[2])
		}
		return n, rest
	}
	n, name := cut(f.Name)
	if n == 0 {
		return nil
	}
	parts, asc := []actPart{}, map[string]bool{}
	rows, _ := a.buildRows()
	for _, r := range rows {
		if r.Broken {
			continue
		}
		if k, rest := cut(r.Name); k > 0 && rest == name {
			if o := a.readBuildOf(r.File); o != nil {
				parts = append(parts, actPart{k, r.File, o})
				if o.Ascendancy != "" {
					asc[o.Ascendancy] = true
				}
			}
		}
	}
	own := f.Ascendancy
	if own == "" && len(asc) > 1 { // which of two classes this act belongs to, nobody can tell
		return []actPart{{n, file, f}}
	}
	parts = slices.DeleteFunc(parts, func(p actPart) bool {
		return p.f.Ascendancy != own && own != "" && (p.f.Ascendancy != "" || len(asc) > 1)
	})
	copyOf := func(p actPart) int {
		if p.file == file {
			return 1 << 30
		}
		m := buildCopy.FindStringSubmatch(p.file)
		if m == nil {
			return 1
		}
		k, _ := strconv.Atoi(m[1])
		return k
	}
	slices.SortStableFunc(parts, func(x, y actPart) int {
		if x.n != y.n {
			return x.n - y.n
		}
		return copyOf(y) - copyOf(x)
	})
	return slices.CompactFunc(parts, func(x, y actPart) bool { return x.n == y.n })
}

var buildCopy = regexp.MustCompile(`(?i) \((\d+)\)\.build$`) // putBuild numbers them

// actAt is the act to look at on a level: the first whose things can all be used by then. The files hold no other hint.
func actAt(parts []actPart, level int) int {
	for i, p := range parts {
		last := 1
		for _, s := range p.f.Slots {
			last = max(last, s.Levels.span()[0])
		}
		for _, s := range p.f.Skills {
			last = max(last, s.Levels.span()[0])
		}
		if level <= last {
			return i
		}
	}
	return len(parts) - 1
}

// glanceSteps is what the overview's keys go through, noted when the page last asked for the build: the levels on which
// something about it (or only its skills) changes, and how many acts it has, the one shown and the player's own.
type glanceSteps struct {
	all, skills    []int
	acts, act, own int
	sets           bool // it has two weapon sets
}

// heldAt is what of a build holds on a level: skills "s", their supports "u", gear "g", passive points "p". Past the last
// level it names, its last state holds, as the page shows it (glance.js glanceNow).
func heldAt(f *buildFile, level int) map[string]bool {
	out := map[string]bool{}
	on := func(l buildLevels, level int) bool { s := l.span(); return s[0] <= level && level <= s[1] }
	end := 0
	for _, s := range f.Skills {
		end = max(end, s.Levels.span()[1])
	}
	for _, s := range f.Skills {
		if at := min(level, end); on(s.Levels, at) {
			out["s "+s.ID] = true
			for _, u := range s.Supports {
				if on(u.Levels, min(level, s.Levels.span()[1])) {
					out["u "+s.ID+" "+u.ID] = true
				}
			}
		}
	}
	end = 0
	for _, s := range f.Slots {
		end = max(end, s.Levels.span()[1])
	}
	for _, s := range f.Slots {
		if on(s.Levels, min(level, end)) {
			out[s.mark()] = true
		}
	}
	end = 0
	for _, s := range f.Passives {
		end = max(end, s.Levels.span()[1])
	}
	for _, s := range f.Passives {
		if on(s.Levels, min(level, end)) {
			out["p "+s.ID] = true
		}
	}
	return out
}

func (s buildSlot) mark() string { return fmt.Sprintf("g %s %d %s %s", s.Slot, s.X, s.Unique, s.Text) }

// levelSteps are the levels on which something changes, and those on which the skills do.
func levelSteps(at func(level int) *buildFile) (all, skills []int) {
	var was map[string]bool
	for level := 1; level <= 100; level++ {
		now := heldAt(at(level), level)
		any, skill := level == 1, level == 1
		for _, m := range [][2]map[string]bool{{was, now}, {now, was}} {
			for k := range m[0] {
				if !m[1][k] {
					any = true
					skill = skill || k[0] == 's' || k[0] == 'u'
				}
			}
		}
		if any {
			all = append(all, level)
		}
		if skill {
			skills = append(skills, level)
		}
		was = now
	}
	return all, skills
}

// markNew marks what the chosen level brings, by what held one level before.
func markNew(v map[string]any, f *buildFile, level int, before map[string]bool) {
	now := heldAt(f, level)
	is := func(k string) bool { return now[k] && !before[k] }
	skills, gear := v["skills"].([]builtPart), v["gear"].([]builtPiece)
	for i, s := range f.Skills {
		skills[i].New = is("s " + s.ID)
		for k, u := range s.Supports {
			skills[i].Supports[k].New = is("u " + s.ID + " " + u.ID)
		}
	}
	for i, s := range f.Slots {
		gear[i].New = is(s.mark())
	}
}

// glanceBuild is the build looked at last, as the window shows it. A build of the campaign comes with the act the player
// is in, or else the one their level fits. level and act are what they chose in the overview (0: nothing chosen).
func (a *app) glanceBuild(level, act int) any {
	a.mu.Lock()
	file, inAct := a.set.BuildOpen, a.set.LastAct
	a.mu.Unlock()
	f := a.readBuildOf(file)
	if f == nil { // none looked at yet, or it is gone: the first of the list, like the window
		rows, _ := a.buildRows()
		if i := slices.IndexFunc(rows, func(r buildRow) bool { return !r.Broken }); i >= 0 {
			file = rows[i].File
			f = a.readBuildOf(file)
		}
	}
	if f == nil {
		a.mu.Lock()
		a.glanceKeys = glanceSteps{all: []int{1}}
		a.mu.Unlock()
		return map[string]any{"name": ""}
	}
	own := a.charLevel()
	parts, steps := a.buildActs(file, f), glanceSteps{}
	at, one := func(int) *buildFile { return f }, f
	actOf := func(l int) int { // the act for a level: whoever is further than it says does not fall back on a higher one
		i := actAt(parts, l)
		switch {
		case own == 0:
		case l == own:
			i = steps.own
		case l > own:
			i = max(i, steps.own)
		default:
			i = min(i, steps.own)
		}
		return i
	}
	if steps.acts = len(parts); steps.acts > 0 {
		at = func(l int) *buildFile { i := actOf(l); return wornUntil(parts[i].f, parts[:i], l) }
		switch {
		case inAct > 0: // the furthest the build has up to there
			for i, p := range parts {
				if p.n <= inAct {
					steps.own = i
				}
			}
		case own > 0:
			steps.own = actAt(parts, own)
		default:
			steps.own = max(slices.IndexFunc(parts, func(p actPart) bool { return p.file == file }), 0)
		}
		switch steps.act = steps.own; {
		case act > 0:
			steps.act = min(act, len(parts)) - 1
		case level > 0:
			steps.act = actOf(level)
		}
		one = parts[steps.act].f
	}
	steps.all, steps.skills = levelSteps(at)
	holds := func(n string) bool {
		return slices.ContainsFunc(one.Slots, func(s buildSlot) bool { return s.Slot == "Weapon"+n || s.Slot == "Offhand"+n })
	}
	steps.sets = holds("1") && holds("2")
	a.mu.Lock()
	a.glanceKeys = steps
	a.mu.Unlock()
	shown := own
	if level > 0 {
		shown = min(level, 100)
	}
	if steps.acts > 0 && shown > 0 {
		one = wornUntil(one, parts[:steps.act], shown)
	}
	v := a.buildView(one)
	if level > 1 && level != own && act == 0 {
		markNew(v, one, shown, heldAt(at(shown-1), shown-1))
	}
	v["own"], v["level"] = own, shown
	v["acts"], v["act_own"] = steps.acts, steps.act == steps.own
	v["steps"], v["skill_steps"] = len(steps.all) > 1, len(steps.skills) > 1
	if steps.acts > 0 {
		v["act"] = parts[steps.act].n
		if steps.act > 0 { // what this act adds to the one before
			had, fresh := map[string]bool{}, []string{}
			for _, p := range parts[steps.act-1].f.Passives {
				had[p.ID] = true
			}
			for _, p := range one.Passives {
				if !had[p.ID] {
					fresh = append(fresh, p.ID)
				}
			}
			v["fresh"] = fresh
		}
		if v["asc"] == "" { // an early act that names no ascendancy: the tree is the same one as later
			for _, p := range parts {
				if p.f.Ascendancy != "" {
					v["asc"] = p.f.Ascendancy
				}
			}
		}
	}
	return v
}

// wornUntil adds what is still worn from the acts before where this act has a piece only for a later level: act 4 with a
// weapon from level 45 on says nothing of level 41, there it is still the one of act 3.
func wornUntil(f *buildFile, before []actPart, level int) *buildFile {
	out := *f
	out.Slots = slices.Clone(f.Slots)
	holds := func(s buildSlot) bool { l := s.Levels.span(); return l[0] <= level && level <= l[1] }
	next := map[string]int{} // slots without a piece now: the level of the next one
	for _, s := range f.Slots {
		k := fmt.Sprint(s.Slot, " ", s.X)
		if n, ok := next[k]; holds(s) {
			next[k] = 0
		} else if from := s.Levels.span()[0]; from > level && (!ok || n > from) {
			next[k] = from
		}
	}
	for _, p := range slices.Backward(before) {
		for _, s := range p.f.Slots {
			if k := fmt.Sprint(s.Slot, " ", s.X); next[k] > 0 && holds(s) {
				s.Levels = buildLevels{s.Levels.span()[0], next[k] - 1}
				out.Slots, next[k] = append(out.Slots, s), 0
			}
		}
	}
	return &out
}

// glanceLevel changes the level the overview is looked at with; the player's own is 0, so it stays theirs when it grows.
// Another level brings the act that fits it. a.mu is held.
func (a *app) glanceLevel(to func(from int) int) {
	own := 0
	if c := a.set.LastChar; c != nil {
		own = c.Level
	}
	from := a.menu.Level
	if from == 0 {
		from = own
	}
	a.menu.Act = 0
	if a.menu.Level = min(max(to(from), 1), 100); a.menu.Level == own {
		a.menu.Level = 0
	}
}

// glanceStep goes to the next level on which something changes, and after the last one back to the player's own: so
// Enter shows what comes next for them. a.mu is held.
func (a *app) glanceStep(steps []int) {
	if len(steps) < 2 {
		return
	}
	own := 0
	if c := a.set.LastChar; c != nil {
		own = c.Level
	}
	a.glanceLevel(func(from int) int {
		next := 0
		if i := slices.IndexFunc(steps, func(l int) bool { return l > from }); i >= 0 {
			next = steps[i]
		}
		switch {
		case from < own && (next == 0 || next > own), next == 0 && from != own && own > 0:
			return own
		case next == 0:
			return steps[0]
		}
		return next
	})
}

func (a *app) readBuildOf(file string) *buildFile {
	path, ok := a.buildPath(file)
	if !ok {
		return nil
	}
	b, err := readBuildFile(path)
	if err != nil {
		return nil
	}
	f, err := parseBuild(b)
	if err != nil {
		return nil
	}
	return f
}
