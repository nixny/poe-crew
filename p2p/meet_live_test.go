package p2p

// The meeting point against the real Discord. It runs only with a webhook of a test channel, whose address lies in a
// file outside the repository (POECREW_DISCORD_HOOK_FILE); the address is never printed. It deletes its messages.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// watch notes what Discord answers: limits, times, refusals, and the messages made (to delete them).
type watch struct {
	mu    sync.Mutex
	took  map[string][]float64
	limit map[string]string
	codes map[string]int
	made  map[string]bool
	after []float64 // how long it asked to wait
}

var msgPath = regexp.MustCompile(`/messages/(\d+)`)

func (w *watch) RoundTrip(r *http.Request) (*http.Response, error) {
	t := time.Now()
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	kind := "file"
	if strings.Contains(r.URL.Path, "/webhooks/") {
		kind = r.Method
	}
	h := resp.Header
	w.mu.Lock()
	defer w.mu.Unlock()
	w.took[kind] = append(w.took[kind], time.Since(t).Seconds()*1000)
	w.codes[kind+" "+resp.Status]++
	if l := h.Get("X-RateLimit-Limit"); l != "" {
		w.limit[kind] = fmt.Sprintf("%s per window, window up to %s s seen, bucket %s", l, max(h.Get("X-RateLimit-Reset-After"), ""), h.Get("X-RateLimit-Bucket"))
	}
	if a, err := strconv.ParseFloat(h.Get("X-RateLimit-Reset-After"), 64); err == nil && resp.StatusCode == http.StatusTooManyRequests {
		w.after = append(w.after, a)
	}
	if s := h.Get("X-RateLimit-Scope"); s != "" {
		w.codes[kind+" limited, scope "+s]++
	}
	if m := msgPath.FindStringSubmatch(r.URL.Path); m != nil {
		w.made[m[1]] = true
	} else if r.Method == http.MethodPost {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(b))
		var made struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(b, &made) == nil && made.ID != "" {
			w.made[made.ID] = true
		}
	}
	return resp, nil
}

// tidy deletes every message this run made.
func (w *watch) tidy(t *testing.T, hook string) {
	w.mu.Lock()
	ids := sortedKeys(w.made)
	w.mu.Unlock()
	left := 0
	for _, id := range ids {
		for try := 0; ; try++ {
			req, _ := http.NewRequest(http.MethodDelete, DiscordAPI+"/webhooks/"+hook+"/messages/"+id, nil)
			resp, err := http.DefaultClient.Do(req)
			if err == nil {
				resp.Body.Close()
			}
			if err == nil && (resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound) {
				break
			}
			if try == 5 {
				left++
				break
			}
			time.Sleep(2 * time.Second)
		}
	}
	t.Logf("deleted %d messages, %d left", len(ids)-left, left)
}

