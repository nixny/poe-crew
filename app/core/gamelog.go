package core

// Reading the game's log (Client.txt). The game writes one line per event; the app follows the file and turns
// known lines into events. Only lines with the client prefix ("2026/12/14 10:00:00 123 abc [INFO Client 1] ") are
// considered, so chat messages cannot fake a death or a level-up.
//
// The patterns are data, not code: English is built in, and a language pack can bring its own (lang/<code>/log.json)
// if the game writes its log in another language (v2/FUNKTIONSPLAN.md, sections 6 and 7). Adapted from the 1.x
// companion (companion/parse.go), which has been proven on real logs.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// clientPrefix anchors every pattern at the start of a real client line.
const clientPrefix = `^[^\[]*\[[A-Z]+ Client \d+\] `

// LogPatterns maps an event kind to regular expressions. Groups per kind:
//
//	death:     1 character
//	level:     1 character, 2 class, 3 level
//	area_gen:  1 area level, 2 area ID, 3 seed (optional)
//	area_name: 1 area name
//	played:    1 duration text ("2 days, 3 hours, …")
//	deaths:    1 the number the game gives for /deaths
//	login:     no group
//	joined:    1 player name
type LogPatterns map[string][]string

// EnglishLogPatterns are used when the game writes its log in English (the default).
var EnglishLogPatterns = LogPatterns{
	"death":     {clientPrefix + `: (.+?) has been slain\.\s*$`, clientPrefix + `: (.+?) has committed suicide\.\s*$`},
	"level":     {clientPrefix + `: (.+?) \(([^)]+)\) is now level (\d+)\s*$`},
	"area_gen":  {clientPrefix + `Generating level (\d+) area "([^"]+)"(?: with seed (\d+))?`},
	"area_name": {clientPrefix + `\[SCENE\] Set Source \[([^\]]+)\]`, clientPrefix + `: You have entered (.+?)\.\s*$`},
	"played":    {clientPrefix + `: You have played for (.+?)\.\s*$`},
	// The game's answer to /deaths, the deaths of the character that is played. Its words are not proven on a real log
	// yet (26.12.: no sample at hand, the wording is the one players quote); until they are, nothing else depends on it.
	"deaths": {clientPrefix + `: You have died (\d+) times?\.?\s*$`},
	// The game reached its login server: at its start, and whenever the player goes back to choose a character. From
	// here on nothing says which character plays until a line names it (a level-up, a death).
	"login":  {clientPrefix + `Connected to \S*login\S* in \d+ ?ms`},
	"joined": {clientPrefix + `: (.+?) has joined the area\.\s*$`},
}

// logCounters are the small things the game logs that only count (version 1's companion counted the same, with
// the same names, so its import fits): the counter, a literal the line must hold (cheap to test on every line), and
// for some a pattern, its first group the amount. System lines start with "] : ", so chat cannot fake them.
var logCounters = []struct {
	name, needle string
	re           *regexp.Regexp
}{
	{"identified", " identified", regexp.MustCompile(`\] : (\d+) Items? identified\s*$`)},
	{"keys", " Key", regexp.MustCompile(`\] : Collected an? .+? Key\s*$`)},
	{"trades", "] : Trade accepted.", nil},
	{"craftfail", "] : Failed to apply item:", nil},
	{"invfull", "] : Not enough room for item.", nil},
	{"locked", "locked.", regexp.MustCompile(`\] : .*locked\.`)},
	{"respawnerr", "] : Error: You can only Respawn at Checkpoint", nil},
	{"omens", " in your inventory has been consumed", regexp.MustCompile(`\] : .* in your inventory has been consumed`)},
	{"disconnects", "Abnormal disconnect", nil},
	{"loading_ms", "[LOADING SCREEN]", regexp.MustCompile(`\[LOADING SCREEN\] \([^)]*\) Duration = ([\d.]+) seconds`)},
	{"alttab", "[WINDOW] Lost focus", nil},
}

// npcLine is somebody of the game talking, "Name, the Title: text": bosses do (package gameplay). A player's name has
// neither a space nor a comma, so chat is none.
var npcLine = regexp.MustCompile(clientPrefix + `([A-Z][A-Za-z'’\-]*(?:,? [A-Za-z'’\-]+){1,6}): \S`)

// notNPC are words of the engine's own lines that look the same (version 1).
var notNPC = []string{"hash", "adapter", "allocated", "disconnect", "device", "pipeline", "selected", "client", "instance", "loading",
	"steam", "error", "shader", "texture", "memory", "server", "version", "found", "scale", "response", "achiev"}

// speaker is who talks in a line of the game's client, "" if nobody does.
func speaker(line string) string {
	_, said, _ := strings.Cut(line, " Client ")
	if _, said, _ = strings.Cut(said, "] "); said == "" || said[0] < 'A' || said[0] > 'Z' { // cheap: most lines end here
		return ""
	}
	m := npcLine.FindStringSubmatch(line)
	if m == nil || len(m[1]) > 50 {
		return ""
	}
	low := strings.ToLower(m[1])
	if slices.ContainsFunc(notNPC, func(w string) bool { return strings.Contains(low, w) }) {
		return ""
	}
	return m[1]
}

