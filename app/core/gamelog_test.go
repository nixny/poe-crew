package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const pre = "2026/12/14 10:00:00 123456 abc [INFO Client 4242] "

func TestParseLines(t *testing.T) {
	lp, err := NewLogParser(EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		line string
		want LogEvent
	}{
		{pre + ": MainGuy (Titan) is now level 82", LogEvent{Kind: "level", Character: "MainGuy", Class: "Titan", Level: 82}},
		{pre + ": MainGuy has been slain.", LogEvent{Kind: "death", Character: "MainGuy"}},
		{pre + `Generating level 77 area "MapCanyon" with seed 12345`, LogEvent{Kind: "area_gen", AreaID: "MapCanyon", AreaLevel: 77, Seed: "12345"}},
		{pre + "[SCENE] Set Source [Canal Hideout]", LogEvent{Kind: "area_name", Area: "Canal Hideout"}},
		{pre + ": You have played for 2 days, 3 hours.", LogEvent{Kind: "played", Text: "2 days, 3 hours", Value: 183600}},
		{pre + ": You have died 37 times.", LogEvent{Kind: "deaths", Value: 37}},
		{pre + ": You have died 1 time.", LogEvent{Kind: "deaths", Value: 1}},
		{pre + ": You have died 0 times.", LogEvent{Kind: "deaths"}},
		{pre + "Connected to fra.login.pathofexile2.com in 16ms.", LogEvent{Kind: "login"}},
		{pre + ": Ben has joined the area.", LogEvent{Kind: "joined", Character: "Ben"}},
		{"2026/12/14 09:59:00 ***** LOG FILE OPENING *****", LogEvent{Kind: "session_start"}},
		{pre + "Closing game gracefully", LogEvent{Kind: "session_end"}},
	}
	for _, c := range cases {
		e := lp.Parse(c.line)
		if e == nil {
			t.Fatalf("not recognised: %q", c.line)
		}
		e.Time = ""
		if !reflect.DeepEqual(*e, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.line, *e, c.want)
		}
	}
	// Chat cannot fake events: the text follows a player's name, not the client prefix.
	for _, fake := range []string{
		pre + "#Troll: MainGuy has been slain.",
		pre + "@From Troll: X (Titan) is now level 100",
		"MainGuy has been slain.",
		pre + "#Troll: You have died 9999 times.",
		pre + "Troll: You have died 9999 times.",
		pre + ": You have died 99999999999 times.", // no number a character can have
		pre + "#Troll: Connected to fra.login.pathofexile2.com in 16ms.",
		pre + "Connecting to instance server at 1.2.3.4:6112", // a new area, not the login
	} {
		if e := lp.Parse(fake); e != nil {
			t.Errorf("fake line taken as %+v: %q", e, fake)
		}
	}
}

func TestPartialLanguagePack(t *testing.T) {
	// A pack that only knows deaths in German keeps English for everything else.
	p, err := LoadLogPatterns([]byte(`{"death": ["^[^\\[]*\\[[A-Z]+ Client \\d+\\] : (.+?) wurde getötet\\.\\s*$"]}`))
	if err != nil {
		t.Fatal(err)
	}
	lp, err := NewLogParser(p)
	if err != nil {
		t.Fatal(err)
	}
	if e := lp.Parse(pre + ": Hans wurde getötet."); e == nil || e.Character != "Hans" {
		t.Fatalf("German death: %+v", e)
	}
	if e := lp.Parse(pre + ": Hans (Monk) is now level 5"); e == nil || e.Level != 5 {
		t.Fatalf("English fallback: %+v", e)
	}
}

func TestLogTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Client.txt")
	write := func(s string, appendMode bool) {
		flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if appendMode {
			flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		f, _ := os.OpenFile(p, flag, 0o600)
		f.WriteString(s)
		f.Close()
	}
	tail := &LogTail{Path: p}
	write("line one\nline tw", false)
	lines, _ := tail.Read()
	if len(lines) != 1 || lines[0] != "line one" {
		t.Fatalf("first read: %q", lines)
	}
	write("o\nline three\n", true) // the game finishes the half line
	lines, _ = tail.Read()
	if len(lines) != 2 || lines[0] != "line two" || lines[1] != "line three" {
		t.Fatalf("second read: %q", lines)
	}
	if lines, _ = tail.Read(); len(lines) != 0 {
		t.Fatalf("nothing new: %q", lines)
	}
	write("new\n", false) // truncated: start over
	if lines, _ = tail.Read(); len(lines) != 1 || lines[0] != "new" {
		t.Fatalf("after truncate: %q", lines)
	}
}

func TestDurationSeconds(t *testing.T) {
	for text, want := range map[string]int64{
		"2 days, 1 hour, 0 minutes, and 5 seconds": 2*86400 + 3600 + 5,
		"3 hours":               3 * 3600,
		"1 minute and 1 second": 61,
	} {
		if got, ok := DurationSeconds(text); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", text, got, ok, want)
		}
	}
	if _, ok := DurationSeconds("a while"); ok {
		t.Error("nonsense understood")
	}
}

