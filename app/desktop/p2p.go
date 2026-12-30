package main

// Crew without a server (v2/P2P-PLAN.md) in the app: the app keeps the crew's data itself, exchanges it with the
// other members' apps over the tailnet, and feeds its own game events and everyone's overlay cards.
//
// Only the exchange (/p2p/v1/…) is reachable from the tailnet, on the app's Tailscale address. The app page,
// settings and dashboard stay on 127.0.0.1.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/crewstate"
	"poecrew/gameplay"
	"poecrew/media"
	"poecrew/p2p"
	"poecrew/server"
	"poecrew/tailnet"
)

const defaultP2PPort = 47821

// p2pRun is the running crew-without-server part of the app.
type p2pRun struct {
	mu        sync.Mutex
	node      *p2p.Node
	srv       *http.Server
	addr      string // own address others reach, "" if no tailnet address was found
	lastSync  time.Time
	reached   int // peers reached in the last round
	tried     int
	refused   int               // peers that answered "not a member"
	older     bool              // the others have a newer version of the exchange and do not talk to this app (syncAll)
	newest    string            // the creator who said so last, "" once they talk to this app again
	removed   bool              // the creator removed this player, for all this app can tell (isOut)
	shut      bool              // the crew's network refuses this device's key: the way cannot open (p2pLoop)
	tn        *tailnet.Node     // built-in Tailscale while the way is open; nil at rest or when the installed Tailscale is used
	up        bool              // the way to the others is open (p2pUp); at rest it is not (live.go)
	upMu      sync.Mutex        // one opening or closing of the way at a time
	inviteMu  sync.Mutex        // one invitation at a time: renewing takes back every key but its own
	builtin   bool              // this crew uses the built-in Tailscale
	rt        http.RoundTripper // how the node's requests travel while the way is open
	started   time.Time         // the way was first opened, or tried to be; zero before (the app rests since its start)
	synced    bool              // reached a member since the start
	area      string            // where the player last went, for the next death
	areaID    string            // the game's id of that area (which act: deaths per part of the game, package crewstate)
	seed      string            // with it the instance (package crewstate: together.go)
	discord   bool              // this app uses no Tailscale for the crew, only its meeting point on Discord (p2pmeet.go)
	meetMu    sync.Mutex
	meet      *p2p.Meet // the place there; guarded by meetMu, as is meetSaved
	meetSaved []byte
	meetAt    time.Time // last exchange that worked
	meetNext  time.Time // the next one is due
	meetSlow  bool      // because everyone has Tailscale
	meetGuest time.Time // until then a friend may join any moment
	meetErr   string
	meetWake  chan struct{}
	ctx       context.Context // ends with the run (meetEnd)
	stop      context.CancelFunc
	dirty     bool
	saving    bool  // the copy is being written right now (dirty was taken, the file is not done)
	logTo     int64 // the game log up to here is in this copy, on disk or about to be written (events.go: logRead)
	wake      chan struct{}
	behind    bool                     // Store.Behind, as last logged
	unheard   map[string]time.Duration // how long this app reaches a member who did not ask it anything (p2pheard.go)
	unheardAt time.Time                // the last round that counted for it
	there     []string                 // the addresses that answered in the last round (syncAll)
	tidied    int64                    // the crew document's version whose files are the only ones left here (p2pTidy)
	leaving   time.Time                // the player left, and this is when there was last something to tell about it (p2pTold)
}

func (a *app) p2pDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "p2p") }

func (a *app) p2pPaths() (key, store string, blobs *p2p.Blobs) {
	d := a.p2pDir()
	return filepath.Join(d, "player.key"), filepath.Join(d, "crew.json"), &p2p.Blobs{Dir: filepath.Join(d, "files")}
}

// tailnetIPv4 finds this PC's Tailscale address (100.64.0.0/10), or "" without Tailscale.
func tailnetIPv4() string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		if ip := tailscaleAddr(i.Name, addrs); ip != "" {
			return ip
		}
	}
	return ""
}

// tailscaleAddr is the Tailscale address among those of one network interface, or "". Phone and hotel networks and other
// VPNs hand out 100.64.0.0/10 as well, and there the app would listen for strangers: Tailscale's interface is the one
// that also has an address in its own IPv6 range, or that is called so (with IPv6 switched off).
func tailscaleAddr(name string, addrs []net.Addr) string {
	ip4, ours := "", strings.Contains(strings.ToLower(name), "tailscale")
	for _, ad := range addrs {
		ipn, ok := ad.(*net.IPNet)
		if !ok {
			continue
		}
		ip, _ := netip.AddrFromSlice(ipn.IP)
		switch ip = ip.Unmap(); {
		case ip.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && ip4 == "":
			ip4 = ip.String()
		case netip.MustParsePrefix("fd7a:115c:a1e0::/48").Contains(ip):
			ours = true
		}
	}
	if !ours {
		return ""
	}
	return ip4
}

// p2pStart opens the crew (from disk, or the node given after create/join) and starts its loop. The way to the
// others opens only while the app is awake (live.go): right away after creating or joining (the invitation that
// follows needs this app's address, and without the way a join is none), otherwise by p2pLoop. Started with the
// PC, the crew's copy is opened for the app page and the dashboard and nothing more, until the game starts.
func (a *app) p2pStart(n *p2p.Node, tn *tailnet.Node) error {
	key, storePath, blobs := a.p2pPaths()
	fresh := n != nil // created or joined just now
	if n == nil {
		id, err := p2p.LoadIdentity(key)
		if err != nil {
			return err
		}
		st, err := p2p.LoadStore(storePath)
		if err != nil {
			return err
		}
		n = &p2p.Node{ID: id, Store: st, Blobs: blobs}
	}
	run := a.p2pRunOf(n, tn != nil)
	if fresh || tn != nil { // without the way this must not go on
		run.started = time.Now()
		if err := a.p2pUp(run, tn); err != nil {
			return err
		}
	}

	seen := map[string]bool{}
	a.p2pCards(run, seen, math.MaxInt64) // what is in the copy already is no news, also from this very second
	a.mu.Lock()
	if a.p2p != nil { // already running (double click)
		a.mu.Unlock()
		a.p2pDown(run)
		return nil
	}
	a.p2p = run
	a.mu.Unlock()
	a.p2pAnnounce()
	go a.p2pLoop(run, storePath, seen) // opens the way if the app is awake, and tries again if that fails
	go a.meetLoop(run)
	if run.builtin {
		go a.tailnetSweep(run)
	}
	return nil
}

// p2pRunOf makes the run of an opened crew: its way to the others is not open yet (p2pUp).
func (a *app) p2pRunOf(n *p2p.Node, builtin bool) *p2pRun {
	run := &p2pRun{node: n, wake: make(chan struct{}, 1), meetWake: make(chan struct{}, 1), dirty: true}
	run.ctx, run.stop = context.WithCancel(context.Background())
	a.mu.Lock()
	run.discord = a.set.P2PDiscord
	a.mu.Unlock()
	run.builtin = !run.discord && (builtin || a.p2pBuiltin())
	if prof, ok := n.Store.Profile(n.ID.ID()); ok && len(prof.Addrs) > 0 {
		run.addr = prof.Addrs[0] // where this app was reached last: the same after a rest
	}
	n.HTTP = &http.Client{Timeout: 15 * time.Second, Transport: run} // through the way that is open (RoundTrip)
	look := func() {
		select {
		case run.wake <- struct{}{}:
		default:
		}
	}
	n.Changed = func() {
		a.bump()
		run.mu.Lock()
		run.dirty = true
		run.mu.Unlock()
		look()
		run.meetPoke(false) // perhaps the crew has a meeting point now, or another one
	}
	n.Asked = func(level bool) { // the first friend of the evening is here: what waited for that (holds) goes to them now
		run.mu.Lock()
		waits := !run.synced
		run.mu.Unlock()
		if waits && level { // with this very answer: behind a firewall they can only ask, and this app never reaches them
			a.p2pFlush(run, true)
			_, storePath, _ := a.p2pPaths()
			a.p2pSave(run, storePath) // on disk first, as in p2pTell
		}
		if waits {
			look()
		}
		a.heardFrom(run)
	}
	return run
}

// p2pBuiltin tells whether the crew uses the built-in Tailscale (what p2pTailnet would start).
func (a *app) p2pBuiltin() bool {
	a.mu.Lock()
	key, oauth := a.set.P2PTSKey, a.set.P2PTSOAuth
	a.mu.Unlock()
	return key != "" || oauth != "" || dirExists(filepath.Join(a.p2pDir(), "tailnet"))
}

// p2pUp opens the run's way to the other members: the built-in Tailscale (tn when create or join just made it,
// else started here) or the installed one, and the listener they reach. p2pDown closes it again.
func (a *app) p2pUp(run *p2pRun, tn *tailnet.Node) error {
	run.upMu.Lock()
	defer run.upMu.Unlock()
	run.mu.Lock()
	up := run.up
	run.mu.Unlock()
	if up { // p2pLoop and an action of the player both asked
		return nil
	}
	n := run.node
	if run.discord { // no way of its own: a Tailscale on this PC belongs to something else
		run.mu.Lock()
		run.rt, run.addr, run.up = http.DefaultTransport, "", true
		run.mu.Unlock()
		return nil
	}
	if tn == nil { // built-in Tailscale, if the crew uses it
		var err error
		if tn, err = a.p2pTailnet(run.ctx, n.ID.ID()); err != nil {
			return err
		}
	}
	a.mu.Lock()
	port := a.set.P2PPort
	a.mu.Unlock()
	if port == 0 {
		port = sidePort(defaultP2PPort)
	}
	listen := ""
	if ip := tailnetIPv4(); ip != "" {
		listen = net.JoinHostPort(ip, strconv.Itoa(port))
	}
	dev := os.Getenv("POECREW_P2P_LISTEN") // e.g. 127.0.0.1:0 to try two apps on one PC
	if dev != "" {
		listen = dev
		run.mu.Lock()
		if was := strings.TrimPrefix(run.addr, "http://"); strings.HasSuffix(dev, ":0") && was != "" {
			listen = was // the same as before the rest, as in a tailnet
		}
		run.mu.Unlock()
	}
	var ln net.Listener
	var rt http.RoundTripper = http.DefaultTransport
	addr := ""
	if tn != nil { // the app is its own device in the crew's tailnet: listen there only
		l, err := tn.Listen(port)
		if err != nil {
			tn.Close()
			return fmt.Errorf("p2p: tailnet listen: %w", err)
		}
		ln, addr = l, tn.Addr(port)
		if t := tn.HTTPClient(15 * time.Second).Transport; t != nil {
			rt = overTailscale(t) // the built-in Tailscale counts it too (netcount.go)
		}
	} else if listen != "" {
		l, err := net.Listen("tcp", listen)
		if err != nil && dev != "" && dev != listen {
			l, err = net.Listen("tcp", dev)
		}
		if err != nil {
			return fmt.Errorf("p2p: cannot listen on %s: %w", listen, err)
		}
		ln, addr = l, "http://"+l.Addr().String()
	} else {
		log.Printf("p2p: no Tailscale address found; this app can reach others but nobody can reach it")
	}
	var srv *http.Server
	if ln != nil {
		h := countedHandler("crew", n.Handler())
		if tn != nil {
			h = countHandler(&netInner, h)
		}
		srv = &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout: time.Minute, WriteTimeout: p2p.FileTime(p2p.MaxBlob) + 15*time.Second, MaxHeaderBytes: 16 << 10}
		go srv.Serve(ln)
	}
	run.mu.Lock()
	run.tn, run.srv, run.rt, run.addr, run.up = tn, srv, rt, addr, true
	run.unheard = nil
	run.builtin = run.builtin || tn != nil
	run.mu.Unlock()
	return nil
}

