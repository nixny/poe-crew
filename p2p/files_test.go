package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"poecrew/media"
)

// asked is an app's address that counts which files were asked for there, in that order, and can keep one waiting.
type asked struct {
	url  string
	mu   sync.Mutex
	sums []string
	slow string
	wait time.Duration
}

func listen(t *testing.T, p *peer) *asked {
	l := &asked{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, sum, ok := strings.Cut(r.URL.Path, "/blob/"); ok {
			l.mu.Lock()
			l.sums = append(l.sums, sum)
			slow := l.slow == "all" || l.slow == sum
			l.mu.Unlock()
			time.Sleep(l.wait)
			if slow {
				<-r.Context().Done() // too slow for the time there is
				return
			}
		}
		p.n.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	l.url = srv.URL
	return l
}

// took returns what was asked for since the last time.
func (l *asked) took() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.sums
	l.sums = nil
	return s
}

// songs places n songs in the crew and returns their fingerprints in the order they are asked for.
func songs(t *testing.T, a *peer, n int) []string {
	t.Helper()
	sums := map[string]bool{}
	for i := range n {
		data := fakeMP3(200 + i)
		sum, err := a.n.Blobs.Put(data)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.n.SetMedia("song_good#"+sum[:12], &MediaItem{Sum: sum, Name: "x", Kind: "song", Ext: "mp3", Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		sums[sum] = true
	}
	return sortedKeys(sums)
}

func drop(t *testing.T, p *peer, sum string) {
	t.Helper()
	if err := os.Remove(filepath.Join(p.n.Blobs.Dir, sum)); err != nil {
		t.Fatal(err)
	}
}

// TestFileMissingAtBoth: the creator is away and two members lack the same file. They did talk to each other, and the
// files one of them has reach the other all the same.
func TestFileMissingAtBoth(t *testing.T) {
	a, b, c := crewOfThree(t)
	s := songs(t, a, 3)
	mustSync(t, b, a)
	drop(t, b, s[0])
	who, err := c.n.SyncWho(context.Background(), b.srv.URL)
	if err != nil || who != b.n.ID.ID() {
		t.Fatalf("Ben counts as away: %q, %v", who, err)
	}
	c.n.Files(context.Background(), b.srv.URL)
	if c.n.Blobs.Has(s[0]) || !c.n.Blobs.Has(s[1]) || !c.n.Blobs.Has(s[2]) {
		t.Fatal("a file nobody has holds up the others")
	}
	mustSync(t, b, a)
	mustSync(t, c, b)
	if !c.n.Blobs.Has(s[0]) {
		t.Fatal("the file does not come once Ben has it")
	}
}

// TestDamagedFile: a file that is not what its fingerprint says is never handed on or played. It counts as missing,
// and comes back: from somebody who has it, or when the player adds it once more.
func TestDamagedFile(t *testing.T) {
	a, b, c := crewOfThree(t)
	s := songs(t, a, 2)
	mustSync(t, b, a)
	right, _ := a.n.Blobs.Get(s[0])
	damage := func() {
		if err := os.WriteFile(filepath.Join(a.n.Blobs.Dir, s[0]), fakeMP3(300), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	damage()
	l := listen(t, a)
	if err := c.n.Sync(context.Background(), l.url); err != nil {
		t.Fatalf("Anna counts as away: %v", err)
	}
	if c.n.Blobs.Has(s[0]) || !c.n.Blobs.Has(s[1]) {
		t.Fatal("the damaged file came along, or held up the other one")
	}
	if a.n.Blobs.Has(s[0]) {
		t.Fatal("the damaged file still counts as there")
	}
	mustSync(t, a, b)
	if got, err := a.n.Blobs.Get(s[0]); err != nil || string(got) != string(right) {
		t.Fatalf("it does not come back from Ben: %v", err)
	}
	if err := c.n.Sync(context.Background(), l.url); err != nil || !c.n.Blobs.Has(s[0]) {
		t.Fatalf("Cleo does not get it after that: %v", err)
	}
	damage()
	if _, err := a.n.Blobs.Put(right); err != nil {
		t.Fatal(err)
	}
	if got, err := a.n.Blobs.Get(s[0]); err != nil || string(got) != string(right) {
		t.Fatalf("adding it once more does not repair it: %v", err)
	}
}

// TestSlowFile: a file that does not come through in the time there is waits behind the others in the next round.
func TestSlowFile(t *testing.T) {
	a, b, _ := crewOfThree(t)
	s := songs(t, a, 3)
	l := listen(t, a)
	l.slow = s[0]
	round := func() []string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := b.n.Sync(ctx, l.url); err != nil {
			t.Fatalf("Anna counts as away: %v", err)
		}
		return l.took()
	}
	if got := round(); len(got) != 1 || got[0] != s[0] {
		t.Fatalf("first round: %v", got)
	}
	if got := round(); len(got) != 3 || got[2] != s[0] || !b.n.Blobs.Has(s[1]) || !b.n.Blobs.Has(s[2]) {
		t.Fatalf("second round: %v", got)
	}
	l.slow = ""
	if round(); !b.n.Blobs.Has(s[0]) {
		t.Fatal("the slow one never comes")
	}
}

// TestFileOverASlowLine: a file may take longer than the app waits for an answer.
func TestFileOverASlowLine(t *testing.T) {
	a, b, _ := crewOfThree(t)
	s := songs(t, a, 1)
	l := listen(t, a)
	l.wait = 600 * time.Millisecond
	b.n.HTTP = &http.Client{Timeout: 300 * time.Millisecond}
	if err := b.n.Sync(context.Background(), l.url); err != nil || !b.n.Blobs.Has(s[0]) {
		t.Fatalf("it never comes: %v", err)
	}
}

// TestRefusedFile: what this app does not take holds up none of the others, and is not loaded again with every round.
func TestRefusedFile(t *testing.T) {
	a, b, _ := crewOfThree(t)
	now := t0
	b.n.Now = func() time.Time { return now }
	a.n.Now = b.n.Now
	good := songs(t, a, 3)
	junk, sum := []byte("definitely not audio"), ""
	for sum == "" || sum > good[0] { // it comes first
		junk = append(junk, '!')
		sum, _ = a.n.Blobs.Put(junk)
	}
	if _, err := a.n.SetMedia("song_good", &MediaItem{Sum: sum, Name: "x", Kind: "song", Ext: "mp3", Size: int64(len(junk))}); err != nil {
		t.Fatal(err)
	}
	l := listen(t, a)
	for i, want := range []int{4, 0, 0, 1} {
		if i == 3 {
			now = now.Add(refusedWait)
		}
		if err := b.n.Sync(context.Background(), l.url); err != nil {
			t.Fatal(err)
		}
		if got := l.took(); len(got) != want || b.n.Blobs.Has(sum) {
			t.Fatalf("round %d: asked %d times, want %d", i, len(got), want)
		}
		if !b.n.Blobs.Has(good[0]) || !b.n.Blobs.Has(good[2]) {
			t.Fatal("the files after a refused one do not come")
		}
	}
}

// TestFilesFromSeveral: asked at once, everybody who is there helps, nothing is loaded twice, and somebody who has none of
// the files takes none away from the others.
func TestFilesFromSeveral(t *testing.T) {
	a, b, c := crewOfThree(t)
	s := songs(t, a, 12)
	mustSync(t, b, a)
	code, err := a.n.MakeInvite("Dave", time.Hour, []string{a.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	n, err := JoinCrew(context.Background(), newIdentity(t), code, "Dave", blobs(t), nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	n.Now = func() time.Time { return t0 }
	from := []*asked{listen(t, a), listen(t, b), listen(t, c)}
	var wg sync.WaitGroup
	for i, l := range from {
		l.wait = 10 * time.Millisecond
		if i == 2 {
			l.wait = 0 // quick to say that it has nothing
		}
		who := []*peer{a, b, c}[i]
		mustSync(t, who, a)
		if _, err := n.SyncWho(context.Background(), l.url); err != nil {
			t.Fatal(err)
		}
	}
	for _, sum := range s {
		drop(t, c, sum)
	}
	for _, l := range from {
		wg.Go(func() { n.Files(context.Background(), l.url) })
	}
	wg.Wait()
	for _, sum := range s {
		if !n.Blobs.Has(sum) {
			t.Errorf("%s did not come", sum[:6])
		}
	}
	x, y := len(from[0].took()), len(from[1].took())
	if x+y != len(s) || x == 0 || y == 0 {
		t.Fatalf("Anna gave %d, Ben %d of %d files", x, y, len(s))
	}
}

// TestManyMissing: an app that lacks a lot is not asked for all of it in one round (it answers only so many requests a
// minute), but every file has its turn.
func TestManyMissing(t *testing.T) {
	a, b, c := crewOfThree(t)
	now := t0
	c.n.Now = func() time.Time { return now }
	b.n.Now = c.n.Now
	s := songs(t, a, missesRound+5)
	mustSync(t, b, a)
	for _, sum := range s[:len(s)-1] {
		drop(t, b, sum)
	}
	l := listen(t, b)
	for i := range 2 {
		if err := c.n.Sync(context.Background(), l.url); err != nil {
			t.Fatal(err)
		}
		if got := l.took(); len(got) > missesRound+1 {
			t.Fatalf("round %d: %d files asked for", i, len(got))
		}
		now = now.Add(30 * time.Second)
	}
	if !c.n.Blobs.Has(s[len(s)-1]) {
		t.Fatal("the last file never had its turn")
	}
}

// TestJoinBeforeTheFiles: whoever joins is in as soon as the crew's records are there. It used to fail when the crew's
// files took longer than the app waits for a join, although the crew had taken the player in.
func TestJoinBeforeTheFiles(t *testing.T) {
	a, _, _ := crewOfThree(t)
	s := songs(t, a, 2)
	l := listen(t, a)
	l.slow = "all"
	code, err := a.n.MakeInvite("Dave", time.Hour, []string{l.url})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := JoinCrew(ctx, newIdentity(t), code, "Dave", blobs(t), nil, t0)
	if err != nil || !n.Store.IsMember(n.ID.ID()) || !a.n.Store.IsMember(n.ID.ID()) {
		t.Fatalf("Dave joins: %v", err)
	}
	if got := l.took(); len(got) != 0 {
		t.Fatalf("the join waited for %d files", len(got))
	}
	n.Now = func() time.Time { return t0 }
	told := 0
	n.Changed = func() { told++ }
	l.slow = ""
	if err := n.Sync(context.Background(), l.url); err != nil || !n.Blobs.Has(s[0]) || !n.Blobs.Has(s[1]) {
		t.Fatalf("the files do not come with the first round: %v", err)
	}
	if told != 1 {
		t.Fatalf("told %d times that files came", told)
	}
	if n.Sync(context.Background(), l.url); told != 1 {
		t.Fatal("told of files although none came")
	}
}

// bigGIF places an animated picture as large as they may be.
func bigGIF(t *testing.T, n *Node) string {
	t.Helper()
	data := append([]byte("GIF89a"), make([]byte, media.Default.GifBytes-6)...)
	sum, err := n.Blobs.Put(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.SetMedia("gif:tod400#a", &MediaItem{Sum: sum, Name: "x", Kind: "gif", Ext: "gif", Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	return sum
}

// A crew document from before 28.12. has its GIFs in two pools: every app reads it the same way, each GIF in a stage and
// the rest without a place, and the creator's next version is written so. The standard ones make room.
func TestOldGifPools(t *testing.T) {
	a, b, _ := crewOfThree(t)
	doc, v := a.n.Store.Doc()
	raw, _ := json.Marshal(doc)
	old := map[string]any{}
	json.Unmarshal(raw, &old)
	files := map[string]MediaItem{}
	for i := range 20 {
		data := []byte("GIF89a-test" + strings.Repeat("x", i))
		sum, err := a.n.Blobs.Put(data)
		if err != nil {
			t.Fatal(err)
		}
		it := MediaItem{Sum: sum, Name: strconv.Itoa(i), Kind: "gif", Ext: "gif", Size: int64(len(data)), Created: int64(i + 1)}
		files["gif_bad#"+sum[:12]] = it
		if i == 19 {
			files["gif_good#"+sum[:12]] = it
		}
	}
	old["media"] = files
	old["giphy"] = []media.Giphy{{GIF: "o14YPU6vooy0o", Slot: "gif_good", Name: "x", Created: 50}}
	r, err := NewRecord(a.n.ID, KindCrew, v+1, time.Now().Unix(), old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.n.Store.Add(r); err != nil {
		t.Fatalf("a document from before is refused: %v", err)
	}
	mustSync(t, b, a)
	has := func(p *peer) (map[string]int, string) {
		n, all := map[string]int{}, ""
		ml := p.n.Store.APIMedia(nil)
		for _, m := range ml.Media {
			n[m.Slot]++
			all += m.ID + " "
		}
		return n, all + fmt.Sprint(ml.Standard)
	}
	na, all := has(a)
	nb, same := has(b)
	if !maps.Equal(na, nb) || all != same || na["gif:tod100"] != 3 || na["gif:none"] != 2 || na["gif:level15"] != 1 || na["gif:level60"] != 1 || len(na) != 9 {
		t.Fatalf("two apps read it differently, or wrongly:\n%v %s\n%v %s", na, all, nb, same)
	}
	if doc, _ := b.n.Store.Doc(); len(doc.Std) != 17+2 { // all of the six death stages, and one each of the two that got one
		t.Fatalf("standard ones out: %d %v", len(doc.Std), doc.Std)
	}
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error { d.Name = "Neu"; return nil }); err != nil {
		t.Fatal(err)
	}
	mustSync(t, b, a)
	if _, now := has(b); now != all {
		t.Fatalf("written anew it is another:\n%s\n%s", all, now)
	}
	if doc, _ := b.n.Store.Doc(); doc.Name != "Neu" {
		t.Fatal("not the new document")
	}
	doc, _ = a.n.Store.Doc()
	raw, _ = json.Marshal(doc)
	if strings.Contains(string(raw), "gif_bad") || strings.Contains(string(raw), "gif_good") {
		t.Fatalf("written with the old pools: %s", raw)
	}
}

type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestLargestFile: the largest picture reaches the others. An app from before 2.0.0-test.5 refuses it, and would load it
// again and again: it hears that it is not here. What only a newer app takes is not asked for.
func TestLargestFile(t *testing.T) {
	a, b, c := crewOfThree(t)
	s, sum := songs(t, a, 1), bigGIF(t, a.n)
	if _, err := a.n.UpdateCrew(func(d *CrewDoc) error {
		d.Media["gif:tod400#b"] = MediaItem{Sum: strings.Repeat("ab", 32), Name: "y", Kind: "gif", Ext: "gif", Size: MaxBlob + 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	l := listen(t, a)
	if err := b.n.Sync(context.Background(), l.url); err != nil || !b.n.Blobs.Has(sum) {
		t.Fatalf("Ben does not get it: %v", err)
	}
	if got := l.took(); len(got) != 2 {
		t.Fatalf("asked for %d files", len(got))
	}
	came := int64(0)
	c.n.HTTP = &http.Client{Transport: tripper(func(r *http.Request) (*http.Response, error) {
		r.Header.Del(headerBig)
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err == nil && strings.Contains(r.URL.Path, "/blob/"+sum) {
			came += resp.ContentLength
		}
		return resp, err
	})}
	if err := c.n.Sync(context.Background(), l.url); err != nil || c.n.Blobs.Has(sum) || !c.n.Blobs.Has(s[0]) || came > 100 {
		t.Fatalf("an older app: %v, %d bytes came, song %v", err, came, c.n.Blobs.Has(s[0]))
	}
}

// TestMeetLargestFile: so it does over Discord. In a round that is too short for it, because the player waits, it is not
// begun, and nothing fails.
func TestMeetLargestFile(t *testing.T) {
	withFakeHook(t)
	c := meetCrew(t, time.Now, "Ben")
	a, b := c[0], c[1]
	sum := bigGIF(t, a.n)
	round := func(p *meeter, limit time.Duration) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		if _, err := p.n.MeetSync(ctx, p.m, false); err != nil {
			t.Fatal(err)
		}
	}
	const short = 40 * time.Second
	long := time.Minute + FileTime(MaxBlob)
	if round(a, short); len(a.m.Files) != 0 || !a.m.More {
		t.Fatalf("begun in a short round: %v, more %v", a.m.Files, a.m.More)
	}
	round(a, long)
	round(a, long) // the page tells of it
	if len(a.m.Files) != 1 {
		t.Fatal("it is not at Discord")
	}
	if round(b, short); b.n.Blobs.Has(sum) || !b.m.More {
		t.Fatalf("loaded in a short round, more %v", b.m.More)
	}
	if round(b, long); !b.n.Blobs.Has(sum) {
		t.Fatal("Ben does not get it")
	}
}
