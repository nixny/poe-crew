package core

// A crew may keep GIFs that lie on Giphy: only their id, and every app shows the picture from Giphy itself (nixny,
// 27.12.). The app does not search Giphy and uses none of its interfaces ("wir machen das per link ohne api"): the
// player finds a GIF in the browser, copies its link and puts it in, and the id is read from the link.

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	ErrGiphyLink  = errors.New("not a link to a GIF on Giphy")
	ErrGiphyShort = errors.New("a short link: the id cannot be read from it")

	giphyID = regexp.MustCompile(`^[A-Za-z0-9]{5,40}$`)
)

// GiphyRef tells whether a card's GIF is one the crew keeps on Giphy ("giphy:<id>", media.Giphy) and no file of its own.
func GiphyRef(gif string) bool {
	id, ok := strings.CutPrefix(gif, "giphy:")
	return ok && giphyID.MatchString(id)
}

// GiphyID reads a GIF's id from what the player put in, and a name where the link has one:
//
//	giphy.com/gifs/<name>-<id>   giphy.com/gifs/<id>   giphy.com/stickers/…   giphy.com/embed/<id>
//	media.giphy.com/media/<id>/giphy.gif   media3.giphy.com/media/v1.<…>/<id>/giphy.webp   i.giphy.com/<id>.webp
//
// or the id alone. A short link (gph.is, giphy.com/go/…) gives ErrGiphyShort: where it leads is only known by
// following it, and the app asks Giphy nothing.
func GiphyID(link string) (id, name string, err error) {
	link = strings.TrimSpace(link)
	if giphyID.MatchString(link) && len(link) >= 9 { // an id alone; a short word is more likely a slip
		return link, "", nil
	}
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, perr := url.Parse(link)
	if perr != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", ErrGiphyLink
	}
	host := strings.ToLower(u.Hostname())
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	switch {
	case host == "gph.is" || strings.HasSuffix(host, ".gph.is"):
		return "", "", ErrGiphyShort
	case host != "giphy.com" && !strings.HasSuffix(host, ".giphy.com"):
		return "", "", ErrGiphyLink
	case len(parts) == 0:
		return "", "", ErrGiphyLink
	}
	last := parts[len(parts)-1]
	switch parts[0] {
	case "go":
		return "", "", ErrGiphyShort
	case "gifs", "stickers", "embed":
		if len(parts) < 2 || len(parts) > 3 { // a page of a GIF; with a channel's name before it: /gifs/<channel>/<name>-<id>
			return "", "", ErrGiphyLink
		}
		id = last
		if i := strings.LastIndex(last, "-"); i >= 0 {
			id, name = last[i+1:], strings.ReplaceAll(last[:i], "-", " ")
		}
	case "media":
		if len(parts) < 3 { // /media/<id>/<file>, or /media/v1.<…>/<id>/<file>
			return "", "", ErrGiphyLink
		}
		id = parts[len(parts)-2]
	default:
		if host != "i.giphy.com" || len(parts) != 1 { // i.giphy.com/<id>.webp
			return "", "", ErrGiphyLink
		}
		id, _, _ = strings.Cut(last, ".")
	}
	if !giphyID.MatchString(id) {
		return "", "", ErrGiphyLink
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return id, name, nil
}
