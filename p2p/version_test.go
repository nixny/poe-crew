package p2p

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Two apps with different versions of the exchange: each learns which of them is the older one. It is neither "nobody is
// there" nor "the crew does not let you in" (asked by the Mac session, 24.12.).
func TestOtherVersion(t *testing.T) {
	a, b, _ := crewOfThree(t)
	for theirs, want := range map[string]error{fmt.Sprint(protocol + 1): ErrNewer, fmt.Sprint(protocol - 1): ErrOlder, "": ErrOlder} {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // Ben's app, had it that version
			if r.Header.Get(headerProto) == theirs {
				t.Error("the same version")
			}
			if theirs != "" {
				w.Header().Set(headerProto, theirs)
			}
			http.Error(w, "whatever it says", http.StatusUpgradeRequired)
		}))
		err := a.n.Sync(t.Context(), other.URL)
		if !errors.Is(err, want) || Refused(err) || SaysRemoved(err) {
			t.Errorf("version %q, exchange: %v", theirs, err)
		}
		code, _ := a.n.MakeInvite("Dora", time.Hour, []string{other.URL})
		if _, err := JoinCrew(t.Context(), newIdentity(t), code, "Dora", blobs(t), nil, t0); !errors.Is(err, want) {
			t.Errorf("version %q, joining: %v", theirs, err)
		}
		code, _ = a.n.MakeInvite("Dora", time.Hour, []string{other.URL, a.srv.URL})
		if _, err := JoinCrew(t.Context(), newIdentity(t), code, "Dora", blobs(t), nil, t0); err != nil {
			t.Errorf("version %q, joining where the next one can help: %v", theirs, err)
		}
		other.Close()

		// The other way round: what asks here with another version hears this one's, before anything else is looked at.
		req, _ := http.NewRequest("POST", b.srv.URL+pathPrefix+"pull", strings.NewReader("anything"))
		if theirs != "" {
			req.Header.Set(headerProto, theirs)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUpgradeRequired || resp.Header.Get(headerProto) != fmt.Sprint(protocol) {
			t.Errorf("version %q asks: %s, %q", theirs, resp.Status, resp.Header.Get(headerProto))
		}
	}
	mustSync(t, a, b)
}

// Not everybody in the code is there. Whoever joins is let in by the one who is, however many before them never answer;
// and if nobody lets them in, they read what an app said, not that the next one is away (found by the design session).
func TestJoinSomeAway(t *testing.T) {
	a, _, _ := crewOfThree(t)
	away := func(w http.ResponseWriter, r *http.Request) { // reads on, so that it notices when the other side gives up
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}
	says := func(code int, msg string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Error(w, msg, code) }
	}
	at := func(h http.HandlerFunc) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	const gone = "http://127.0.0.1:1"
	old, full, strange := at(says(http.StatusUpgradeRequired, "")), at(says(http.StatusForbidden, "the crew is full")), at(says(http.StatusNotFound, "what?"))
	join := func(peers ...string) error {
		code, err := a.n.MakeInvite("Dora", time.Hour, peers)
		if err != nil {
			t.Fatal(err)
		}
		_, err = JoinCrew(t.Context(), newIdentity(t), code, "Dora", blobs(t), nil, t0)
		return err
	}
	for name, peers := range map[string][]string{"first": {old, gone}, "last": {gone, old}, "before a stranger": {old, strange}, "after one": {strange, old}} {
		if err := join(peers...); !errors.Is(err, ErrOlder) {
			t.Errorf("an older app %s: %v", name, err)
		}
	}
	if err := join(strange, full, gone); err == nil || !strings.Contains(err.Error(), "the crew is full") {
		t.Errorf("a full crew: %v", err)
	}
	if err := join(old, gone, a.srv.URL); err != nil {
		t.Errorf("the last one lets them in: %v", err)
	}

	defer func(d time.Duration) { lookTime = d }(lookTime)
	lookTime = 50 * time.Millisecond
	code, _ := a.n.MakeInvite("Emil", time.Hour, []string{at(away), at(away), at(away), a.srv.URL})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := JoinCrew(ctx, newIdentity(t), code, "Emil", blobs(t), &http.Client{Timeout: time.Second}, t0); err != nil {
		t.Errorf("three of the crew never answer, the fourth does: %v", err)
	}
}
