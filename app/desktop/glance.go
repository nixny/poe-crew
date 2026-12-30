package main

// The glance, a card of its own over the game (windows.go menuKey): the build looked at last, piece by piece, and the item checked
// last. So the player sees them over the game, without leaving it.

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/gameplay"
)

func (a *app) handleGlance(w http.ResponseWriter, r *http.Request) any {
	switch r.URL.Query().Get("what") {
	case "head":
		return a.glanceHead()
	case "item":
		st, lang := &a.tools.item, a.itemLang()
		st.mu.Lock()
		defer st.mu.Unlock()
		return map[string]any{"item": st.last.in(lang)}
	case "build":
		level, _ := strconv.Atoi(r.URL.Query().Get("level"))
		act, _ := strconv.Atoi(r.URL.Query().Get("act"))
		return a.glanceBuild(level, act)
	}
	return map[string]string{"error": "input.invalid"}
}

// glanceHead is what stands beside the rows: whose level it is (nixny, 29.12.: "welcher charakter spielt sollte auch
// angezeigt werden"), the level and what the item checked last is worth.
func (a *app) glanceHead() any {
	who, _ := a.whoPlays()
	st, lang := &a.tools.item, a.itemLang()
	st.mu.Lock()
	defer st.mu.Unlock()
	return map[string]any{"char": who.Name, "level": who.Level, "item": st.last.in(lang)}
}

// charLevel is the level of the character that plays; 0: not known.
func (a *app) charLevel() int {
	who, _ := a.whoPlays()
	return who.Level
}

