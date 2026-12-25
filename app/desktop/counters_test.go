package main

import (
	"path/filepath"
	"testing"
	"time"

	"poecrew/app/core"
)

// Counters add up and go out once with what is new; going away takes the pause back from play time; the
// longest pause goes out only when it grew.
func TestCounters(t *testing.T) {
	a := &app{settingsPath: filepath.Join(t.TempDir(), "settings.json"), set: &core.Settings{}}
	s := 15 * time.Second
	a.countLog(&core.LogEvent{Kind: "count", Text: "loading_ms", Value: 2500})
	a.countLog(&core.LogEvent{Kind: "count", Text: "trades", Value: 1})
	for i := 0; i < 8; i++ { // two minutes playing with mouse and keyboard
		a.playTimes(s, false, 0, s, 0, 0)
	}
	a.playTimes(s, true, 105*time.Second, 0, 0, 105*time.Second) // away: the 90 s before were no play
	e := a.takeCounters()
	want := map[string]int64{"loading_ms": 2500, "loading_n": 1, "trades": 1, "play_s": 30, "afk_s": 105, "input_kbm_s": 120}
	if e == nil || e.Kind != "counters" || len(e.Add) != len(want) || e.Max["afk_max_s"] != 105 {
		t.Fatalf("event: %+v", e)
	}
	for k, v := range want {
		if e.Add[k] != v {
			t.Errorf("%s = %d, want %d", k, e.Add[k], v)
		}
	}
	if e := a.takeCounters(); e != nil {
		t.Fatalf("sent twice: %+v", e)
	}
	a.playTimes(s, false, 0, 0, s, 105*time.Second) // a controller; the longest pause the same
	if e := a.takeCounters(); e == nil || e.Max != nil || e.Add["input_pad_s"] != 15 || e.Add["play_s"] != 15 {
		t.Fatalf("second: %+v", e)
	}
}
