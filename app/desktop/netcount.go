package main

// What the app sends and receives over the internet, by the way it goes: to the crew's server, to the crew directly
// (Tailscale or the members' own network), to Discord, and the rest (updates, a report). The page "Performance"
// shows it (nixny, 23.12.: he wants to see what the app costs, many of his friends have a poor connection).
//
// Counted are the HTTP requests the app itself makes and answers: their bodies as they pass, and their head lines
// by their length. Not counted: what stays on this PC (the app's windows, the solo server, the local dashboard) and
// the encryption around a request. Since the app started, in memory only.
//
// The built-in Tailscale is the exception: it counts every packet it carries (tailnet.Traffic), so what the
// connection itself costs can be told: its count less what the app sent through it (netInner) is the way "tailscale".
// A Tailscale the player installed cannot be asked.

import (
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"poecrew/tailnet"
)

// netCtr counts one way, as the player sees it: down is what came in, up what went out.
type netCtr struct{ down, up atomic.Int64 }

// netWays are the ways in the order the page shows them. "tailscale" has no counter of its own (netRead).
var netWays = []string{"server", "crew", "tailscale", "discord", "other"}

var netCtrs = map[string]*netCtr{"server": {}, "crew": {}, "discord": {}, "other": {}}

// netInner is what the app sent and received through the built-in Tailscale (to the crew, or to a server that is
// only in the tailnet). It counts for its way as well.
var netInner netCtr

// tsTraffic is the built-in Tailscale's own count (a variable for the tests).
var tsTraffic = tailnet.Traffic

// tsOver is the way "tailscale" as it was last told: it never goes back.
var tsOver struct {
	sync.Mutex
	down, up int64
}

// netRead reads every way's count. The way "tailscale" is what the built-in Tailscale carried beyond the app's own
// requests: the encryption around each packet, the connection underneath, keeping the way open, relays.
func netRead() (down, up map[string]int64) {
	down, up = map[string]int64{}, map[string]int64{}
	for w, c := range netCtrs {
		down[w], up[w] = c.down.Load(), c.up.Load()
	}
	d, u := tsTraffic()
	tsOver.Lock()
	tsOver.down, tsOver.up = max(tsOver.down, d-netInner.down.Load()), max(tsOver.up, u-netInner.up.Load())
	down["tailscale"], up["tailscale"] = tsOver.down, tsOver.up
	tsOver.Unlock()
	return down, up
}

// innerRT counts what goes through the built-in Tailscale. A type of its own: counted wraps it once more for its way.
type innerRT struct{ countRT }

// overTailscale wraps a transport of the built-in Tailscale.
func overTailscale(rt http.RoundTripper) http.RoundTripper {
	if rt == nil {
		return nil
	}
	return innerRT{countRT{rt, &netInner}}
}

// countRT counts what goes through a transport.
type countRT struct {
	rt  http.RoundTripper
	ctr *netCtr
}

// counted wraps a transport (nil: the default one) so its traffic counts for a way. A transport that counts already
// stays as it is: a client copied from a counted one must not count twice.
func counted(way string, rt http.RoundTripper) http.RoundTripper {
	if rt == nil {
		rt = http.DefaultTransport
	}
	if c, ok := rt.(countRT); ok {
		return c
	}
	return countRT{rt, netCtrs[way]}
}

// countedClient is a client of its own whose traffic counts for a way.
func countedClient(way string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: counted(way, nil)}
}

// CloseIdleConnections reaches the transport below: p2pDown closes the connections to the crew before the rest.
func (t countRT) CloseIdleConnections() {
	if c, ok := t.rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t countRT) RoundTrip(req *http.Request) (*http.Response, error) {
	if onThisPC(req.URL.Hostname()) { // the solo server, the local dashboard: no internet
		return t.rt.RoundTrip(req)
	}
	head := headBytes(req.Method, req.URL.RequestURI(), req.Header)
	if req.Body != nil && req.Body != http.NoBody {
		r2 := req.WithContext(req.Context()) // a transport must not change the caller's request
		r2.Body = &countBody{req.Body, &t.ctr.up}
		req = r2
	}
	resp, err := t.rt.RoundTrip(req)
	if err != nil { // nobody there: nothing but the attempt went out
		return resp, err
	}
	t.ctr.up.Add(head)
	t.ctr.down.Add(headBytes(resp.Proto, resp.Status, resp.Header))
	resp.Body = &countBody{resp.Body, &t.ctr.down}
	return resp, nil
}

// countedHandler counts what a listener of the app takes in and answers (the crew's members asking this app).
func countedHandler(way string, h http.Handler) http.Handler { return countHandler(netCtrs[way], h) }

func countHandler(c *netCtr, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.down.Add(headBytes(r.Method, r.URL.RequestURI(), r.Header))
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = &countBody{r.Body, &c.down}
		}
		h.ServeHTTP(&countWriter{ResponseWriter: w, n: &c.up}, r)
	})
}

type countBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b *countBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

type countWriter struct {
	http.ResponseWriter
	n     *atomic.Int64
	wrote bool
}

func (w *countWriter) Write(p []byte) (int, error) {
	if !w.wrote { // the answer's head, once
		w.wrote = true
		w.n.Add(headBytes("HTTP/1.1", "200 OK", w.Header()))
	}
	n, err := w.ResponseWriter.Write(p)
	w.n.Add(int64(n))
	return n, err
}

func (w *countWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *countWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// headBytes is about what the first line and the header lines take on the wire.
func headBytes(a, b string, h http.Header) int64 {
	n := len(a) + len(b) + 12
	for k, vs := range h {
		for _, v := range vs {
			n += len(k) + len(v) + 4
		}
	}
	return int64(n)
}

// onThisPC tells whether a host is this PC itself.
func onThisPC(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
