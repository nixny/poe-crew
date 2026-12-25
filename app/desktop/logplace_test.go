package main

import (
	"testing"

	"poecrew/app/core"
	"poecrew/p2p"
)

// The place in the game log follows the crew's copy (events.go): it moves on only when everything the log said up
// to it is in the copy on disk.
func TestLogPlaceWaitsForTheCrewCopy(t *testing.T) {
	a := testApp(t)
	a.set.LogOffset = 10
	run := &p2pRun{}
	place := func() int64 {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.set.LogOffset
	}
	// Recorded, the copy not written yet.
	run.dirty = true
	if a.logRead(run, 50) || place() != 10 || run.logTo != 50 {
		t.Fatalf("moved before the copy was written: place %d, read to %d", place(), run.logTo)
	}
	// The copy is being written.
	run.dirty, run.saving = false, true
	if a.logRead(run, 60) || place() != 10 {
		t.Fatal("moved while the copy was being written")
	}
	// Written: the place follows and is on disk at once.
	a.logKept(60)
	if saved, err := core.LoadSettings(a.settingsPath); err != nil || saved.LogOffset != 60 {
		t.Fatalf("the place was not written with the copy: %v", err)
	}
	a.logKept(0) // nothing read for this copy: nothing changes
	if place() != 60 {
		t.Fatal("an empty place was taken")
	}
	// Nothing waits: the place simply follows, and something that counts makes the loop write it.
	run.saving = false
	owed := true
	a.logPlace(run, 70, &owed)
	if saved, err := core.LoadSettings(a.settingsPath); err != nil || saved.LogOffset != 70 || owed {
		t.Fatalf("the place was not written though something that counts was owed: %v", err)
	}
}

// A death, and the app ends hard a moment later (found by the Mac session: four seconds after the death the place
// in the log was not on disk yet, the next start read the line again and the death counted twice). What is on disk
// must fit together at any moment: the place past the death only when the copy has the death.
func TestHardEndAfterADeathReadsNoLineTwice(t *testing.T) {
	a := ghostApp(t)
	run := a.p2pNow()
	_, storePath, _ := a.p2pPaths()
	onDisk := func() (place int64, deaths int) { // the place first: the copy is written before it
		if s, err := core.LoadSettings(a.settingsPath); err == nil {
			place = s.LogOffset
		}
		if st, err := p2p.LoadStore(storePath); err == nil {
			for _, f := range st.Feed(50) {
				if f.Type == "death" {
					deaths++
				}
			}
		}
		return place, deaths
	}
	a.plays("Anni")
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Anni"})
	owed := true
	waitFor(t, "the place in the log on disk", func() bool {
		a.logPlace(run, 500, &owed) // what the log loop does every second
		place, deaths := onDisk()
		if place == 500 && deaths != 1 {
			t.Fatalf("the place is past the death, the copy on disk has %d deaths", deaths)
		}
		return place == 500
	})
	// The next start goes on from there: the line with the death is behind it.
	if s, err := core.LoadSettings(a.settingsPath); err != nil || s.LogOffset != 500 {
		t.Fatalf("place on disk: %v", err)
	}
	// A clean end takes along what the loop has read since: the place goes with the copy.
	a.p2pEvent(&core.LogEvent{Kind: "death", Character: "Anni"})
	a.logRead(run, 900)
	a.p2pStop()
	a.mu.Lock()
	a.save() // as quit does
	a.mu.Unlock()
	if place, deaths := onDisk(); place != 900 || deaths != 2 {
		t.Fatalf("after a clean end: place %d, %d deaths on disk", place, deaths)
	}
}
