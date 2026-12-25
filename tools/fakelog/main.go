// Command fakelog plays the game for tests where Path of Exile 2 cannot run (a Windows VM without a graphics card,
// a Mac): it writes log lines in the game's format to logs/Client.txt next to itself, by key press or on its own.
//
// Build it under a name that starts with "PathOfExile" (e.g. PathOfExile_Testspiel.exe): the app then takes it for
// the running game and finds the log through its folder, exactly as with the real game.
//
//	fakelog [-name TestHeld] [-class Mercenary] [-log path/to/Client.txt] [-play "2 1 3 4" -every 2s -hold 10m]
//
// -play runs the given keys without asking (for scripted tests), then keeps running for -hold, so the app still sees
// a running game.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// areas the game passes through: id, name, area level. The ids decide the act on the comparison page.
var areas = []struct {
	id, name string
	level    int
}{
	{"G1_1", "The Riverbank", 1}, {"G1_town", "Clearfell Encampment", 15}, {"G1_4", "Grelwood", 5},
	{"G2_1", "Vastiri Outskirts", 20}, {"G3_1", "Sandswept Marsh", 33}, {"C_G1_1", "The Riverbank", 45},
	{"MapCrypt", "Crypt", 70}, {"HideoutFelled", "Felled Hideout", 1},
}

type game struct {
	f           *os.File
	name, class string
	level, area int
	played      time.Duration
	started     time.Time
	pid         int
	others      []string
}

func (g *game) line(text string) {
	now := time.Now()
	tick := now.Sub(g.started).Milliseconds() + 100000
	fmt.Fprintf(g.f, "%s %d %x [INFO Client %d] %s\r\n", now.Format("2006/01/02 15:04:05"), tick, tick*7919, g.pid, text)
	g.f.Sync()
}

func (g *game) enter(i int) {
	g.area = i
	a := areas[i]
	g.line(fmt.Sprintf(`Generating level %d area "%s" with seed %d`, a.level, a.id, rand.Intn(1<<31)))
	g.line("[SCENE] Set Source [" + a.name + "]")
	fmt.Printf("  → Gebiet: %s (%s)\n", a.name, a.id)
}

func (g *game) do(key string) bool {
	switch key {
	case "1":
		g.line(": " + g.name + " has been slain.")
		fmt.Println("  → Tod")
	case "2":
		if g.level < 100 {
			g.level++
		}
		g.line(fmt.Sprintf(": %s (%s) is now level %d", g.name, g.class, g.level))
		fmt.Printf("  → Level %d\n", g.level)
	case "3":
		g.enter((g.area + 1) % len(areas))
	case "4":
		g.played += 47*time.Minute + time.Duration(rand.Intn(3600))*time.Second
		d := g.played
		g.line(fmt.Sprintf(": You have played for %d days, %d hours, %d minutes, and %d seconds.",
			int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60, int(d.Seconds())%60))
		fmt.Println("  → /played")
	case "5":
		who := g.others[rand.Intn(len(g.others))]
		g.line(": " + who + " has joined the area.")
		fmt.Println("  → " + who + " ist im Gebiet")
	case "6":
		g.line("Closing game gracefully")
		fmt.Println("  → Spiel beendet. Tschüss.")
		return false
	case "7":
		fmt.Println("  Automatisch: alle 5 Sekunden ein Ereignis. Mit Strg+C beenden.")
		for {
			time.Sleep(5 * time.Second)
			r := rand.Intn(10)
			switch {
			case r < 2:
				g.do("1")
			case r < 6:
				g.do("2")
			default:
				g.do("3")
			}
		}
	default:
		fmt.Println("  ? 1–7 oder q")
	}
	return true
}

func main() {
	name := flag.String("name", "TestHeld", "character name")
	class := flag.String("class", "Mercenary", "character class")
	logPath := flag.String("log", "", "log file (default: logs/Client.txt next to this program)")
	play := flag.String("play", "", "keys to run without asking, e.g. \"2 1 3 4\"")
	every := flag.Duration("every", 2*time.Second, "pause between the -play keys")
	hold := flag.Duration("hold", 10*time.Minute, "how long to keep running after -play")
	flag.Parse()
	if *logPath == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		*logPath = filepath.Join(filepath.Dir(exe), "logs", "Client.txt")
	}
	if err := os.MkdirAll(filepath.Dir(*logPath), 0o755); err != nil {
		fmt.Println("Ordner für das Log lässt sich nicht anlegen:", err)
		os.Exit(1)
	}
	f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Println("Log lässt sich nicht öffnen:", err)
		os.Exit(1)
	}
	defer f.Close()
	g := &game{f: f, name: *name, class: *class, level: 1, started: time.Now(), pid: os.Getpid(),
		others: []string{"Ben", "Cleo", "Dario"}}
	fmt.Fprintf(f, "%s ***** LOG FILE OPENING *****\r\n", time.Now().Format("2006/01/02 15:04:05"))
	g.enter(0)
	fmt.Printf("Testspiel für Crew – kein echtes Spiel.\nLog: %s\nFigur: %s (%s)\n\n", *logPath, g.name, g.class)
	if *play != "" {
		for _, k := range strings.Fields(*play) {
			time.Sleep(*every)
			if !g.do(k) {
				return
			}
		}
		time.Sleep(*hold)
		return
	}
	fmt.Println("1 Tod · 2 Level-Up · 3 Gebiet wechseln · 4 /played · 5 Mitspieler kommt · 6 Spiel beenden · 7 automatisch · q Ende")
	in := bufio.NewScanner(os.Stdin)
	for fmt.Print("> "); in.Scan(); fmt.Print("> ") {
		k := strings.TrimSpace(in.Text())
		if k == "q" || !g.do(k) {
			return
		}
	}
}