// p2pDown closes the run's way to the others: the listener, open connections and the built-in Tailscale. The
// crew's copy stays open (the app page and the dashboard read it), and the address stays known.
func (a *app) p2pDown(run *p2pRun) {
	run.upMu.Lock() // an opening in progress is finished first, so nothing is left running (given up if the run is over)
	defer run.upMu.Unlock()
	run.mu.Lock()
	tn, srv, rt := run.tn, run.srv, run.rt
	run.tn, run.srv, run.rt, run.up = nil, nil, nil, false
	run.mu.Unlock()
	if srv != nil {
		srv.Close()
	}
	if t, ok := rt.(interface{ CloseIdleConnections() }); ok {
		t.CloseIdleConnections()
	}
	if tn != nil {
		tn.Close()
	}
}

var errResting = errors.New("p2p: at rest")

// RoundTrip sends the node's requests through the way that is open now; at rest nothing goes out.
func (r *p2pRun) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	rt := r.rt
	r.mu.Unlock()
	if rt == nil {
		return nil, errResting
	}
	return counted("crew", rt).RoundTrip(req) // what goes to the crew's members (netcount.go)
}

// p2pNudge makes a crew without a server look at once whether its way to the others should be open.
func (a *app) p2pNudge() {
	a.mu.Lock()
	runs := []*p2pRun{a.p2p, a.ghost}
	a.mu.Unlock()
	for _, run := range runs {
		if run != nil {
			select {
			case run.wake <- struct{}{}:
			default:
			}
			run.meetPoke(false)
		}
	}
}

// p2pAwaitUp waits for the way to the others after a rest, for what cannot be done without it (logging this
// device out of the crew's tailnet when leaving). The caller has woken the app (handleP2P). Not if the crew's
// network refuses this device: that way never opens. A player removed while their app was off waited the whole half
// minute here when they entered the new code, and again when they left the crew instead (found by the Mac session,
// 24.12.).
func (a *app) p2pAwaitUp(run *p2pRun) {
	a.p2pNudge()
	for t0 := time.Now(); time.Since(t0) < 30*time.Second; time.Sleep(200 * time.Millisecond) {
		run.mu.Lock()
		up, shut := run.up, run.shut
		run.mu.Unlock()
		if up || shut || !a.awake() {
			return
		}
	}
}

// p2pTailnet starts the built-in Tailscale if the crew uses it (a key is set), else returns nil. Without a connection it
// tries for a minute: with ctx, the run's own, whoever ends the run (p2pDown) does not wait for that.
func (a *app) p2pTailnet(ctx context.Context, playerID string) (*tailnet.Node, error) {
	a.mu.Lock()
	key, control, name, oauth := a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PName, a.set.P2PTSOAuth
	a.mu.Unlock()
	fresh := !dirExists(filepath.Join(a.p2pDir(), "tailnet"))
	if fresh && key == "" && oauth != "" { // a new crew of a creator who set up the tailnet before: no setup again
		k, err := ownDeviceKey(oauth, name)
		if err != nil {
			return nil, err
		}
		key, control = k, tsControlURL // OAuth clients exist only at Tailscale; the crew before may have used a Headscale
		a.mu.Lock()
		a.set.P2PTSKey, a.set.P2PTSControl = key, control
		a.save()
		a.mu.Unlock()
	}
	if key == "" && fresh {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return tailnet.Start(ctx, tailnet.Options{Dir: filepath.Join(a.p2pDir(), "tailnet"), Hostname: deviceName(name, playerID),
		AuthKey: key, ControlURL: control, Logf: tailnetLog()})
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// tailnetLog keeps Tailscale's messages out of the app log unless POECREW_TAILNET_LOG=1.
func tailnetLog() func(string, ...any) {
	if os.Getenv("POECREW_TAILNET_LOG") == "1" {
		return log.Printf
	}
	return nil
}

// deviceName is the app's name in the tailnet: poecrew-<name>-<start of the player key>, letters and digits only.
func deviceName(name, id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 20 {
			break
		}
	}
	short := deviceShort(id)
	if b.Len() == 0 {
		return "poecrew-" + short
	}
	return "poecrew-" + b.String() + "-" + short
}

// deviceShort is the end of a player's device name: the first six letters or digits of their key, in lower case.
func deviceShort(id string) string {
	short := strings.ToLower(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, id))
	return short[:min(len(short), 6)]
}

// p2pAnnounce publishes the player's name and address in their profile when they changed.
func (a *app) p2pAnnounce() {
	a.mu.Lock()
	run, name, dID, pic := a.p2p, a.set.P2PName, a.set.DiscordID, a.set.DiscordPic
	if a.set.P2PPic != "" { // an own picture comes before Discord's
		pic = a.set.P2PPic
	}
	a.mu.Unlock()
	if run == nil {
		return
	}
	run.mu.Lock()
	addr, leaving := run.addr, run.leaving
	run.mu.Unlock()
	if !leaving.IsZero() {
		return
	}
	n := run.node
	if pic != "" && (n.Blobs == nil || !n.Blobs.Has(pic)) {
		pic = "" // the file is gone (e.g. after leaving a crew): the others could not fetch it
	}
	want := p2p.Profile{Name: name, DiscordID: dID, Pic: pic, Version: version}
	have, ok := n.Store.Profile(n.ID.ID())
	if addr != "" {
		want.Addrs = []string{addr}
	}
	if ok {
		want.Characters, want.Title = have.Characters, have.Title // set on the profile page, not here
		if have.Name == want.Name && have.DiscordID == want.DiscordID && have.Pic == want.Pic && have.Version == want.Version &&
			slices.Equal(have.Addrs, want.Addrs) && !have.Left {
			return // nothing new to say
		}
	}
	if _, err := n.SetProfile(want); err != nil {
		log.Printf("p2p: profile: %v", err)
	}
}

func mergeAddrs(have, add []string) []string {
	out := append([]string{}, have...)
	for _, a := range add {
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// p2pPeers lists every address worth trying: from the members' profiles and the invitation.
func (a *app) p2pPeers(run *p2pRun) []string {
	if run.discord {
		return nil // others may have Tailscale; this app does not
	}
	a.mu.Lock()
	extra := append([]string{}, a.set.P2PPeers...)
	a.mu.Unlock()
	run.mu.Lock()
	self := run.addr
	run.mu.Unlock()
	var out []string
	for _, p := range mergeAddrs(run.node.Store.Addrs(run.node.ID.ID()), extra) {
		if p != self {
			out = append(out, p)
		}
	}
	return out
}

// p2pLoop syncs with everyone every 30 seconds (or right away when nudged), saves changes and turns new crew
// events into overlay cards. The way to the others is open only while the app is awake (live.go): at rest the
// loop keeps the crew's copy for the app page and the dashboard, and neither sends nor asks.
func (a *app) p2pLoop(run *p2pRun, storePath string, seen map[string]bool) {
	since := time.Now().Unix() // what happened before is no news
	var tried time.Time        // the way was last opened; a failed try waits before the next
	pause := netRetry
	news := func() {
		a.p2pSave(run, storePath) // on disk before the others can have it
		a.p2pCards(run, seen, since)
	}
	var told int64 // the version of the crew document that everybody gets with the round
	// What the creator changes in the middle of a round goes out at once, as a death does (p2pTell): with somebody who
	// does not answer the next round is 15 seconds away (found by the Mac session, 28.12.).
	tell := func() {
		news()
		r, ok := run.node.CrewSince(told)
		if !ok {
			return
		}
		told = r.Seq
		peers := a.p2pPeers(run)
		go func() {
			ctx, cancel := context.WithTimeout(run.ctx, 10*time.Second)
			defer cancel()
			run.node.Publish(ctx, peers, r)
		}()
	}
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		a.mu.Lock()
		still := a.p2p == run
		a.mu.Unlock()
		if !still {
			return
		}
		want := a.awake()
		run.mu.Lock()
		up := run.up
		run.mu.Unlock()
		switch {
		case want && !up && time.Since(tried) >= pause:
			tried = time.Now()
			run.mu.Lock()
			if run.started.IsZero() {
				run.started = tried
			}
			run.mu.Unlock()
			var err error
			run.meanwhile(news, func() { err = a.p2pUp(run, nil) })
			// The crew's network does not let this device in any more: the creator's app took it out together with the
			// player, while this app was off (removeFromTailnet).
			doc, _ := run.node.Store.Doc()
			shut := tailnet.IsKeyRefused(err)
			out := shut && doc.Creator != run.node.ID.ID()
			run.mu.Lock()
			run.shut = shut // nothing waits for this way any more (p2pAwaitUp)
			if out {
				run.removed = true
			}
			run.mu.Unlock()
			a.mu.Lock()
			still = a.p2p == run
			if err != nil {
				log.Printf("p2p: %v", err)
				if !out && still {
					a.lastErr = "p2p.start"
				}
				pause = min(pause*2, 5*time.Minute)
			} else {
				pause = netRetry
				if a.lastErr == "p2p.start" {
					a.lastErr = ""
				}
			}
			a.mu.Unlock()
			if !still { // the crew was left or reset while the way was being opened
				a.p2pDown(run)
				return
			}
			if up = err == nil; up {
				a.p2pAnnounce()
			}
			a.bump()
		case !want && up:
			a.p2pDown(run)
			up, tried, pause = false, time.Time{}, netRetry
			a.bump()
		}
		news()
		reached := 0
		if up {
			tried, refused := len(a.p2pPeers(run)), 0
			var who map[string]bool
			_, told = run.node.Store.Doc()
			run.meanwhile(tell, func() { reached, refused, who = a.syncAll(run, 20*time.Second) })
			a.heardCheck(run, who, time.Now())
			run.mu.Lock()
			if run.reached != reached || run.tried != tried || run.refused != refused {
				a.bump() // who can be reached changed
			}
			run.lastSync, run.reached, run.tried, run.refused = time.Now(), reached, tried, refused
			run.mu.Unlock()
		}
		a.p2pSave(run, storePath)
		if reached > 0 {
			a.dropInvitePeers(run)
		}
		if b := run.node.Store.Behind(); b != run.behind {
			if run.behind = b; b {
				log.Printf("p2p: %v: what the creator changes does not arrive here until this app is updated", p2p.ErrNewer)
			}
			a.bump()
		}
		a.p2pTidy(run)
		a.p2pFlush(run, reached > 0)
		a.p2pCards(run, seen, since)
		if doc, _ := run.node.Store.Doc(); doc.Ended { // the creator deleted the crew: this app leaves too
			if doc.Creator == run.node.ID.ID() {
				// This app deleted it: the "end" action turns the run into a ghost (p2pghost.go). If the app ended in
				// the middle of that, it is done here at the next start; else the crew would stay as if alive.
				if a.p2pGhost(run) {
					a.withdrawInviteKeys()
				}
				return
			}
			log.Printf("p2p: the crew was deleted by its creator")
			go a.p2pEnded(run)
			return
		}
		if reached > 0 { // last: who is there and what is new shows at once, however long the crew's songs take
			run.meanwhile(tell, func() { a.p2pFiles(run) })
		}
		select {
		case <-tick.C:
		case <-run.wake:
			time.Sleep(newsSettle)
		}
	}
}

// p2pTidy removes what the crew has deleted from this PC too, whenever the crew document has changed. While an app still
// passes on a crew that was left (p2pghost.go), the others may ask it for that crew's files.
func (a *app) p2pTidy(run *p2pRun) {
	_, v := run.node.Store.Doc()
	a.mu.Lock()
	mine := a.p2p == run && a.ghost == nil
	keep := []string{a.set.P2PPic, a.set.DiscordPic}
	a.mu.Unlock()
	if !mine || v == run.tidied {
		return
	}
	run.tidied = v
	if n := run.node.TidyFiles(keep...); n > 0 {
		log.Printf("p2p: files the crew no longer uses, now gone here too: %d", n)
	}
}

// newsSettle lets a burst of changes settle.
const newsSettle = 500 * time.Millisecond

// meanwhile does something slow for p2pLoop: a round with the others, where somebody who is not there takes 15 seconds, or
// opening the way to them. News that come in until then, sent by the others, brought by this round or the player's own,
// do not wait for its end.
func (r *p2pRun) meanwhile(news, slow func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		slow()
	}()
	for again := false; ; {
		select {
		case <-r.wake:
			again = true
			time.Sleep(newsSettle)
			news()
		case <-done:
			if again { // the next round passes the news on
				select {
				case r.wake <- struct{}{}:
				default:
				}
			}
			return
		}
	}
}

