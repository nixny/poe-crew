package media

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The list of what the app brings along: every file once, in a list of its kind, with all a page has to say about it.
func TestStdList(t *testing.T) {
	free := map[string]bool{"CC0-1.0": true, "public-domain": true, "CC-BY-3.0": true, "CC-BY-4.0": true}
	sum := regexp.MustCompile(`^[0-9a-f]{64}$`)
	in, seen := map[string]int{}, map[string]bool{}
	for _, it := range stdItems {
		in[it.List]++
		if it.Kind == "" || seen[it.ID] || !stdID.MatchString(it.ID) || !sum.MatchString(it.Sum) || StdOf(it.Ref()) != it || StdPlace(nil, it) != it.List {
			t.Errorf("%s: %+v", it.ID, it)
		}
		if seen[it.ID] = true; !free[it.Licence] || it.Author == "" || !strings.HasPrefix(it.Source, "https://") || it.Title["de"] == "" || it.Title["en"] == "" {
			t.Errorf("%s: licence, author, source or title: %+v", it.ID, it)
		}
	}
	if len(seen) != len(stdByID) || len(seen) == 0 {
		t.Errorf("%d in the lists, %d files", len(seen), len(stdByID))
	}
	for slot, n := range in {
		l, ok := ListOf(slot)
		if !ok || l.Max > 0 && n > l.Max || l.Mode == Playlist && n < 10 || l.Mode == One && n > 1 { // ten clips at least (nixny, 27.12.)
			t.Errorf("%s has %d", slot, n)
		}
	}
	for _, ref := range []string{"", "fs-719053", "std:", "std:nope", strings.Repeat("a", 64)} {
		if StdOf(ref) != nil {
			t.Errorf("%q is a standard file", ref)
		}
	}
}

