package main

// The first-start assistant (design „Einstieg“, 7 steps): what it needs from the app besides the existing actions.
// The characters the game log already knows (step 5) and saving them on a server; "done" so it does not come again.

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"poecrew/app/core"
)

// handleLogCharacters lists the characters of the game log (level lines), newest first, at most 20: the player picks
// theirs in the assistant and in the profile.
func (a *app) handleLogCharacters(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	userPath := a.set.LogPath
	a.mu.Unlock()
	path := core.FindGameLog(userPath)
	if path == "" {
		return map[string]any{"characters": []logChar{}, "log": false}
	}
	out, ok := scanLogChars(path)
	return map[string]any{"characters": out, "log": ok}
}

// logChar is a character the game log knows: its last level-up with class and level.
type logChar struct {
	Name  string `json:"name"`
	Class string `json:"class"`
	Level int    `json:"level"`
}

// The characters of the game log, kept from one question to the next: the file is read once from its beginning, after
// that only what the game has written since.
var logChars struct {
	mu   sync.Mutex
	path string
	off  int64 // read up to here, the end of the last whole line
	n    int   // level lines so far: the later one has the higher number
	by   map[string]*logCharSeen
}

type logCharSeen struct {
	logChar
	lines, last int // how many level lines name it, and the number of its last one
}

// fellows are the characters the game log saw joining the area (lower case). The game writes that of others only, never
// of the character that is played, so none of them is the player's own (nixny, 28.12.: "auch mitspieler können dabei
// sein?!?"). It fills with the scan below and while the game runs (eventLoop).
var fellows sync.Map

func isFellow(name string) bool {
	_, ok := fellows.Load(strings.ToLower(name))
	return ok
}

const joinedWords = " has joined the area."

var joinedLine = []byte(joinedWords)

var levelLine = []byte(" is now level ") // in every line that tells of a level-up (EnglishLogPatterns); cheap to look for

// scanLogChars returns the characters the game log knows, the one that levelled last first, at most 20.
//
// It goes through the whole log: only its last 8 MB were read before, and in a long log a character of last year was
// not found, with no way left to enter it by hand (found by the design session with a 200 MB log, 28.12.). A line is
// only parsed if it holds the words of a level-up, so that is quick.
//
// The log also has the level-ups of everybody who stood nearby. Whoever it saw joining the area is left out (fellows). The player's own characters are those it names most
// often, level after level, so of more than 20 the ones with the most level lines stay, and the three that levelled
// last in any case (a character begun today has few lines yet).
func scanLogChars(path string) ([]logChar, bool) {
	c := &logChars
	c.mu.Lock()
	defer c.mu.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return []logChar{}, false
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || path != c.path || st.Size() < c.off { // another file, or it was made shorter
		c.path, c.off, c.n, c.by = path, 0, 0, map[string]*logCharSeen{}
	}
	if _, err := f.Seek(c.off, io.SeekStart); err != nil {
		return []logChar{}, false
	}
	parser, _ := core.NewLogParser(core.EnglishLogPatterns)
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull { // the end, or a last line the game has not finished: next time
			break
		}
		c.off += int64(len(line))
		if err != nil || !bytes.Contains(line, levelLine) && !bytes.Contains(line, joinedLine) { // a part of a line longer than the buffer is none
			continue
		}
		e := parser.Parse(strings.TrimRight(string(line), "\r\n"))
		if e != nil && e.Kind == "joined" {
			fellows.Store(strings.ToLower(e.Character), true)
			continue
		}
		if e == nil || e.Kind != "level" || e.Character == "" {
			continue
		}
		c.n++
		k := strings.ToLower(e.Character)
		if c.by[k] == nil {
			c.by[k] = &logCharSeen{}
		}
		c.by[k].logChar, c.by[k].last = logChar{e.Character, e.Class, e.Level}, c.n
		c.by[k].lines++
	}
	all := make([]*logCharSeen, 0, len(c.by))
	for _, v := range c.by {
		if !isFellow(v.Name) {
			all = append(all, v)
		}
	}
	slices.SortFunc(all, func(a, b *logCharSeen) int { return b.last - a.last }) // who levelled last comes first
	if len(all) > 20 {
		rest := all[3:]
		slices.SortStableFunc(rest, func(a, b *logCharSeen) int { return b.lines - a.lines })
		all = all[:20]
		slices.SortFunc(all, func(a, b *logCharSeen) int { return b.last - a.last })
	}
	out := make([]logChar, len(all))
	for i, v := range all {
		out[i] = v.logChar
	}
	return out, true
}

// charFromLog reads the game log once (wish 22.12.: after the assistant everything is there at once): the
// character played last becomes the banner's, with its class and level, before the next level-up.
func (a *app) charFromLog() {
	a.mu.Lock()
	userPath := a.set.LogPath
	a.mu.Unlock()
	path := core.FindGameLog(userPath)
	if path == "" {
		return
	}
	chars, _ := scanLogChars(path)
	if len(chars) == 0 {
		return
	}
	a.mu.Lock()
	a.set.LastChar = &core.CharSeen{Name: chars[0].Name, Class: chars[0].Class, Level: chars[0].Level}
	a.save()
	a.mu.Unlock()
	a.bump()
}

// handleServerCharacters saves the picked characters on the crew's server (step 5), like the dashboard's profile.
func (a *app) handleServerCharacters(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	var in struct {
		Characters []map[string]any `json:"characters"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	if c == nil || c.Token == "" {
		return map[string]string{"error": "auth.required"}
	}
	if err := c.Do("POST", "/api/v2/me/characters", map[string]any{"characters": in.Characters}, nil); err != nil {
		return map[string]string{"error": errText(err)}
	}
	a.fetchMe(c)         // the profile changed: a build added right after goes to the character of its class (player.go)
	a.mirror().changed() // and the local dashboard's kept copy is not fresh any more
	return map[string]bool{"ok": true}
}

// handleOnboarded remembers that the assistant is done (or skipped).
func (a *app) handleOnboarded(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Done bool `json:"done"`
	}
	readBody(r, &in)
	a.mu.Lock()
	a.set.Onboarded = in.Done
	a.save()
	a.mu.Unlock()
	return map[string]bool{"ok": true}
}

// handleCharSeen remembers that the player closed the notice of a character found in the game log: it does not come
// again for this one, also after a restart. With "undo" the name is forgotten again (the tests; no button asks).
func (a *app) handleCharSeen(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Name string `json:"name"`
	}
	readBody(r, &in)
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" || len(name) > 64 {
		return map[string]any{"error": "input.invalid"}
	}
	a.mu.Lock()
	if !slices.Contains(a.set.CharSeen, name) {
		a.set.CharSeen = append(a.set.CharSeen, name)
		if len(a.set.CharSeen) > 500 { // nobody has that many; the oldest go
			a.set.CharSeen = a.set.CharSeen[len(a.set.CharSeen)-500:]
		}
		a.save()
	}
	a.mu.Unlock()
	a.bump()
	return map[string]bool{"ok": true}
}