// maxDeaths is the most deaths taken from the game for one character: far above what anybody reaches.
const maxDeaths = 1_000_000

// LogEvent is one recognised line.
type LogEvent struct {
	Kind      string `json:"kind"` // death, level, area_gen, area_name, played, deaths, login, joined, session_start, session_end; speak (Character: who of the game talks); count (Text: the counter, Value: the amount; the app adds them up)
	Character string `json:"character,omitempty"`
	Class     string `json:"class,omitempty"`
	Level     int    `json:"level,omitempty"`
	AreaID    string `json:"area_id,omitempty"`
	AreaLevel int    `json:"area_level,omitempty"`
	Seed      string `json:"seed,omitempty"`
	Area      string `json:"area,omitempty"`
	Text      string `json:"text,omitempty"`
	Time      string `json:"time,omitempty"`  // "2026/12/14 10:00:00" as written by the game (local time)
	Value     int64  `json:"value,omitempty"` // played: the duration in seconds; deaths: the game's number; map: the run's seconds
	// Line is the mark of the log line this was found in (LineMark): a short hash, not the line. A crew without a
	// server tells by it a line read again after a hard end from a new one, and a crew's server a line of the game
	// log that is read again later (History) from one it counted while the app read along.
	Line string `json:"line,omitempty"`
	At   int64  `json:"at,omitempty"` // when the line was written (LineTime, unix seconds); 0: now
	// Found by package gameplay (kinds act, map, crash): see app/desktop/events.go.
	Part      string         `json:"part,omitempty"`      // act: act, cruel, interlude, endgame
	N         int            `json:"n,omitempty"`         // act: its number
	Died      map[string]int `json:"died,omitempty"`      // map: deaths in the run by character, also of those who played along
	LostBy    []string       `json:"lost_by,omitempty"`   // map: who died and left within 90 s
	Boss      string         `json:"boss,omitempty"`      // map: the boss that talked in it
	BossDied  []string       `json:"boss_died,omitempty"` // map: who died around its last words
	Continued bool           `json:"continued,omitempty"` // map: the same run as the one before (back from town)
	Reason    string         `json:"reason,omitempty"`    // crash: desync, hang, memory, graphics, file, error
	// counters: what grew since the last report and highest values, by version 1's companion names (crewstate).
	Add map[string]int64 `json:"add,omitempty"`
	Max map[string]int64 `json:"max,omitempty"`
}

// LogParser turns lines into events with a compiled set of patterns.
type LogParser struct {
	kinds   []string
	res     map[string][]*regexp.Regexp
	lastAch string // the time of the last achievement line: the game writes one twice in the same second
}

// NewLogParser compiles patterns. Kinds missing in p fall back to English, so a language pack may be partial.
func NewLogParser(p LogPatterns) (*LogParser, error) {
	lp := &LogParser{res: map[string][]*regexp.Regexp{}}
	for _, kind := range []string{"death", "level", "area_gen", "area_name", "played", "deaths", "login", "joined"} {
		src := p[kind]
		if len(src) == 0 {
			src = EnglishLogPatterns[kind]
		}
		for _, s := range src {
			re, err := regexp.Compile(s)
			if err != nil {
				return nil, errors.New("log pattern " + kind + ": " + err.Error())
			}
			lp.res[kind] = append(lp.res[kind], re)
		}
		lp.kinds = append(lp.kinds, kind)
	}
	return lp, nil
}

// LoadLogPatterns reads a language pack's log.json.
func LoadLogPatterns(b []byte) (LogPatterns, error) {
	var p LogPatterns
	return p, json.Unmarshal(b, &p)
}