// dropInvitePeers forgets the invitation's addresses once the members' own are known: they may go stale. Not after the
// run is over: a round that was still waiting for a member then took away the address of the code the crew just moved
// with, and the app never found the others in the new tailnet (found by the Mac session).
func (a *app) dropInvitePeers(run *p2pRun) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.p2p == run && len(a.set.P2PPeers) > 0 && len(run.node.Store.Addrs(run.node.ID.ID())) > 0 {
		a.set.P2PPeers = nil
		a.save()
	}
}

// p2pSave writes the crew's copy if something in it is not on disk yet; when it returns, everything recorded before
// is, unless writing failed (then the next round tries again). It does nothing once the run is over: a round that was
// still waiting for a member when the crew was left or deleted must not write over the copy of the crew after it.
func (a *app) p2pSave(run *p2pRun, storePath string) {
	a.crewFile.Lock()
	defer a.crewFile.Unlock()
	a.mu.Lock()
	crew := a.p2p == run
	mine := crew || a.ghost == run
	a.mu.Unlock()
	run.mu.Lock()
	if !mine || !run.dirty {
		run.mu.Unlock()
		return
	}
	to := run.logTo                     // what the game log said up to here is in the copy that is written now
	run.dirty, run.saving = false, true // until the file is written, nothing may count as kept (events.go: logRead)
	run.mu.Unlock()
	err := run.node.Store.Save(storePath)
	if err != nil {
		log.Printf("p2p: save: %v", err)
	} else if crew { // the place in the log is no longer a ghost's: the app reads on without that crew
		a.logKept(to)
	}
	run.mu.Lock()
	run.saving = false
	run.dirty = run.dirty || err != nil // not kept: the place in the game log stays where it is
	run.mu.Unlock()
}

// p2pCards shows crew events that are new since the last look (not the history at start).
func (a *app) p2pCards(run *p2pRun, seen map[string]bool, since int64) {
	a.mu.Lock()
	want := a.set.Overlay
	a.mu.Unlock()
	want = want && a.cardsNow() && a.setupDone()
	pics := map[string]string{}
	for _, p := range run.node.Store.Players() {
		pics[p.ID] = p.Pic
	}
	items := run.node.Store.Feed(50)
	slices.Reverse(items) // oldest first, the order the cards come in
	var fresh []p2p.FeedItem
	keys := feedKeys(len(items))
	for _, it := range items {
		key := keys(it.Player + "|" + strconv.FormatInt(it.At, 10) + "|" + it.Type + "|" + it.Character + "|" + strconv.Itoa(it.Level))
		if !seen[key] && want && it.At >= max(since, time.Now().Unix()-cardMaxAge) {
			fresh = append(fresh, it)
		}
		seen[key] = true
	}
	me := run.node.ID.ID()
	doc, _ := run.node.Store.Doc() // what the crew switched off (cardEvents)
	a.setStdOff(doc.StdOff)
	entry := func(player string, at int64, kind, character string) string {
		if kind != "death" { // only a death names its character on both sides
			character = ""
		}
		return player + "|" + strconv.FormatInt(at, 10) + "|" + kind + "|" + strings.ToLower(character)
	}
	levels := map[string]int{} // the character's at that time (crewstate): a map's own level is the area's, a death has none
	if len(fresh) > 0 {
		for _, f := range run.node.Store.APIFeed("") {
			levels[entry(f.Account, f.At, f.Kind, f.Character)] = f.Level
		}
	}
	for _, it := range lastCards(fresh) {
		level := levels[entry(it.Player, it.At, it.Type, it.Character)]
		if it.Type == "level" {
			level = it.Level
		}
		for _, e := range a.cardEvents(it.Player == me, me, it.Name, pics[it.Player], it.Character, level, it.Area, it.Cards) {
			a.cards.push(e)
		}
	}
	if len(seen) > 5000 {
		clear(seen)
	}
}

// p2pEvent records one of the player's own game events and sends it straight to the others.
func (a *app) p2pEvent(e *core.LogEvent) {
	a.mu.Lock()
	run := a.p2p
	a.mu.Unlock()
	if run == nil {
		return
	}
	pe := p2p.Event{Character: e.Character, Class: e.Class, Level: e.Level, Area: e.Area, Line: e.Line}
	switch e.Kind {
	case "death", "level":
		pe.Type = e.Kind
	case "act", "map", "crash": // found in the log (package gameplay); the cards are decided when it is recorded
		pe.Type, pe.AreaID, pe.Part, pe.N, pe.Died, pe.LostBy, pe.Continued, pe.Reason =
			e.Kind, e.AreaID, e.Part, e.N, e.Died, e.LostBy, e.Continued, e.Reason
		if e.Kind == "map" {
			pe.Level, pe.Value, pe.Seed, pe.Boss, pe.BossDied = e.AreaLevel, e.Value, e.Seed, e.Boss, e.BossDied
		}
	case "area_gen": // the area's id comes just before its name; it travels with the name
		run.mu.Lock()
		run.areaID, run.seed = e.AreaID, e.Seed
		run.mu.Unlock()
		return
	case "area_name":
		if !gameplay.Place(e.Area) {
			return
		}
		pe.Type = "area"
	case "session_end": // the game was closed: whoever was with them no longer is (crewstate: together.go)
		pe.Type = e.Kind
	case "counters": // what grew since the last report (crewstate: count); no feed entry, no card
		if len(e.Add) == 0 && len(e.Max) == 0 {
			return
		}
		pe.Type, pe.Add, pe.Max = "counters", e.Add, e.Max
	case "afk": // away from the keyboard (Value 1) or back (0): only when it changes, the crew bar shows it
		pe.Type, pe.Value = "afk", min(max(e.Value, 0), 1)
	case "played": // the player typed /played (crewstate: told); the app never types anything into the game
		if e.Value <= 0 {
			return
		}
		pe.Type, pe.Stat, pe.Value = "stat", "played", e.Value
	case "deaths": // the game's answer to /deaths lifts the character's count (crewstate: told)
		if e.Value <= 0 {
			return
		}
		pe.Type, pe.Stat, pe.Value = "stat", "deaths", e.Value
	case "login": // the game is at its login server: which character plays is open again
		pe.Type, pe.Stat = "stat", "login"
	default:
		return
	}
	at := time.Now()
	if e.At > 0 { // read later than it was written
		at = time.Unix(e.At, 0)
	}
	run.mu.Lock()
	switch { // a death line names no area: it happened where the player last went
	case pe.Type == "area":
		run.area = pe.Area
		pe.AreaID, pe.Seed = run.areaID, run.seed
	case pe.Type == "death" && pe.Area == "":
		pe.Area, pe.AreaID = run.area, run.areaID
	}
	run.mu.Unlock()
	a.p2pRecord(run, pe, at)
}

// holds tells whether own events wait for the first exchange with the crew (see p2pRecord): until it was reached, or
// two minutes after the way to it was first opened. That can be hours after the app's start. Call with r.mu held.
func (r *p2pRun) holds(peers int, now time.Time) bool {
	return !r.synced && peers > 0 && (r.started.IsZero() || now.Sub(r.started) < 2*time.Minute)
}

// ways counts where this app could meet the crew: the members' addresses and the meeting point.
func (r *p2pRun) ways(peers []string) int {
	if doc, _ := r.node.Store.Doc(); doc.Meet != nil {
		return len(peers) + 1
	}
	return len(peers)
}

// p2pRecord records one own event. The player sees it at once, its card as well as the numbers. But if this copy lost
// its data (reinstall, restored key), the event's number may already be taken by one the others have; numbered now, it
// would split the copies for good. So its number, and the way to the others, wait for the first exchange with the crew,
// which brings back our own events, for a member who asks here and knows none that are missing, or for two minutes
// (package p2p: held.go).
func (a *app) p2pRecord(run *p2pRun, pe p2p.Event, at time.Time) {
	peers := a.p2pPeers(run)
	run.mu.Lock()
	hold := run.holds(run.ways(peers), time.Now())
	run.mu.Unlock()
	if hold {
		if err := run.node.Hold(pe, at); err != nil {
			log.Printf("p2p: event: %v", err)
		}
		return
	}
	recs := a.p2pSettle(run) // the wait is over, but these were not numbered yet: they come first
	r, err := run.node.AddEventAt(pe, at)
	if err != nil {
		log.Printf("p2p: event: %v", err)
	} else {
		recs = append(recs, r)
	}
	a.p2pTell(run, peers, recs)
}

func (a *app) p2pSettle(run *p2pRun) []p2p.Record {
	recs, err := run.node.Settle()
	if err != nil {
		log.Printf("p2p: event: %v", err)
	}
	return recs
}

// errHistoryLater: the crew was not reached yet since the app's start; the lines are to be brought again in a while.
var errHistoryLater = errors.New("p2p: the crew was not reached yet")

