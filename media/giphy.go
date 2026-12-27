package media

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// GIFs the crew keeps by their id on Giphy (nixny, 27.12.): no file and no address, because Giphy's rules allow no
// copies. Every app shows them from Giphy itself. They are in the GIF pools beside the crew's own files and are drawn
// like them; a card names one as "giphy:<id>" where it would name a file by its fingerprint.

// Giphy is one of them.
type Giphy struct {
	GIF     string `json:"giphy"` // its id on Giphy
	Slot    string `json:"slot"`  // gif_good, gif_bad
	Name    string `json:"name"`
	By      string `json:"by,omitempty"` // the account that added it (a crew without a server: only the creator does)
	Created int64  `json:"created"`
}

// MaxGiphy is how many of them one pool takes. A crew without a server keeps them in its signed crew document.
const MaxGiphy = 100

const giphyMark = "giphy:"

var (
	giphyID = regexp.MustCompile(`^[A-Za-z0-9]{5,40}$`)

	ErrGiphySlot = errors.New("media.slot")
	ErrGiphyID   = errors.New("input.invalid")
	ErrGiphyFull = errors.New("media.giphy_full")
)

// ID is the entry's id for the pages: a GIF is in a pool once.
func (g Giphy) ID() string { return giphyMark + g.Slot + ":" + g.GIF }

// Sum stands where a file has its fingerprint (triggers.File, Card.Gif).
func (g Giphy) Sum() string { return giphyMark + g.GIF }

// AddGiphy puts GIFs into a pool and returns the new list and how many are new; the ones it has are passed over. All of
// add or, with an error, nothing.
func AddGiphy(have []Giphy, slot string, add []Giphy, by string, now int64) ([]Giphy, int, error) {
	if !ValidSlot("gif", slot) {
		return have, 0, ErrGiphySlot
	}
	out, in := slices.Clone(have), map[string]bool{}
	for _, g := range have {
		if g.Slot == slot {
			in[g.GIF] = true
		}
	}
	for _, g := range add {
		if !giphyID.MatchString(g.GIF) {
			return have, 0, ErrGiphyID
		}
		if in[g.GIF] {
			continue
		}
		in[g.GIF] = true
		name := CleanName(g.Name)
		if name == "" {
			name = "GIF"
		}
		out = append(out, Giphy{GIF: g.GIF, Slot: slot, Name: name, By: by, Created: now})
	}
	if len(in) > MaxGiphy && len(out) > len(have) {
		return have, 0, ErrGiphyFull
	}
	return out, len(out) - len(have), nil
}

// FindGiphy is the entry with this id, or nil.
func FindGiphy(have []Giphy, id string) *Giphy {
	if !strings.HasPrefix(id, giphyMark) {
		return nil
	}
	for i := range have {
		if have[i].ID() == id {
			return &have[i]
		}
	}
	return nil
}

// DropGiphy returns the list without the entry with this id.
func DropGiphy(have []Giphy, id string) []Giphy {
	return slices.DeleteFunc(slices.Clone(have), func(g Giphy) bool { return g.ID() == id })
}

// ValidGiphy checks a list that comes from elsewhere (a crew document without a server). A pool this version does not
// know is a newer one's.
func ValidGiphy(l []Giphy) bool {
	n, seen := map[string]int{}, map[string]bool{}
	for _, g := range l {
		kind := KindOf(g.Slot)
		if n[g.Slot]++; n[g.Slot] > MaxGiphy || seen[g.ID()] || kind != "gif" && kind != "" || len(g.Slot) > 80 ||
			!giphyID.MatchString(g.GIF) || len(g.Name) > MaxNameBytes {
			return false
		}
		seen[g.ID()] = true
	}
	return true
}
