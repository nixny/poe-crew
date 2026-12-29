package main

// Suggestions while the player types an item's name into the window "Check an item". The names are the app's own list
// (gamenames.tsv), searched here: nobody is told what was typed (the pictures beside the names come from GitHub the first time, buildart.go). English and German names count alike, also mixed
// ("Göttlicher Orb" finds the Göttliche Sphäre, the Divine Orb), and small mistakes are forgiven.

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	findMax  = 6  // suggestions at once
	typedMax = 80 // characters of a typed name
)

// findWait is how long the first letters wait for the prices; later ones have them. A variable for the tests.
var findWait = 2 * time.Second

var folded = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss", "ae", "a", "oe", "o", "ue", "u", "'", "", "’", "")

// foldWords splits a name into words without umlauts and apostrophes: "Göttliche" and "Goettliche" are the same.
func foldWords(s string) []string {
	return strings.FieldsFunc(folded.Replace(strings.ToLower(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

type findName struct {
	*gameName
	words  []string // of both languages
	en, de string   // the whole names, folded
}

var findNames = sync.OnceValue(func() []findName {
	var out []findName
	had := map[*gameName]bool{}
	for _, list := range []map[string][]*gameName{gameNames().name, gameNames().unique} {
		for _, ns := range list {
			for _, n := range ns {
				if had[n] {
					continue
				}
				had[n] = true
				en, de := foldWords(n.En), foldWords(n.De)
				out = append(out, findName{n, append(slices.Clone(en), de...), strings.Join(en, " "), strings.Join(de, " ")})
			}
		}
	}
	return out
})

const (
	sloppy  = 100 // only with a mistake: counts as long as nothing fits without one
	noMatch = 10000
)

// wordMatch tells how well a typed word fits a word of a name: 0 is the same word, noMatch another one.
func wordMatch(typed, word string) int {
	switch {
	case typed == word:
		return 0
	case strings.HasPrefix(word, typed):
		return 1
	case len(typed) >= 3 && strings.Contains(word, typed):
		return 2
	}
	same := 0
	for same < len(typed) && same < len(word) && typed[same] == word[same] {
		same++
	}
	if same >= 5 && same >= len(typed)-2 && same >= len(word)-3 { // another ending: göttlicher, göttliche
		return 3
	}
	if len(typed) < 5 {
		return noMatch
	}
	if typos(typed, word) <= 1+len(typed)/9 {
		return sloppy
	}
	return noMatch
}

// typos counts the letters to change, add, leave out or swap with their neighbour to get from a to b or, as a is still
// being typed, to a beginning of b.
func typos(a, b string) int {
	before, last, row := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range last {
		last[j] = j
	}
	for i := range len(a) {
		row[0] = i + 1
		for j := range len(b) {
			c := last[j]
			if a[i] != b[j] {
				c++
			}
			row[j+1] = min(c, last[j+1]+1, row[j]+1)
			if i > 0 && j > 0 && a[i] == b[j-1] && a[i-1] == b[j] {
				row[j+1] = min(row[j+1], before[j-1]+1)
			}
		}
		before, last, row = last, row, before
	}
	return slices.Min(last)
}

// match: every typed word has to fit one of the name's words, in either language.
func (n *findName) match(typed []string) int {
	whole := strings.Join(typed, " ")
	if whole == n.en || whole == n.de {
		return 0
	}
	sum := 1
	for _, t := range typed {
		best := noMatch
		for _, w := range n.words {
			best = min(best, wordMatch(t, w))
		}
		if best == noMatch {
			return noMatch
		}
		sum += best
	}
	return sum
}

type foundName struct {
	n     *gameName
	Name  string  `json:"name"`
	En    string  `json:"en"`
	Also  string  `json:"also,omitempty"` // its name in the other language
	Pic   string  `json:"pic,omitempty"`
	Ex    float64 `json:"ex,omitempty"`
	units float64
	score int
}

// nowPrices is what the league's prices say, as far as the app has them.
type nowPrices struct {
	l    *leaguePrices
	uniq map[string]uniquePrice
	late bool // still being fetched
}

type findState struct {
	mu   sync.Mutex
	have nowPrices
	busy chan struct{} // closed when the look that is under way has ended; nil: none is
}

// knownPrices looks for the prices, once at a time whatever the player types meanwhile, and waits at most that long
// (0: until they are here, or known not to come). The exchange's prices do not wait for those of the unique items.
func (a *app) knownPrices(wait time.Duration) nowPrices {
	f := &a.tools.find
	f.mu.Lock()
	if f.busy == nil {
		f.busy = make(chan struct{})
		go a.lookPrices(f.busy)
	}
	done := f.busy
	f.mu.Unlock()
	var late <-chan time.Time
	if wait > 0 {
		late = time.After(wait)
	}
	select {
	case <-done:
	case <-late:
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.have
	out.late = f.busy == done
	return out
}

func (a *app) lookPrices(done chan struct{}) {
	f, now := &a.tools.find, time.Now()
	var l *leaguePrices
	if d, _, _ := a.pricesNow(now); d != nil {
		l = a.priceLeague(d)
	}
	f.mu.Lock()
	if l == nil || f.have.l == nil || f.have.l.Name != l.Name {
		f.have.uniq = nil
	}
	f.have.l = l
	f.mu.Unlock()
	var uniq map[string]uniquePrice
	if l != nil {
		uniq, _, _ = a.uniques(l.Name, now)
	}
	f.mu.Lock()
	f.have.uniq, f.busy = uniq, nil
	f.mu.Unlock()
	close(done)
}

// findItems is what a typed name may mean, the likeliest first. What has no price stays away unless it fits better than
// all that has one: the game's files also name things nobody can own.
func findItems(text, lang string, l *leaguePrices, uniq map[string]uniquePrice) []foundName {
	typed := foldWords(text)
	if len(typed) == 0 || utf8.RuneCountInString(text) > typedMax {
		return nil
	}
	var out []foundName
	seen := map[string]bool{}
	all := findNames()
	for i := range all {
		n := &all[i]
		score := n.match(typed)
		if score >= noMatch {
			continue
		}
		f := foundName{n: n.gameName, Name: n.in(lang), En: n.En, Also: n.De, Pic: n.Pic, score: score}
		if lang == "de" {
			f.Also = n.En
		}
		if f.Also == f.Name {
			f.Also = ""
		}
		if n.Cat == "unique" {
			f.Ex = uniq[strings.ToLower(n.En)].Ex
		} else if l != nil {
			p := l.Items[n.ID]
			f.Ex, f.units = p.Ex, p.Units
		}
		out = append(out, f)
	}
	best, priced := noMatch, noMatch
	for _, f := range out {
		best = min(best, f.score)
		if f.Ex > 0 {
			priced = min(priced, f.score)
		}
	}
	out = slices.DeleteFunc(out, func(f foundName) bool {
		return best < sloppy && f.score >= sloppy || f.Ex == 0 && f.score > 0 && f.score >= priced
	})
	slices.SortFunc(out, func(x, y foundName) int {
		if x.score == y.score && (x.Ex > 0) != (y.Ex > 0) {
			return cmp.Compare(y.Ex, x.Ex)
		}
		return cmp.Or(cmp.Compare(x.score, y.score), cmp.Compare(y.units, x.units), cmp.Compare(len(x.Name), len(y.Name)), strings.Compare(x.Name, y.Name), strings.Compare(x.n.ID, y.n.ID))
	})
	out = slices.DeleteFunc(out, func(f foundName) bool { // several of one name are one line
		k := f.Name + "|" + f.Also
		had := seen[k]
		seen[k] = true
		return had
	})
	return out[:min(len(out), findMax)]
}

// handleItemNames answers while the player types. Without text it only fetches the prices, for the first letter.
func (a *app) handleItemNames(w http.ResponseWriter, r *http.Request) any {
	p := a.knownPrices(findWait)
	out := map[string]any{"names": append([]foundName{}, findItems(r.URL.Query().Get("q"), a.itemLang(), p.l, p.uniq)...), "late": p.late}
	if p.l != nil {
		out["div"], out["chaos"] = p.l.Div, p.l.Chaos
	}
	return out
}

// checkTyped prices the item a typed name means. en is the English name of the suggestion taken, "" if the player took
// none: then the likeliest counts, and the answer says which one that is.
func (a *app) checkTyped(text, en string, now time.Time) *itemAnswer {
	p, lang := a.knownPrices(0), a.itemLang()
	found := findItems(text, lang, p.l, p.uniq)
	if len(found) == 0 {
		return &itemAnswer{How: "unnamed", At: now.Unix()}
	}
	n := found[max(0, slices.IndexFunc(found, func(f foundName) bool { return f.En == en }))].n
	it := &gameItem{Name: n.En, Rarity: "currency", Stack: 1}
	if n.Cat == "unique" { // of several with one name the one whose price is known
		it.Rarity, it.Base = "unique", cmp.Or(p.uniq[strings.ToLower(n.En)].Base, "?")
	}
	out := a.priceItem(it, now)
	out.n, out.Name, out.Base, out.Pic = n, n.in(lang), "", cmp.Or(out.Pic, n.Pic)
	return out
}
