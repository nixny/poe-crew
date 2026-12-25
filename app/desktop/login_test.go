package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A server without Discord is refused at once, and a Discord login that waits for the browser can be cancelled:
// the app must never hang on a login nobody can finish.
func TestLoginRefusedWithoutDiscordAndCancellable(t *testing.T) {
	discord := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if discord {
			w.Write([]byte(`{"api":2,"discord":true}`))
		} else {
			w.Write([]byte(`{"api":2,"discord":false,"dev_login":true}`))
		}
	}))
	defer srv.Close()
	opened := make(chan string, 1)
	old := openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	defer func() { openBrowser = old }()

	a := testApp(t)
	a.set.Server = srv.URL
	call := func() map[string]string {
		got, _ := a.handleLogin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/login", nil)).(map[string]string)
		return got
	}
	if got := call(); got["error"] != "login.no_discord" {
		t.Fatalf("without Discord: %v", got)
	}
	if a.loggingIn {
		t.Fatal("still logging in after the refusal")
	}

	discord = true
	if got := call(); got["error"] != "" {
		t.Fatalf("with Discord: %v", got)
	}
	<-opened
	a.handleLoginCancel(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/login/cancel", nil))
	for i := 0; i < 100; i++ {
		a.mu.Lock()
		busy, errText := a.loggingIn, a.lastErr
		a.mu.Unlock()
		if !busy {
			if errText != "" {
				t.Fatalf("cancel left an error: %q", errText)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("login still waiting after cancel")
}
