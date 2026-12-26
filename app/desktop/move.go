package main

// "Move to Applications" (nixny, 26.12.: "gibt es keine dmg datei die dafür sorgt das die bei mac richtig liegt?" and
// "beides, knopf direkt in test.6 mit rein"): a Mac app started where it was unpacked can neither update itself nor
// start at login (appCopy). One press puts it where it belongs and starts it there. The system's part is
// move_darwin.go; Windows has no such place and never shows the button.

import (
	"errors"
	"log"
	"net/http"
	"sync"
	"time"
)

var (
	errMoveFailed = errors.New("the app cannot be moved")
	errMoveExists = errors.New("another app is there already")

	// moveApp puts the app where it belongs and starts it there as soon as this one has ended. After an error nothing
	// has changed and the app goes on as it was.
	moveApp = func(version string) error { return errMoveFailed }
	// quitMoved ends this app after that (a variable for the tests).
	quitMoved = func(a *app) { a.quit() }

	moveRun sync.Mutex
)

// handleAppMove: errors are app.move_failed and app.move_exists (an app of that name that must not be replaced:
// another one, or a newer Crew). After "ok" this app ends and the moved one opens its window; settings and data are
// not touched. A second press meanwhile changes nothing.
func (a *app) handleAppMove(w http.ResponseWriter, r *http.Request) any {
	if !moveRun.TryLock() {
		return map[string]bool{"ok": true}
	}
	if err := moveApp(a.version); err != nil {
		moveRun.Unlock()
		log.Printf("move: %v", err)
		if errors.Is(err, errMoveExists) {
			return map[string]string{"error": "app.move_exists"}
		}
		return map[string]string{"error": "app.move_failed"}
	}
	log.Printf("move: done, ending so that the moved app can start")
	go func() { // the page gets its answer first; the lock stays taken
		time.Sleep(500 * time.Millisecond)
		quitMoved(a)
	}()
	return map[string]bool{"ok": true}
}