// actSeen notes the act the player is in; towns count, a hideout says nothing. a.mu is held (readLine).
func (a *app) actSeen(e *core.LogEvent) {
	if e.Kind != "area_gen" {
		return
	}
	switch part, n, _ := gameplay.Part(e.AreaID); part {
	case "":
		return
	case "act":
		a.set.LastAct = n
	default:
		a.set.LastAct = actOver
	}
	if act := a.set.LastAct; a.set.ActFrom[act] == 0 { // the first time; a way back changes nothing
		from := -1 // where the app finds them, or an act they had left behind: nobody knows since when
		if c := a.set.LastChar; c != nil && c.Level > 0 && len(a.set.ActFrom) > 0 && act > slices.Max(slices.Collect(maps.Keys(a.set.ActFrom))) {
			from = c.Level
		}
		if a.set.ActFrom = maps.Clone(a.set.ActFrom); a.set.ActFrom == nil {
			a.set.ActFrom = map[int]int{}
		}
		a.set.ActFrom[act] = from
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

// actNow is the act somebody is in: the one the game told, or else the one that fits their level, or else that of the file.
func actNow(parts []actPart, inAct, level int, file string) (now int) {
	switch {
	case inAct > 0: // the furthest the build has up to there
		for i, p := range parts {
			if p.n <= inAct {
				now = i
			}
		}
	case level > 0:
		now = actAt(parts, level)
	default:
		now = max(slices.IndexFunc(parts, func(p actPart) bool { return p.file == file }), 0)
	}
	return now
}

// glanceSteps is what the overview's keys go through, noted when the page last asked for the build: the levels on which
// something about it (or only its skills) changes, and how many acts it has, the one shown and the player's own.
type glanceSteps struct {
	all, skills    []int
	acts, act, own int
	sets           bool // it has two weapon sets

	chars []core.CharSeen // the profile's characters
	who   string          // the one that plays
	level int             // its level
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

// markNew marks what came last with a level, for the skills and for the gear on their own: it stays new until something
// newer comes (nixny, 30.12.). at gives the build of a level, f is the one shown.
func markNew(v map[string]any, f *buildFile, level int, at func(level int) *buildFile) {
	now := heldAt(f, level)
	since := func(kinds string) (from int, came map[string]bool) {
		came, held := map[string]bool{}, now
		for l := level; l > 1 && len(came) == 0; l-- {
			before := heldAt(at(l-1), l-1)
			for k := range held {
				if strings.Contains(kinds, k[:1]) && !before[k] && now[k] {
					from, came[k] = l, true
				}
			}
			held = before
		}
		return from, came
	}
	mark := func(l buildLevels, key string, from int, came map[string]bool) int {
		if came[key] && l.span()[0] <= level { // the same thing can be listed again for later
			return from
		}
		return 0
	}
	skills, gear := v["skills"].([]builtPart), v["gear"].([]builtPiece)
	from, came := since("su")
	for i, s := range f.Skills {
		skills[i].New = mark(s.Levels, "s "+s.ID, from, came)
		for k, u := range s.Supports {
			if s.Levels.span()[0] <= level {
				skills[i].Supports[k].New = mark(u.Levels, "u "+s.ID+" "+u.ID, from, came)
			}
		}
	}
	from, came = since("g")
	for i, s := range f.Slots {
		gear[i].New = mark(s.Levels, s.mark(), from, came)
	}
}

// glanceBuild is the build of the character that plays (player.go buildNow), as the window shows it. A build of the campaign comes with the act the player
// is in, or else the one their level fits. level and act are what they chose in the overview (0: nothing chosen).
func (a *app) glanceBuild(level, act int) any {
	a.mu.Lock()
	inAct, began := a.set.LastAct, a.set.ActFrom[a.set.LastAct]
	a.mu.Unlock()
	file, f, who, chars := a.buildNow()
	a.mu.Lock()
	if m := &a.menu; m.Open && m.Glance && (m.None != (f == nil) || m.Chars != len(chars) || m.Who != who.Name) { // added or taken away meanwhile, or another plays
		if row := m.Row; m.None != (f == nil) {
			m.None = f == nil
			if m.unfold(a.set.MenuFold); row == 0 { // the characters are being gone through
				m.Row = 0
			}
		}
		if m.Who != who.Name { // what was chosen was for the other one (as player.go switchChar)
			m.Level, m.Act, m.Set, m.Page = 0, 0, 0, [6]int{}
			level, act = 0, 0
		}
		m.Chars, m.Who = len(chars), who.Name
		a.changes.Add(1)
	}
	if f == nil {
		a.glanceKeys = glanceSteps{all: []int{1}, chars: chars, who: who.Name, level: who.Level}
	}
	a.mu.Unlock()
	if f == nil {
		rows, _ := a.buildRows()
		broken := len(rows)
		if slices.ContainsFunc(rows, func(r buildRow) bool { return !r.Broken }) { // there are some, but none for this character
			broken = 0
		}
		// other: it is this character that has none. Without a profile there is no character to add one at.
		return map[string]any{"name": "", "who": who.Name, "who_class": who.Class, "broken": broken, "other": len(chars) > 0 && len(rows) > 0 && broken == 0}
	}
	own := who.Level
	parts, steps := a.buildActs(file, f), glanceSteps{chars: chars, who: who.Name, level: own}
	at, one := func(int) *buildFile { return f }, f
	came := at                 // the build of a level, to find what came last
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
		steps.own = actNow(parts, inAct, own, file)
		switch steps.act = steps.own; {
		case act > 0:
			steps.act = min(act, len(parts)) - 1
		case level > 0:
			steps.act = actOf(level)
		}
		one = parts[steps.act].f
		// The game tells the act but not the level it began on: up to the player's own level their act counts all the way down,
		// or all it adds would be new again with every level. Files that name no levels have no level 1 of their own either.
		came = func(l int) *buildFile {
			i := actOf(max(l, 2))
			if inAct > 0 && (level == 0 || level >= own) && l <= own {
				if i = steps.own; l < began && i > 0 { // noted when it began: before that the act before
					i = min(actOf(l), i-1)
				}
			}
			return wornUntil(parts[i].f, parts[:i], l)
		}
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
	if steps.acts > 0 {
		one = inOrder(one, parts[:steps.act])
	} else {
		one = inOrder(one, nil)
	}
	v := a.buildView(one)
	if act == 0 {
		markNew(v, one, shown, came)
	}
	v["who"], v["who_class"], v["own"], v["level"], v["items"] = who.Name, who.Class, own, shown, a.itemLang()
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

// inOrder puts the passive points in the order they are taken: act by act, and in an act as its file lists them. A point
// that was given back meanwhile is taken again only in this act.
func inOrder(f *buildFile, before []actPart) *buildFile {
	at, had, out := map[string][]buildPart{}, map[string]bool{}, *f // at: as this act's file has it, also more than once (for other levels)
	for _, p := range f.Passives {
		at[p.ID] = append(at[p.ID], p)
	}
	kept, held := make([]map[string]bool, len(before)), func(id string) bool { return at[id] != nil }
	for i := len(before) - 1; i >= 0; i-- {
		now, later := map[string]bool{}, held
		for _, p := range before[i].f.Passives {
			if later(p.ID) {
				now[p.ID] = true
			}
		}
		kept[i], held = now, func(id string) bool { return now[id] }
	}
	out.Passives = nil
	take := func(list []buildPart, ok func(id string) bool) {
		for _, p := range list {
			if ok(p.ID) && !had[p.ID] {
				had[p.ID] = true
				out.Passives = append(out.Passives, at[p.ID]...)
			}
		}
	}
	for i, p := range before {
		take(walked(p.f.Passives), func(id string) bool { return kept[i][id] })
	}
	take(walked(f.Passives), func(string) bool { return true })
	return &out
}

// classStarts are the nodes a class begins at. No file lists them.
var classStarts = []string{"templar598", "six704", "marauder594", "duelist597", "ranger596", "witch595"}

// walked is a list of points as somebody can take them, each next to one they have. The files of the planners are written
// that way and stay as they are. One in no such order (sorted by name, say) is walked: from the middle of the tree, where every class
// begins, one branch to its end and then the next.
func walked(list []buildPart) []buildPart {
	art := buildArt()
	near := map[int][]int{}
	for _, e := range art.edges {
		near[e.A], near[e.B] = append(near[e.A], e.B), append(near[e.B], e.A)
	}
	place := map[int]int{} // node: where it is in the list
	for i, p := range list {
		if n, ok := art.index[p.ID]; ok {
			if _, twice := place[n]; !twice {
				place[n] = i
			}
		}
	}
	// The parts that hang together: usually the tree and the ascendancy.
	part, parts := map[int]int{}, 0
	for i, p := range list {
		n, ok := art.index[p.ID]
		if _, seen := part[n]; !ok || seen || place[n] != i {
			continue
		}
		parts++
		part[n] = parts
		for todo := []int{n}; len(todo) > 0; {
			n, todo = todo[0], todo[1:]
			for _, m := range near[n] {
				if _, in := place[m]; in && part[m] == 0 {
					part[m] = parts
					todo = append(todo, m)
				}
			}
		}
	}
	start := func(m int) bool { return art.nodes[m].Kind == "a" || slices.Contains(classStarts, art.nodes[m].ID) }
	loose, begins := 0, map[int]bool{} // begins: the parts that reach a start; any other has one loose point, its first
	for n, i := range place {
		if slices.ContainsFunc(near[n], start) {
			begins[part[n]] = true
		}
		if !slices.ContainsFunc(near[n], func(m int) bool { // next to one they have, or to where they start
			k, in := place[m]
			return in && k < i || start(m)
		}) {
			loose++
		}
	}
	if loose <= parts-len(begins) {
		return list
	}
	first := make([]int, parts+1) // the node each part begins with: next to the ascendancy's start, else nearest to the middle
	far := func(n int) float64 {
		if slices.ContainsFunc(near[n], func(m int) bool { return art.nodes[m].Kind == "a" }) {
			return -1
		}
		return math.Hypot(art.nodes[n].X, art.nodes[n].Y)
	}
	for i := range first {
		first[i] = -1
	}
	for _, p := range list {
		if n, ok := art.index[p.ID]; ok {
			if was := first[part[n]]; was < 0 || far(n) < far(was) {
				first[part[n]] = n
			}
		}
	}
	out, done := []buildPart{}, map[int]bool{}
	var walk func(n int)
	walk = func(n int) {
		done[n] = true
		out = append(out, list[place[n]])
		next := slices.Clone(near[n])
		slices.SortFunc(next, func(x, y int) int { return place[x] - place[y] })
		for _, m := range next {
			if _, in := place[m]; in && !done[m] {
				walk(m)
			}
		}
	}
	for _, p := range list {
		if n, ok := art.index[p.ID]; !ok {
			out = append(out, p) // not in the tree of today
		} else if !done[n] {
			walk(first[part[n]])
		}
	}
	return out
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
	own := a.glanceKeys.level
	from := a.menu.Level
	if from == 0 {
		from = own
	}
	a.menu.Act = 0
	if a.menu.Level = min(max(to(from), 1), 100); a.menu.Level == own {
		a.menu.Level = 0
	}
}

// menuKeyDown tells whether a key of the open menu is still held (tray_windows.go, macapp_darwin.go). Both systems report
// such a key only when it goes down.
var menuKeyDown = func(key string) bool { return false }

// Held, ← → run through the levels, faster after the first few. Not faster than the card can follow: else it stops
// levels past the one that was meant.
var holdWait, holdStep, holdFast = 400 * time.Millisecond, 120 * time.Millisecond, 50 * time.Millisecond

func (a *app) holdLevel(key string, step, press int) {
	time.Sleep(holdWait)
	for every := holdStep; menuKeyDown(key); every = max(every*9/10, holdFast) {
		a.mu.Lock()
		if a.menuPress != press || !a.menu.Open || a.menu.away || !a.menu.Glance || a.menu.rows()[a.menu.Row] != "level" { // another key, or closed
			a.mu.Unlock()
			return
		}
		was := a.menu.Level
		a.glanceLevel(func(from int) int { return from + step })
		still := a.menu.Level == was
		a.mu.Unlock()
		if still { // the first or the last one
			return
		}
		a.changes.Add(1)
		time.Sleep(every)
	}
}

// glanceStep goes to the next level on which something changes, and after the last one back to the player's own: so
// Enter shows what comes next for them. a.mu is held.
func (a *app) glanceStep(steps []int) {
	if len(steps) < 2 {
		return
	}
	own := a.glanceKeys.level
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

// hasBuild tells whether there is a build at all.
func (a *app) hasBuild() bool {
	rows, _ := a.buildRows()
	return slices.ContainsFunc(rows, func(r buildRow) bool { return !r.Broken })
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
