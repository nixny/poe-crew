package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

type stubRT func(*http.Request) (*http.Response, error)

func (f stubRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// What the app sends and receives counts for its way: bodies as they pass, head lines by their length. What stays on
// this PC does not count, and a client copied from a counted one does not count twice.
func TestNetCount(t *testing.T) {
	c := netCtrs["server"]
	up0, down0 := c.up.Load(), c.down.Load()
	rt := counted("server", counted("server", stubRT(func(r *http.Request) (*http.Response, error) {
		io.Copy(io.Discard, r.Body) // the transport reads what is sent
		return &http.Response{Proto: "HTTP/1.1", Status: "200 OK", StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(strings.Repeat("d", 5000)))}, nil
	})))
	send := func(url string) {
		t.Helper()
		req, _ := http.NewRequest("POST", url, strings.NewReader(strings.Repeat("u", 1000)))
		req.Header.Set("Authorization", "Bearer x")
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	send("https://crew.example/api/v2/app/events")
	up, down := c.up.Load()-up0, c.down.Load()-down0
	if up < 1000 || up > 1200 || down < 5000 || down > 5200 {
		t.Fatalf("counted %d up and %d down for 1000 sent and 5000 received", up, down)
	}
	send("http://127.0.0.1:8090/api/v2/app/events")
	send("http://localhost:8090/api/v2/app/events")
	if u, d := c.up.Load()-up0, c.down.Load()-down0; u != up || d != down {
		t.Fatalf("what stays on this PC was counted: %d up, %d down", u-up, d-down)
	}
}

// A listener of the app (the crew's members ask this one) counts the other way round: what comes in is down.
func TestNetCountListener(t *testing.T) {
	c := netCtrs["crew"]
	up0, down0 := c.up.Load(), c.down.Load()
	h := countedHandler("crew", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Write([]byte(strings.Repeat("a", 3000)))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/sync", strings.NewReader(strings.Repeat("q", 700))))
	up, down := c.up.Load()-up0, c.down.Load()-down0
	if down < 700 || down > 800 || up < 3000 || up > 3100 {
		t.Fatalf("counted %d down and %d up for 700 asked and 3000 answered", down, up)
	}
}

// The page's readings: a part's share of the whole computer from two looks, its average and peak since the page
// opened, a part that is not running, the traffic per minute, and a fresh start after the page was closed. What is
// not measured yet is left out (the page shows a dash), and so is what this player does not have.
func TestPerfLook(t *testing.T) {
	var p perfState
	at := time.Unix(1_800_000_000, 0)
	find := func(m map[string]any, list, id string) map[string]any {
		for _, r := range m[list].([]map[string]any) {
			if r["id"] == id {
				return r
			}
		}
		return nil
	}
	part := func(m map[string]any, id string) map[string]any {
		t.Helper()
		r := find(m, "parts", id)
		if r == nil {
			t.Fatalf("no part %s", id)
		}
		return r
	}
	cores := float64(runtime.NumCPU()) // shares are of the whole computer
	procs := func(mainCPU, ovCPU time.Duration, more ...procInfo) []procInfo {
		return append([]procInfo{{PID: 10, Group: "main", CPU: mainCPU, RAM: 40 << 20},
			{PID: 20, Group: "overlay", CPU: ovCPU, RAM: 100 << 20}, {PID: 21, Group: "overlay", CPU: ovCPU, RAM: 50 << 20}}, more...)
	}
	has := map[string]bool{"crew": true, "discord": true, "other": true} // a crew without a server
	quietNet(t)                                                          // other tests counted before

	m := p.look(at, procs(0, 0), true, has)
	if r := part(m, "app"); r["on"] != true || r["cpu"] != nil || r["avg"] != nil || r["ram"] != uint64(40<<20) {
		t.Fatalf("the first look has no share yet: %v", r)
	}
	if r := part(m, "window"); r["on"] != false || r["cpu"] != nil || r["ram"] != nil {
		t.Fatalf("a part that is not running is listed as off: %v", r)
	}
	if find(m, "parts", "dash") != nil || find(m, "parts", "main") != nil || len(m["parts"].([]map[string]any)) != 3 {
		t.Fatalf("the parts: %v", m["parts"])
	}
	if r := m["total"].(map[string]any); r["cpu"] != nil || r["ram"] != uint64(190<<20) {
		t.Fatalf("the whole at the first look: %v", r)
	}
	if r := find(m, "ways", "discord"); r == nil || r["in"] != int64(0) || r["in_min"] != nil {
		t.Fatalf("no rate after one look: %v", r)
	}
	if find(m, "ways", "server") != nil || len(m["ways"].([]map[string]any)) != 3 {
		t.Fatalf("a way this player does not have is left out: %v", m["ways"])
	}

	// Two seconds later: the program used 0.2 s, each of the overlay's two processes 0.5 s. The dashboard's window
	// was opened.
	netCtrs["discord"].down.Add(3000)
	netCtrs["server"].up.Add(500) // left from before the crew: it shows, so the rows add up
	dash := procInfo{PID: 30, Group: "dash", RAM: 80 << 20}
	m = p.look(at.Add(2*time.Second), procs(200*time.Millisecond, 500*time.Millisecond, dash), true, has)
	if r := part(m, "app"); r["cpu"] != round2(10/cores) {
		t.Fatalf("the program's share: %v", r)
	}
	if r := part(m, "overlay"); r["cpu"] != round2(50/cores) || r["ram"] != uint64(150<<20) {
		t.Fatalf("the overlay's two processes together: %v", r)
	}
	if r := part(m, "dash"); r["on"] != true || r["cpu"] != nil || r["ram"] != uint64(80<<20) {
		t.Fatalf("a window that was just opened has no share yet: %v", r)
	}
	if r := m["total"].(map[string]any); r["cpu"] != round2(60/cores) || r["max"] != round2(60/cores) || r["ram_max"] != uint64(270<<20) {
		t.Fatalf("all together: %v", r)
	}
	if r := find(m, "ways", "server"); r == nil || r["out"] != int64(500) {
		t.Fatalf("a way with traffic shows: %v", m["ways"])
	}

	// Two more seconds, nothing used, the dashboard's window closed again: the average halves, the peak stays, the
	// window stays listed as off. The traffic: 3000 bytes in 4 s.
	m = p.look(at.Add(4*time.Second), procs(200*time.Millisecond, 500*time.Millisecond), true, has)
	if r := part(m, "overlay"); r["cpu"] != 0.0 || r["avg"] != round2(25/cores) || r["max"] != round2(50/cores) {
		t.Fatalf("average and peak: %v", r)
	}
	if r := part(m, "dash"); r["on"] != false || r["ram"] != nil || r["ram_max"] != uint64(80<<20) {
		t.Fatalf("a window that was open stays listed: %v", r)
	}
	if r := find(m, "ways", "discord"); r["in"] != int64(3000) || r["in_min"] != int64(45000) || r["out_min"] != int64(0) {
		t.Fatalf("the traffic per minute: %v", r)
	}
	if r := m["net"].(map[string]any); r["in"] != int64(3000) || r["out"] != int64(500) || r["in_min"] != int64(45000) || r["out_min"] != int64(7500) {
		t.Fatalf("the whole traffic: %v", r)
	}

	// The page was closed and opened again: everything counts anew, the totals of the traffic stay.
	m = p.look(at.Add(time.Minute), procs(900*time.Millisecond, 900*time.Millisecond), true, has)
	if r := part(m, "overlay"); r["avg"] != nil || r["max"] != nil || r["cpu"] != nil {
		t.Fatalf("after the page was closed: %v", r)
	}
	if find(m, "parts", "dash") != nil {
		t.Fatalf("the dashboard's window was not open since: %v", m["parts"])
	}
	if r := find(m, "ways", "discord"); r["in"] != int64(3000) || r["in_min"] != nil {
		t.Fatalf("the traffic after the page was closed: %v", r)
	}

	// The process list cannot be read: the program is still listed as running, without values.
	m = p.look(at.Add(time.Minute+2*time.Second), nil, false, has)
	if r := part(m, "app"); m["ok"] != false || r["on"] != true || r["cpu"] != nil || r["ram"] != nil {
		t.Fatalf("without a process list: %v %v", m["ok"], r)
	}
}

// Windows: all windows share the web view's processes. One window open: everything of the web view is that window's.
// Two open: they cannot be told apart and are one part. The web view outlives the window that started it while
// another one is open; it is nobody's child then and is found by its command line. Another program's web view, and
// what it started, is left out.
func TestWebviewGroups(t *testing.T) {
	const self, win, ov, win2 = 100, 110, 120, 130
	kinds := map[int]string{win: "window", ov: "overlay", win2: "window", 150: "main"} // 150: the solo server
	kindOf := func(pid int) string { return kinds[pid] }
	ours := func(pid int) bool { return pid == 200 }
	host := func(pid int) treeProc { return treeProc{pid, self, "crew.exe"} }
	web := []treeProc{{200, win, webviewExe}, {201, 200, webviewExe}, {202, 200, webviewExe}, {203, 202, "crashpad.exe"}}
	other := []treeProc{{1, 0, "system"}, {300, 1, "teams.exe"}, {310, 300, webviewExe}, {311, 310, webviewExe}, {320, 999, webviewExe}, {321, 320, webviewExe}, {140, self, "stranger.exe"}, {150, self, "crew.exe"}, {151, 150, "child-of-solo.exe"}}
	list := func(ps ...[]treeProc) []treeProc {
		all := []treeProc{{self, 1, "crew.exe"}}
		for _, p := range ps {
			all = append(all, p...)
		}
		return all
	}
	for _, c := range []struct {
		name string
		all  []treeProc
		want map[int]string
	}{
		{"no window", list(other), map[int]string{self: "main", 150: "main"}},
		{"the app window alone", list([]treeProc{host(win)}, web, other),
			map[int]string{self: "main", 150: "main", win: "window", 200: "window", 201: "window", 202: "window", 203: "window"}},
		{"app window and overlay", list([]treeProc{host(win), host(ov)}, web, other),
			map[int]string{self: "main", 150: "main", win: "shared", ov: "shared", 200: "shared", 201: "shared", 202: "shared", 203: "shared"}},
		{"the app window was closed, the overlay runs", list([]treeProc{host(ov)}, web, other),
			map[int]string{self: "main", 150: "main", ov: "overlay", 200: "overlay", 201: "overlay", 202: "overlay", 203: "overlay"}},
		{"and opened again", list([]treeProc{host(ov), host(win2)}, web, other),
			map[int]string{self: "main", 150: "main", ov: "shared", win2: "shared", 200: "shared", 201: "shared", 202: "shared", 203: "shared"}},
	} {
		got := webviewGroups(self, c.all, kindOf, ours)
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
			continue
		}
		for pid, g := range c.want {
			if got[pid] != g {
				t.Errorf("%s: process %d is %q, want %q", c.name, pid, got[pid], g)
			}
		}
	}
}

// quietNet sets the counters to zero and takes the built-in Tailscale out for a test.
func quietNet(t *testing.T) {
	for _, c := range netCtrs {
		c.down.Store(0)
		c.up.Store(0)
	}
	netInner.down.Store(0)
	netInner.up.Store(0)
	was := tsTraffic
	tsTraffic = func() (int64, int64) { return 0, 0 }
	tsOver.Lock()
	tsOver.down, tsOver.up = 0, 0
	tsOver.Unlock()
	t.Cleanup(func() { tsTraffic = was })
}

// The built-in Tailscale counts every packet it carries. What remains after the app's own requests through it is the
// way "tailscale"; it shows once there is something, counts for the whole, and never goes back.
func TestPerfLookTailscale(t *testing.T) {
	quietNet(t)
	var carried [2]int64
	tsTraffic = func() (int64, int64) { return carried[0], carried[1] }
	var p perfState
	at := time.Unix(1_800_000_000, 0)
	way := func(m map[string]any) map[string]any {
		for _, r := range m["ways"].([]map[string]any) {
			if r["id"] == "tailscale" {
				return r
			}
		}
		return nil
	}
	has := map[string]bool{"crew": true, "other": true}
	if r := way(p.look(at, nil, true, has)); r != nil {
		t.Fatalf("no built-in Tailscale, no row: %v", r)
	}
	// The app sent 1000 bytes to the crew through it and received 4000; Tailscale carried 1500 and 5200 for that.
	rt := counted("crew", overTailscale(stubRT(func(r *http.Request) (*http.Response, error) {
		io.Copy(io.Discard, r.Body)
		return &http.Response{Proto: "HTTP/1.1", Status: "200 OK", StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(strings.Repeat("d", 4000)))}, nil
	})))
	req, _ := http.NewRequest("POST", "http://100.64.0.7:8123/sync", strings.NewReader(strings.Repeat("u", 1000)))
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	in, out := netInner.down.Load(), netInner.up.Load()
	if in < 4000 || in > 4100 || out < 1000 || out > 1100 || netCtrs["crew"].down.Load() != in || netCtrs["crew"].up.Load() != out {
		t.Fatalf("through the built-in Tailscale: %d in, %d out; the crew's way %d and %d", in, out, netCtrs["crew"].down.Load(), netCtrs["crew"].up.Load())
	}
	carried = [2]int64{5200, 1500}
	m := p.look(at.Add(2*time.Second), nil, true, has)
	r := way(m)
	if r == nil || r["in"] != 5200-in || r["out"] != 1500-out {
		t.Fatalf("what the connection itself took: %v", r)
	}
	if n := m["net"].(map[string]any); n["in"] != int64(5200) || n["out"] != int64(1500) {
		t.Fatalf("the whole is what went over the line: %v", n)
	}
	// The app's request is counted a moment before Tailscale has carried it: the row does not go back.
	netInner.down.Add(9000)
	if r2 := way(p.look(at.Add(4*time.Second), nil, true, has)); r2["in"] != r["in"] || r2["out"] != r["out"] {
		t.Fatalf("the row went back: %v, before %v", r2, r)
	}
}

