package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHandleAppMove(t *testing.T) {
	a := testApp(t)
	oldMove, oldQuit := moveApp, quitMoved
	t.Cleanup(func() { moveApp, quitMoved = oldMove, oldQuit })
	quit := make(chan bool, 2)
	quitMoved = func(*app) { quit <- true }
	call := func() any {
		return a.handleAppMove(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/app-move", nil))
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("disk full"), "app.move_failed"},
		{errMoveFailed, "app.move_failed"},
		{fmt.Errorf("%w: a newer Crew", errMoveExists), "app.move_exists"},
	} {
		moveApp = func(string) error { return c.err }
		if m, _ := call().(map[string]string); m["error"] != c.want {
			t.Errorf("%v: %v, want %s", c.err, m, c.want)
		}
	}
	n := 0
	moveApp = func(string) error { n++; return nil }
	for range 2 { // a second press while the app is about to end
		if m, _ := call().(map[string]bool); !m["ok"] {
			t.Errorf("answer %v", m)
		}
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("the app does not end")
	}
	time.Sleep(700 * time.Millisecond)
	if n != 1 || len(quit) != 0 {
		t.Errorf("moved %d times, ended %d times", n, 1+len(quit))
	}
	moveRun.Unlock()
}
