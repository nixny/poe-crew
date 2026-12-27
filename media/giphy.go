package media

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// GIFs the crew keeps by their id on Giphy (nixny, 27.12.): no file and no address, because Giphy's rules allow no
// copies. Every app shows them from Giphy itself. They are in the stages beside the crew's own files and are drawn
// like them; a card names one as "giphy:<id>" where it would name a file by its fingerprint.

// Giphy is one of them.
type Giphy struct {
	GIF     string `json:"giphy"` // its id on Giphy
	Slot    string `json:"slot"`  // the stage, or NoPlace
	Name    string `json:"name"`
	By      string `json:"by,omitempty"` // the account that added it (a crew without a server: only the creator does)
	Created int64  `json:"created"`
}

// MaxGiphy is how many of them a crew keeps, those without a place included. A crew without a server has them in its
// signed crew document.
const MaxGiphy = 100

const giphyMark = "giphy:"

var (
	giphyID = regexp.MustCompile(`^[A-Za-z0-9]{5,40}$`)

	ErrSlot     = errors.New("media.slot")
	ErrInput    = errors.New("input.invalid")
	ErrListFull = errors.New("media.list_full")
	ErrQuota    = errors.New("media.quota")
	ErrNone     = errors.New("not_found")
)

// ID is the entry's id for the pages: a GIF is in a list once.
func (g Giphy) ID() string { return giphyMark + g.Slot + ":" + g.GIF }

// Sum stands where a file has its fingerprint (triggers.File, Card.Gif).
func (g Giphy) Sum() string { return giphyMark + g.GIF }

// IsGiphy says whether what stands for a file's fingerprint is a GIF on Giphy (Sum).
func IsGiphy(sum string) bool { return strings.HasPrefix(sum, giphyMark) }

// AddGiphy puts GIFs into a list and returns the new list and how many are new; the ones it has are passed over. All of
// add or, with an error, nothing. room is how many the list still takes (GifRoom).
func AddGiphy(have []Giphy, slot string, add []Giphy, by string, now int64, room int) ([]Giphy, int, error) {
	if !ValidSlot("gif", slot) {
		return have, 0, ErrSlot
	}
	if len(add) > MaxGiphy {
		return have, 0, ErrInput
	}
	out := slices.Clone(have)
	for _, g := range add {
		if !giphyID.MatchString(g.GIF) {
			return have, 0, ErrInput
		}
		n := Giphy{GIF: g.GIF, Slot: slot, Name: cmp.Or(CleanName(g.Name), "GIF"), By: by, Created: now}
		if FindGiphy(out, n.ID()) == nil {
			out = append(out, n)
		}
	}
	switch n := len(out) - len(have); {
	case n > room:
		return have, 0, ErrListFull
	case n > 0 && len(out) > MaxGiphy:
		return have, 0, ErrQuota
	default:
		return out, n, nil
	}
}

// MoveGiphy puts the entry with this id into another list; if that has the GIF already, the entry just goes.
func MoveGiphy(have []Giphy, id, slot string, room int) ([]Giphy, error) {
	g := FindGiphy(have, id)
	switch {
	case g == nil:
		return have, ErrNone
	case !ValidSlot("gif", slot):
		return have, ErrSlot
	case g.Slot == slot:
		return have, nil
	}
	to := *g
	if to.Slot = slot; FindGiphy(have, to.ID()) != nil {
		return DropGiphy(have, id), nil
	}
	if room < 1 {
		return have, ErrListFull
	}
	out := slices.Clone(have)
	*FindGiphy(out, id) = to
	return out, nil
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

// ValidGiphy checks a list that comes from elsewhere (a crew document without a server). A list this version does not
// know is a newer one's. The two pools until 27.12. took a hundred each.
func ValidGiphy(l []Giphy) bool {
	seen := map[string]bool{}
	for _, g := range l {
		if kind := KindThen(g.Slot); seen[g.ID()] || kind != "gif" && kind != "" || len(g.Slot) > 80 ||
			!giphyID.MatchString(g.GIF) || len(g.Name) > MaxNameBytes {
			return false
		}
		seen[g.ID()] = true
	}
	return len(l) <= 3*MaxGiphy
}