// p2pHistory records deaths and level-ups from the game log read again, at most 500 at a time, and tells how many were
// new (package p2p: past.go). As with other events of the player's own the crew is asked first what it knows (p2pRecord):
// nothing is kept here until then, the caller has the log.
func (a *app) p2pHistory(events []*core.LogEvent) (deaths, levels int, err error) {
	run := a.p2pNow()
	if run == nil {
		return 0, 0, errP2PNotRunning
	}
	peers := a.p2pPeers(run)
	run.mu.Lock()
	hold := run.holds(run.ways(peers), time.Now())
	run.mu.Unlock()
	if hold {
		a.gate.seen(&a.gate.asked) // at rest the way to the crew is closed
		a.p2pNudge()
		return 0, 0, errHistoryLater
	}
	lines := map[string][]p2p.PastLine{}
	for _, e := range events {
		l := p2p.PastLine{At: e.At, Line: e.Line}
		switch e.Kind {
		case "level":
			if l.Level, l.Class = e.Level, e.Class; e.Level < 1 {
				continue
			}
		case "death":
			l.AreaID, l.Area = e.AreaID, e.Area
		default:
			continue
		}
		lines[e.Character] = append(lines[e.Character], l)
	}
	recs := a.p2pSettle(run) // the live ones that waited come first
	past, deaths, levels, err := run.node.AddPast(lines)
	a.p2pTell(run, peers, append(recs, past...))
	return deaths, levels, err
}

// p2pTell sends own events right away when one of them matters for the overlays.
func (a *app) p2pTell(run *p2pRun, peers []string, recs []p2p.Record) {
	send, meet := false, false
	for _, r := range recs {
		var e p2p.Event
		if r.Decode(&e) != nil {
			continue
		}
		switch e.Type {
		case "area", "stat": // travel with the next regular sync, no need to hurry
		case "death", "level", "act", "map", "crash":
			send, meet = true, true
		default: // goes to the meeting point with the next look
			send = true
		}
	}
	if send {
		go func() {
			// First on disk, then to the others: the loop may be waiting for a member who does not answer. Ended hard
			// before the copy was written, this app would give the event's number to another one.
			_, storePath, _ := a.p2pPaths()
			a.p2pSave(run, storePath)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			run.node.Publish(ctx, peers, recs...)
		}()
	}
	if meet {
		run.meetNews()
	}
}

// p2pFlush numbers the events that waited, once the crew was reached (or after two minutes alone).
func (a *app) p2pFlush(run *p2pRun, reached bool) {
	peers := a.p2pPeers(run)
	run.mu.Lock()
	if reached {
		run.synced = true
	}
	hold := run.holds(run.ways(peers), time.Now())
	run.mu.Unlock()
	if !hold {
		a.p2pTell(run, peers, a.p2pSettle(run))
	}
}

// p2pStop stops exchanging; the data stays on disk.
func (a *app) p2pStop() {
	a.mu.Lock()
	run := a.p2p
	a.p2p = nil
	a.mu.Unlock()
	if run == nil {
		return
	}
	run.meetEnd()
	a.p2pDown(run)
	_, storePath, _ := a.p2pPaths()
	a.crewFile.Lock() // after a round's own save that may be writing (p2pSave); nothing writes the copy after this
	defer a.crewFile.Unlock()
	run.mu.Lock()
	to := run.logTo
	run.mu.Unlock()
	if err := run.node.Store.Save(storePath); err != nil {
		log.Printf("p2p: save: %v", err)
		return
	}
	a.logKept(to) // the place in the game log goes with the copy: a clean end reads no line twice
}

// resumeP2P starts the crew-without-server part at app start if it was on.
func (a *app) resumeP2P() {
	a.mu.Lock()
	on, ended := a.set.P2P, a.set.P2PEndedAt != 0
	a.mu.Unlock()
	if !on {
		if ended {
			a.resumeGhost() // a crew this player deleted, still to be told to the others
		}
		return
	}
	if err := a.p2pStart(nil, nil); err != nil {
		log.Printf("p2p: %v", err)
		code := "p2p.start"
		if errors.Is(err, p2p.ErrNewer) { // a newer version of the app was here before
			code = "p2p.outdated"
		}
		a.mu.Lock()
		a.lastErr = code
		a.mu.Unlock()
	}
}

// ── App page API ─────────────────────────────────────────────────────────────

func (a *app) p2pState() map[string]any {
	a.mu.Lock()
	run, on, auto, lent, ghost, heard := a.p2p, a.set.P2P, a.set.P2PTSOAuth != "", a.set.P2PTSLent, a.ghost, a.set.P2PHeard
	a.mu.Unlock()
	out := map[string]any{"on": on, "running": run != nil, "tailscale": tailnetIPv4() != "", "tailnet_auto": auto}
	if ghost != nil { // still being passed on; a new crew ends that (p2pghost.go)
		doc, _ := ghost.node.Store.Doc()
		out["passing"], out["leaving"] = doc.Ended, !doc.Ended // a crew this player deleted, or one they left
	}
	if run == nil {
		return out
	}
	n := run.node
	doc, rev := n.Store.Doc()
	run.mu.Lock()
	out["addr"], out["reached"], out["tried"], out["refused"] = run.addr, run.reached, run.tried, run.refused
	out["resting"], out["builtin_tailscale"] = !run.up, run.builtin // at rest: the way opens with the game (live.go)
	out["tailnet_lent"] = run.builtin && !auto && lent              // the crew was handed over: this app cannot let anyone into its tailnet
	if h := run.heardState(heard); h != "" {
		out["heard"] = h
	}
	only := run.onlyDiscord(doc)
	out["meet_only"], out["meet_error"] = only, run.meetErr // meet_only: this app has no other way
	if run.isOut() || run.reached == 0 && run.meetErr == "p2p.meet_out" {
		// Removed: the page says so when all who were asked refuse. Those whose app is off cannot, and they do not matter.
		out["tried"] = max(run.refused, 1)
		out["refused"] = out["tried"]
	}
	if !run.meetAt.IsZero() {
		out["meet_at"] = run.meetAt.Format(time.RFC3339)
	}
	if !run.lastSync.IsZero() {
		out["last_sync"] = run.lastSync.Format(time.RFC3339)
	}
	out["outdated"] = run.older || n.Store.Behind() // the others' apps, or the creator's, are newer: not all of it arrives here
	run.mu.Unlock()
	out["crew"] = doc.Name
	// Another one with every change by the creator, as with a crew server (crewRev): what wakes the page is already in it.
	// last_sync is not until the round is over, and nothing tells the page then (found by the Mac session, 28.12.).
	out["rev"] = rev
	out["me"] = n.ID.ID()
	out["suggested"] = slices.DeleteFunc(n.Store.Suggested(n.ID.ID()), func(c *crewstate.Character) bool { return isFellow(c.Name) }) // for the notice; with a server it is in "me" (ui.go)
	out["creator"] = doc.Creator == n.ID.ID()
	out["players"] = n.Store.Players()
	out["feed"] = n.Store.Feed(30)
	out["media"] = doc.Media
	out["meet"] = doc.Meet != nil // the crew has a meeting point on Discord; its address is never shown again
	out["slots"] = media.Slots
	out["themes"] = media.Themes
	if prof, ok := n.Store.Profile(n.ID.ID()); ok {
		out["profile"] = prof
	}
	return out
}

type p2pIn struct {
	Crew       string          `json:"crew"`
	Name       string          `json:"name"`
	Code       string          `json:"code"`
	ID         string          `json:"id"`
	Days       int             `json:"days"`
	Slot       string          `json:"slot"`
	Channel    string          `json:"channel"`
	Token      string          `json:"token"`
	Way        string          `json:"way"` // join: "discord" leaves the code's Tailscale access aside
	Characters []p2p.Character `json:"characters"`
	Rows       []charRow       `json:"-"`       // profile from the dashboard: only the fields a row has change
	Consent    bool            `json:"consent"` // create/join: the player confirmed switching on the built-in Tailscale
}

// handleP2P runs the crew-without-server actions of the app page.
func (a *app) handleP2P(w http.ResponseWriter, r *http.Request) any {
	var in p2pIn
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	a.wakeForPage() // what the player changes goes to the others now, not with the next game (live.go)
	out, err := a.p2pAction(r.PathValue("action"), in)
	if err != nil {
		log.Printf("p2p %s: %v", r.PathValue("action"), err)
		return map[string]string{"error": p2pErrCode(err)}
	}
	if out == nil {
		out = map[string]bool{"ok": true}
	}
	return out
}

var (
	errP2PNotRunning = errors.New("p2p.not_running")
	errAlreadyInCrew = errors.New("p2p: already in a crew")
	errBadName       = errors.New("p2p: name")
	errNameTooSoon   = errors.New("p2p: name changed less than a week ago")
	errConfirmName   = errors.New("p2p: the crew's name was not repeated")
	errBadCrewName   = errors.New("p2p: crew name")
	errTooManyChars  = errors.New("p2p: too many characters")
	errNoCharacter   = errors.New("p2p: no such character")
	errNoConsent     = errors.New("tailnet.consent")
	errCreatorLeaves = errors.New("p2p: the creator hands the crew over first")
	errNotCreator    = errors.New("p2p: only the creator invites")
	errInviteTailnet = errors.New("p2p: no access to the crew's tailnet to give away")
	errCodeNoAnswer  = errors.New("p2p: nobody answers at the code's addresses")
)

