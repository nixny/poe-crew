package main

// The first-start assistant (design „Einstieg“, 7 steps): what it needs from the app besides the existing actions.
// The characters the game log already knows (step 5) and saving them on a server; "done" so it does not come again.

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"poecrew/app/core"
)

// handleLogCharacters lists the characters of the game log (level lines), newest first, at most 20: the player picks
// theirs in the assistant. Only the end of a long log is read.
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

// scanLogChars reads the end of the game log (its last 8 MB) once and returns its characters, the last one played
// first, at most 20.
func scanLogChars(path string) ([]logChar, bool) {
	out := []logChar{}
	f, err := os.Open(path)
	if err != nil {
		return out, false
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 8<<20 {
		f.Seek(st.Size()-8<<20, io.SeekStart)
	}
	parser, _ := core.NewLogParser(core.EnglishLogPatterns)
	seen := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		e := parser.Parse(sc.Text())
		if e == nil || e.Kind != "level" || e.Character == "" {
			continue
		}
		if i, ok := seen[strings.ToLower(e.Character)]; ok {
			out = append(out[:i], out[i+1:]...)
			for k, v := range seen {
				if v > i {
					seen[k] = v - 1
				}
			}
		}
		seen[strings.ToLower(e.Character)] = len(out)
		out = append(out, logChar{e.Character, e.Class, e.Level})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 { // newest first
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > 20 {
		out = out[:20]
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
	a.mu.Lock()
	a.meAt = a.meAt.AddDate(-1, 0, 0) // the profile changed: fetch it again
	a.mu.Unlock()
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
