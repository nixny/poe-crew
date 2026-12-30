package main

// Builds for the game's own Build Planner: files "*.build" in a folder the game watches
// (https://www.pathofexile.com/developer/docs/game#buildplanner, version 1, experimental). The app lists them, shows what
// is in one, puts new ones there and turns one into a code that can be sent in any chat. It changes and deletes no
// file that is there; the game reads the folder by itself.

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/zlib"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	buildExt      = ".build"
	buildCode     = "CREWBUILD1:" // then the file, deflated and in base64
	buildMax      = 1 << 20       // a build file has a few KB
	buildFilesMax = 300
	buildZipMax   = 40 // the builds taken out of one package
)

// ── The format ──

type buildFile struct {
	Name        string      `json:"name"`
	Author      string      `json:"author"`
	Link        string      `json:"link"`
	Description string      `json:"description"`
	Ascendancy  string      `json:"ascendancy"`
	Passives    []buildPart `json:"passives"`
	Skills      []buildPart `json:"skills"`
	Slots       []buildSlot `json:"inventory_slots"`
}

// buildPart is a passive, a skill or a support gem: only its id, or an object.
type buildPart struct {
	ID       string
	Levels   buildLevels
	Text     string
	Set      int // a passive of only one weapon set: 1 or 2
	Supports []buildPart
}

