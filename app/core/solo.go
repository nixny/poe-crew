package core

// Solo mode on the app side (decision F): when the player chooses "Play solo", the app starts the server built
// into its own program on 127.0.0.1, with its data in the app's folder, and logs in with the local solo key.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// SoloCommand is the program line that starts the local server: the app itself with "--server" (the server is
// built in, so there is nothing to download or install), or POECREW_SOLO_BINARY for development and tests.
func SoloCommand() ([]string, error) {
	if p := os.Getenv("POECREW_SOLO_BINARY"); p != "" {
		return []string{p}, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return []string{exe, "--server"}, nil
}

// SoloPort is the local server's usual port (47821 is the crew without a server, 47822 the tailnet dashboard).
const SoloPort = 47823

// SoloServer is a running local server.
type SoloServer struct {
	URL   string
	Key   string
	cmd   *exec.Cmd
	stdin io.WriteCloser // closing it (or the app ending) stops the server
	ended chan struct{}  // closed once the process is over
}

// Ended is closed once the server's process is over, asked for (Stop) or not.
func (s *SoloServer) Ended() <-chan struct{} { return s.ended }

// PID is the server's process (0 if there is none), for the app's page "Performance".
func (s *SoloServer) PID() int {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return 0
	}
	return s.cmd.Process.Pid
}

// StartSolo starts the server (a SoloCommand line) with its data in dataDir and waits until it answers.
func StartSolo(cmdline []string, dataDir string) (*SoloServer, error) {
	if len(cmdline) == 0 {
		return nil, errors.New("solo: no server program")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	// The same port every time, so a bookmarked dashboard keeps working; any free one if it is taken.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", SoloPort))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	cmd := exec.Command(cmdline[0], cmdline[1:]...)
	cmd.Env = append(os.Environ(), "POECREW_SOLO=1", "POECREW_SOLO_STDIN=1", "POECREW_LISTEN="+addr,
		"POECREW_DATA="+dataDir, "POECREW_PUBLIC_URL=http://"+addr)
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	logf, _ := os.OpenFile(filepath.Join(dataDir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	err = cmd.Start()
	if logf != nil {
		logf.Close() // the server has its own handle; held open here, Windows refuses to move the folder (reset)
	}
	if err != nil {
		return nil, err
	}
	s := &SoloServer{URL: "http://" + addr, cmd: cmd, stdin: stdin, ended: make(chan struct{})}
	go func() { cmd.Wait(); close(s.ended) }()
	hc := &http.Client{Timeout: time.Second}
	for i := 0; i < 100; i++ { // up to 10 seconds
		if resp, err := hc.Get(s.URL + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				b, err := os.ReadFile(filepath.Join(dataDir, "solo.key"))
				if err != nil {
					s.Stop()
					return nil, err
				}
				s.Key = strings.TrimSpace(string(b))
				return s, nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.Stop()
	return nil, errors.New("solo: the local server did not start (see server.log)")
}

// Login returns an app token for the solo account.
func (s *SoloServer) Login(c *Client, name string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if err := c.Do("POST", "/auth/solo", map[string]string{"key": s.Key, "for": "app", "name": name}, &out); err != nil {
		return "", err
	}
	c.Token = out.Token
	return out.Token, nil
}

// DashboardURL logs the browser in and opens the dashboard of the solo server.
func (s *SoloServer) DashboardURL() string { return s.URL + "/auth/solo?key=" + s.Key }

// Stop ends the local server (it also ends by itself when the app ends).
func (s *SoloServer) Stop() {
	if s.stdin != nil {
		s.stdin.Close()
	}
	select {
	case <-s.ended:
	case <-time.After(5 * time.Second):
		s.cmd.Process.Kill()
	}
}
