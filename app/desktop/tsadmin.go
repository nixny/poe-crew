package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"poecrew/p2p"
	"poecrew/tailnet"
)

// tsAPIBase is Tailscale's API, tsControlURL the control server a set-up tailnet uses ("" = Tailscale's own);
// tests point both at stand-ins.
var tsAPIBase, tsControlURL = "", ""

// tsAdmin is the tailnet admin when the tailnet's owner entered an OAuth client, else nil.
func (a *app) tsAdmin() *tailnet.Admin {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.set.P2PTSOAuth == "" {
		return nil
	}
	return &tailnet.Admin{Secret: a.set.P2PTSOAuth, BaseURL: tsAPIBase}
}

// ownDeviceKey trades an OAuth client for a one-time key with which the app's own device joins.
func ownDeviceKey(secret, name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	k, err := (&tailnet.Admin{Secret: secret, BaseURL: tsAPIBase}).NewKey(ctx, false, time.Hour, "Crew device "+name)
	if err != nil {
		return "", fmt.Errorf("p2p: tailnet admin: %w", err)
	}
	return k.Secret, nil
}

// inviteTailnet is the tailnet access an invitation carries: a fresh key valid as long as the invitation when the
// app has the owner's OAuth client, else the crew's key entered by hand, else none (installed Tailscale, or a crew
// handed over by someone whose app made the keys: the new creator has only the one their own invitation brought).
// keyID is the fresh key's, for withdrawInviteKeys.
func (a *app) inviteTailnet(days int, who string) (ts *p2p.TailnetAccess, keyID string, err error) {
	a.mu.Lock()
	key, control, lent := a.set.P2PTSKey, a.set.P2PTSControl, a.set.P2PTSLent
	a.mu.Unlock()
	ad := a.tsAdmin()
	if ad == nil {
		if key == "" || lent {
			return nil, "", nil
		}
		return &p2p.TailnetAccess{Key: key, Control: control}, "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	k, err := ad.NewKey(ctx, true, time.Duration(days)*24*time.Hour, "Crew invite "+who)
	if err != nil {
		return nil, "", fmt.Errorf("p2p: tailnet admin: %w", err)
	}
	a.mu.Lock()
	ids := append(a.set.P2PTSKeyIDs, k.ID)
	if len(ids) > 100 { // older ones have run out long ago
		ids = ids[len(ids)-100:]
	}
	a.set.P2PTSKeyIDs = ids
	a.save()
	a.mu.Unlock()
	return &p2p.TailnetAccess{Key: k.Secret, Control: tsControlURL, Lent: true}, k.ID, nil
}

// p2pDeviceIn tells whether this app's device is in the tailnet the OAuth client belongs to. If that cannot be
// found out it says no: a new device works in any case.
func (a *app) p2pDeviceIn(run *p2pRun, oauth string) bool {
	run.mu.Lock()
	addr := run.addr
	run.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	in, err := (&tailnet.Admin{Secret: oauth, BaseURL: tsAPIBase}).HasDevice(ctx, addr, "-"+deviceShort(run.node.ID.ID()))
	if err != nil {
		log.Printf("tailnet: look for this device: %v", err)
	}
	return in
}

// withdrawInviteKeys takes back the tailnet keys of all invitations made so far, so an old invitation no longer
// opens the tailnet either. keep: the key of an invitation that is being made. It returns a warning code, or "" when all
// went well or there is nothing to do.
func (a *app) withdrawInviteKeys(keep ...string) string {
	ad := a.tsAdmin()
	a.mu.Lock()
	ids := slices.Clone(a.set.P2PTSKeyIDs)
	a.mu.Unlock()
	if ad == nil || len(ids) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	left, warn := []string{}, ""
	for _, id := range ids {
		if slices.Contains(keep, id) {
			left = append(left, id)
		} else if err := ad.DeleteKey(ctx, id); err != nil {
			log.Printf("tailnet: withdraw key: %v", err)
			left, warn = append(left, id), "p2p.tailnet_admin"
		}
	}
	a.mu.Lock()
	a.set.P2PTSKeyIDs = left
	a.save()
	a.mu.Unlock()
	return warn
}

// removeFromTailnet removes the device of a player who was removed from the crew. Only a crew device (tagged)
// at an address of their profile whose name was made from their player key goes; addresses another member or
// this app uses are left out, since a profile could claim them.
func (a *app) removeFromTailnet(run *p2pRun, id string, addrs []string) (int, string) {
	ad := a.tsAdmin()
	if ad == nil || len(addrs) == 0 {
		return 0, ""
	}
	others := run.node.Store.Addrs(run.node.ID.ID())
	run.mu.Lock()
	others = append(others, run.addr)
	run.mu.Unlock()
	mine := slices.DeleteFunc(slices.Clone(addrs), func(s string) bool {
		return slices.ContainsFunc(others, func(o string) bool { return sameHost(o, s) })
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := ad.RemoveDevicesAt(ctx, mine, "-"+deviceShort(id))
	if err != nil {
		log.Printf("tailnet: remove device: %v", err)
		return n, "p2p.tailnet_admin"
	}
	return n, ""
}

// tailnetForget logs this app's device out of a tailnet it left behind (its state is in dir) and forgets it.
func tailnetForget(dir, name, control string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if tn, err := tailnet.Start(ctx, tailnet.Options{Dir: dir, Hostname: name, ControlURL: control, Logf: tailnetLog()}); err == nil {
		if err := tn.Logout(ctx); err != nil {
			log.Printf("tailnet: logout: %v", err)
		}
		tn.Close()
	}
	os.RemoveAll(dir)
}

// sameHost compares two exchange addresses by host only (http://ip:port).
func sameHost(a, b string) bool {
	host := func(s string) string {
		s = strings.TrimPrefix(s, "http://")
		if i := strings.LastIndexByte(s, ':'); i > 0 {
			s = s[:i]
		}
		return s
	}
	return a != "" && b != "" && host(a) == host(b)
}

// tailnetSweep runs in the creator's app while the crew is on, or its ghost (p2pghost.go: then everyone leaves one by
// one, and their devices would stay): a minute after the start and then every hour it
// removes crew devices that logged out (players who left), so the tailnet does not fill up with old entries.
func (a *app) tailnetSweep(run *p2pRun) {
	wait := time.Minute
	for {
		time.Sleep(wait)
		wait = time.Hour
		a.mu.Lock()
		still := a.p2p == run || a.ghost == run
		a.mu.Unlock()
		if !still {
			return
		}
		if !a.awake() { // at rest nobody is asked (live.go): look again when the app is awake
			wait = time.Minute
			continue
		}
		ad := a.tsAdmin()
		if ad == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		tailnetTidy(ctx, ad, run)
		cancel()
	}
}

// tailnetTidy removes the logged-out devices of this crew's players (removed ones and the creator's own older ones
// too), never a server or another crew sharing the tag; a device still connected never counts as logged out.
func tailnetTidy(ctx context.Context, ad *tailnet.Admin, run *p2pRun) {
	var ends []string
	for _, p := range run.node.Store.Players() {
		ends = append(ends, "-"+deviceShort(p.ID))
	}
	if n, err := ad.RemoveLoggedOut(ctx, ends); err != nil {
		log.Printf("tailnet: tidy up: %v", err)
	} else if n > 0 {
		log.Printf("tailnet: removed %d device(s) of players who left", n)
	}
}