func p2pErrCode(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case errors.Is(err, tailnet.ErrSetupToken):
		return "p2p.setup_token"
	case errors.Is(err, tailnet.ErrSetupPolicy):
		return "p2p.setup_policy"
	case errors.Is(err, tailnet.ErrSetupClient):
		return "p2p.setup_client"
	case errors.Is(err, tailnet.ErrSetupOffline):
		return "p2p.setup_offline"
	// Tailscale's API was asked for a key (ownDeviceKey, inviteTailnet), and nothing has changed yet. Before the words
	// further down: "connect" there means that nobody of the crew answers.
	case tailnet.IsAdminRefused(err):
		return "p2p.tailnet_admin_refused"
	case strings.Contains(s, "tailnet admin"):
		return "p2p.setup_offline"
	case errors.Is(err, p2p.ErrNewer):
		return "p2p.outdated"
	case errors.Is(err, p2p.ErrOlder):
		return "p2p.peer_outdated"
	case errors.Is(err, errNoConsent):
		return "tailnet.consent"
	case errors.Is(err, errP2PNotRunning):
		return "p2p.not_running"
	case errors.Is(err, errAlreadyInCrew):
		return "p2p.already_in_crew"
	case errors.Is(err, errBadName):
		return "p2p.name"
	case errors.Is(err, errNameTooSoon):
		return "name.too_soon"
	case errors.Is(err, errCreatorLeaves):
		return "crew.creator_must_transfer"
	case errors.Is(err, errInviteTailnet):
		return "p2p.invite_tailnet"
	case errors.Is(err, errCodeNoAnswer): // friends may be there: only the one who made the code was asked
		return "p2p.code_no_answer"
	case strings.Contains(s, "crew is full"):
		return "crew.full"
	case errors.Is(err, errConfirmName):
		return "crew.confirm_name"
	case errors.Is(err, errBadCrewName):
		return "p2p.crew_name"
	case errors.Is(err, errTooManyChars):
		return "p2p.too_many_characters"
	case errors.Is(err, errNoCharacter):
		return "not_found"
	case errors.Is(err, p2p.ErrMeetHook):
		return "p2p.meet_address"
	case errors.Is(err, p2p.ErrMeetGone):
		return "p2p.meet_gone"
	case errors.Is(err, p2p.ErrMeetOut):
		return "p2p.not_let_in"
	case errors.Is(err, errMeetOnlyWay):
		return "p2p.meet_only_way"
	case errors.Is(err, p2p.ErrMeetWait), strings.Contains(s, "Discord"):
		return "p2p.meet_failed"
	case errors.Is(err, p2p.ErrInviteAuthor):
		return "p2p.invite_author"
	case strings.Contains(s, "does not count any more"):
		return "p2p.invite_withdrawn"
	case strings.Contains(s, "not let in"):
		return "p2p.not_let_in"
	case strings.Contains(s, "not a member"), strings.Contains(s, "was removed"):
		return "p2p.unknown_player"
	case strings.Contains(s, "expired"):
		return "p2p.invite_expired"
	case strings.Contains(s, "withdrawn"):
		return "p2p.invite_withdrawn"
	case strings.Contains(s, "invitation code"), strings.Contains(s, "signature"):
		return "p2p.invite_bad"
	case strings.Contains(s, "connect"), strings.Contains(s, "timeout"), strings.Contains(s, "no address"):
		return "p2p.unreachable"
	case strings.Contains(s, "creator"):
		return "p2p.not_creator"
	case tailnet.IsKeyRefused(err):
		return "p2p.tailnet_refused"
	case strings.Contains(s, "tailnet key"):
		return "p2p.tailnet_key"
	case strings.Contains(s, "tailnet"):
		return "p2p.tailnet_failed"
	case strings.Contains(s, "build link"):
		return "p2p.build_link"
	case strings.Contains(s, "media.quota"):
		return "media.quota"
	case strings.Contains(s, "media.duplicate"):
		return "media.duplicate"
	case strings.Contains(s, "media.list_full"):
		return "media.list_full"
	case errors.Is(err, context.DeadlineExceeded): // whoever is away in a tailnet does not refuse, they just never answer
		return "p2p.unreachable"
	}
	return "p2p.failed"
}

// charRow is one character as a save sends it; nil fields stay as they are.
type charRow struct {
	Name     string  `json:"name"`
	Class    *string `json:"class"`
	Main     bool    `json:"main"`
	Hidden   *bool   `json:"hidden"`
	BuildURL *string `json:"build_url"`
	Level    int     `json:"level"` // quiet start value, taken only for a character with none yet
}

func fullRow(c p2p.Character) charRow {
	return charRow{Name: c.Name, Class: &c.Class, Main: c.Main, Hidden: &c.Hidden, BuildURL: &c.BuildURL, Level: c.Level}
}

// ownProfileBack gives a player who comes back what they last said about themselves. The crew may never have heard
// of it: a character entered just before the creator removed them, or while they were out. Joining anew starts from
// what the crew knows, and the old copy's newer word did not get through; such a character was gone, at the player's
// and at everybody's, its deaths counted nowhere, and no notice said so, because the app had shown that character
// before (found by the Mac session, 23.12.). Characters are only added and the known ones brought up to the player's
// last word; none goes. The title and the picture are theirs to say as well. Name, addresses and "left" stay as the
// join set them. A copy older than what the crew knows (a backup, a second PC) has nothing to say: what the player has
// hidden or taken out since would be back.
func ownProfileBack(n *p2p.Node, old *p2p.Store) {
	me := n.ID.ID()
	was, ok := old.Profile(me)
	if !ok || old.CrewID() != n.Store.CrewID() || old.ProfileVersion(me) <= n.Store.ProfileVersion(me) {
		return
	}
	now, _ := n.Store.Profile(me)
	rows := make([]charRow, len(was.Characters))
	for i, c := range was.Characters {
		rows[i] = fullRow(c)
	}
	chars, err := mergeCharacters(now.Characters, rows)
	if err != nil {
		log.Printf("p2p: the own profile from the old copy: %v", err)
		return
	}
	if slices.Equal(chars, now.Characters) && was.Title == now.Title && was.Pic == now.Pic && was.DiscordID == now.DiscordID {
		return
	}
	now.Characters, now.Title, now.Pic, now.DiscordID = chars, was.Title, was.Pic, was.DiscordID
	if _, err := n.SetProfile(now); err != nil {
		log.Printf("p2p: the own profile from the old copy: %v", err)
	}
}

// mergeCharacters adds rows to the profile's characters and updates the known ones (by name); it never removes one,
// as on a server (nixny, 22.12.: "maximal zusätzlich, niemals ersetzen"). A row marked main becomes the main one;
// without one the main stays. Empty rows of a form are skipped.
func mergeCharacters(old []p2p.Character, rows []charRow) ([]p2p.Character, error) {
	out := slices.Clone(old)
	main := -1
	for _, r := range rows {
		name, ok := cleanP2PName(r.Name, 40)
		if !ok {
			continue
		}
		i := slices.IndexFunc(out, func(c p2p.Character) bool { return strings.EqualFold(c.Name, name) })
		if i < 0 {
			out = append(out, p2p.Character{Name: name})
			i = len(out) - 1
		}
		c := &out[i]
		if r.Class != nil {
			c.Class, _ = cleanP2PName(*r.Class, 40)
		}
		if r.Hidden != nil {
			c.Hidden = *r.Hidden
		}
		if r.BuildURL != nil {
			build := strings.TrimSpace(*r.BuildURL)
			if build != "" && (!strings.HasPrefix(build, "https://") || len(build) > 300 || strings.ContainsAny(build, " \"<>")) {
				return nil, errors.New("p2p: build link")
			}
			c.BuildURL = build
		}
		if c.Level == 0 && r.Level > 0 && r.Level <= 100 {
			c.Level = r.Level
		}
		if r.Main && main < 0 {
			main = i
		}
	}
	if len(out) > 20 {
		return nil, errTooManyChars
	}
	if main >= 0 {
		for i := range out {
			out[i].Main = i == main
		}
	}
	if len(out) > 0 && !slices.ContainsFunc(out, func(c p2p.Character) bool { return c.Main }) {
		out[0].Main = true
	}
	return out, nil
}

func cleanP2PName(s string, max int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || len([]rune(s)) > max {
		return "", false
	}
	return s, true
}

// p2pUnjoin takes this app out of the tailnet of a crew it could not join (tn: its device there, if it got that far).
// Tailscale ignores a new key while a device is logged in, so with the device kept the next crew, joined or made
// here, would sit in this one's tailnet, where nobody finds it. Another try with the same code logs in anew.
func (a *app) p2pUnjoin(tn *tailnet.Node) {
	if tn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := tn.Logout(ctx); err != nil {
			log.Printf("tailnet: logout: %v", err)
		}
		cancel()
		tn.Close()
	}
	os.RemoveAll(filepath.Join(a.p2pDir(), "tailnet"))
	a.mu.Lock()
	a.set.P2PTSKey, a.set.P2PTSControl = "", ""
	a.save()
	a.mu.Unlock()
}

// reachable keeps the app awake for a while after an invitation (live.go): the friend's app has to reach this one to
// join. Not if the crew has a meeting point, where friends join without anyone: there the app only looks more often,
// if it is awake anyway.
func (a *app) reachable(run *p2pRun) {
	if doc, _ := run.node.Store.Doc(); doc.Meet == nil {
		a.gate.seen(&a.gate.invite)
		return
	}
	run.mu.Lock()
	run.meetGuest = time.Now().Add(meetInvite)
	run.mu.Unlock()
	run.meetPoke(true)
}

// onlyDiscord tells whether the meeting point is this app's only way: chosen so, or the crew has one and this PC has
// no Tailscale, neither its own nor the app's. The caller holds r.mu.
func (r *p2pRun) onlyDiscord(doc p2p.CrewDoc) bool {
	return r.discord || doc.Meet != nil && r.addr == "" && !r.builtin
}

// p2pRejoin takes a new code of the own crew. It is the way back when the crew's webhook was deleted in Discord, from
// Discord only to Tailscale, once the crew has it, and into another tailnet: a crew handed over moves to the new
// creator's when that one sets Tailscale up.
func (a *app) p2pRejoin(run *p2pRun, c p2p.InviteCode, inv p2p.Invite, in p2pIn) error {
	if err := run.node.InviteCounts(c, inv); err != nil && !errors.Is(err, p2p.ErrInviteAuthor) {
		return err // withdrawn
	}
	doc, _ := run.node.Store.Doc()
	run.mu.Lock()
	only, builtin := run.onlyDiscord(doc), run.builtin
	run.mu.Unlock()
	// Also from a Tailscale the player installed: the creator's app has one of its own now, perhaps in another tailnet.
	canMove := !only && c.Tailnet != nil && in.Way != "discord"
	// there: the code's author answers at its addresses in the network this app is in. Asked only where it decides.
	there := (canMove || !only && c.Meet == nil) && a.reaches(run, c)
	// here: the code brings the very access this app is in the crew's network with, and its device there runs, so
	// there is nowhere to move to. Entered once more while the creator was away, the same code gave the app a new
	// device in the same network and the answer "taken over" (found by the Mac session, 23.12.). If the device does
	// not come up (its folder is damaged, say), the same code is the way back: the move makes a new one (the
	// infrastructure session). Asked after reaches, which waits for the device.
	a.mu.Lock()
	key, control := a.set.P2PTSKey, a.set.P2PTSControl
	a.mu.Unlock()
	run.mu.Lock()
	here := builtin && alreadyThere(c, key, control, run.up, run.addr)
	run.mu.Unlock()
	moves := canMove && !there && !here
	toTailscale := only && in.Way != "discord" && (c.Tailnet != nil || len(c.Peers) > 0) || moves
	if toTailscale && !in.Consent {
		return errNoConsent
	}
	if c.Meet != nil {
		err := a.meetNow(run, func(ctx context.Context, m *p2p.Meet) error { return run.node.MeetAt(ctx, m, c, inv) })
		if err != nil && (!toTailscale || errors.Is(err, p2p.ErrMeetOut) || errors.Is(err, p2p.ErrInviteAuthor)) {
			return err
		}
	} else if !toTailscale {
		// The own crew's code, and nothing about the way changes. "You are in a crew already, leave it first" was
		// the wrong answer to someone who is in this very crew (found by the Mac session, 23.12.: the field for a
		// new code is on every member's page now, and a code is entered twice). If nobody answers at the code's
		// addresses, the app says so. Else the addresses are taken, since the creator's may be new, and a round
		// starts: but only from the creator's own code (newCreator), or anyone could point this app at theirs.
		if !there {
			return errCodeNoAnswer
		}
		if err := a.newCreator(run, c, inv); err != nil {
			return err
		}
		a.mu.Lock()
		if len(c.Peers) > 0 && a.p2p == run {
			a.set.P2PPeers = c.Peers
			a.save()
		}
		a.mu.Unlock()
		a.p2pNudge()
		return nil
	}
	if !toTailscale {
		return nil
	}
	a.p2pStop() // first, so that no round of the old way touches what the code brings (dropInvitePeers)
	a.mu.Lock()
	was, peers, key, control, lent := a.set.P2PDiscord, a.set.P2PPeers, a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSLent
	a.set.P2PDiscord, a.set.P2PPeers = false, c.Peers
	if c.Tailnet != nil {
		a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSLent = c.Tailnet.Key, c.Tailnet.Control, c.Tailnet.Lent
	}
	name := a.set.P2PName
	a.save()
	a.mu.Unlock()
	dir := filepath.Join(a.p2pDir(), "tailnet")
	if moves && dirExists(dir) { // the device in the tailnet so far is kept until the new one works
		os.RemoveAll(dir + ".old")
		if err := os.Rename(dir, dir+".old"); err != nil {
			log.Printf("tailnet: %v", err)
		}
	}
	if err := a.p2pStart(nil, nil); err != nil {
		return err
	}
	run = a.p2pNow()
	if run == nil {
		return nil
	}
	err := a.p2pUp(run, nil) // the player waits for "connected"
	if err == nil {
		if err = a.newCreator(run, c, inv); err != nil {
			a.p2pQuitTailnet(run, false)
		}
	}
	if err == nil {
		if dirExists(dir + ".old") {
			go tailnetForget(dir+".old", deviceName(name, run.node.ID.ID()), control)
		}
		return nil
	}
	a.p2pStop() // it did not work: back to where the crew met until now
	os.RemoveAll(dir)
	if dirExists(dir + ".old") {
		os.Rename(dir+".old", dir)
	}
	a.mu.Lock()
	a.set.P2PDiscord, a.set.P2PPeers, a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSLent = was, peers, key, control, lent
	a.save()
	a.mu.Unlock()
	if e := a.p2pStart(nil, nil); e != nil {
		return e
	}
	return err
}

