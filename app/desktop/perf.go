package main

// The page "Performance": what the app costs on this PC (nixny, 23.12.; version 1's page "Auslastung"). Processor
// and memory of the app's parts, and what it sends and receives (netcount.go).
//
// The parts are the app's processes: the program itself, and one process per window (the app window, the overlay,
// on a Mac the dashboard window) with whatever the system's web view runs for it. They are looked at only when the
// page asks, every two seconds while it is open: nothing is measured in the background, and nothing is asked of any
// server. Averages and peaks count since the page was opened.

import (
	"math"
	"net/http"
	"runtime"
	"sync"
	"time"
)

// procInfo is one process of the app, as the system reports it (perf_windows.go, perf_unix.go).
type procInfo struct {
	PID   int
	Group string        // main, window, overlay, dash; "shared" where the windows cannot be told apart (webviewGroups)
	CPU   time.Duration // processor time since it started
	RAM   uint64        // bytes
}

// perfParts are the parts in the order the page shows them.
var perfParts = []string{"main", "window", "overlay", "shared", "dash"}

// treeProc is one line of a system's process list.
type treeProc struct {
	pid, ppid int
	exe       string // the program's file name, lower case
}

// webviewExe is the program Windows' web view (WebView2) runs its processes as.
const webviewExe = "msedgewebview2.exe"

// webviewGroups sorts Windows' process list into the app's parts. kindOf tells which window a child of this program
// is ("main" for the solo server, which counts to the program; "" for a stranger), ours whether a web view's first
// process works for this app's windows.
//
// All the app's windows use one folder for the web view's data, so they share its processes: the first window that
// opens starts them, every later one joins in. Two things follow. Windows open at the same time cannot be told
// apart, so they are one part then, "shared": their own processes and the web view's together. And the web view's
// processes outlive the window that started them while another one is open; they are nobody's children then
// (the app window was closed and opened again while the overlay ran) and are found by ours instead. A separate
// folder for each window would tell them apart, at the price of a second set of processes whenever two are open.
func webviewGroups(self int, all []treeProc, kindOf func(pid int) string, ours func(pid int) bool) map[int]string {
	group := map[int]string{self: "main"}
	exe := map[int]string{}
	for _, p := range all {
		exe[p.pid] = p.exe
	}
	kinds := map[string]bool{}
	for _, p := range all {
		if p.ppid == self && p.pid != 0 && p.pid != self {
			if g := kindOf(p.pid); g != "" {
				group[p.pid] = g
				if g != "main" {
					kinds[g] = true
				}
			}
		}
	}
	if len(kinds) == 0 {
		return group
	}
	grow := func() { // what a process of a part started, and what that started
		for changed := true; changed; {
			changed = false
			for _, p := range all {
				if g, ok := group[p.ppid]; ok && g != "main" && group[p.pid] == "" && p.pid != 0 {
					group[p.pid] = g
					changed = true
				}
			}
		}
	}
	grow()
	for _, p := range all { // a web view whose first window is gone: its first process has no web view above it
		if group[p.pid] == "" && p.exe == webviewExe && exe[p.ppid] != webviewExe && ours(p.pid) {
			group[p.pid] = "web"
		}
	}
	grow()
	only := ""
	if len(kinds) == 1 {
		for k := range kinds {
			only = k
		}
	}
	for pid, g := range group {
		switch {
		case g == "main":
		case only == "":
			group[pid] = "shared"
		case g == "web":
			group[pid] = only
		}
	}
	return group
}

const (
	perfIdle   = 10 * time.Second // no question for this long: the page was closed, the next one starts anew
	perfWindow = time.Minute      // the traffic "per minute" looks this far back
)

type perfPart struct {
	on             bool
	known          bool    // cpu is a real share: the part was there at the look before as well
	cpu, sum, peak float64 // now, summed for the average, highest
	n              int
	ram, ramPeak   uint64
}

type perfMark struct {
	at  time.Time
	cpu time.Duration
}

type netMark struct {
	at   time.Time
	down map[string]int64
	up   map[string]int64
}

