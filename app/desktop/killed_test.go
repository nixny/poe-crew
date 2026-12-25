package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
)

// TestKilledChild is the app TestKilledAtAnyMoment starts and kills: the crew without a server and the log loop.
func TestKilledChild(t *testing.T) {
	path := os.Getenv("POECREW_TEST_KILLED")
	if path == "" {
		t.Skip("only started by TestKilledAtAnyMoment")
	}
	set, err := core.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{settingsPath: path, set: set, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	a.resumeP2P()
	go func() { time.Sleep(30 * time.Second); os.Exit(3) }() // never left behind
	a.eventLoop()
}

// logApp is a crew without a server whose app follows a game log of its own: the settings and the copy are on disk,
// startToKill runs the app on them.
func logApp(t *testing.T) (a *app, gameLog, storePath string) {
	t.Helper()
	a = testApp(t)
	gameLog = filepath.Join(filepath.Dir(a.settingsPath), "Client.txt")
	if err := os.WriteFile(gameLog, []byte("2026/12/23 10:00:00 1000 abc [INFO Client 1] : hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.set.Onboarded, a.set.LogPath, a.set.LogFile = true, gameLog, gameLog
	if _, err := a.p2pAction("create", p2pIn{Crew: "Hart", Name: "Anna", Consent: true}); err != nil {
		t.Fatal(err)
	}
	a.plays("Hero")
	a.p2pStop()
	a.mu.Lock()
	a.save()
	a.mu.Unlock()
	_, storePath, _ = a.p2pPaths()
	return a, gameLog, storePath
}

func (a *app) startToKill(t *testing.T) *exec.Cmd {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run", "^TestKilledChild$")
	c.Env = append(os.Environ(), "POECREW_TEST_KILLED="+a.settingsPath)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	return c
}

func deathsOnDisk(t *testing.T, storePath string) (at []int64) {
	t.Helper()
	st, err := p2p.LoadStore(storePath)
	if err != nil {
		t.Fatalf("the copy cannot be read: %v", err)
	}
	for _, e := range st.Feed(1000) {
		if e.Type == "death" {
			at = append(at, e.At)
		}
	}
	return at
}

func addTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

// An evening played without the app: started afterwards, it takes every death at the time it happened. What happens
// from then on counts at once.
func TestPlayedWithoutTheApp(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	a, gameLog, storePath := logApp(t)
	line := func(at time.Time) string {
		return at.Format("2006/01/02 15:04:05") + fmt.Sprintf(" %d abc [INFO Client 1] : Hero has been slain.\n", at.UnixMilli()%1e9)
	}
	now := time.Now()
	want := []int64{now.Add(-5 * time.Hour).Unix(), now.Add(-3 * time.Hour).Unix(), now.Add(-2 * time.Hour).Unix()}
	for _, at := range want {
		addTo(t, gameLog, line(time.Unix(at, 0)))
	}
	c := a.startToKill(t)
	defer func() { c.Process.Kill(); c.Wait() }()
	waitFor(t, "the evening is in the copy", func() bool { return len(deathsOnDisk(t, storePath)) == 3 })
	addTo(t, gameLog, line(now.Add(-time.Hour))) // the PC's clock says another time than the log: read live, it is now
	waitFor(t, "the new death is in the copy", func() bool { return len(deathsOnDisk(t, storePath)) == 4 })
	got := deathsOnDisk(t, storePath) // newest first
	if d := time.Now().Unix() - got[0]; d < 0 || d > 60 {
		t.Fatalf("the live death counts %d seconds ago", d)
	}
	for i, at := range want {
		if got[3-i] != at {
			t.Fatalf("death %d counts at %d, happened at %d", i, got[3-i], at)
		}
	}
}

// The app is killed again and again at any moment while deaths go into the game log, also in the middle of a line:
// in the end the crew's copy has every death once. Every other time the kill comes right when the copy was written.
func TestKilledAtAnyMoment(t *testing.T) {
	t.Setenv("POECREW_P2P_LISTEN", "127.0.0.1:0")
	for i := range 4 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			a, gameLog, storePath := logApp(t)
			write := func(s string) { addTo(t, gameLog, s) }
			changed := func() time.Time {
				st, err := os.Stat(storePath)
				if err != nil {
					t.Fatal(err)
				}
				return st.ModTime()
			}
			// run lets the app live that long, or (aim) only until its copy of the crew is written after the deaths:
			// the place in the log is written right behind it.
			run := func(life time.Duration, aim bool, while func()) {
				c := a.startToKill(t)
				end := time.Now().Add(life)
				while()
				for was := changed(); time.Now().Before(end) && (!aim || changed().Equal(was)); {
					time.Sleep(200 * time.Microsecond)
				}
				c.Process.Kill()
				c.Wait()
			}
			deaths := func() int { return len(deathsOnDisk(t, storePath)) }
			written := 0
			for round := range 8 {
				aim := round%2 == 0
				life := 900*time.Millisecond + time.Duration(rand.IntN(1500))*time.Millisecond
				if aim {
					life = 4 * time.Second
				}
				run(life, aim, func() {
					for range 2 {
						time.Sleep(time.Duration(rand.IntN(300)) * time.Millisecond)
						written++
						line := fmt.Sprintf("2026/12/23 10:00:%02d %d abc [INFO Client 1] : Hero has been slain.\n", written, 2000+written)
						cut := rand.IntN(len(line))
						write(line[:cut])
						time.Sleep(time.Duration(rand.IntN(100)) * time.Millisecond)
						write(line[cut:])
					}
				})
			}
			for end := time.Now().Add(20 * time.Second); deaths() < written && time.Now().Before(end); {
				run(4*time.Second, false, func() {})
			}
			if n := deaths(); n != written {
				t.Fatalf("%d deaths in the log, %d in the crew's copy", written, n)
			}
		})
	}
}