// newCreator checks where a code led this app: if it is not from the creator this app knows, the crew has to say there
// that it was handed over.
func (a *app) newCreator(run *p2pRun, c p2p.InviteCode, inv p2p.Invite) error {
	err := run.node.InviteCounts(c, inv)
	for end := time.Now().Add(20 * time.Second); errors.Is(err, p2p.ErrInviteAuthor) && time.Now().Before(end); {
		if !a.reaches(run, c) {
			time.Sleep(time.Second) // a new device needs a moment to find the others
		}
		err = run.node.InviteCounts(c, inv)
	}
	return err
}

// alreadyThere tells whether a code leads where this app is: it brings the Tailscale access the app has (key and
// control server), and the app's device there is up with an address.
func alreadyThere(c p2p.InviteCode, key, control string, up bool, addr string) bool {
	return c.Tailnet != nil && c.Tailnet.Key != "" && c.Tailnet.Key == key && c.Tailnet.Control == control && up && addr != ""
}

// reaches tells whether the creator who made the code answers at one of its addresses, in the tailnet this app is in.
func (a *app) reaches(run *p2pRun, c p2p.InviteCode) bool {
	a.p2pAwaitUp(run)
	ok := make(chan bool, len(c.Peers))
	ctx, cancel := context.WithTimeout(run.ctx, 10*time.Second)
	defer cancel()
	for _, p := range c.Peers {
		go func() {
			who, err := run.node.SyncWho(ctx, p)
			ok <- err == nil && who == c.Invite.Author
		}()
	}
	for range c.Peers {
		if <-ok {
			return true
		}
	}
	return false
}

// outNeedsYes tells whether a removed player's new code needs their yes before the app joins anew: it brings
// Tailscale, the crew's own network or addresses in one. Not if the player chose Discord only for a code that has
// both: the join leaves the code's Tailscale aside then, and "without your yes" was the wrong answer to that choice.
func outNeedsYes(c p2p.InviteCode, way string) bool {
	return (c.Tailnet != nil || len(c.Peers) > 0) && !(c.Meet != nil && way == "discord")
}

// p2pOut tells whether the creator removed this player and made the invitation since then.
func (a *app) p2pOut(run *p2pRun, inv p2p.Invite) bool {
	doc, _ := run.node.Store.Doc()
	run.mu.Lock()
	defer run.mu.Unlock()
	refused := run.isOut() || run.refused > 0 && run.reached == 0 || run.meetErr == "p2p.meet_out"
	in := run.node.Store.IsMember(run.node.ID.ID()) // for all this app knows
	return refused && (inv.Epoch > doc.InviteEpoch || !in && inv.Epoch == doc.InviteEpoch)
}

// p2pFarewell tells the others that this player leaves. It returns whether that is done (p2pTold).
func (a *app) p2pFarewell(run *p2pRun) bool {
	n, me := run.node, run.node.ID.ID()
	run.mu.Lock()
	run.leaving = time.Now()
	knows := run.crewKnows()
	run.mu.Unlock()
	if knows || !n.Store.IsMember(me) || len(n.Store.MemberIDs()) < 2 {
		return true
	}
	prof, _ := n.Store.Profile(me)
	prof.Left, prof.Addrs = true, nil
	if _, err := n.SetProfile(prof); err != nil {
		log.Printf("p2p: leaving: %v", err)
		return true
	}
	for range 2 { // twice: the crew may just have been handed to this player
		a.meetRound(run, true)
		if a.p2pTold(run, nil) {
			return true
		}
		a.p2pAwaitUp(run)
		_, refused, who := a.syncAll(run, 6*time.Second)
		log.Printf("p2p: leaving: %d of the crew heard it, %d do not count this player any more", len(who), refused)
		if len(who) == 0 && refused > 0 || a.p2pTold(run, who) {
			return true
		}
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.crewKnows() // perhaps only the tries just now showed it
}

// p2pTold tells whether the crew knows that this player left: its creator does, who could otherwise still hand the crew
// to them, or it is at the meeting point. If that just happened, the crew goes back, which is news again. who answered
// a moment ago.
func (a *app) p2pTold(run *p2pRun, who map[string]bool) bool {
	n, me := run.node, run.node.ID.ID()
	doc, _ := n.Store.Doc()
	if doc.Ended || !n.Store.IsMember(me) || len(n.Store.MemberIDs()) == 0 {
		return true
	}
	if doc.Creator == me {
		if _, err := n.HandBack(); err != nil {
			log.Printf("p2p: handing the crew back: %v", err)
			return true
		}
		run.mu.Lock()
		run.leaving, run.dirty = time.Now(), true
		run.mu.Unlock()
		run.meetPoke(true)
		select {
		case run.wake <- struct{}{}:
		default:
		}
		return false
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return who[doc.Creator] || run.meetAt.After(run.leaving) || run.meetErr == "p2p.meet_out"
}

// syncAll exchanges with every member at once: how many were reached, how many refused, and who answered. It
// notes in run.removed whether the creator removed this player: one of the others says so and nobody was reached (an old
// copy may not know yet that the player is back). That stays until somebody takes the player again: once their device is
// out of the crew's network, nobody can say it any more.
func (a *app) syncAll(run *p2pRun, wait time.Duration) (reached, refused int, who map[string]bool) {
	removed := false
	newer := map[string]bool{} // who has a newer version of the exchange
	who = map[string]bool{}
	var there []string
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, p := range a.p2pPeers(run) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			id, err := run.node.SyncWho(ctx, p)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				reached++
				who[id] = true
				there = append(there, p)
			} else if p2p.Refused(err) {
				refused++
				removed = removed || p2p.SaysRemoved(err)
			} else if errors.Is(err, p2p.ErrNewer) {
				if id = run.node.Store.AddrOwner(p); id == "" { // from the invitation
					id = p
				}
				newer[id] = true
			}
		}()
	}
	wg.Wait()
	doc, _ := run.node.Store.Doc()
	run.mu.Lock()
	run.there = there
	if removed = reached == 0 && (removed || run.removed); run.removed != removed {
		run.removed = removed
		a.bump()
	}
	// Any app can say that it is newer. It counts from the creator, until they talk to this app again, or from more
	// players than still talk to it; and when nobody answers, it stays as it was. So one member cannot tell everybody
	// else for good that their app is too old.
	if newer[doc.Creator] {
		run.newest = doc.Creator
	} else if who[doc.Creator] {
		run.newest = ""
	}
	if older := run.newest == doc.Creator || len(newer) > len(who); len(newer)+len(who) > 0 && older != run.older {
		run.older = older
		if older {
			log.Printf("p2p: %v", p2p.ErrNewer)
		}
		a.bump()
	}
	run.mu.Unlock()
	return reached, refused, who
}

// p2pFiles loads the crew's files that are missing here from everybody who just answered, at once. How long that may take
// is said there (p2p.FileTime).
func (a *app) p2pFiles(run *p2pRun) {
	run.mu.Lock()
	there := run.there
	run.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range there {
		wg.Go(func() { run.node.Files(run.ctx, p) })
	}
	wg.Wait()
}

// isOut tells whether the creator removed this player, for all this app can tell. The caller holds r.mu.
func (r *p2pRun) isOut() bool { return r.removed || r.node.ToldRemoved() }

// crewKnows tells whether nobody has to hear that this player leaves: the creator removed them. Such a player whose
// device the crew's network had shut out read "nobody is there now, your app tells them as soon as somebody is", and the
// app kept the crew to try that network again every half minute, for up to sixty days (found by the Mac session, 24.12.).
// But if it is only the network that says so, the device's access may have run out, and the crew's meeting point still
// takes the farewell; without one there is no way left to tell it. The caller holds r.mu.
func (r *p2pRun) crewKnows() bool {
	doc, _ := r.node.Store.Doc()
	return r.isOut() && (r.node.ToldRemoved() || !r.shut || doc.Meet == nil)
}

// p2pLeave ends the crew for this app. Its device goes out of the crew's tailnet too, so it does not linger there. The
// OAuth client stays for the next crew. warn is what went wrong so far, for the page.
func (a *app) p2pLeave(run *p2pRun, warn string) string {
	if run != nil {
		if w := a.p2pQuitTailnet(run, true); w != "" {
			warn = w
		}
	}
	a.p2pStop()
	os.RemoveAll(filepath.Join(a.p2pDir(), "tailnet"))
	os.Remove(a.meetPath())
	a.mu.Lock()
	a.set.P2P, a.set.P2PTSKey, a.set.P2PTSLent, a.set.P2PTSKeyIDs, a.set.P2PDiscord = false, "", false, nil, false
	a.crewErrOver()
	a.save()
	a.mu.Unlock()
	a.bump()
	return warn
}

// crewErrOver takes a problem of the crew without a server off the page: that crew is over, or a new one is here. After
// leaving a crew that did not start, the overview went on saying so (found by the Mac session, 24.12.). a.mu is held.
func (a *app) crewErrOver() {
	if strings.HasPrefix(a.lastErr, "p2p.") {
		a.lastErr = ""
	}
}

