package main

// What the window "Builds" needs to draw a build (buildart.tsv, written by buildart_gen.go from repoe-fork/poe2, MIT):
// which picture belongs to an item or a gem, and the passive tree. (What the exchange trades: gamenames.tsv.) The pictures themselves belong to Grinding Gear
// Games and are not part of the app: it fetches the few a build shows from the same project and keeps them.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed buildart.tsv
var buildArtTSV string

// artURL is where the pictures are (a variable for the tests).
var artURL = "https://repoe-fork.github.io/poe2/Art/"

// The pictures of the passives come in one sheet, from Grinding Gear Games' own export of the tree
// (https://github.com/grindinggear/poe2-skilltree-export, made for tools). The places in buildart.tsv belong to this commit.
const treeSheet = "tree"

var sheetURL = "https://raw.githubusercontent.com/grindinggear/poe2-skilltree-export/1a72b08b75823aae3110523a81f164a99511e7e7/assets/skills.webp"

const artMax = 1 << 20 // a picture has a few KB, the sheet 540

type itemArt struct {
	En, De, Pic string
	W, H        int
}

type gemArt struct{ Pic, Color string }

type treeNode struct {
	ID, Kind, Asc, En, De string // Kind: "" small, "n" notable, "k" keystone, "j" jewel socket, "a" start of an ascendancy
	X, Y                  float64
	Pic                   []int  // x, y and width in the sheet; nil: none
	Does, Tut             string // what it does, in English and German, a line each
}

type treeEdge struct {
	A, B   int
	Arc    bool // along a circle around CX, CY
	CX, CY float64
}

type buildArtList struct {
	item  map[string]*itemArt // by name in lower case, both languages; a unique item goes before a base
	gem   map[string]gemArt   // by id
	pics  map[string]bool     // every picture there is: nothing else is fetched
	nodes []treeNode
	index map[string]int
	edges []treeEdge
}

var buildArt = sync.OnceValue(func() *buildArtList {
	l := &buildArtList{item: map[string]*itemArt{}, gem: map[string]gemArt{}, pics: map[string]bool{treeSheet: true}, index: map[string]int{}}
	num := func(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }
	edges, kind, twice := [][]string{}, map[string]string{}, map[string]bool{}
	for line := range strings.Lines(buildArtTSV) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		switch {
		case (f[0] == "b" || f[0] == "u") && len(f) == 6:
			x := &itemArt{En: f[1], De: f[2], Pic: f[3], W: int(num(f[4])), H: int(num(f[5]))}
			if x.De == "" {
				x.De = x.En
			}
			l.pics[x.Pic] = true
			for _, n := range []string{x.En, x.De} { // the bases come first, a unique item of the same name replaces them
				n = strings.ToLower(n)
				was := l.item[n]
				switch {
				case was != nil && was != x && kind[n] == f[0] && was.En != x.En: // one German name for two items: which one is not known
					twice[n] = true
				case was == nil || f[0] == "u":
					l.item[n], kind[n] = x, f[0]
					delete(twice, n)
				}
			}
		case f[0] == "g" && len(f) == 4:
			id := f[1]
			if !strings.HasPrefix(id, "Metadata/") { // two are written "Metadata/items/…"
				id = "Metadata/Items/" + id
			}
			l.gem[id] = gemArt{f[2], f[3]}
			l.pics[f[2]] = true
		case f[0] == "n" && len(f) == 11:
			n := treeNode{ID: f[1], X: num(f[2]), Y: num(f[3]), Kind: f[4], Asc: f[5], En: f[6], De: f[7]}
			if n.De == "" {
				n.De = n.En
			}
			for _, v := range strings.Split(f[8], ",") {
				if v != "" {
					n.Pic = append(n.Pic, int(num(v)))
				}
			}
			n.Does = strings.ReplaceAll(f[9], `\n`, "\n")
			if n.Tut = strings.ReplaceAll(f[10], `\n`, "\n"); n.Tut == "" {
				n.Tut = n.Does
			}
			l.index[n.ID] = len(l.nodes)
			l.nodes = append(l.nodes, n)
		case f[0] == "e" && len(f) >= 3:
			edges = append(edges, f)
		}
	}
	for n := range twice {
		delete(l.item, n)
	}
	for _, f := range edges {
		a, ok1 := l.index[f[1]]
		b, ok2 := l.index[f[2]]
		if !ok1 || !ok2 {
			continue
		}
		e := treeEdge{A: a, B: b}
		if len(f) == 5 {
			e.Arc, e.CX, e.CY = true, num(f[3]), num(f[4])
		}
		l.edges = append(l.edges, e)
	}
	return l
})

// find names the item a slot's text speaks of: its first line, or the longest name in it ("any Topaz Ring with life").
func (l *buildArtList) find(line string) *itemArt {
	line = strings.ToLower(strings.TrimSpace(line))
	if x := l.item[line]; x != nil {
		return x
	}
	words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t,;:()[]/+", r) })
	for n := min(len(words), 6); n >= 2; n-- {
		for i := 0; i+n <= len(words); i++ {
			if x := l.item[strings.Join(words[i:i+n], " ")]; x != nil {
				return x
			}
		}
	}
	return nil
}

