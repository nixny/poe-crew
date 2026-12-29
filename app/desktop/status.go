package main

// The status in Discord (Rich Presence): while the game runs, the player's Discord profile shows the class, the level,
// the area (from the game's log) and since when it runs. Off unless the player switches it on. It goes through the connection the Discord
// app offers on this computer (a pipe or socket); no sign-in, no token, and nothing goes to the crew. Switched off, or
// with the game gone, the connection is closed, and Discord takes the status away by itself.

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/gameplay"
)

const (
	statusEvery = 15 * time.Second // Discord takes five changes in 20 seconds; the area changes less often than this
	statusWait  = 5 * time.Second  // an answer of the Discord app on this computer
	statusAgain = time.Minute
	statusMax   = 64 << 10
)

type statusState struct {
	mu    sync.Mutex
	area  string         // where the player is, as the log said last
	char  *core.CharSeen // the character of this login, known from its level-up
	shown [2]string      // the two lines Discord shows now
	conn  string         // the Discord app on this computer: "on" it shows them, "none" it does not answer, "" not tried
}

// statusSeen notes the area and the character (readLine).
func (a *app) statusSeen(e *core.LogEvent) {
	s := &a.tools.status
	s.mu.Lock()
	defer s.mu.Unlock()
	switch e.Kind {
	case "session_start", "session_end", "login": // another character may come
		s.area, s.char = "", nil
	case "area_name":
		if gameplay.Place(e.Area) { // the log also names the world map there, and "(null)"
			s.area = e.Area
		}
	case "level":
		if e.Character != "" && e.Level > 0 && !isFellow(e.Character) {
			s.char = &core.CharSeen{Name: e.Character, Class: e.Class, Level: e.Level}
		}
	}
}

// statusLines are the two lines: "Titan, Level 87" and the area. The character is the one of the profile that plays, as
// far as it may be shown (player.go publicChar): the log names one only at a level-up or a death, and at level 90 the next may be hours away. Without a profile the first
// line stays empty until then, unless the log knows only one character.
func (a *app) statusLines() (lines [2]string) {
	who, profile := a.publicChar()
	a.mu.Lock()
	file := a.logFile
	a.mu.Unlock()
	s := &a.tools.status
	s.mu.Lock()
	c := s.char
	lines[1] = s.area
	s.mu.Unlock()
	if profile {
		c = who
	} else if c == nil && file != "" {
		if chars, ok := scanLogChars(file); ok && len(chars) == 1 {
			c = &core.CharSeen{Class: chars[0].Class, Level: chars[0].Level}
		}
	}
	if c != nil && c.Level > 0 {
		lines[0] = "Level " + strconv.Itoa(c.Level) // the same in both languages
		if c.Class != "" {
			lines[0] = c.Class + ", " + lines[0]
		}
	}
	return lines
}

// activity is what Discord is told. A line has 2 to 128 characters there.
func activity(lines [2]string, since time.Time) map[string]any {
	out := map[string]any{}
	for i, key := range []string{"details", "state"} {
		if r := []rune(lines[i]); len(r) >= 2 {
			out[key] = string(r[:min(len(r), 128)])
		}
	}
	if !since.IsZero() {
		out["timestamps"] = map[string]int64{"start": since.Unix()}
	}
	return out
}