// A note about a child process goes when the process ends, and only then: the solo server runs as long as the app,
// and its note went with the 32nd window opened since.
func TestPerfNote(t *testing.T) {
	perfNote(4711, "solo")
	for i := 0; i < 40; i++ {
		perfNote(5000+i, "overlay")
		perfNote(5000+i, "")
	}
	perfNote(0, "app")
	perfKindsMu.Lock()
	solo, n, zero := perfKinds[4711], len(perfKinds), perfKinds[0]
	delete(perfKinds, 4711)
	perfKindsMu.Unlock()
	if solo != "solo" || zero != "" || n < 1 {
		t.Fatalf("the notes: solo %q, %d in all, process 0 %q", solo, n, zero)
	}
}

// Several windows as one part: the page gets one row for them, and the rows of the single windows go.
func TestPerfLookShared(t *testing.T) {
	quietNet(t)
	var p perfState
	at := time.Unix(1_800_000_000, 0)
	ids := func(m map[string]any) string {
		var s []string
		for _, r := range m["parts"].([]map[string]any) {
			s = append(s, r["id"].(string))
		}
		return strings.Join(s, " ")
	}
	one := []procInfo{{PID: 10, Group: "main", RAM: 1 << 20}, {PID: 20, Group: "window", RAM: 2 << 20}}
	two := []procInfo{{PID: 10, Group: "main", RAM: 1 << 20}, {PID: 20, Group: "shared", RAM: 2 << 20}, {PID: 30, Group: "shared", RAM: 4 << 20}}
	if got := ids(p.look(at, one, true, nil)); got != "app window overlay" {
		t.Fatalf("one window: %s", got)
	}
	m := p.look(at.Add(2*time.Second), two, true, nil)
	if got := ids(m); got != "app shared" {
		t.Fatalf("two windows: %s", got)
	}
	if r := m["parts"].([]map[string]any)[1]; r["on"] != true || r["ram"] != uint64(6<<20) {
		t.Fatalf("the windows together: %v", r)
	}
	if got := ids(p.look(at.Add(4*time.Second), one, true, nil)); got != "app window overlay" {
		t.Fatalf("one window again: %s", got)
	}
}