// Parse returns the event of a line, or nil if the line means nothing to the app.
func (lp *LogParser) Parse(line string) *LogEvent {
	line = strings.TrimRight(line, "\r\n")
	// Session markers have no client prefix pattern of their own.
	if strings.Contains(line, "***** LOG FILE OPENING *****") {
		return &LogEvent{Kind: "session_start", Time: logTime(line)}
	}
	if strings.Contains(line, "] Closing game gracefully") || strings.HasSuffix(line, "Closing game gracefully") {
		return &LogEvent{Kind: "session_end", Time: logTime(line)}
	}
	if strings.Contains(line, "chievement stored") { // an achievement (version 1: once per second)
		if at := logTime(line); at == "" || at != lp.lastAch {
			lp.lastAch = at
			return &LogEvent{Kind: "count", Text: "achievements", Value: 1, Time: at}
		}
		return nil
	}
	if !strings.Contains(line, " Client ") { // fast path: most lines are not client lines
		if strings.Contains(line, "Deadlock detected") {
			return &LogEvent{Kind: "crit", Text: line, Time: logTime(line)}
		}
		return nil
	}
	if strings.Contains(line, "[CRIT") || strings.Contains(line, "[EXCEPTION]") { // for the crash reason only
		return &LogEvent{Kind: "crit", Text: line, Time: logTime(line)}
	}
	for _, kind := range lp.kinds {
		for _, re := range lp.res[kind] {
			m := re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			e := &LogEvent{Kind: kind, Time: logTime(line)}
			switch kind {
			case "death":
				e.Character = m[1]
			case "level":
				e.Character, e.Class = m[1], m[2]
				e.Level, _ = strconv.Atoi(m[3])
			case "area_gen":
				e.AreaLevel, _ = strconv.Atoi(m[1])
				e.AreaID = m[2]
				if len(m) > 3 {
					e.Seed = m[3]
				}
			case "area_name":
				e.Area = m[1]
			case "played":
				e.Text = m[1]
				e.Value, _ = DurationSeconds(m[1])
			case "deaths":
				n, err := strconv.ParseInt(m[1], 10, 64)
				if err != nil || n > maxDeaths {
					return nil // no number a character can have
				}
				e.Value = n
			case "joined":
				e.Character = m[1]
			}
			return e
		}
	}
	for _, c := range logCounters {
		if !strings.Contains(line, c.needle) {
			continue
		}
		n := int64(1)
		if c.re != nil {
			m := c.re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if len(m) > 1 {
				f, err := strconv.ParseFloat(m[1], 64)
				if err != nil || f < 0 {
					continue
				}
				if c.name == "loading_ms" {
					f *= 1000
				}
				n = int64(f)
			}
		}
		return &LogEvent{Kind: "count", Text: c.name, Value: n, Time: logTime(line)}
	}
	if who := speaker(line); who != "" {
		return &LogEvent{Kind: "speak", Character: who, Time: logTime(line)}
	}
	return nil
}

// OtherLine is a line that means nothing by itself, only that the game was running then (package gameplay). nil: it
// does not say when.
func OtherLine(line string) *LogEvent {
	if at := logTime(line); at != "" {
		return &LogEvent{Kind: "line", Time: at}
	}
	return nil
}

// logTime takes the "YYYY/MM/DD hh:mm:ss" the game puts at the start of each line.
func logTime(line string) string {
	if len(line) >= 19 && line[4] == '/' && line[13] == ':' {
		return line[:19]
	}
	return ""
}

// LineTime is when the game wrote a line, for lines that were not read right away: now if the line does not say or
// says something impossible. The log has the PC's local time without a zone, so it can be an hour off around the
// change to winter time: who follows the log live takes the time of reading instead.
func LineTime(line string, now time.Time) time.Time {
	at, err := time.ParseInLocation("2006/01/02 15:04:05", logTime(line), now.Location())
	if err != nil || at.After(now) {
		return now
	}
	return at
}

// LineMark is a short mark of a log line: the same line always has the same one. The game writes the date and a
// running count of milliseconds in front of every line, so two lines with the same mark are the same line. "" for a
// line without a time.
func LineMark(line string) string {
	line = strings.TrimRight(line, "\r\n")
	if logTime(line) == "" {
		return ""
	}
	h := sha256.Sum256([]byte(line))
	return base64.RawURLEncoding.EncodeToString(h[:9])
}

// LogTail follows a growing log file. It remembers the position, reads only complete lines and starts over
// if the file got shorter (the game or the user truncated it).
type LogTail struct {
	Path   string
	Offset int64
	rest   []byte // an incomplete last line, kept until the game finishes it
}

// Read returns all complete new lines since the last call.
func (t *LogTail) Read() ([]string, error) {
	f, err := os.Open(t.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < t.Offset { // file was truncated or replaced
		t.Offset, t.rest = 0, nil
	}
	if st.Size() == t.Offset {
		return nil, nil
	}
	if _, err := f.Seek(t.Offset, io.SeekStart); err != nil {
		return nil, err
	}
	// Read at most 8 MB per call, so a huge old log does not block the app; the rest comes on the next call.
	data, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return nil, err
	}
	t.Offset += int64(len(data))
	data = append(t.rest, data...)
	t.rest = nil
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	complete := len(data) > 0 && data[len(data)-1] == '\n'
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if !complete && len(lines) > 0 { // keep the unfinished last line for next time
		t.rest = bytes.Clone(data[bytes.LastIndexByte(data, '\n')+1:])
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

// DurationSeconds reads the game's duration text ("2 days, 1 hour, 0 minutes, and 5 seconds", as /played writes
// it) into seconds. ok is false if nothing in it was understood. English unit names; a language pack can add others.
func DurationSeconds(text string) (secs int64, ok bool) {
	units := map[string]int64{"day": 86400, "days": 86400, "hour": 3600, "hours": 3600,
		"minute": 60, "minutes": 60, "second": 1, "seconds": 1}
	f := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
	for i := 0; i+1 < len(f); i++ {
		n, err := strconv.ParseInt(f[i], 10, 64)
		if err != nil {
			continue
		}
		if u, found := units[strings.ToLower(f[i+1])]; found {
			secs += n * u
			ok = true
			i++
		}
	}
	return secs, ok
}

// Place is where the next start has to go on: behind the last complete line. An unfinished one is read again whole.
func (t *LogTail) Place() int64 { return t.Offset - int64(len(t.rest)) }