func (p *buildPart) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &p.ID)
	}
	var o struct {
		ID       string      `json:"id"`
		Levels   buildLevels `json:"level_interval"`
		Text     string      `json:"additional_text"`
		Set      int         `json:"weapon_set"`
		Supports []buildPart `json:"support_skills"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	*p = buildPart(o)
	return nil
}

type buildSlot struct {
	Slot   string      `json:"inventory_id"`
	Levels buildLevels `json:"level_interval"`
	Unique string      `json:"unique_name"`
	Text   string      `json:"additional_text"`
	X      int         `json:"slot_x"` // which one of several: flasks, charms
}

// buildLevels is a level or a range of levels.
type buildLevels []int

func (l *buildLevels) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, (*[]int)(l))
	}
	var n *int
	if err := json.Unmarshal(b, &n); err != nil || n == nil {
		return err
	}
	*l = buildLevels{*n}
	return nil
}

// span is the first and the last level it holds for.
func (l buildLevels) span() [2]int {
	lvl := func(n int) int { return max(1, min(n, 100)) }
	switch len(l) {
	case 0:
		return [2]int{1, 100}
	case 1:
		return [2]int{lvl(l[0]), 100} // "from this level on"
	}
	return [2]int{lvl(l[0]), lvl(l[1])}
}

func (l buildLevels) String() string {
	switch {
	case len(l) == 0, len(l) > 1 && l[0] <= 1 && l[1] >= 100:
		return ""
	case len(l) == 1 || l[0] == l[1]:
		return strconv.Itoa(l[0])
	case l[1] >= 100:
		return strconv.Itoa(l[0]) + "+"
	}
	return strconv.Itoa(l[0]) + "–" + strconv.Itoa(l[1])
}

// buildDepth is how deep a build's JSON goes at most (a support gem's levels are the seventh level). A few hundred
// characters of a code can hold thousands of levels, which blow up when they are read and written again.
const buildDepth = 16

func tooDeep(b []byte) bool {
	depth, text := 0, false
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case text && c == '\\':
			i++
		case c == '"':
			text = !text
		case text:
		case c == '{' || c == '[':
			if depth++; depth > buildDepth {
				return true
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return false
}

var errBuild = errors.New("build.invalid")

func parseBuild(b []byte) (*buildFile, error) {
	f := &buildFile{}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if len(b) > buildMax || !utf8.Valid(b) || tooDeep(b) || json.Unmarshal(b, f) != nil || strings.TrimSpace(f.Name) == "" {
		return nil, errBuild
	}
	// A real one has some 15 slots, 10 skills and 120 passives; a made-up one with thousands would only hang the window.
	many := len(f.Slots) > 500 || len(f.Skills) > 300 || len(f.Passives) > 2000
	for _, s := range f.Skills {
		many = many || len(s.Supports) > 50
	}
	if many {
		return nil, errBuild
	}
	// Names come from strangers and stand in lists and on cards: one line, and no longer than one.
	if f.Name, f.Author = oneLine(f.Name), oneLine(f.Author); f.Name == "" {
		return nil, errBuild
	}
	return f, nil
}

func oneLine(s string) string {
	r := []rune(strings.Join(strings.FieldsFunc(s, func(c rune) bool { return unicode.IsControl(c) || c == '\u2028' || c == '\u2029' }), " "))
	return strings.TrimSpace(string(r[:min(len(r), 200)]))
}

// buildMarkup is the game's formatting: <red>{text}, <rgb(1, 2, 3)>{text}, one in the other.
var buildMarkup = regexp.MustCompile(`<(?:[a-z]+|rgb\([0-9 ,]+\))>\{([^{}]*)\}`)

func plainText(s string) string {
	if len(s) > 20000 { // a made-up one: it would hold up the card over the game
		s = strings.ToValidUTF8(s[:20000], "")
	}
	for range 8 {
		n := buildMarkup.ReplaceAllString(s, "$1")
		if n == s {
			break
		}
		s = n
	}
	return strings.TrimSpace(s)
}

// ── The code ──

func encodeBuild(b []byte) (string, error) {
	var small, out bytes.Buffer
	if err := json.Compact(&small, bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))); err != nil {
		return "", err
	}
	w, _ := flate.NewWriter(&out, flate.DefaultCompression) // the best one takes seconds for a file made to be slow
	w.Write(small.Bytes())
	if err := w.Close(); err != nil {
		return "", err
	}
	return buildCode + base64.RawURLEncoding.EncodeToString(out.Bytes()), nil
}

// readBuild takes a code or a build file's text and returns the file.
func readBuild(text string) ([]byte, *buildFile, error) {
	text = strings.TrimSpace(text)
	b := []byte(text)
	if code, ok := strings.CutPrefix(text, buildCode); ok {
		// A chat may break a long code into lines.
		packed, err := base64.RawURLEncoding.DecodeString(strings.Join(strings.Fields(code), ""))
		if err != nil {
			return nil, nil, errBuild
		}
		plain, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(packed)), buildMax+1))
		if err != nil || len(plain) > buildMax {
			return nil, nil, errBuild
		}
		var out bytes.Buffer
		if tooDeep(plain) || json.Indent(&out, plain, "", "\t") != nil {
			return nil, nil, errBuild
		}
		b = out.Bytes()
	}
	f, err := parseBuild(b)
	return b, f, err
}

// notBuild says what somebody took for a build. The two that come most often have an answer of their own: the address
// of a page, and what Path of Building copies (its own code, or its file), which holds no build of the game's kind.
func notBuild(text string) error {
	text = strings.TrimSpace(text)
	if isPoB(text) {
		return errors.New("build.pob")
	}
	if buildLink.MatchString(text) {
		return errors.New("build.link")
	}
	return errBuild
}

var buildLink = regexp.MustCompile(`(?i)^(?:https?://\S+|(?:www\.)?(?:pobb\.in|pob\.codes|poe\.ninja|maxroll\.gg|mobalytics\.gg|pathofexile2?\.com)/\S*)$`)

// isPoB: the text of a Path of Building file, or that text packed (zlib, base64 for addresses).
func isPoB(text string) bool {
	const tag = "<PathOfBuilding" // "2" for this game
	if strings.HasPrefix(text, "<") {
		return strings.Contains(text[:min(len(text), 1000)], tag)
	}
	code := strings.NewReplacer("+", "-", "/", "_", "=", "").Replace(strings.Join(strings.Fields(text), ""))
	packed, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil {
		return false
	}
	z, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		return false
	}
	head, _ := io.ReadAll(io.LimitReader(z, 1000))
	return bytes.Contains(head, []byte(tag))
}

// ── The folder ──

// gameDocs is the game's folder in the player's documents (a variable for the tests).
var gameDocs = func() string {
	docs := documentsDir()
	if docs == "" {
		return ""
	}
	return filepath.Join(docs, "My Games", "Path of Exile 2")
}

// buildDir is where the builds are, and whether the game reads them there: the folder the player chose, the game's own,
// or, on a computer without the game, one beside the app's settings.
func (a *app) buildDir() (dir string, game bool) {
	a.mu.Lock()
	dir = a.set.BuildDir
	a.mu.Unlock()
	if dir != "" {
		return dir, filepath.Base(dir) == "BuildPlanner"
	}
	if g := gameDocs(); g != "" {
		if st, err := os.Stat(g); err == nil && st.IsDir() {
			return filepath.Join(g, "BuildPlanner"), true
		}
	}
	return filepath.Join(filepath.Dir(a.settingsPath), "builds"), false
}

type buildRow struct {
	File       string `json:"file"`
	Name       string `json:"name"`
	Author     string `json:"author,omitempty"`
	Ascendancy string `json:"ascendancy,omitempty"`
	Passives   int    `json:"passives"`
	Skills     int    `json:"skills"`
	Slots      int    `json:"slots"`
	Link       string `json:"link,omitempty"` // where it is from
	Broken     bool   `json:"broken,omitempty"`
	// Classes are those it is for, as the log writes them: the assistant proposes the character of one of them.
	Classes []string `json:"classes,omitempty"`
	asc     string   // the ascendancy as the file writes it
	Stamp   string   `json:"stamp,omitempty"` // of what the file holds: the page sees that the open one was written anew
}

// linked: the file names the page it is from, and the profile would take that address.
func (f *buildFile) linked() bool {
	return strings.HasPrefix(f.Link, "https://") && len(f.Link) <= 300 && !strings.ContainsAny(f.Link, " <>\"")
}

func rowOf(file string, f *buildFile, lang string) buildRow {
	r := buildRow{File: file, Name: f.Name, Author: f.Author, Passives: len(f.Passives), Skills: len(f.Skills), Slots: len(f.Slots), Ascendancy: f.Ascendancy, asc: f.Ascendancy, Classes: buildClasses(f.Ascendancy)}
	if n := gameNames().id[f.Ascendancy]; n != nil {
		r.Ascendancy = n.in(lang)
	}
	if f.linked() {
		r.Link = f.Link
	}
	return r
}

func readBuildFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errBuild
	}
	return io.ReadAll(io.LimitReader(f, buildMax+1))
}