// p2pInvite makes an invitation. renew: every one made before stops counting, and that only once everything the new
// one needs is there. Whoever cannot get a new code just now keeps the old one (found by the Mac session, 24.12.).
func (a *app) p2pInvite(run *p2pRun, in p2pIn, renew bool) (any, error) {
	run.inviteMu.Lock()
	defer run.inviteMu.Unlock()
	doc, _ := run.node.Store.Doc()
	if doc.Creator != run.node.ID.ID() {
		return nil, errNotCreator
	}
	days, name := min(max(in.Days, 1), 30), strings.TrimSpace(in.Name)
	peers := a.invitePeers(run)
	var err error
	if renew && doc.Meet != nil { // the crew is about to move there: does Discord answer?
		err = a.meetNow(run, func(context.Context, *p2p.Meet) error { return nil })
	} else {
		err = a.meetSettled(run)
	}
	if err != nil {
		return nil, err
	}
	var ts *p2p.TailnetAccess
	keyID := ""
	if !run.discord {
		if ts, keyID, err = a.inviteTailnet(days, name); err != nil {
			return nil, err
		}
	}
	run.mu.Lock()
	builtin := run.builtin
	run.mu.Unlock()
	if builtin && ts == nil { // the friend could not get into the crew's tailnet
		if doc.Meet == nil {
			return nil, errInviteTailnet
		}
		peers = nil // over Discord then
	}
	warn := ""
	if renew {
		if _, err := run.node.InvalidateInvites(); err != nil {
			return nil, err
		}
		warn = a.withdrawInviteKeys(keyID)
		if err := a.meetSettled(run); err != nil {
			return nil, err
		}
	}
	code, err := run.node.MakeInviteWith(name, time.Duration(days)*24*time.Hour, peers, ts)
	if err != nil {
		return nil, err
	}
	a.reachable(run)
	return map[string]any{"ok": true, "code": code, "warning": warn}, nil
}

// invitePeers are the addresses an invitation leads to: this app's and every other member's. Whoever joins is let in by
// the first who is there.
func (a *app) invitePeers(run *p2pRun) []string {
	own := []string{}
	run.mu.Lock()
	if run.addr != "" {
		own = append(own, run.addr)
	}
	run.mu.Unlock()
	return mergeAddrs(own, a.p2pPeers(run))
}

// p2pCodeNow is the standing invitation with the addresses known today, "" if it leads to them already. The first code
// of a crew knows only the creator's, and led nowhere while they were away. It lets into the same tailnet and runs out on
// the same day; the codes given away before count on.
func (a *app) p2pCodeNow(run *p2pRun, c p2p.InviteCode, inv p2p.Invite) string {
	run.inviteMu.Lock()
	defer run.inviteMu.Unlock()
	doc, _ := run.node.Store.Doc()
	run.mu.Lock()
	builtin := run.builtin
	run.mu.Unlock()
	peers := a.invitePeers(run)
	if inv.Epoch != doc.InviteEpoch || doc.Meet != nil && doc.Meet.Board == "" || // being renewed, or on the move
		len(peers) == 0 || builtin && c.Tailnet == nil || slices.Equal(peers, mergeAddrs(nil, c.Peers)) {
		return ""
	}
	code, err := run.node.MakeInviteWith(inv.Name, time.Until(time.Unix(inv.Expires, 0)), peers, c.Tailnet)
	if err != nil {
		log.Printf("p2p: invitation: %v", err)
		return ""
	}
	return code
}

// forgetCode drops the standing invitation: it says where the crew met until now.
func (a *app) forgetCode() {
	a.mu.Lock()
	a.set.P2PCode = ""
	a.save()
	a.mu.Unlock()
}

