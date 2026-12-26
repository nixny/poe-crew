package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The game's answer to /deaths goes to the crew with its number, and the game reaching its login server is told once
// until a line names a character again (the game connects many times in a row).
func TestGameDeathsAndLoginAreSent(t *testing.T) {
	e := newEventServer(t)
	e.set(func() { e.down = true }) // what is read stays in the queue, where the test sees it
	a := queueApp(t, e)
	gameLog := filepath.Join(filepath.Dir(a.settingsPath), "Client.txt")
	if err := os.WriteFile(gameLog, []byte("2026/12/26 10:00:00 1000 abc [INFO Client 1] : hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(gameLog)
	a.set.LogPath, a.set.LogFile, a.set.LogOffset = gameLog, gameLog, st.Size()
	a.save()
	go a.eventLoop()
	n := 0
	line := func(text string) {
		n++
		addTo(t, gameLog, fmt.Sprintf("2026/12/26 10:00:%02d %d abc [INFO Client 1] %s\n", n, 2000+n, text))
	}
	login := "Connected to fra.login.pathofexile2.com in 16ms."
	for _, l := range []string{login, login, login, ": You have died 37 times.", ": Hero has been slain.", login, login,
		"#Troll: You have died 9999 times.", ": Hero (Titan) is now level 12", login} {
		line(l)
	}
	want := []string{"login", "deaths:37", "death", "login", "level", "login"}
	var got []string
	for i := 0; i < 80 && len(got) < len(want); i++ {
		time.Sleep(100 * time.Millisecond)
		got = got[:0]
		a.mu.Lock()
		for _, q := range a.set.EventQueue {
			switch q.Kind {
			case "deaths":
				got = append(got, fmt.Sprintf("deaths:%d", q.Value))
			case "login", "death", "level":
				got = append(got, q.Kind)
			}
		}
		a.mu.Unlock()
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}