// perfState is what the page's questions add up to.
type perfState struct {
	mu    sync.Mutex
	asked time.Time
	since time.Time
	last  map[int]perfMark // each process at the look before
	parts map[string]*perfPart
	net   []netMark // the counters at the last looks, at most perfWindow back
}

// perfKinds notes what each child process of the app is: a window (app, overlay, dash; startChild tells) or the solo
// server.
var (
	perfKindsMu sync.Mutex
	perfKinds   = map[int]string{}
)

// perfNote remembers a child process that was just started; with an empty kind it forgets one that ended.
func perfNote(pid int, kind string) {
	if pid == 0 {
		return
	}
	perfKindsMu.Lock()
	defer perfKindsMu.Unlock()
	if kind == "" {
		delete(perfKinds, pid)
		return
	}
	perfKinds[pid] = kind
}

// perfProcs lists the app's processes (a variable for the tests).
var perfProcs = appProcs

func (a *app) handlePerf(w http.ResponseWriter, r *http.Request) any {
	procs, err := perfProcs()
	return a.perf.look(time.Now(), procs, err == nil, a.netWaysNow())
}

// netWaysNow tells which ways this player has at all: solo has neither a server on the internet nor a crew, and
// Discord is a way only for a crew that meets there (or once something went there, the sign-in for one).
func (a *app) netWaysNow() map[string]bool {
	a.mu.Lock()
	run := a.p2p
	server := a.set.Server != "" && !a.set.Solo && run == nil // the solo server is on this PC: no traffic
	a.mu.Unlock()
	discord := netCtrs["discord"].down.Load()+netCtrs["discord"].up.Load() > 0
	if run != nil {
		doc, _ := run.node.Store.Doc()
		run.mu.Lock()
		discord = discord || run.discord || doc.Meet != nil
		run.mu.Unlock()
	}
	return map[string]bool{"server": server, "crew": run != nil, "discord": discord, "other": true}
}