// A part's share goes on when one of its processes is new (a web view's helper was started again): the new one
// counts from the next look on.
func TestPerfLookNewHelper(t *testing.T) {
	quietNet(t)
	var p perfState
	at := time.Unix(1_800_000_000, 0)
	cores := float64(runtime.NumCPU())
	ov := func(m map[string]any) map[string]any {
		for _, r := range m["parts"].([]map[string]any) {
			if r["id"] == "overlay" {
				return r
			}
		}
		return nil
	}
	old := procInfo{PID: 20, Group: "overlay", RAM: 1 << 20}
	p.look(at, []procInfo{old}, true, nil)
	old.CPU = 400 * time.Millisecond
	fresh := procInfo{PID: 21, Group: "overlay", CPU: 5 * time.Second, RAM: 1 << 20} // whatever it used before it was seen
	if r := ov(p.look(at.Add(2*time.Second), []procInfo{old, fresh}, true, nil)); r["cpu"] != round2(20/cores) || r["ram"] != uint64(2<<20) {
		t.Fatalf("with a new helper: %v", r)
	}
	old.CPU, fresh.CPU = 400*time.Millisecond, 5200*time.Millisecond
	if r := ov(p.look(at.Add(4*time.Second), []procInfo{old, fresh}, true, nil)); r["cpu"] != round2(10/cores) {
		t.Fatalf("the look after: %v", r)
	}
}

// Before a rest the app closes its connections to the crew, through both counters.
func TestNetCountClosesIdle(t *testing.T) {
	c := &closeIdleRT{}
	counted("crew", overTailscale(c)).(interface{ CloseIdleConnections() }).CloseIdleConnections()
	if c.n != 1 {
		t.Fatalf("closed %d times", c.n)
	}
}

type closeIdleRT struct {
	http.RoundTripper
	n int
}

func (c *closeIdleRT) CloseIdleConnections() { c.n++ }