// buildEntries are the build files of the folder by name. Of too many the newest: one just added is always there.
func buildEntries(dir string) (out []os.DirEntry, more bool) {
	entries, _ := os.ReadDir(dir) // no folder yet: no builds
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), buildExt) {
			out = append(out, e)
		}
	}
	if len(out) <= buildFilesMax {
		return out, false
	}
	at := map[string]time.Time{}
	for _, e := range out {
		if st, err := e.Info(); err == nil {
			at[e.Name()] = st.ModTime()
		}
	}
	slices.SortStableFunc(out, func(x, y os.DirEntry) int { return at[y.Name()].Compare(at[x.Name()]) })
	out = out[:buildFilesMax]
	slices.SortFunc(out, func(x, y os.DirEntry) int { return strings.Compare(x.Name(), y.Name()) })
	return out, true
}

// buildRows is the list of the folder, and whether there are more than it holds.
func (a *app) buildRows() (rows []buildRow, more bool) {
	dir, _ := a.buildDir()
	lang := a.itemLang()
	rows = []buildRow{}
	entries, more := buildEntries(dir)
	for _, e := range entries {
		row := buildRow{File: e.Name(), Name: strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), Broken: true}
		if b, err := readBuildFile(filepath.Join(dir, e.Name())); err == nil {
			if f, err := parseBuild(b); err == nil {
				row = rowOf(e.Name(), f, lang)
				sum := sha256.Sum256(b)
				row.Stamp = hex.EncodeToString(sum[:6])
			}
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(x, y buildRow) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return rows, more
}

func (a *app) handleBuilds(w http.ResponseWriter, r *http.Request) any {
	dir, game := a.buildDir()
	rows, more := a.buildRows()
	a.mu.Lock()
	own, open := a.set.BuildDir != "", a.set.BuildOpen
	look := map[string]any{"char": a.buildLook, "n": a.buildLooks}
	a.mu.Unlock()
	who, all := a.whoPlays()
	main, chars := "", []map[string]any{} // chars: the tabs of the window, in the profile's order
	for _, c := range all {
		chars = append(chars, map[string]any{"name": c.Name, "class": c.Class, "level": c.Level})
	}
	if len(all) > 0 {
		main = all[0].Name
	}
	return map[string]any{"dir": dir, "game": game, "own_dir": own, "builds": rows, "more": more, "open": open, "shown": a.buildShown(), "who": who.Name, "main": main, "chars": chars, "look": look}
}

// buildPath is a file of the list, by its name alone.
func (a *app) buildPath(file string) (string, bool) {
	if file == "" || file != filepath.Base(file) || strings.ContainsAny(file, `/\:`) || !strings.EqualFold(filepath.Ext(file), buildExt) {
		return "", false
	}
	dir, _ := a.buildDir()
	return filepath.Join(dir, file), true
}

// buildTitle is a file's name without its part ("Act 3 - ").
func buildTitle(file string) string {
	if _, rest, ok := strings.Cut(file, " - "); ok {
		return rest
	}
	return file
}

// actFile is the act of that build a character is in; a build without acts stays as it is.
func (a *app) actFile(file, char string) string {
	f := a.readBuildOf(file)
	if f == nil {
		return file
	}
	parts := a.buildActs(file, f)
	if len(parts) == 0 {
		return file
	}
	who, all := a.whoPlays()
	inAct := 0
	if i := charIn(all, char); i < 0 || strings.EqualFold(char, who.Name) { // the game tells only of the one that plays
		a.mu.Lock()
		inAct = a.set.LastAct
		a.mu.Unlock()
	} else {
		who = all[i]
	}
	return parts[actNow(parts, inAct, who.Level, file)].file
}

func (a *app) handleBuild(w http.ResponseWriter, r *http.Request) any {
	path, ok := a.buildPath(r.URL.Query().Get("file"))
	if !ok {
		return map[string]string{"error": "input.invalid"}
	}
	if r.URL.Query().Get("now") != "" { // the window opens at the act this character is in, as the overview does
		path, _ = a.buildPath(a.actFile(filepath.Base(path), r.URL.Query().Get("char")))
	}
	b, err := readBuildFile(path)
	if err != nil {
		return map[string]string{"error": "build.gone"}
	}
	f, err := parseBuild(b)
	if err != nil {
		return map[string]string{"error": "build.invalid"}
	}
	code, err := encodeBuild(b)
	if err != nil {
		return map[string]string{"error": "build.invalid"}
	}
	all, peek, fits := a.ownChars(), r.URL.Query().Get("peek") != "", false
	if len(all) == 1 && !peek { // one of another class is for a character still to come
		rows, _ := a.buildRows()
		fits = classFits(all[0].Class, buildsOf(rows)[filepath.Base(path)].asc, false)
	}
	a.mu.Lock()
	if last := filepath.Base(path); fits && a.set.BuildOf[strings.ToLower(all[0].Name)] != last { // the only character has it, also when a second one comes
		a.giveBuild(all[0].Name, last)
	}
	if last := filepath.Base(path); a.set.BuildOpen != last && !peek { // the overlay's menu shows this one (glance.go)
		if buildTitle(last) != buildTitle(a.set.BuildOpen) { // another build, not only another act: the overview starts at its first thing
			a.menu.Page = [6]int{}
		}
		a.set.BuildOpen = last
		a.save()
	}
	if !peek && !fits && a.set.BuildOf != nil { // chosen for nobody yet: suggested again, also where one was taken away (noBuild)
		a.set.BuildOf = maps.Clone(a.set.BuildOf)
		if delete(a.set.BuildOf, noGuess); len(all) == 0 {
			delete(a.set.BuildOf, "")
			if last := a.set.LastChar; last != nil && a.set.BuildOf[strings.ToLower(last.Name)] == noBuild {
				delete(a.set.BuildOf, strings.ToLower(last.Name))
			}
		}
		a.save()
	}
	a.mu.Unlock()
	out := a.buildView(f)
	out["file"], out["code"] = filepath.Base(path), code
	if i := charIn(all, r.URL.Query().Get("char")); i >= 0 { // shown at this character: at their level
		out["level"] = all[i].Level
	} else if l := a.ownerLevel(filepath.Base(path)); l > 0 {
		out["level"] = l
	}
	return out
}

// builtPart is a skill, a support or (in builtPiece) an item, ready to be drawn.
type builtPart struct {
	Name     string      `json:"name"`
	Levels   string      `json:"levels,omitempty"`
	Span     [2]int      `json:"span"` // the first and the last level it holds for
	Text     string      `json:"text,omitempty"`
	Pic      string      `json:"pic,omitempty"` // for /api/art
	Color    string      `json:"color,omitempty"`
	Supports []builtPart `json:"supports,omitempty"`
	New      int         `json:"new,omitempty"` // the level that brought it, while nothing newer has come (glance.go markNew)
}

type builtPiece struct {
	builtPart
	Slot   string `json:"slot"`
	X      int    `json:"x"`
	W      int    `json:"w,omitempty"`
	H      int    `json:"h,omitempty"`
	Unique bool   `json:"unique,omitempty"`
}

type takenPoint struct {
	ID   string `json:"id"`
	Span [2]int `json:"span"`
	Set  int    `json:"set,omitempty"`
	Text string `json:"text,omitempty"`
}

// buildView is a build for the window, with the names in the game's language and without the game's formatting.
func (a *app) buildView(f *buildFile) map[string]any {
	lang, art := a.itemLang(), buildArt()
	gem := func(s buildPart) builtPart {
		p := builtPart{Name: s.ID[strings.LastIndex(s.ID, "/")+1:], Levels: s.Levels.String(), Span: s.Levels.span(), Text: plainText(s.Text)}
		if n := gameNames().id[s.ID]; n != nil {
			p.Name = n.in(lang)
		}
		g := art.gem[s.ID]
		p.Pic, p.Color = g.Pic, g.Color
		return p
	}
	skills, gear, points := []builtPart{}, []builtPiece{}, []takenPoint{}
	for _, s := range f.Skills {
		p := gem(s)
		for _, u := range s.Supports {
			p.Supports = append(p.Supports, gem(u))
		}
		skills = append(skills, p)
	}
	for _, s := range f.Slots {
		p := builtPiece{builtPart: builtPart{Levels: s.Levels.String(), Span: s.Levels.span(), Text: plainText(s.Text)}, Slot: s.Slot, X: s.X, Unique: s.Unique != ""}
		first, rest, _ := strings.Cut(p.Text, "\n")
		look := first
		if p.Unique {
			look = s.Unique
			p.Name = s.Unique
		}
		x := art.find(look)
		if x != nil {
			p.Pic, p.W, p.H = x.Pic, x.W, x.H
			if name := strings.TrimSpace(look); strings.EqualFold(name, x.En) || strings.EqualFold(name, x.De) {
				p.Name = x.En
				if lang == "de" {
					p.Name = x.De
				}
			}
		}
		if !p.Unique {
			if p.Name == "" { // more than a name, or one nobody knows: as the author wrote it
				p.Name = strings.TrimSpace(first)
			}
			p.Text = strings.TrimSpace(rest)
		}
		gear = append(gear, p)
	}
	lost := 0 // points the tree of today does not have: the build is older or newer, or its program wrote them wrong
	for _, s := range f.Passives {
		if _, ok := art.index[s.ID]; !ok {
			lost++
		}
		points = append(points, takenPoint{s.ID, s.Levels.span(), s.Set, plainText(s.Text)})
	}
	link := ""
	if f.linked() {
		link = f.Link
	}
	level := a.charLevel()
	row := rowOf("", f, lang)
	return map[string]any{"name": f.Name, "author": f.Author, "link": link, "description": plainText(f.Description), "ascendancy": row.Ascendancy, "asc": f.Ascendancy,
		"skills": skills, "gear": gear, "points": points, "lost": lost, "level": level}
}

// buildSites are planners that hand out the game's own .build files. Crew only opens them in the browser: the player
// loads the file there, nothing is fetched from them.
var buildSites = map[string]string{"mobalytics": "https://mobalytics.gg/poe-2/builds", "maxroll": "https://maxroll.gg/poe2", "ninja": "https://poe.ninja/poe2/builds"}

func (a *app) handleBuildSite(w http.ResponseWriter, r *http.Request) any {
	var in struct{ Site string }
	url := ""
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) == nil {
		url = buildSites[in.Site]
	}
	if url == "" {
		return map[string]string{"error": "input.invalid"}
	}
	openBrowser(url)
	return map[string]bool{"ok": true}
}