// statusLoop keeps the status while it is wanted and the game runs.
func (a *app) statusLoop() {
	var conn *discordPipe
	var since, sent time.Time
	drop := func(state string) {
		if conn != nil {
			conn.Close()
			conn = nil
		}
		a.statusConn(state)
	}
	for {
		a.mu.Lock()
		want := a.set.DiscordStatus && !a.set.Watcher
		a.mu.Unlock()
		if want {
			running, known := a.gameNow()
			want = running && known
		}
		if !want {
			drop("")
			since = time.Time{}
			time.Sleep(3 * time.Second)
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		if conn == nil {
			c, err := dialDiscord(discordClientID)
			if err != nil { // no Discord app here: tried again later
				a.statusConn("none")
			} else {
				conn, sent = c, time.Time{}
			}
		}
		// Said again now and then: only so a Discord that was closed or started anew is noticed.
		if lines := a.statusLines(); conn != nil && (a.statusNew(lines) || time.Since(sent) > statusAgain) {
			if err := conn.set(activity(lines, since)); err != nil {
				drop("none")
			} else {
				sent = time.Now()
				a.statusShown(lines)
			}
		}
		for t := time.Duration(0); t < statusEvery; t += time.Second { // switched off, it goes at once
			time.Sleep(time.Second)
			a.mu.Lock()
			off := !a.set.DiscordStatus
			a.mu.Unlock()
			if off {
				break
			}
		}
	}
}

func (a *app) statusNew(lines [2]string) bool {
	a.tools.status.mu.Lock()
	defer a.tools.status.mu.Unlock()
	return a.tools.status.shown != lines
}

func (a *app) statusShown(lines [2]string) {
	a.tools.status.mu.Lock()
	news := a.tools.status.shown != lines
	a.tools.status.shown = lines
	a.tools.status.mu.Unlock()
	a.statusConn("on")
	if news {
		a.bump()
	}
}

func (a *app) statusConn(state string) {
	s := &a.tools.status
	s.mu.Lock()
	news := s.conn != state
	s.conn = state
	if state != "on" {
		s.shown = [2]string{}
	}
	s.mu.Unlock()
	if news {
		a.bump() // the page says it
	}
}

// handleStatus tells the page what would be shown and whether Discord has it.
func (a *app) handleStatus(w http.ResponseWriter, r *http.Request) any {
	lines := a.statusLines()
	running, _ := a.gameNow()
	a.tools.status.mu.Lock()
	defer a.tools.status.mu.Unlock()
	return map[string]any{"game": running, "conn": a.tools.status.conn, "lines": lines}
}

// ── Discord's connection on this computer ──

// discordConn is a pipe or socket with a time limit.
type discordConn interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}

type discordPipe struct {
	c discordConn
	n int
}

var errDiscordPipe = errors.New("discord: unexpected answer")

// dialDiscord finds the Discord app (it takes the first free of ten names) and says who is speaking.
func dialDiscord(client string) (*discordPipe, error) {
	err := errDiscordPipe
	for i := range 10 {
		var c discordConn
		if c, err = openDiscord(i); err != nil {
			continue
		}
		p := &discordPipe{c: c}
		if err = p.send(0, map[string]any{"v": 1, "client_id": client}); err == nil {
			err = p.answer("READY")
		}
		if err == nil {
			return p, nil
		}
		c.Close()
	}
	return nil, err
}

func (p *discordPipe) Close() error { return p.c.Close() }

func (p *discordPipe) set(activity map[string]any) error {
	p.n++
	if err := p.send(1, map[string]any{"cmd": "SET_ACTIVITY", "nonce": strconv.Itoa(p.n),
		"args": map[string]any{"pid": os.Getpid(), "activity": activity}}); err != nil {
		return err
	}
	return p.answer("")
}

// send writes one message: its kind, its length, both as 32 bits with the low byte first, and the JSON.
func (p *discordPipe) send(op uint32, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	head := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, op), uint32(len(b)))
	p.c.SetDeadline(time.Now().Add(statusWait))
	_, err = p.c.Write(append(head, b...))
	return err
}

// answer reads the answer to the last message; evt is the event it must name ("": anything but an error).
func (p *discordPipe) answer(evt string) error {
	for range 8 {
		p.c.SetDeadline(time.Now().Add(statusWait))
		var head [8]byte
		if _, err := io.ReadFull(p.c, head[:]); err != nil {
			return err
		}
		op, n := binary.LittleEndian.Uint32(head[:4]), binary.LittleEndian.Uint32(head[4:])
		if n > statusMax {
			return errDiscordPipe
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(p.c, b); err != nil {
			return err
		}
		if op == 3 { // ping: the same back
			if err := p.send(4, json.RawMessage(b)); err != nil {
				return err
			}
			continue
		}
		var in struct {
			Evt string `json:"evt"`
		}
		if op != 1 || json.Unmarshal(b, &in) != nil || in.Evt == "ERROR" || evt != "" && in.Evt != evt {
			return errDiscordPipe
		}
		return nil
	}
	return errDiscordPipe
}
