package discordtest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// No program that is released contains the stand-in.
func TestInNoRelease(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "poecrew/cmd/poecrew-server", "poecrew/app/desktop").Output()
	if err != nil || !strings.Contains(string(out), "poecrew/server\n") {
		t.Fatalf("%v: %.200s", err, out)
	}
	if strings.Contains(string(out), "discordtest") {
		t.Error("the stand-in for Discord is part of a program")
	}
}

func TestPage(t *testing.T) {
	h := Handler()
	get := func(q string) *http.Response {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/oauth2/authorize?state=s1&redirect_uri=http://127.0.0.1:1/auth/callback"+q, nil))
		return w.Result()
	}
	r := get("")
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !strings.Contains(string(b), `name="state" value="s1"`) {
		t.Errorf("asks for a name: %d %s", r.StatusCode, b)
	}
	if to := get("&name=Anna").Header.Get("Location"); to != "http://127.0.0.1:1/auth/callback?code=QW5uYQ&state=s1" {
		t.Errorf("back with it: %s", to)
	}
}
