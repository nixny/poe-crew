package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A death while somebody who is set up runs the assistant again counts where the player ends up: the old place after
// "Cancel", the new one after "Finish". The log was skipped while the assistant was open, so such a death was counted
// nowhere (found by the Windows session, 26.12.).
func TestDeathWhileTheAssistantSwitches(t *testing.T) {
	for _, end := range []string{"cancel", "finish"} {
		t.Run(end, func(t *testing.T) {
			old, other := newEventServer(t), newEventServer(t)
			a := queueApp(t, old)
			gameLog := filepath.Join(filepath.Dir(a.settingsPath), "Client.txt")
			if err := os.WriteFile(gameLog, []byte("2026/12/26 10:00:00 1000 abc [INFO Client 1] : hello\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			st, _ := os.Stat(gameLog)
			a.set.LogPath, a.set.LogFile, a.set.LogOffset = gameLog, gameLog, st.Size()
			a.save()
			go a.eventLoop()
			die := func(sec int) {
				addTo(t, gameLog, fmt.Sprintf("2026/12/26 10:00:%02d %d abc [INFO Client 1] : Hero has been slain.\n", sec, 2000+sec))
			}
			counted := func(e *eventServer) int {
				e.mu.Lock()
				defer e.mu.Unlock()
				return e.deaths // only they: a "login" of the app's own stands before the first (withLogins)
			}
			wait := func(what string, ok func() bool) {
				t.Helper()
				for i := 0; i < 80 && !ok(); i++ {
					time.Sleep(100 * time.Millisecond)
				}
				if !ok() {
					t.Fatalf("%s: old place %d, other place %d, waiting %v", what, counted(old), counted(other), waiting(a))
				}
			}

			// Before the assistant a death counts where the player is.
			die(1)
			wait("before the assistant", func() bool { return counted(old) == 1 })

			// The assistant is run again and points the app to another server: the log waits, before and after that.
			a.handleWizardBegin(httptest.NewRecorder(), postJSON("/api/wizard/begin", "{}"))
			die(2)
			time.Sleep(2500 * time.Millisecond)
			a.mu.Lock()
			a.set.Server, a.me = other.srv.URL, nil
			a.save()
			a.mu.Unlock()
			die(3)
			time.Sleep(2500 * time.Millisecond)
			if counted(old) != 1 || counted(other) != 0 {
				t.Fatalf("while the assistant is open: old place %d, other place %d", counted(old), counted(other))
			}

			if end == "cancel" {
				a.handleWizardUndo(httptest.NewRecorder(), postJSON("/api/wizard/undo", "{}"))
				a.mu.Lock()
				a.set.Overlay, a.set.OverlayAnyTime = true, true // awake without the game, as before
				a.mu.Unlock()
				wait("after Cancel", func() bool { return counted(old) == 3 })
				die(4) // and the one after it is not taken for known
				wait("the next one after Cancel", func() bool { return counted(old) == 4 })
				if counted(other) != 0 {
					t.Fatalf("the other place counted %d", counted(other))
				}
				old.mu.Lock()
				got := slices.Clone(old.got)
				old.mu.Unlock()
				if !slices.IsSorted(got) || len(slices.Compact(slices.Clone(got))) != len(got) {
					t.Fatalf("numbers at the old place: %v", got)
				}
				return
			}
			a.handleWizardDone(httptest.NewRecorder(), postJSON("/api/wizard/done", "{}"))
			wait("after Finish", func() bool { return counted(other) == 2 })
			if counted(old) != 1 {
				t.Fatalf("the old place counted %d", counted(old))
			}
		})
	}
}
