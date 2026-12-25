package tailnet

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

// cable is a line to a server that can be pulled out and plugged in again.
type cable struct {
	ln    net.Listener
	to    string
	mu    sync.Mutex
	out   bool
	conns []net.Conn
}

func newCable(t *testing.T, to string) *cable {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &cable{ln: ln, to: to}
	t.Cleanup(func() { ln.Close(); c.pull(true) })
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", c.to)
			c.mu.Lock()
			if err != nil || c.out {
				in.Close()
				if out != nil {
					out.Close()
				}
			} else {
				c.conns = append(c.conns, in, out)
				go func() { io.Copy(in, out); in.Close() }()
				go func() { io.Copy(out, in); out.Close() }()
			}
			c.mu.Unlock()
		}
	}()
	return c
}

func (c *cable) pull(out bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.out = out
	if out {
		for _, x := range c.conns {
			x.Close()
		}
		c.conns = nil
	}
}

// The app tells the player when the crew cannot be kept up to date because Tailscale is away.
func TestOnline(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local Tailscale control server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	control := runControl(t)
	u, _ := url.Parse(control.HTTPTestServer.URL)
	line := newCable(t, u.Host)

	n := startNode(t, ctx, "http://"+line.ln.Addr().String(), "poecrew-a")
	b := startNode(t, ctx, control.HTTPTestServer.URL, "poecrew-b")
	ln, err := b.Listen(80)
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hi") }))

	wait := func(what string, want bool) {
		t.Helper()
		from := time.Now()
		for n.Online(ctx) != want {
			if time.Since(from) > 40*time.Second {
				t.Fatalf("%s: still %v", what, !want)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("%s: online %v after %s", what, want, time.Since(from).Round(10*time.Millisecond))
	}
	reach := func() error {
		r, err := n.HTTPClient(10 * time.Second).Get(b.Addr(80))
		if err == nil {
			r.Body.Close()
		}
		return err
	}
	wait("joined", true)
	if err := reach(); err != nil {
		t.Fatal(err)
	}
	line.pull(true)
	wait("line pulled", false)
	t.Logf("a device it already knows, meanwhile: %v", reach()) // Tailscale promises nothing here
	line.pull(false)
	wait("plugged in again", true)
	control.SetExpireAllNodes(true)
	wait("key expired", false)
	control.SetExpireAllNodes(false)
	wait("key good again", true)
	n.Close()
	wait("closed", false)
}
