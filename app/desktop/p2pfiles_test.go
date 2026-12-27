package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poecrew/media"
	"poecrew/p2p"
)

// TestP2PFileNames: a crew without a server takes every file name, as a server does: one letter, sixty Japanese ones
// (180 bytes, cut to what the crew document allows), and only an empty one not. A full store says so.
func TestP2PFileNames(t *testing.T) {
	a := testApp(t)
	if _, err := a.p2pAction("create", p2pIn{Crew: "Ohne Server", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.p2pStop)
	run := a.p2p
	if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.NoStandard = true; return nil }); err != nil { // three places free
		t.Fatal(err)
	}
	put := func(name, more string) string {
		return p2pMediaPut(run, "gif:tod100", name, "", strings.NewReader("GIF89a-test-content"+more))
	}
	for i, name := range []string{"1", strings.Repeat("死", 60), strings.Repeat("ä", 60)} {
		if code := put(name, strings.Repeat("x", i)); code != "" {
			t.Fatalf("%q: %s", name, code)
		}
	}
	if code := put(" ", "none"); code != "input.invalid" {
		t.Fatalf("no name: %q", code)
	}
	if code := put("4", "four"); code != "media.list_full" {
		t.Fatalf("a fourth GIF: %q", code)
	}
	// The same file again is refused, as by a server, also in place of itself; the entry keeps its name (looked at below).
	// In another list it is fine.
	same := func() io.Reader { return strings.NewReader("GIF89a-test-content") }
	doc, _ := run.node.Store.Doc()
	for key, it := range doc.Media {
		if it.Name == "1" {
			if code := p2pMediaPut(run, "gif:tod100", "Again", "", same()); code != "media.duplicate" {
				t.Fatalf("the same file again: %q", code)
			}
			if code := p2pMediaPut(run, "gif:tod100", "Again", key, same()); code != "media.duplicate" {
				t.Fatalf("the same file in place of itself: %q", code)
			}
		}
	}
	// Unless it was gone or damaged on this PC: adding it again is how the player brings it back.
	for key, it := range doc.Media {
		file := filepath.Join(run.node.Blobs.Dir, it.Sum)
		if it.Name != "1" {
			continue
		}
		for what, spoil := range map[string]func() error{"gone": func() error { return os.Remove(file) },
			"damaged": func() error { return os.WriteFile(file, []byte("GIF89a-something-else"), 0o600) }} {
			if err := spoil(); err != nil {
				t.Fatal(err)
			}
			if code := p2pMediaPut(run, "gif:tod100", "Again", "", same()); code != "" {
				t.Fatalf("a %s file added again: %q", what, code)
			}
			now, _ := run.node.Store.Doc()
			if b, err := os.ReadFile(file); err != nil || string(b) != "GIF89a-test-content" || len(now.Media) != len(doc.Media) || now.Media[key] != it {
				t.Fatalf("a %s file does not come back as it was: %v", what, err)
			}
		}
	}
	if code := p2pMediaPut(run, "gif:akt", "Good", "", same()); code != "" {
		t.Fatalf("the same file in another list: %q", code)
	}
	names := map[string]string{}
	for _, m := range run.node.Store.APIMedia(nil).Media {
		names[m.Name] = m.By
	}
	if len(names) != 4 || names["Good"] != "Anna" || names["1"] != "Anna" || names[strings.Repeat("死", 40)] != "Anna" || names[strings.Repeat("ä", 60)] != "Anna" {
		t.Fatalf("names: %v", names)
	}
	if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error {
		for k, it := range d.Media {
			it.Size = media.Default.QuotaBytes - 100
			d.Media = map[string]p2p.MediaItem{k: it}
			break
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code := p2pMediaPut(run, "gif:akt", "one more", "", strings.NewReader("GIF89a-test-content"+strings.Repeat("y", 100))); code != "media.quota" {
		t.Fatalf("a full store: %q", code)
	}
	if a.p2pState()["outdated"] != false || p2pErrCode(p2p.ErrNewer) != "p2p.outdated" {
		t.Fatal("too old for the crew: the page needs to know")
	}
}

// TestP2PTidy: what the crew deleted goes from this PC when the crew document changes, but not the player's own pictures,
// which only the settings name, and nothing while the app still passes on a crew that was left.
func TestP2PTidy(t *testing.T) {
	a := testApp(t)
	id, err := p2p.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_, _, blobs := a.p2pPaths()
	n, err := p2p.CreateCrew(id, "Ohne Server", "Anna", blobs, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run := a.p2pRunOf(n, false) // without its loop, which would tidy too
	a.p2p = run
	old := time.Now().Add(-48 * time.Hour)
	put := func(s string) string {
		sum, err := run.node.Blobs.Put([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		os.Chtimes(filepath.Join(run.node.Blobs.Dir, sum), old, old)
		return sum
	}
	a.set.P2PPic, a.set.DiscordPic = put("own"), put("discord")
	gone := put("deleted")
	run.tidied = 0
	a.ghost = &p2pRun{}
	a.p2pTidy(run)
	if !run.node.Blobs.Has(gone) {
		t.Fatal("tidied while a crew is passed on")
	}
	a.ghost = nil
	a.p2pTidy(run)
	if run.node.Blobs.Has(gone) || !run.node.Blobs.Has(a.set.P2PPic) || !run.node.Blobs.Has(a.set.DiscordPic) {
		t.Fatal("the deleted file has to go, the own pictures have to stay")
	}
	later := put("later")
	a.p2pTidy(run)
	if !run.node.Blobs.Has(later) {
		t.Fatal("tidied again without a change")
	}
	if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Name = "Neu"; return nil }); err != nil {
		t.Fatal(err)
	}
	a.p2pTidy(run)
	if run.node.Blobs.Has(later) {
		t.Fatal("not tidied after a change")
	}
}

// TestJoinWhileFilesLoad: the player is in the crew at once, and the crew's files come by themselves, one round after
// the other without the usual pause, also when one of them cannot be had from anybody.
func TestJoinWhileFilesLoad(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	anna, _, _ := mateCrew(t)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/blob/") {
			time.Sleep(300 * time.Millisecond)
		}
		anna.n.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	if _, err := anna.n.SetProfile(p2p.Profile{Name: "Anna", Addrs: []string{slow.URL}}); err != nil {
		t.Fatal(err)
	}
	var sums []string
	for i := range 6 {
		data := []byte("GIF89a-test-content" + strings.Repeat("x", i))
		sum, err := anna.n.Blobs.Put(data)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := anna.n.SetMedia("gif:none#"+sum[:12], &p2p.MediaItem{Sum: sum, Name: "x", Kind: "gif", Ext: "gif", Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		sums = append(sums, sum)
	}
	os.Remove(filepath.Join(anna.n.Blobs.Dir, sums[0]))
	code, err := anna.n.MakeInvite("", time.Hour, []string{slow.URL})
	if err != nil {
		t.Fatal(err)
	}
	a := player(t)
	t0 := time.Now()
	a.do(t, "join", p2pIn{Code: code, Name: "Cleo", Consent: true})
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("in after %v: the join waited for the files", d)
	}
	var reached time.Duration
	for {
		a.p2p.mu.Lock()
		if reached == 0 && a.p2p.reached > 0 {
			reached = time.Since(t0)
		}
		a.p2p.mu.Unlock()
		have := 0
		for _, sum := range sums[1:] {
			if a.p2p.node.Blobs.Has(sum) {
				have++
			}
		}
		if have == 5 && reached > 0 {
			break
		}
		if time.Since(t0) > 15*time.Second {
			t.Fatalf("%d of 5 files, reached after %v", have, reached)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if all := time.Since(t0); reached > all-500*time.Millisecond {
		t.Fatalf("shown as connected after %v, with the files after %v", reached, all)
	}
}

// The overlay gets a song with its real type, also one without an ID3 header (cut by the app).
func TestBlobType(t *testing.T) {
	a := testApp(t)
	frame := append([]byte{0xFF, 0xFB, 0x90, 0x00}, make([]byte, 413)...) // 128 kbit/s, 44.1 kHz
	sum, err := a.mediaCache().blobs.Put(bytes.Repeat(frame, 20))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/p2p-blob/"+sum, nil)
	r.SetPathValue("sum", sum)
	r.Header.Set("X-PoeCrew-UI", a.secret)
	w := httptest.NewRecorder()
	a.handleP2PBlob(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
	}
}