// buildFileName makes a file name every system takes out of a build's name.
func buildFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	name = strings.Trim(name, " .")
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	if name == "" || slices.Contains([]string{"CON", "PRN", "AUX", "NUL"}, stem) ||
		len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) { // names Windows keeps for itself
		name = "Build " + name
	}
	return strings.TrimSpace(name)
}

// sameBuild is the file in the folder that holds this build already, whatever it is called.
func sameBuild(dir, code string) string {
	entries, _ := buildEntries(dir)
	for _, e := range entries {
		if b, err := readBuildFile(filepath.Join(dir, e.Name())); err == nil && len(b) <= buildMax && !tooDeep(b) {
			if c, err := encodeBuild(b); err == nil && c == code {
				return e.Name()
			}
		}
	}
	return ""
}

// buildsInZip are the files of builds in a package, as websites give several variants of one build. Only their contents
// are used: nothing is unpacked anywhere, and their names in the package say nothing about where they go. One that is
// too big or cannot be read comes as nil.
func buildsInZip(b []byte) ([][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errBuild
	}
	var out [][]byte
	for _, f := range z.File {
		name := f.Name[strings.LastIndexAny(f.Name, `/\`)+1:]
		if !strings.EqualFold(filepath.Ext(name), buildExt) || strings.HasPrefix(name, ".") || !f.Mode().IsRegular() { // "._x.build" comes from Macs
			continue
		}
		if len(out) == buildZipMax {
			return nil, errors.New("build.zip_many")
		}
		var one []byte
		if r, err := f.Open(); err == nil {
			one, err = io.ReadAll(io.LimitReader(r, buildMax+1))
			if r.Close(); err != nil || len(one) > buildMax {
				one = nil
			}
		}
		out = append(out, one)
	}
	if len(out) == 0 {
		return nil, errors.New("build.zip_empty")
	}
	return out, nil
}

// handleBuildImport puts builds into the folder: a code, the text of a build file, or a package (zip) of such files.
// It answers which files they are, the one to show first, how many are new, how many were there already and how many could not be read.
func (a *app) handleBuildImport(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Text string `json:"text"`
		Zip  []byte `json:"zip"`
		Look bool   `json:"look"` // only what is in it: the assistant sets nothing up before its last step
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8*buildMax)).Decode(&in) != nil || len(in.Zip) > buildMax {
		return map[string]string{"error": "build.invalid"}
	}
	texts := [][]byte{[]byte(in.Text)}
	if len(in.Zip) > 0 {
		var err error
		if texts, err = buildsInZip(in.Zip); err != nil {
			return map[string]string{"error": err.Error()}
		}
	}
	dir, _ := a.buildDir()
	files, fresh, added, had, bad, why, all := []string{}, []string{}, 0, 0, 0, errBuild, []buildRow{}
	for _, text := range texts {
		b, f, err := readBuild(string(text))
		if err != nil {
			bad++
			why = notBuild(string(text))
			continue
		}
		if len(f.Passives)+len(f.Skills)+len(f.Slots) == 0 { // some other file with a name in it
			bad++
			why = errors.New("build.nothing")
			continue
		}
		if in.Look {
			all = append(all, rowOf("", f, a.itemLang()))
			continue
		}
		file, old, err := putBuild(dir, b, f)
		if err != nil {
			log.Printf("build: %v", err)
			return map[string]string{"error": "build.write"}
		}
		if old {
			had++
		} else {
			added++
			fresh = append(fresh, file)
		}
		files = append(files, file)
	}
	if len(all) > 0 {
		return map[string]any{"builds": all, "bad": bad}
	}
	if len(files) == 0 {
		return map[string]string{"error": why.Error()}
	}
	a.bump() // the app's page says whether there is a build
	return map[string]any{"file": files[0], "files": files, "fresh": fresh, "added": added, "had": had, "bad": bad}
}

// putBuild writes a build into the folder. One that is there already with the same content is not put there twice (had);
// another of the same name gets a number.
func putBuild(dir string, b []byte, f *buildFile) (file string, had bool, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	code, err := encodeBuild(b)
	if err != nil {
		return "", false, err
	}
	if file := sameBuild(dir, code); file != "" {
		return file, true, nil
	}
	stem := buildFileName(f.Name)
	for n := 1; n < 100; n++ {
		file := stem + buildExt
		if n > 1 {
			file = stem + " (" + strconv.Itoa(n) + ")" + buildExt
		}
		path := filepath.Join(dir, file)
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // never over a file that is there
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err == nil {
			_, err = out.Write(b)
			if e := out.Close(); err == nil {
				err = e
			}
			if err != nil {
				os.Remove(path) // half a file, just made here
			}
		}
		return file, false, err
	}
	return "", false, errors.New("too many builds of this name")
}

// handleBuildDir takes the folder the player chose; "" goes back to the app's own choice.
func (a *app) handleBuildDir(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Dir string `json:"dir"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	dir := strings.Trim(strings.TrimSpace(in.Dir), `"`)
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() || !filepath.IsAbs(dir) {
			return map[string]string{"error": "build.no_dir"}
		}
		dir = filepath.Clean(dir)
	}
	a.mu.Lock()
	a.set.BuildDir = dir
	a.save()
	a.mu.Unlock()
	return map[string]bool{"ok": true}
}

// handleBuildFolder shows the folder in the system's file manager.
func (a *app) handleBuildFolder(w http.ResponseWriter, r *http.Request) any {
	dir, _ := a.buildDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return map[string]string{"error": "build.write"}
	}
	prog := map[string]string{"windows": "explorer.exe", "darwin": "/usr/bin/open"}[runtime.GOOS]
	if prog == "" {
		prog = "xdg-open"
	}
	cmd := exec.Command(prog, dir)
	if err := cmd.Start(); err != nil {
		log.Printf("build folder: %v", err)
		return map[string]string{"error": "unknown"}
	}
	go cmd.Wait()
	return map[string]bool{"ok": true}
}