func stdInList(changed map[string]string, slot string) (ids []string) {
	for at, it := range StdIn(changed) {
		if at == slot {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

// Standard files make room for the crew's own, are taken out and put back, and never take a place that is not free.
func TestStdPlaces(t *testing.T) {
	const stage, other = "gif:tod100", "gif:tod400"
	own := map[string]int{}
	count := func(slot string) int { return own[slot] }
	home := stdInList(nil, stage)
	if len(home) != 3 || GifRoom(stage, 0, nil, false) != 0 || GifRoom(stage, 1, nil, true) != 2 || GifRoom(NoPlace, 99, nil, false) < 99 || GifRoom("song_good", 99, nil, false) < 99 {
		t.Fatalf("fresh crew: %v", home)
	}
	if got := SettleStd(nil, count); len(got) != 0 {
		t.Fatalf("a fresh crew has changes: %v", got)
	}
	own[stage], own["song_milestone"] = 2, 1 // an own song for the 69th pushes nothing out: it plays instead
	before := map[string]string{home[0]: ""}
	got := SettleStd(before, count)
	if len(before) != 1 || len(stdInList(got, stage)) != 1 || stdInList(got, stage)[0] != home[1] || len(stdInList(got, "song_milestone")) != 1 || len(got) != 2 {
		t.Fatalf("two of the crew's own: %v", got)
	}
	if again := SettleStd(got, count); !maps.Equal(again, got) {
		t.Fatalf("settled twice: %v", again)
	}
	for what, c := range map[string]struct {
		ids  []string
		out  bool
		slot string
		err  error
	}{
		"back into a full stage": {ids: []string{home[2]}, err: ErrListFull}, "nobody knows it": {ids: []string{home[1], "nope"}, out: true, err: ErrInput}, "a sound in a stage": {ids: stdInList(nil, "death_random")[:1], slot: other, err: ErrInput},
		"a GIF in no stage": {ids: home[:1], slot: NoPlace, err: ErrInput}, "a GIF in a song list": {ids: home[:1], slot: "song_death", err: ErrInput},
	} {
		if m, err := ChangeStd(got, c.ids, c.out, c.slot, count); err != c.err || !maps.Equal(m, got) {
			t.Errorf("%s: %v %v", what, err, m)
		}
	}
	free := GifRoom(other, 0, got, false)
	if free != 1 {
		t.Fatalf("room at %s: %d", other, free)
	}
	m, err := ChangeStd(got, home[2:], false, other, count)
	if err != nil || m[home[2]] != other || len(stdInList(m, other)) != 3 || GifRoom(other, 0, m, false) != 0 {
		t.Fatalf("into another stage: %v %v", err, m)
	}
	if m, err = ChangeStd(m, home[2:], false, other, count); err != nil { // where it is already
		t.Fatalf("again: %v", err)
	}
	own[stage] = 0
	if m, err = ChangeStd(m, home, false, "", count); err != nil || len(stdInList(m, stage)) != 3 || len(m) != 0 { // home: no change left
		t.Fatalf("all back home: %v %v", err, m)
	}
	list := stdInList(nil, "streak:std-no")
	if m, err = ChangeStd(m, list[:2], true, "", count); err != nil || len(stdInList(m, "streak:std-no")) != len(list)-2 {
		t.Fatalf("two clips out: %v", err)
	}
	if m, err = ChangeStd(m, list, false, "", count); err != nil || fmt.Sprint(stdInList(m, "streak:std-no")) != fmt.Sprint(list) {
		t.Fatalf("back in their old order: %v", err)
	}
	if !ValidStd(m) || !ValidStd(map[string]string{"later-1": "gif:later"}) || ValidStd(map[string]string{"A b": ""}) || ValidStd(map[string]string{"a": strings.Repeat("x", 81)}) {
		t.Error("what a crew document may hold")
	}
}

// The GIFs of the two old pools: the oldest first, one to each stage of their half in turn, three each at most, the rest
// without a place. What is in a stage already stays and counts.
func TestSettleGifs(t *testing.T) {
	var l []GifAt
	for i := range 20 {
		l = append(l, GifAt{Key: fmt.Sprintf("b%02d", i), Slot: "gif_bad", Created: int64(100 - i)}, GifAt{Key: fmt.Sprintf("g%02d", i), Slot: "gif_level", Created: 5})
	}
	l = append(l, GifAt{Key: "there", Slot: "gif:tod100", Created: 200}, GifAt{Key: "newer", Slot: "gif:later"}, GifAt{Key: "song", Slot: "song_good"})
	to := SettleGifs(l)
	n := map[string]int{}
	for _, slot := range to {
		n[slot]++
	}
	if len(to) != 40 || n[NoPlace] != 3+2 || n["gif:tod100"] != 2 || n["gif:tod400"] != 3 || n["gif:serie"] != 3 || to["there"] != "" {
		t.Fatalf("%v", n)
	}
	// b19 is the oldest. The first round passes over nothing but the stage that has one.
	for key, want := range map[string]string{"b19": "gif:tod400", "b18": "gif:tod700", "b15": "gif:crew250", "b14": "gif:tod100", "g00": "gif:level15", "g05": "gif:serie", "g06": "gif:level15", "b00": NoPlace, "g19": NoPlace} {
		if to[key] != want {
			t.Errorf("%s goes to %s, want %s", key, to[key], want)
		}
	}
	if len(SettleGifs([]GifAt{{Key: "a", Slot: "gif:akt"}})) != 0 {
		t.Error("nothing to settle, and something moves")
	}
}

// Three switches for what the app brings along, and the one from before for all of it.
func TestStdOff(t *testing.T) {
	var o StdOff
	step := func(part string, off bool, want ...string) {
		t.Helper()
		var err error
		if o, err = o.Set(part, off); err != nil || !slices.Equal(o, want) || o.All() != (len(want) == 3) || !ValidStdOff(o) {
			t.Fatalf("%q off %v: %v %v, want %v", part, off, o, err, want)
		}
	}
	step(StdSounds, true, StdSounds)
	step(StdSounds, true, StdSounds)
	step(StdGifs, true, StdGifs, StdSounds)
	step(StdLines, true, StdGifs, StdLines, StdSounds)
	step(StdGifs, false, StdLines, StdSounds)
	step("", true, StdGifs, StdLines, StdSounds)
	step("", false)
	if to, err := o.Set("titles", true); err != ErrInput || len(to) != 0 {
		t.Errorf("an unknown part: %v %v", to, err)
	}
	if !o.Settled(true).All() || len(o.Settled(false)) != 0 || !(StdOff{StdGifs}).Settled(true).All() || len((StdOff{StdGifs}).Settled(false)) != 1 {
		t.Error("the switch from before")
	}
	if o.List() == nil || ValidStdOff(StdOff{""}) || !ValidStdOff(StdOff{"of-a-later-version"}) {
		t.Error("list or check")
	}
}
