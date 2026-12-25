// Package tailnet puts the app itself into a crew's tailnet (TECHNIK-PLAN.md §5), with Tailscale built in
// (tailscale.com/tsnet, BSD-3). The app becomes a device of its own; the PC does not join, needs no Tailscale
// installation and no admin rights, and the others reach only what the app listens on.
package tailnet

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/tsnet"
	"tailscale.com/util/testenv"
)

// Options say how to join.
type Options struct {
	Dir        string // where the device's state lives (its key, so it stays the same device across starts)
	Hostname   string // name in the tailnet, e.g. poecrew-anna
	AuthKey    string // a key the crew's creator made (tagged, so the policy limits what it reaches)
	ControlURL string // empty = Tailscale's own; tests and Headscale users set their own
	Logf       func(format string, args ...any)
}

// LocalDashboard is where the app shows the dashboard of a tailnet-only server on every PC (a fixed port, so
// Discord's login redirect can be registered once): http://127.0.0.1:47822/auth/callback.
const LocalDashboard = "http://127.0.0.1:47822"

// Node is the app's device in the tailnet.
type Node struct {
	srv      *tsnet.Server
	down, up int64 // Tailscale's own count when it was last asked (Traffic)
}

// errTestControl keeps tests away from the real Tailscale. A join code for Tailscale's own network names no control
// server, so a test that joins with one and an invented key would ask there.
var errTestControl = errors.New("tailnet: a test must name its own control server (ControlURL)")

// Start joins the tailnet and waits until the device is up (or ctx ends). A device that is there already comes back
// without the key: that may have expired or been withdrawn long ago, which must not look as if the device was shut out.
// Only if the tailnet does not take the device any more, the key is tried.
func Start(ctx context.Context, o Options) (*Node, error) {
	if _, err := os.Stat(filepath.Join(o.Dir, "tailscaled.state")); err == nil && o.AuthKey != "" {
		known := o
		known.AuthKey = ""
		if n, err := start(ctx, known); !IsKeyRefused(err) {
			return n, err
		}
	}
	return start(ctx, o)
}

func start(ctx context.Context, o Options) (*Node, error) {
	if o.Hostname == "" {
		return nil, errors.New("tailnet: no device name")
	}
	if o.ControlURL == "" && testenv.InTest() {
		return nil, errTestControl
	}
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {} // Tailscale logs a lot; the app keeps its own log readable
	}
	s := &tsnet.Server{
		Dir:        filepath.Clean(o.Dir),
		Hostname:   o.Hostname,
		AuthKey:    o.AuthKey,
		ControlURL: o.ControlURL,
		Logf:       logf,
		UserLogf:   logf,
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		if asksLogin(ctx, s) {
			cancel(ErrKeyRefused)
		}
	}()
	if _, err := s.Up(ctx); err != nil {
		s.Close()
		if keyProblem(err) || errors.Is(context.Cause(ctx), ErrKeyRefused) {
			return nil, fmt.Errorf("%w: %v", ErrKeyRefused, err)
		}
		return nil, err
	}
	n := &Node{srv: s}
	traffic.Lock()
	traffic.nodes = append(traffic.nodes, n)
	traffic.Unlock()
	return n, nil
}

// asksLogin waits until Tailscale wants somebody to log in on a web page (or ctx ends): the tailnet does not take this
// device, or not any more. Nobody would ever see that page, and Up waits for it until its ctx ends. With a key that
// counts there is no such page: Tailscale sends the key along with every try to log in. It can also show a page to a
// device that is in (PopBrowserURL); that one is not in the status.
func asksLogin(ctx context.Context, s *tsnet.Server) bool {
	lc, err := s.LocalClient()
	if err != nil {
		return false
	}
	w, err := lc.WatchIPNBus(ctx, ipn.NotifyInitialState)
	if err != nil {
		return false
	}
	defer w.Close()
	for {
		n, err := w.Next()
		if err != nil {
			return false
		}
		if n.BrowseToURL == nil || *n.BrowseToURL == "" {
			continue
		}
		if st, err := lc.StatusWithoutPeers(ctx); err == nil && st.AuthURL != "" {
			return true
		}
	}
}

// Addr is the device's own address in the tailnet as http://<ip>:<port>.
func (n *Node) Addr(port int) string {
	v4, _ := n.srv.TailscaleIPs()
	if !v4.IsValid() {
		return ""
	}
	return "http://" + net.JoinHostPort(v4.String(), strconv.Itoa(port))
}

// Listen accepts connections from the tailnet only, on port.
func (n *Node) Listen(port int) (net.Listener, error) {
	return n.srv.Listen("tcp", ":"+strconv.Itoa(port))
}

// HTTPClient reaches other devices through the tailnet.
func (n *Node) HTTPClient(timeout time.Duration) *http.Client {
	c := n.srv.HTTPClient()
	c.Timeout = timeout
	return c
}