// look takes one reading and returns what the page shows. has: which ways of the traffic this player has.
func (p *perfState) look(now time.Time, procs []procInfo, ok bool, has map[string]bool) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.parts == nil || now.Sub(p.asked) > perfIdle {
		p.since, p.last, p.parts, p.net = now, map[int]perfMark{}, map[string]*perfPart{}, nil
	}
	p.asked = now
	// In percent of the whole computer on every system, as version 1 and the Task Manager show it: all cores
	// together are 100 %. (A Mac's own list counts one core as 100 %; the two must not mix on one page, the design.)
	cores := float64(runtime.NumCPU())
	known := map[string]bool{} // parts with a process that was there at the look before: their share can be told
	now2 := map[string]*perfPart{}
	seen := map[int]bool{}
	for _, pr := range procs {
		st := now2[pr.Group]
		if st == nil {
			st = &perfPart{}
			now2[pr.Group] = st
		}
		st.on = true
		st.ram += pr.RAM
		seen[pr.PID] = true
		// A process that just started counts from the next look on; the others of its part go on counting (a web
		// view's helper comes and goes, and the part's share must not turn into a dash each time).
		if l, had := p.last[pr.PID]; had && pr.CPU >= l.cpu {
			if dt := now.Sub(l.at).Seconds(); dt > 0.2 {
				st.cpu += (pr.CPU - l.cpu).Seconds() / dt / cores * 100
				known[pr.Group] = true
			}
		}
		p.last[pr.PID] = perfMark{now, pr.CPU}
	}
	for pid := range p.last { // processes that ended
		if !seen[pid] {
			delete(p.last, pid)
		}
	}
	total := &perfPart{}
	for _, id := range perfParts {
		st, was := now2[id], p.parts[id]
		if was == nil {
			was = &perfPart{}
			p.parts[id] = was
		}
		was.on, was.cpu, was.ram, was.known = st != nil, 0, 0, false
		if st == nil {
			continue
		}
		was.cpu, was.ram, was.known = st.cpu, st.ram, known[id]
		was.ramPeak = max(was.ramPeak, st.ram)
		if known[id] {
			was.sum += st.cpu
			was.n++
			was.peak = max(was.peak, st.cpu)
		}
		total.on = true
		total.cpu += st.cpu
		total.ram += st.ram
	}
	tot := p.parts["total"]
	if tot == nil {
		tot = &perfPart{}
		p.parts["total"] = tot
	}
	tot.on, tot.cpu, tot.ram, tot.known = total.on, total.cpu, total.ram, len(known) > 0
	if total.on { // all together at the same moment, so its peak and average are true
		tot.ramPeak = max(tot.ramPeak, total.ram)
		if tot.known {
			tot.sum += total.cpu
			tot.n++
			tot.peak = max(tot.peak, total.cpu)
		}
	}
	// What the page gets (the design, §73): the whole as "total", then the parts. A value that is not measured yet is
	// left out, the page then shows a dash; a zero is a real zero. The program, the app window and the overlay are
	// always listed, running or not, so no row jumps; the dashboard's own window only once it was open. On Windows,
	// with several windows open, one row "shared" stands for all of them.
	row := func(st *perfPart) map[string]any {
		r := map[string]any{}
		if st.on {
			r["ram"] = st.ram
			if st.known { // a share needs two looks
				r["cpu"] = round2(st.cpu)
			}
		}
		if st.n > 0 {
			r["avg"], r["max"] = round2(st.sum/float64(st.n)), round2(st.peak)
		}
		if st.ramPeak > 0 {
			r["ram_max"] = st.ramPeak
		}
		return r
	}
	parts := []map[string]any{}
	together := p.parts["shared"].on // Windows, several windows open: they are one part (webviewGroups)
	for _, id := range perfParts {
		st := p.parts[id]
		switch {
		case id == "dash" && (st.ramPeak == 0 || together), id == "shared" && !together:
			continue
		case together && (id == "window" || id == "overlay"):
			continue
		}
		r := row(st)
		r["id"], r["on"] = id, st.on || id == "main" // the program runs: it is the one answering
		if id == "main" {
			r["id"] = "app" // the page's name for the program itself; "window" is the app's window
		}
		parts = append(parts, r)
	}

	// The traffic: totals since the app started, and per minute from the looks of the last minute. A way this player
	// does not have is left out, unless something went over it since the app started: the rows add up to the whole.
	// The built-in Tailscale's own share shows the same way: once it carried something.
	m := netMark{at: now}
	m.down, m.up = netRead()
	p.net = append(p.net, m)
	for len(p.net) > 1 && now.Sub(p.net[0].at) > perfWindow {
		p.net = p.net[1:]
	}
	first := p.net[0]
	span := now.Sub(first.at).Seconds()
	rated := span >= 4 // two looks are too few for a rate: one request would look like a flood
	ways := []map[string]any{}
	var td, tu, tdm, tum int64
	for _, w := range netWays {
		td, tu = td+m.down[w], tu+m.up[w]
		r := map[string]any{"id": w, "in": m.down[w], "out": m.up[w]}
		if rated { // scaled to a minute
			d, u := int64(float64(m.down[w]-first.down[w])/span*60), int64(float64(m.up[w]-first.up[w])/span*60)
			r["in_min"], r["out_min"] = d, u
			tdm, tum = tdm+d, tum+u
		}
		if has[w] || m.down[w]+m.up[w] > 0 {
			ways = append(ways, r)
		}
	}
	net := map[string]any{"in": td, "out": tu}
	if rated {
		net["in_min"], net["out_min"] = tdm, tum
	}
	return map[string]any{"ok": ok, "since": p.since.Unix(), "cores": runtime.NumCPU(), "total": row(tot),
		"parts": parts, "net": net, "ways": ways, "net_since": appStarted.Unix()}
}

// round2: two decimals. Of a whole computer with twelve cores, an idle overlay takes 0.03 %; with one decimal nearly
// every value read 0.0 and looked like not measured (found by the Mac session, 23.12.).
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// appStarted is when this process began (the traffic counts from then).
var appStarted = time.Now()