// liveHook is the test channel's webhook, if there is one.
func liveHook(t *testing.T) (string, *watch) {
	path := os.Getenv("POECREW_DISCORD_HOOK_FILE")
	if path == "" {
		t.Skip("needs a webhook of a test channel")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hook, err := ParseHook(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	realInTest = true
	return hook, &watch{took: map[string][]float64{}, limit: map[string]string{}, codes: map[string]int{}, made: map[string]bool{}}
}

// The rest of it at the real Discord: a sound and a picture travel, a removed player stays behind, everyone else
// follows, also who was away, and switching off reaches them all.
func TestMeetLiveMoves(t *testing.T) {
	hook, w := liveHook(t)
	defer w.tidy(t, hook)
	hc := &http.Client{Timeout: 30 * time.Second, Transport: w}
	ctx := context.Background()
	start := time.Now()
	step := func(what string) { t.Logf("%5.1f s  %s", time.Since(start).Seconds(), what) }
	wait := func(p *meeter) {
		time.Sleep(max(time.Until(p.m.Wait), 0) + 300*time.Millisecond)
	}
	round := func(p *meeter) { // as the app does: a "wait" only means another try
		t.Helper()
		for range 25 {
			_, err := p.n.MeetSync(ctx, p.m, true)
			if err == nil && !p.m.More {
				return
			}
			if err != nil && !errors.Is(err, ErrMeetWait) {
				t.Fatal(err)
			}
			wait(p)
		}
		t.Fatal("still not through")
	}
	an, err := CreateCrew(newIdentity(t), "Probe", "P0", &Blobs{Dir: t.TempDir()}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a := &meeter{an, &Meet{HTTP: hc}}
	open := func() {
		t.Helper()
		for {
			err := an.MeetOpen(ctx, a.m, hook)
			if err == nil {
				return
			}
			if !errors.Is(err, ErrMeetWait) {
				t.Fatal(err)
			}
			wait(a)
		}
	}
	open()
	round(a)
	join := func(name string) *meeter {
		t.Helper()
		code, err := an.MakeInvite(name, time.Hour, nil)
		if err != nil {
			t.Fatal(err)
		}
		n, m, err := JoinMeet(ctx, newIdentity(t), code, name, &Blobs{Dir: t.TempDir()}, hc, time.Now)
		if err != nil {
			t.Fatalf("%s joins: %v", name, err)
		}
		return &meeter{n, m}
	}
	b, c := join("P1"), join("P2")
	step("two joined")
	song := fakeMP3(1600) // 42 s, 670 KB: about as long as the app allows
	sum, _ := an.Blobs.Put(song)
	if _, err := an.SetMedia("song_good", &MediaItem{Sum: sum, Name: "Crew", Kind: "song", Ext: "mp3", Size: int64(len(song))}); err != nil {
		t.Fatal(err)
	}
	pic := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("Picture"), 40)...)
	face, _ := b.n.Blobs.Put(pic)
	b.n.SetProfile(Profile{Name: "P1", Pic: face})
	for range 2 {
		for _, p := range []*meeter{a, b, c} {
			round(p)
		}
	}
	if !b.n.Blobs.Has(sum) || !c.n.Blobs.Has(sum) || !a.n.Blobs.Has(face) || !c.n.Blobs.Has(face) {
		w.report(t, "Discord:")
		t.Fatalf("song: %v %v, picture: %v %v", b.n.Blobs.Has(sum), c.n.Blobs.Has(sum), a.n.Blobs.Has(face), c.n.Blobs.Has(face))
	}
	step("song and picture are with everyone")

	old := a.m.Cfg.Board
	b.die(t, "Crypt") // away from now on
	if _, err := an.Remove(c.n.ID.ID()); err != nil {
		t.Fatal(err)
	}
	round(a)
	a.die(t, "Forge")
	round(a)
	if a.m.Cfg.Board == old {
		t.Fatal("the crew did not move")
	}
	for { // the removed player
		_, err := c.n.MeetSync(ctx, c.m, false)
		if errors.Is(err, ErrMeetOut) {
			break
		}
		if !errors.Is(err, ErrMeetWait) {
			t.Fatalf("the removed player: %v", err)
		}
		wait(c)
	}
	round(b)
	round(a)
	if b.m.Cfg.Board != a.m.Cfg.Board || deaths(a.n, b.n.ID.ID()) != 1 || deaths(b.n, an.ID.ID()) != 1 || deaths(c.n, an.ID.ID()) != 0 {
		t.Fatal("not everyone followed, or the removed player reads along")
	}
	step("moved without the removed player")
	d := join("P3")
	round(d)
	if !d.n.Blobs.Has(sum) || !d.n.Blobs.Has(face) || deaths(d.n, b.n.ID.ID()) != 1 {
		t.Fatal("a newcomer after the move lacks something")
	}
	step("a newcomer has everything")
	if _, err := an.UpdateCrew(func(d *CrewDoc) error { d.Meet = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*meeter{a, a, b, b, d, d} {
		round(p)
	}
	for _, p := range []*meeter{a, b, d} {
		if p.m.Cfg.Board != "" {
			t.Fatal("switched off, but not everyone heard of it")
		}
	}
	step("switched off everywhere")
	w.report(t, "Discord:")
}

func (w *watch) report(t *testing.T, title string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t.Log(title)
	for k, l := range w.took {
		sort.Float64s(l)
		t.Logf("  %-6s %4d times, half in %4.0f ms, 95%% in %4.0f ms; limit: %s", k, len(l), l[len(l)/2], l[len(l)*95/100], w.limit[k])
	}
	t.Logf("  answers: %v", w.codes)
	if len(w.after) > 0 {
		sort.Float64s(w.after)
		t.Logf("  asked to wait %d times, half %.1f s, longest %.1f s", len(w.after), w.after[len(w.after)/2], w.after[len(w.after)-1])
	}
	w.took, w.codes, w.after = map[string][]float64{}, map[string]int{}, nil
}

func TestMeetLive(t *testing.T) {
	hook, w := liveHook(t)
	ctx := context.Background()
	hc := &http.Client{Timeout: 30 * time.Second, Transport: w}
	an, err := CreateCrew(newIdentity(t), "Probe", "P0", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	am := &Meet{HTTP: hc}
	err = an.MeetOpen(ctx, am, hook)
	if err != nil {
		t.Fatal(err)
	}
	crew := []*meeter{{an, am}}
	defer w.tidy(t, hook)
	an.SetProfile(Profile{Name: "P0"})
	sync1 := func(p *meeter, last bool) {
		t.Helper()
		if _, err := p.n.MeetSync(ctx, p.m, last); err != nil {
			t.Fatal(err)
		}
	}
	sync1(crew[0], true)
	for i := range 7 {
		code, err := an.MakeInvite("", time.Hour, nil)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			t.Logf("the join code has %d characters", len(code))
		}
		t0 := time.Now()
		n, m, err := JoinMeet(ctx, newIdentity(t), code, fmt.Sprintf("P%d", i+1), nil, hc, time.Now)
		if err != nil {
			t.Fatalf("join %d: %v", i+1, err)
		}
		if i == 0 {
			t.Logf("joining took %.1f s", time.Since(t0).Seconds())
		}
		crew = append(crew, &meeter{n, m})
	}
	w.report(t, "setting up a crew of 8")

	// A page with an old and a new part: the change must keep the old file and replace the new one.
	for range 900 {
		crew[1].die(t, "Crypt")
	}
	sync1(crew[1], true)
	old := crew[1].m.Old
	crew[1].die(t, "Forge")
	sync1(crew[1], true)
	sync1(crew[2], false)
	if old == "" || crew[1].m.Old != old || deaths(crew[2].n, crew[1].n.ID.ID()) != 901 {
		t.Errorf("long history: old part %v kept %v, %d of 901 arrived", old != "", crew[1].m.Old == old, deaths(crew[2].n, crew[1].n.ID.ID()))
	}
	w.report(t, "a history of 901 deaths")

	// How many requests in a row Discord lets through.
	refused := 0
	for range 40 {
		if _, err := crew[3].m.call(ctx, time.Now(), http.MethodGet, am.Cfg.Board, "", nil, nil); errors.Is(err, ErrMeetWait) {
			refused++
			time.Sleep(time.Until(crew[3].m.Wait))
		}
	}
	w.report(t, fmt.Sprintf("40 reads as fast as possible, told to wait %d times", refused))

	liveEvening(t, w, crew, "fast motion", 2*time.Minute, 25*time.Second)
	liveEvening(t, w, crew, "a normal evening", 2*time.Minute, 90*time.Second)
}

// liveEvening lets everyone look as Meet.Next says and die once per every.
func liveEvening(t *testing.T, w *watch, crew []*meeter, title string, length, every time.Duration) {
	ctx := context.Background()
	type key struct{ by, n int }
	var mu sync.Mutex
	born := map[key]time.Time{}
	var lag []float64
	var wg sync.WaitGroup
	end := time.Now().Add(length)
	waits := 0
	for i, p := range crew {
		wg.Add(1)
		start := map[int]int{} // what this player knows from before
		for j, q := range crew {
			start[j] = deaths(p.n, q.n.ID.ID())
		}
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 625 * time.Millisecond)
			seen := start
			next := time.Now().Add(time.Duration(i) * every / 8)
			look := time.Now()
			for time.Now().Before(end.Add(20 * time.Second)) {
				if now := time.Now(); now.After(next) && now.Before(end) {
					next = now.Add(every)
					if _, err := p.n.AddEvent(Event{Type: "death", Character: "Hero", Area: "Live"}); err != nil {
						t.Error(err)
					}
					mu.Lock()
					born[key{i, deaths(p.n, p.n.ID.ID())}] = now
					mu.Unlock()
					if now.After(p.m.Wait) { // own news at once
						look = now
					}
				}
				if time.Now().Before(look) {
					time.Sleep(50 * time.Millisecond)
					continue
				}
				_, err := p.n.MeetSync(ctx, p.m, false)
				if errors.Is(err, ErrMeetWait) {
					mu.Lock()
					waits++
					mu.Unlock()
				} else if err != nil {
					t.Errorf("player %d: %v", i, err)
					return
				}
				mu.Lock()
				for j, q := range crew {
					d := deaths(p.n, q.n.ID.ID())
					for k := seen[j] + 1; j != i && k <= d; k++ {
						if at, ok := born[key{j, k}]; ok {
							lag = append(lag, time.Since(at).Seconds())
						}
					}
					seen[j] = d
				}
				mu.Unlock()
				look = time.Now().Add(p.m.Next(time.Now(), err))
			}
		}()
	}
	wg.Wait()
	w.report(t, title)
	if len(lag) == 0 {
		t.Fatal("nothing arrived")
	}
	sort.Float64s(lag)
	t.Logf("  %d deaths, seen %d of %d times by the others; half after %.1f s, 95%% after %.1f s, worst %.1f s; told to wait %d times",
		len(born), len(lag), len(born)*7, lag[len(lag)/2], lag[len(lag)*95/100], lag[len(lag)-1], waits)
	if len(lag) != len(born)*7 {
		t.Errorf("%s: %d of %d arrived", title, len(lag), len(born)*7)
	}
}