// treeView is the passive tree with one ascendancy, which the game draws in the middle too.
func (l *buildArtList) treeView(asc, lang string) map[string]any {
	const room = 1250 // free around the middle
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, n := range l.nodes {
		if n.Asc == asc && asc != "" {
			x0, y0, x1, y1 = min(x0, n.X), min(y0, n.Y), max(x1, n.X), max(y1, n.Y)
		}
	}
	mx, my, scale := (x0+x1)/2, (y0+y1)/2, 1.0
	if d := math.Hypot(x1-x0, y1-y0) / 2; d > room {
		scale = room / d
	}
	place := func(x, y float64, asc string) (int, int) {
		if asc != "" {
			x, y = (x-mx)*scale, (y-my)*scale
		}
		return int(math.Round(x)), int(math.Round(y))
	}
	nodes, edges, at := [][]any{}, [][]int{}, map[int]int{}
	for i, n := range l.nodes {
		if n.Asc != "" && n.Asc != asc {
			continue
		}
		at[i] = len(nodes)
		x, y := place(n.X, n.Y, n.Asc)
		name, does := n.En, n.Does
		if lang == "de" {
			name, does = n.De, n.Tut
		}
		nodes = append(nodes, []any{n.ID, x, y, n.Kind, name, n.Asc != "", n.Pic, does})
	}
	for _, e := range l.edges {
		a, ok1 := at[e.A]
		b, ok2 := at[e.B]
		if !ok1 || !ok2 {
			continue
		}
		row := []int{a, b}
		if e.Arc {
			x, y := place(e.CX, e.CY, l.nodes[e.A].Asc)
			row = append(row, x, y)
		}
		edges = append(edges, row)
	}
	return map[string]any{"asc": asc, "sheet": treeSheet, "nodes": nodes, "edges": edges}
}

func (a *app) handleBuildTree(w http.ResponseWriter, r *http.Request) any {
	return buildArt().treeView(r.URL.Query().Get("asc"), a.itemLang())
}

// artState keeps the pictures' downloads apart: a few at a time, each once.
type artState struct {
	mu   sync.Mutex
	busy map[string]*sync.Mutex
	fail map[string]time.Time // not asked for again within a minute; "" is the page itself
	slot chan struct{}
}

func (a *app) artDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "art") }

// picture returns one of the pictures the list knows, from the disk or from the project's page.
func (a *app) picture(pic string) ([]byte, error) {
	if !gameNames().pics[pic] && !buildArt().pics[pic] { // the short list first: prices alone need not read the long one
		return nil, errors.New("no such picture")
	}
	s := &a.tools.art
	s.mu.Lock()
	if s.busy == nil {
		s.busy, s.slot = map[string]*sync.Mutex{}, make(chan struct{}, 6)
	}
	one := s.busy[pic]
	if one == nil {
		one = &sync.Mutex{}
		s.busy[pic] = one
	}
	s.mu.Unlock()
	one.Lock()
	defer one.Unlock()
	key := pic
	if pic == treeSheet { // another version's places belong to another sheet
		key = sheetURL
	}
	sum := sha256.Sum256([]byte(key))
	file := filepath.Join(a.artDir(), hex.EncodeToString(sum[:12])+".webp")
	if b, err := os.ReadFile(file); err == nil && isWebP(b) {
		return b, nil
	}
	s.slot <- struct{}{}
	defer func() { <-s.slot }()
	if s.failed(pic) || pic != treeSheet && s.failed("") {
		return nil, errors.New("not there a moment ago")
	}
	b, err := a.fetchArt(pic)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(a.artDir(), 0o700); err == nil {
		if err = os.WriteFile(file+".new", b, 0o600); err == nil {
			err = os.Rename(file+".new", file)
		}
		if err != nil {
			log.Printf("picture: %v", err)
		}
	}
	return b, nil
}

func (s *artState) failed(what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.fail[what]) < time.Minute
}

func (s *artState) note(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail == nil {
		s.fail = map[string]time.Time{}
	}
	s.fail[what] = time.Now()
}

func (a *app) fetchArt(pic string) (b []byte, err error) {
	s := &a.tools.art
	from, wait, host := artURL+pic+".webp", 6*time.Second, ""
	if pic == treeSheet { // another host, and half a megabyte: a slow line needs a while
		from, wait, host = sheetURL, 40*time.Second, treeSheet
	}
	c := countedClient("other", wait)
	defer c.CloseIdleConnections()
	r, err := toolGet(c, from)
	if err != nil {
		s.note(host) // no way there, or it asked us to wait: the others of this host need not try
		return nil, err
	}
	defer func() {
		if err != nil {
			s.note(pic)
		}
	}()
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, errors.New(r.Status)
	}
	if b, err = io.ReadAll(io.LimitReader(r.Body, artMax+1)); err != nil {
		s.note(host) // it stopped in the middle: the others would take as long
		return nil, err
	}
	if len(b) > artMax || !isWebP(b) {
		return nil, errors.New("not a picture")
	}
	return b, nil
}

func isWebP(b []byte) bool {
	return len(b) > 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WEBP"
}

func (a *app) handleArt(w http.ResponseWriter, r *http.Request) {
	b, err := a.picture(r.URL.Query().Get("p"))
	if err != nil {
		http.Error(w, "no picture", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}