// p2pDo is p2pAction (p2pturn.go) once it is the action's turn.
func (a *app) p2pDo(action string, in p2pIn) (any, error) {
	keyPath, storePath, blobs := a.p2pPaths()
	a.mu.Lock()
	run, on := a.p2p, a.set.P2P
	a.mu.Unlock()
	switch action {
	case "code": // what a join code needs, before the player agrees to anything
		c, inv, err := p2p.DecodeInvite(in.Code)
		if err != nil {
			return nil, err
		}
		if time.Now().Unix() > inv.Expires {
			return nil, errors.New("p2p: the invitation has expired")
		}
		// tailnet: the code brings the crew's own network, the one the creator's app set up. A member on a Tailscale
		// they installed moves into it with the app's built-in one, and the page asks them first.
		// out: the creator removed this player and made this code since then. With it they join anew, and the page
		// asks them as for any join (it asked a member only where the app changes its way, and a removed player
		// on a Tailscale they installed was then refused for a yes nobody had asked for; found by the Mac session,
		// 23.12.).
		out := run != nil && inv.CrewID == run.node.Store.CrewID() && a.p2pOut(run, inv)
		return map[string]any{"ok": true, "tailscale": c.Tailnet != nil || len(c.Peers) > 0, "tailnet": c.Tailnet != nil, "discord": c.Meet != nil, "out": out}, nil
	case "create", "join":
		if run != nil {
			c, inv, err := p2p.DecodeInvite(in.Code)
			if action != "join" || err != nil || inv.CrewID != run.node.Store.CrewID() {
				return nil, errAlreadyInCrew
			}
			if !a.p2pOut(run, inv) {
				return nil, a.p2pRejoin(run, c, inv, in)
			}
			// The creator removed this player and invites them again: they join anew.
			if in.Consent = in.Consent || !outNeedsYes(c, in.Way); !in.Consent {
				return nil, errNoConsent
			}
			if in.Name == "" {
				a.mu.Lock()
				in.Name = a.set.P2PName
				a.mu.Unlock()
			}
			a.p2pLeave(run, a.withdrawInviteKeys())
		}
		if !in.Consent { // the page asks first (checkbox and button); the app never switches Tailscale on unasked
			return nil, errNoConsent
		}
		name, ok := cleanP2PName(in.Name, 32)
		if !ok {
			return nil, errBadName
		}
		if err := os.MkdirAll(a.p2pDir(), 0o700); err != nil {
			return nil, err
		}
		load := p2p.NewcomerIdentity
		a.mu.Lock()
		if a.set.P2P { // a crew that did not start: it is theirs until they leave it
			load = p2p.LoadIdentity
		}
		a.mu.Unlock()
		id, err := load(keyPath)
		if err != nil {
			return nil, err
		}
		var n *p2p.Node
		var tn *tailnet.Node
		var peers []string
		var meet *p2p.Meet
		discord := false // no Tailscale for this crew
		if action == "create" {
			crew, ok := cleanP2PName(in.Crew, 40)
			if !ok {
				return nil, errBadCrewName
			}
			hook := ""
			if discord = strings.TrimSpace(in.Channel) != ""; discord {
				if hook, err = p2p.ParseHook(in.Channel); err != nil {
					return nil, err
				}
			}
			a.ghostEnd() // a crew deleted before: its folder is needed now, the passing on ends here
			n, err = p2p.CreateCrew(id, crew, name, blobs, time.Now())
			if err == nil && discord {
				meet = &p2p.Meet{HTTP: countedClient("discord", 30*time.Second)}
				if err = meetTry(context.Background(), meet, func(ctx context.Context) error { return n.MeetOpen(ctx, meet, hook) }); err == nil {
					// The crew itself has to be there before the first code is given away.
					err = meetTry(context.Background(), meet, func(ctx context.Context) error { _, err := n.MeetSync(ctx, meet, true); return err })
				}
			}
		} else {
			var c p2p.InviteCode
			if c, _, err = p2p.DecodeInvite(in.Code); err == nil {
				a.ghostEnd() // as for "create"; a code that cannot be read leaves the ghost alone
				if c.Meet != nil && in.Way == "discord" {
					c.Tailnet, c.Peers = nil, nil
				}
				peers = c.Peers
				discord = c.Meet != nil && c.Tailnet == nil && len(peers) == 0
				hc := &http.Client{Timeout: 15 * time.Second}
				if c.Tailnet != nil { // join the crew's tailnet with the app's built-in Tailscale first
					a.mu.Lock()
					a.set.P2PName, a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSLent = name, c.Tailnet.Key, c.Tailnet.Control, c.Tailnet.Lent
					a.mu.Unlock()
					if tn, err = a.p2pTailnet(context.Background(), id.ID()); err != nil {
						a.p2pUnjoin(nil)
						return nil, fmt.Errorf("p2p: tailnet: %w", err)
					}
					hc = tn.HTTPClient(15 * time.Second)
					hc.Transport = overTailscale(hc.Transport)
				}
				wait := 30 * time.Second
				if c.Meet != nil {
					wait = 12 * time.Second // there is another way
				}
				if !discord { // over Tailscale: at once, if someone of the crew is awake
					ctx, cancel := context.WithTimeout(context.Background(), wait)
					hc.Transport = counted("crew", hc.Transport) // the join counts as traffic with the crew (netcount.go)
					n, err = p2p.JoinCrew(ctx, id, in.Code, name, blobs, hc, time.Now())
					cancel()
				}
				if discord || err != nil && c.Meet != nil { // nobody has to be awake for this
					ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
					var merr error
					n, meet, merr = p2p.JoinMeet(ctx, id, in.Code, name, blobs, countedClient("discord", 30*time.Second), time.Now)
					cancel()
					if discord || merr == nil {
						err = merr
					}
				}
				if err != nil && tn != nil {
					a.p2pUnjoin(tn)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		if old, err := p2p.LoadStore(storePath); err == nil && action == "join" { // back in the crew this app was in last
			if err := n.Recall(old); err != nil {
				log.Printf("p2p: the old copy: %v", err)
			}
			ownProfileBack(n, old)
		}
		if meet != nil {
			a.meetFirst(meet)
		}
		a.mu.Lock()
		a.set.P2P, a.set.P2PName, a.set.P2PPeers, a.set.P2PDiscord = true, name, peers, discord
		a.crewErrOver()
		a.save()
		a.mu.Unlock()
		if err := a.p2pStart(n, tn); err != nil {
			// The way could not be opened (the port is taken, say): no crew came of it. Without this the settings
			// said "crew on" with no crew, and the page showed a stopped crew until the next start of the app
			// (found by the Mac session).
			a.mu.Lock()
			a.set.P2P, a.set.P2PPeers, a.set.P2PDiscord = false, nil, false
			a.save()
			a.mu.Unlock()
			return nil, err
		}
		return nil, nil
	case "leave":
		if run == nil && !on { // left already, in another window: the ghost still needs the device and the meeting point
			return map[string]any{"ok": true}, nil
		}
		if run != nil {
			if doc, _ := run.node.Store.Doc(); doc.Creator == run.node.ID.ID() && len(run.node.Store.MemberIDs()) > 1 {
				return nil, errCreatorLeaves // or nobody could manage the crew any more (as on a server)
			}
		}
		warn := a.withdrawInviteKeys()
		if run != nil && !a.p2pFarewell(run) && a.p2pGhost(run) { // nobody heard it: the app passes it on
			return map[string]any{"ok": true, "warning": warn, "untold": true}, nil
		}
		return map[string]any{"ok": true, "warning": a.p2pLeave(run, warn)}, nil
	}
	if run == nil {
		return nil, errP2PNotRunning
	}
	defer a.p2pSave(run, storePath) // what the player just changed is on disk when the page says so
	switch action {
	case "end": // the creator deletes the crew for everyone: final, no way back (decided 21.12.)
		doc, _ := run.node.Store.Doc()
		if strings.TrimSpace(in.Name) != doc.Name {
			return nil, errConfirmName
		}
		if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Ended = true; return nil }); err != nil {
			return nil, err
		}
		// For this app the crew is gone now. The others hear of it from the run that stays behind as a ghost
		// (p2pghost.go): telling "whoever can be reached now" and leaving at once left the crew alive wherever an
		// app rested, and since the apps rest outside the game that was nearly everywhere (found by the Mac
		// session, 23.12.).
		a.p2pGhost(run)
		warn := a.withdrawInviteKeys()
		return map[string]any{"ok": true, "warning": warn}, nil
	case "invite", "renew_invite": // renew: no invitation made before counts any more
		return a.p2pInvite(run, in, action == "renew_invite")
	case "remove": // also takes back open invitations' tailnet keys and the player's device, if the app may
		prof, _ := run.node.Store.Profile(in.ID)
		if _, err := run.node.Remove(in.ID); err != nil {
			return nil, err
		}
		if doc, _ := run.node.Store.Doc(); doc.Meet != nil {
			a.forgetCode()     // it leads to the place the player knows
			run.meetPoke(true) // the crew moves away from there
		}
		tell := func() {
			ctx, cancel := context.WithTimeout(run.ctx, 5*time.Second)
			defer cancel()
			for _, addr := range prof.Addrs {
				run.node.TellRemoved(ctx, addr, in.ID)
			}
		}
		if a.tsAdmin() != nil {
			tell() // before their device goes: after that nobody can
		} else {
			go tell()
		}
		n, warn := a.removeFromTailnet(run, in.ID, prof.Addrs)
		if w := a.withdrawInviteKeys(); warn == "" {
			warn = w
		}
		return map[string]any{"ok": true, "tailnet_removed": n, "warning": warn}, nil
	case "handover":
		a.meetRound(run, true) // someone who just left does not get the crew any more
		if _, err := run.node.HandOver(in.ID); err != nil {
			return nil, err
		}
		run.meetPoke(true)
		return map[string]any{"ok": true, "warning": a.withdrawInviteKeys()}, nil
	case "tailnet": // use the built-in Tailscale with the crew's key or the owner's OAuth client (restarts the exchange)
		key, control := strings.TrimSpace(in.Token), strings.TrimSpace(in.Channel)
		if key != "" && !strings.HasPrefix(key, "tskey-") {
			return nil, errors.New("p2p: tailnet key")
		}
		if control != "" && (!strings.HasPrefix(control, "https://") || tailnet.IsOAuthSecret(key)) {
			return nil, errors.New("p2p: tailnet key") // Headscale has no OAuth clients
		}
		// A one-time access token (setup guide): the app adds tag and rule to the policy and makes its OAuth client.
		var setup *tailnet.SetupResult
		token := ""
		if tailnet.IsAPIToken(key) {
			if control != "" {
				return nil, errors.New("p2p: tailnet key")
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			res, err := tailnet.Setup(ctx, key, tsAPIBase, nil)
			cancel()
			if err != nil {
				return nil, err
			}
			setup, token, key, control = &res, key, res.Secret, tsControlURL
		}
		oauth := ""
		// The guide run again with another account (the first was the wrong one, say): this app's device has to move to
		// the new tailnet, or the invitations would open one this app is not in.
		moved := false
		if tailnet.IsOAuthSecret(key) {
			a.mu.Lock()
			name := a.set.P2PName
			a.mu.Unlock()
			own, err := ownDeviceKey(key, name)
			if err != nil {
				return nil, err
			}
			oauth, key = key, own
			if dirExists(filepath.Join(a.p2pDir(), "tailnet")) {
				moved = !a.p2pDeviceIn(run, oauth)
			}
			if moved { // while the app still has the access to the tailnet it is in
				a.withdrawInviteKeys()
				a.p2pQuitTailnet(run, false)
			}
		} else {
			a.withdrawInviteKeys() // switching away from the OAuth client: its invitation keys go with it
		}
		a.mu.Lock()
		a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSOAuth, a.set.P2PTSLent = key, control, oauth, false
		a.set.P2PDiscord = false // Tailscale now, if the crew began with Discord only
		a.set.P2PCode = ""       // the standing invitation carries the access until now
		if oauth == "" {
			a.set.P2PTSKeyIDs = nil
		}
		a.save()
		a.mu.Unlock()
		a.p2pStop()
		if key == "" || moved { // back to the installed Tailscale, or to another tailnet: forget the app's device there
			os.RemoveAll(filepath.Join(a.p2pDir(), "tailnet"))
		}
		if err := a.p2pStart(nil, nil); err != nil {
			return nil, err
		}
		// The player waits for "connected": open the way now and say why if it cannot be opened. Otherwise
		// p2pLoop opens it, and keeps trying by itself.
		if run := a.p2pNow(); run != nil {
			if err := a.p2pUp(run, nil); err != nil {
				return nil, err
			}
		}
		if setup == nil {
			return nil, nil
		}
		// Connected: the access token is not needed any more (it keeps the right to change everything).
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		deleted := tailnet.DeleteAPIToken(ctx, token, tsAPIBase, nil) == nil
		return map[string]any{"ok": true, "setup": true, "restricted": setup.Restricted, "open_rules": setup.OpenRules, "token_deleted": deleted}, nil
	case "meet": // creator: the crew meets at this Discord webhook from now on, beside or instead of the one before
		hook, err := p2p.ParseHook(in.Channel)
		if err != nil {
			return nil, err
		}
		if err := a.meetNow(run, func(ctx context.Context, m *p2p.Meet) error { return run.node.MeetOpen(ctx, m, hook) }); err != nil {
			return nil, err
		}
		a.forgetCode()
		return nil, nil
	case "meet_off":
		if run.node.MeetOnly() {
			return nil, errMeetOnlyWay
		}
		if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Meet = nil; return nil }); err != nil {
			return nil, err
		}
		a.forgetCode()
		run.meetPoke(true) // it tells the others there, a last time
		return nil, nil
	case "media_remove": // Slot is the file's key ("<list>#<id>")
		_, err := run.node.SetMedia(in.Slot, nil)
		return nil, err
	case "profile":
		name, ok := cleanP2PName(in.Name, 32)
		if !ok {
			return nil, errBadName
		}
		rows := in.Rows
		if rows == nil { // the app page sends whole rows
			for _, c := range in.Characters {
				rows = append(rows, fullRow(c))
			}
		}
		a.mu.Lock()
		if name != a.set.P2PName { // a new name once a week, as on a server
			now := time.Now().Unix()
			if a.set.P2PNameAt != 0 && now < a.set.P2PNameAt+int64(server.DefaultLimits.NameChangeEvery/time.Second) {
				a.mu.Unlock()
				return nil, errNameTooSoon
			}
			a.set.P2PNameAt = now
		}
		a.set.P2PName = name
		a.save()
		a.mu.Unlock()
		prof, _ := run.node.Store.Profile(run.node.ID.ID())
		chars, err := mergeCharacters(prof.Characters, rows)
		if err != nil {
			return nil, err
		}
		prof.Name, prof.Characters = name, chars
		_, err = run.node.SetProfile(prof)
		return nil, err
	case "char_remove": // only on the player's own explicit action; in.ID is the character's name
		prof, _ := run.node.Store.Profile(run.node.ID.ID())
		var rest []p2p.Character
		found := false
		for _, c := range prof.Characters {
			if !found && strings.EqualFold(c.Name, strings.TrimSpace(in.ID)) {
				found = true
				continue
			}
			rest = append(rest, c)
		}
		if !found {
			return nil, errNoCharacter
		}
		if len(rest) > 0 && !slices.ContainsFunc(rest, func(c p2p.Character) bool { return c.Main }) {
			rest[0].Main = true
		}
		prof.Characters = rest
		_, err := run.node.SetProfile(prof)
		return nil, err
	case "sync":
		select {
		case run.wake <- struct{}{}:
		default:
		}
		return nil, nil
	case "reachable": // the creator showed or copied the join code
		a.reachable(run)
		return nil, nil
	}
	return nil, errors.New("p2p: unknown action")
}

// handleP2PMediaUpload takes a file for a crew slot (creator only), with the same checks as the server.
func (a *app) handleP2PMediaUpload(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	a.mu.Lock()
	run := a.p2p
	a.mu.Unlock()
	if run == nil {
		return map[string]string{"error": "p2p.not_running"}
	}
	q := r.URL.Query()
	if code := p2pMediaPut(run, q.Get("slot"), q.Get("name"), q.Get("replace"), r.Body); code != "" {
		return map[string]string{"error": code}
	}
	return map[string]bool{"ok": true}
}

// p2pMediaPut places a file in a crew slot (creator only) and returns "" or an error code. replace: the key of the
// file it takes the place of (the media page's "Ersetzen"), or "".
func p2pMediaPut(run *p2pRun, slot, name, replace string, body io.Reader) string {
	kind := media.KindOf(slot)
	if kind == "" {
		return "media.slot"
	}
	if name = media.CleanName(name); name == "" {
		return "input.invalid"
	}
	b, err := io.ReadAll(io.LimitReader(body, p2p.MaxBlob+1))
	if err != nil || len(b) > p2p.MaxBlob {
		return "file.too_big"
	}
	ext, secs, code := media.Check(kind, b, media.Default)
	if code != "" {
		return code
	}
	h := sha256.Sum256(b)
	_, missing := run.node.Blobs.Get(hex.EncodeToString(h[:]))
	sum, err := run.node.Blobs.Put(b)
	if err != nil {
		log.Printf("p2p media: %v", err)
		return "p2p.failed"
	}
	it := &p2p.MediaItem{Sum: sum, Name: name, Kind: kind, Ext: ext, Size: int64(len(b)), Seconds: secs, Created: time.Now().Unix()}
	// A list with one file per trigger takes the new one in place of the old; the others keep all their files.
	l, _ := media.ListOf(slot)
	again := false // the crew has this file, but it was gone or damaged on this PC: now it is back, all is well
	if _, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error {
		for key, old := range d.Media { // as with a server: the same file again changes nothing, also in its own place
			if p2p.ListOfKey(key) == slot && old.Sum == sum {
				again = missing != nil
				return errors.New("p2p: media.duplicate")
			}
		}
		for key := range d.Media {
			if p2p.ListOfKey(key) == slot && (l.Mode == media.One || key == replace) {
				delete(d.Media, key)
			}
		}
		if d.GifRoom(slot) == 0 {
			return media.ErrListFull
		}
		d.Media[slot+"#"+sum[:12]] = *it
		var used int64
		for _, it := range d.Media {
			used += it.Size
		}
		if used > media.Default.QuotaBytes {
			return errors.New("p2p: media.quota")
		}
		return nil
	}); err != nil && !again {
		return p2pErrCode(err)
	}
	return ""
}

// handleP2PBlob serves a crew file to the app page and the overlay (P2P copy or the server crew's cache).
func (a *app) handleP2PBlob(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-PoeCrew-UI") != a.secret {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	data, err := a.mediaFile(r.PathValue("sum"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", media.Type(data))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(data)
}
