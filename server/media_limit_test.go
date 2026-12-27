package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A whole playlist at once is no misuse (24 sounds were too many until 24.12.); the crew's limit per hour counts, and
// alone on the own computer there is none.
func TestUploadLimit(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	send := func(u *user, head map[string]string, i int) any {
		h := map[string]string{"Content-Type": "audio/mpeg"}
		for k, v := range head {
			h[k] = v
		}
		_, m := u.do("POST", fmt.Sprintf("/api/v2/crew/media?kind=sound&slot=streak:Lang&name=Clip+%d", i), bytes.NewReader(append(fakeMP3(20), byte(i), byte(i>>8))), h)
		return m["error"]
	}
	if DefaultLimits.UploadsPerHour < 100 {
		t.Fatalf("%d uploads per hour: too few for the playlists", DefaultLimits.UploadsPerHour)
	}
	ts.s.lim.UploadsPerHour = 40
	for i := range 41 {
		if err := send(anna, nil, i); (err == nil) != (i < 40) || i == 40 && err != "media.upload_limit" {
			t.Fatalf("upload %d: %v", i+1, err)
		}
	}

	solo := newTestServer(t)
	solo.s.cfg.Addr = "127.0.0.1:9999"
	if err := solo.s.soloSetup(); err != nil {
		t.Fatal(err)
	}
	solo.s.lim.UploadsPerHour = 5
	key, _ := os.ReadFile(filepath.Join(solo.s.cfg.DataDir, "solo.key"))
	me := &user{t: t, ts: solo, c: &http.Client{}}
	_, m := me.post("/auth/solo", map[string]any{"key": strings.TrimSpace(string(key)), "for": "app", "name": "Anna"})
	bearer := map[string]string{"Authorization": "Bearer " + m["token"].(string)}
	for i := range 310 {
		if err := send(me, bearer, i); err != nil {
			t.Fatalf("alone, upload %d: %v", i+1, err)
		}
	}
	if b, _ := json.Marshal(solo.s.st.Crews); strings.Contains(string(b), `"uploads"`) {
		t.Error("alone nobody counts uploads")
	}
}

// In a full store a file can still be replaced by one that is not bigger, and so can the one of a list that holds one;
// what goes makes the room (found by the Mac session, 24.12.).
func TestReplaceInAFullStore(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	put := func(list string, frames, n int, replaces any) (id, code any) {
		_, m := anna.do("POST", fmt.Sprintf("/api/v2/crew/media?kind=song&slot=%s&name=Song&replaces=%v", list, replaces),
			bytes.NewReader(append(fakeMP3(frames), byte(n))), map[string]string{"Content-Type": "audio/mpeg"})
		return m["id"], m["error"]
	}
	want := func(what string, code, want any, files int) {
		t.Helper()
		ts.s.mu.Lock()
		defer ts.s.mu.Unlock()
		cr, sum := ts.s.st.crewOf(ts.s.st.Accounts[anna.id]), int64(0)
		for _, m := range ts.s.st.Media {
			sum += m.Size
		}
		if code != want || len(ts.s.st.Media) != files || cr.MediaBytes != sum {
			t.Fatalf("%s: %v, %d files, %d of %d bytes", what, code, len(ts.s.st.Media), cr.MediaBytes, sum)
		}
	}
	first, code := put("song_good", 100, 1, "")
	want("the first", code, nil, 1)
	_, code = put("song_milestone", 100, 2, "")
	want("the 69th death's", code, nil, 2)
	ts.s.mu.Lock()
	ts.s.lim.MediaQuotaBytes = 2 * int64(len(fakeMP3(100))+1)
	ts.s.mu.Unlock()
	_, code = put("song_good", 100, 3, "")
	want("one more", code, "media.quota", 2)
	_, code = put("song_good", 101, 4, first)
	want("a bigger one in its place", code, "media.quota", 2)
	_, code = put("song_good", 100, 5, first)
	want("in its place", code, nil, 2)
	only, code := put("song_milestone", 100, 6, "")
	want("into a list that holds one", code, nil, 2)
	anna.must("/api/v2/crew/media/update", map[string]any{"id": only, "slot": "song_milestone", "name": "New"})
	want("a new name where it is", nil, nil, 2)
	_, code = put("song_milestone", 101, 7, "")
	want("a bigger one into it", code, "media.quota", 2)
}

// An animated picture may have 10 MB (25.12.), a song 4: each has its own limit, although all come to one address.
func TestLargestUpload(t *testing.T) {
	ts := newTestServer(t)
	anna := ts.crewWith("Anna")[0]
	gif := append([]byte("GIF89a"), make([]byte, 10<<20-6)...)
	for _, x := range []struct {
		what, kind, slot string
		data             []byte
		want             any
	}{
		{"a GIF of 10 MB", "gif", "gif:tod400", gif, nil},
		{"a larger one", "gif", "gif:tod400", append(gif, 0), "file.too_big"},
		{"a song over 4 MB", "song", "song_good", append(fakeMP3(100), make([]byte, 4<<20)...), "file.too_big"},
	} {
		_, m := anna.do("POST", "/api/v2/crew/media?kind="+x.kind+"&slot="+x.slot+"&name=X", bytes.NewReader(x.data), map[string]string{"Content-Type": "application/octet-stream"})
		if m["error"] != x.want {
			t.Errorf("%s: %v", x.what, m["error"])
		}
	}
}