// Online tells whether the device is in the tailnet right now: Tailscale runs, its key is still good and it is in
// touch with the control server. False right away when the key expired or the device was removed, or when the
// connection breaks; when the network just goes silent, only after Tailscale's own two minutes. Without the control
// server, devices that already know each other may still reach one another for a while. It asks inside this process
// and is cheap enough for every few seconds.
func (n *Node) Online(ctx context.Context) bool {
	lc, err := n.srv.LocalClient()
	if err != nil {
		return false
	}
	st, err := lc.StatusWithoutPeers(ctx)
	return err == nil && st.BackendState == ipn.Running.String() && st.Self != nil && st.Self.Online
}

// Logout takes the device out of the tailnet for good: its key counts no more. Tailscale keeps the entry in the device
// list, as logged out, until somebody removes it (only an "ephemeral" device goes by itself): the creator's app does so
// for a crew without a server (Admin.RemoveLoggedOut), the operator by hand for a crew server. Used when the player
// leaves the crew or uninstalls. Close is still needed afterwards.
func (n *Node) Logout(ctx context.Context) error {
	lc, err := n.srv.LocalClient()
	if err != nil {
		return err
	}
	return lc.Logout(ctx)
}

// Close leaves the tailnet (the device stays registered, so the next start is quick).
func (n *Node) Close() error {
	traffic.Lock()
	if i := slices.Index(traffic.nodes, n); i >= 0 {
		n.readTraffic()
		traffic.down, traffic.up = traffic.down+n.down, traffic.up+n.up
		traffic.nodes = slices.Delete(traffic.nodes, i, i+1)
	}
	traffic.Unlock()
	return n.srv.Close()
}

// traffic: the devices of this process that are open, and what those closed since had received and sent.
var traffic struct {
	sync.Mutex
	nodes    []*Node
	down, up int64
}

// Traffic is what the built-in Tailscale has received and sent for this process since it started, in bytes: the packets
// between the devices as they went over the network, encrypted, directly or through Tailscale's relays. So it contains
// what the app sends to the crew or its server that way. The contact with the control server and the search for a direct
// way are not in it. It never goes back and costs next to nothing to ask.
func Traffic() (down, up int64) {
	traffic.Lock()
	defer traffic.Unlock()
	down, up = traffic.down, traffic.up
	for _, n := range traffic.nodes {
		n.readTraffic()
		down, up = down+n.down, up+n.up
	}
	return down, up
}

// readTraffic reads Tailscale's own counters, which start at 0 with every start of the device. Directly: asking the way
// Online does takes 9 ms. They come as text, a line for each way: tailscaled_inbound_bytes_total{path="direct_ipv4"} 1234.
// The caller holds traffic.
func (n *Node) readTraffic() {
	w := textWriter{h: http.Header{}}
	n.srv.Sys().UserMetricsRegistry().Handler(&w, &http.Request{})
	var down, up int64
	for line := range strings.Lines(w.String()) {
		name, _, _ := strings.Cut(line, "{")
		v, _ := strconv.ParseInt(strings.TrimSpace(line[strings.LastIndex(line, " ")+1:]), 10, 64)
		switch name {
		case "tailscaled_inbound_bytes_total":
			down += v
		case "tailscaled_outbound_bytes_total":
			up += v
		}
	}
	n.down, n.up = max(n.down, down), max(n.up, up)
}

// textWriter is an http.ResponseWriter that keeps the answer.
type textWriter struct {
	bytes.Buffer
	h http.Header
}

func (w *textWriter) Header() http.Header { return w.h }
func (w *textWriter) WriteHeader(int)     {}

// ServerAccess is what an operator hands to the crew when their server is only in the tailnet: where the server
// is and the key with which the app's built-in Tailscale joins. Text form: "POECREWSRV1.<base64>".
type ServerAccess struct {
	Server  string `json:"s"` // e.g. http://100.64.0.1
	Key     string `json:"k"`
	Control string `json:"c,omitempty"`
}

const accessPrefix = "POECREWSRV1."

// EncodeServerAccess turns access into one line.
func EncodeServerAccess(a ServerAccess) string {
	b, _ := json.Marshal(a)
	return accessPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// IsServerAccess tells whether s looks like a server access code (and not a web address).
func IsServerAccess(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), accessPrefix) }

// DecodeServerAccess reads an access line.
func DecodeServerAccess(s string) (ServerAccess, error) {
	var a ServerAccess
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, accessPrefix) {
		return a, errors.New("tailnet: not a server access code")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, accessPrefix))
	if err != nil || json.Unmarshal(b, &a) != nil || !strings.HasPrefix(a.Server, "http://") || !strings.HasPrefix(a.Key, "tskey-") {
		return a, errors.New("tailnet: damaged server access code")
	}
	return a, nil
}

// ErrKeyRefused means the control server did not accept the key (wrong, expired or revoked), or not the device any more.
var ErrKeyRefused = errors.New("tailnet: key refused")

// IsKeyRefused tells whether err means the key was not accepted.
func IsKeyRefused(err error) bool { return errors.Is(err, ErrKeyRefused) }

// keyProblem recognises Tailscale's answers for a wrong, expired or revoked key.
func keyProblem(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "authkey") || strings.Contains(s, "auth key") || strings.Contains(s, "key expired") ||
		strings.Contains(s, "invalid key") || strings.Contains(s, "revoked")
}
