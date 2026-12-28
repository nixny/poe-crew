package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
			w.Write([]byte(`{"api":2,"discord":false}`))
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

// The code from the browser signs in and ends the wait for that browser: nothing of the login that waited comes back
// afterwards, and a new one can start at once. A wait that runs out says so, and not that the server is away. (Both
// found by the Mac session, 28.12.: "no connection" stood over a player who was signed in.)
func TestCodeEndsTheWaitingLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v2/app/exchange" {
			w.Write([]byte(`{"token":"T1"}`))
			return
		}
		w.Write([]byte(`{"api":2,"discord":true}`))
	}))
	defer srv.Close()
	opened := make(chan string, 4)
	old, oldWait := openBrowser, loginWait
	openBrowser = func(u string) error { opened <- u; return nil }
	defer func() { openBrowser, loginWait = old, oldWait }()

	a := testApp(t)
	a.set.Server = srv.URL
	login := func() {
		t.Helper()
		if got, _ := a.handleLogin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/login", nil)).(map[string]string); got["error"] != "" {
			t.Fatalf("login: %v", got)
		}
		<-opened
	}
	now := func() (bool, string, string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.loggingIn, a.set.Token, a.lastErr
	}

	loginWait = time.Minute
	login()
	if got, _ := a.handleCode(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/code", strings.NewReader(`{"code":"X"}`))).(map[string]string); got["error"] != "" {
		t.Fatalf("code: %v", got)
	}
	if busy, tok, e := now(); busy || tok != "T1" || e != "" {
		t.Fatalf("after the code: waiting %v, token %q, error %q", busy, tok, e)
	}

	// A new login right after it: the ended one, still on its way out, does not end this one's wait.
	login()
	time.Sleep(200 * time.Millisecond)
	if busy, _, e := now(); !busy || e != "" {
		t.Fatalf("the new login: waiting %v, error %q", busy, e)
	}
	a.handleLoginCancel(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/login/cancel", nil))
	if busy, tok, e := now(); busy || tok != "T1" || e != "" {
		t.Fatalf("after cancel: waiting %v, token %q, error %q", busy, tok, e)
	}

	loginWait = 100 * time.Millisecond
	login()
	for i := 0; ; i++ {
		busy, _, e := now()
		if !busy {
			if e != "auth.expired" {
				t.Fatalf("a wait that ran out says %q", e)
			}
			break
		}
		if i > 500 {
			t.Fatal("still waiting long after the time was up")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