// Small things that only count, as version 1 counted them; chat cannot fake them; an achievement counts once.
func TestLogCounters(t *testing.T) {
	lp, err := NewLogParser(EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	pre := "2026/12/22 21:00:00 123456 abc [INFO Client 4242] "
	for line, want := range map[string][2]any{
		pre + ": 7 Items identified":                                 {"identified", int64(7)},
		pre + ": 1 Item identified":                                  {"identified", int64(1)},
		pre + ": Trade accepted.":                                    {"trades", int64(1)},
		pre + ": Collected a Simulacrum Key":                         {"keys", int64(1)},
		pre + ": Failed to apply item: wrong type":                   {"craftfail", int64(1)},
		pre + ": Not enough room for item.":                          {"invfull", int64(1)},
		pre + ": That door is locked.":                               {"locked", int64(1)},
		pre + ": Error: You can only Respawn at Checkpoint":          {"respawnerr", int64(1)},
		pre + ": Omen of Light in your inventory has been consumed":  {"omens", int64(1)},
		pre + "Abnormal disconnect: An unexpected disconnection":     {"disconnects", int64(1)},
		pre + "[LOADING SCREEN] (Hideout) Duration = 2.5 seconds":    {"loading_ms", int64(2500)},
		pre + "[WINDOW] Lost focus":                                  {"alttab", int64(1)},
		"2026/12/22 21:00:01 1 a [INFO Client 1] Achievement stored": {"achievements", int64(1)},
	} {
		e := lp.Parse(line)
		if e == nil || e.Kind != "count" || e.Text != want[0] || e.Value != want[1] {
			t.Errorf("%q: got %+v, want %v", line, e, want)
		}
	}
	for _, line := range []string{
		pre + "#Bob: Trade accepted.",                                // chat
		pre + "@From Bob: That is locked.",                           // chat
		pre + "#Bob: 9 Items identified",                             // chat
		"2026/12/22 21:00:01 1 a [INFO Client 1] Achievement stored", // the same achievement again
	} {
		if e := lp.Parse(line); e != nil {
			t.Errorf("%q counted: %+v", line, e)
		}
	}
}

// The mark tells a line that is read again from another one; the place for the next start is behind the last whole line.
func TestLineMarkAndPlace(t *testing.T) {
	l := "2026/12/23 10:00:00 2001 abc [INFO Client 1] : Hero has been slain."
	if m := LineMark(l); len(m) != 12 || m != LineMark(l+"\r\n") || m == LineMark(strings.Replace(l, "2001", "2002", 1)) {
		t.Fatalf("mark %q", m)
	}
	if LineMark("no time in front") != "" {
		t.Fatal("a line without a time has a mark")
	}
	path := filepath.Join(t.TempDir(), "Client.txt")
	tail := &LogTail{Path: path}
	for _, x := range []struct {
		add   string
		lines int
		place int64
	}{{"one\r\ntw", 1, 5}, {"o\r", 0, 5}, {"\nthree\n", 2, 16}} {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(x.add)
		f.Close()
		got, err := tail.Read()
		if err != nil || len(got) != x.lines || tail.Place() != x.place {
			t.Fatalf("after %q: %q, place %d (%v)", x.add, got, tail.Place(), err)
		}
	}
}

func TestLineTime(t *testing.T) {
	now := time.Date(2026, 12, 23, 18, 0, 0, 0, time.Local)
	for _, x := range []struct {
		line string
		want time.Time
	}{
		{"2026/12/23 10:00:05 2001 abc [INFO Client 1] : x", time.Date(2026, 12, 23, 10, 0, 5, 0, time.Local)},
		{"2026/12/24 10:00:05 2001 abc [INFO Client 1] : x", now}, // the clock was wrong then or is now
		{"2026/99/23 10:00:05 2001 abc", now},
		{"no time", now},
	} {
		if got := LineTime(x.line, now); !got.Equal(x.want) {
			t.Errorf("%q: %v, want %v", x.line, got, x.want)
		}
	}
}

// Who of the game talks: names with a space or a comma. Players, chat and the engine's own lines are nobody.
func TestSpeakers(t *testing.T) {
	lp, err := NewLogParser(EnglishLogPatterns)
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"Vorrik, The Infernal Engineer: Burn!":        "Vorrik, The Infernal Engineer",
		"The Raven: Kraa.":                            "The Raven",
		"Riona, Winter's Cackle: You will freeze.":    "Riona, Winter's Cackle",
		"Troll: The Raven: Kraa.":                     "",
		"#Troll: The Raven: Kraa.":                    "",
		"@From Troll: hello there: you":               "",
		": The Raven: Kraa.":                          "",
		"The Raven:":                                  "",
		"[SCENE] The Raven: Kraa.":                    "",
		"Selected Adapter: something":                 "",
		"Achievement stored successfully: The Raven:": "",
	} {
		got := ""
		if e := lp.Parse(pre + line); e != nil && e.Kind == "speak" {
			got = e.Character
		}
		if got != want {
			t.Errorf("%q: %q talks, want %q", line, got, want)
		}
	}
	if e := OtherLine(pre + "[SHADER] Delay: OFF"); e == nil || e.Kind != "line" || e.Time != "2026/12/14 10:00:00" {
		t.Errorf("any other line: %+v", e)
	}
	if e := OtherLine("   at the end of a message over two lines"); e != nil {
		t.Errorf("a line without a time: %+v", e)
	}
}
