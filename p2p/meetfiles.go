package p2p

// The crew's files at the meeting point on Discord: sounds, songs and pictures (the creator puts the crew's there,
// each player their own picture). Each is a message of its own, encrypted with a key of its own; the author's page
// lists them. Who lacks one looks at the author's page. A few go with each round, so they never hold up the news.

import (
	"context"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"

	"poecrew/media"
)

// meetFileRef is where a file is and what opens it.
type meetFileRef struct {
	M string `json:"m"`
	K string `json:"k"`
}

// meetList is what an author's page listed when it was version V.
type meetList struct {
	V     int64
	Files map[string]meetFileRef
}

const (
	meetFilesRound = 3 // files that go or come in one round
	meetFileUse    = "crew file"
)

// meetWants lists the files this player lacks (fingerprint → whose page has it) and those this player has to bring.
func (n *Node) meetWants() (lack map[string]string, mine map[string]bool) {
	lack, mine = map[string]string{}, map[string]bool{}
	me := n.ID.ID()
	add := func(sum, author string) {
		if author == me {
			mine[sum] = true
		} else if !n.Blobs.Has(sum) {
			lack[sum] = author
		}
	}
	for _, id := range n.Store.MemberIDs() {
		if p, ok := n.Store.Profile(id); ok && validSum(p.Pic) {
			add(p.Pic, id)
		}
	}
	doc, _ := n.Store.Doc()
	for key, it := range doc.Media {
		if media.Now(ListOfKey(key)) != "" {
			add(it.Sum, doc.Creator)
		}
	}
	return lack, mine
}

// meetFiles brings and fetches a few files. m.More says whether some are left to do, or the page has to tell of them.
func (n *Node) meetFiles(ctx context.Context, m *Meet) error {
	m.More, m.bringing = false, false
	if n.Blobs == nil || m.Cfg.Board == "" {
		return nil
	}
	defer func() { m.More = m.More || m.bringing || m.filesV }()
	lack, mine := n.meetWants()
	left := meetFilesRound
	for _, sum := range sortedKeys(mine) {
		if _, ok := m.Files[sum]; ok || !n.Blobs.Has(sum) {
			continue
		}
		if left == 0 {
			m.bringing = true
			return nil
		}
		left--
		data, err := n.Blobs.Get(sum)
		if err != nil {
			continue
		}
		ref := meetFileRef{K: newMeetKey()}
		g, err := ref.aead()
		if err != nil {
			return err
		}
		msg, err := m.call(ctx, n.now(), http.MethodPost, "", "", nil, []meetFile{{"file", sealWith(g, data, meetFileUse)}})
		if err != nil {
			m.bringing = errors.Is(err, ErrMeetWait)
			return err
		}
		if m.Files == nil {
			m.Files = map[string]meetFileRef{}
		}
		ref.M = msg.ID
		m.Files[sum], m.filesV = ref, true
	}
	for _, sum := range sortedKeys(m.Files) { // no longer wanted
		if mine[sum] {
			continue
		}
		if err := m.delete(ctx, n.now(), m.Files[sum].M); err != nil && !errors.Is(err, ErrMeetGone) {
			return err
		}
		delete(m.Files, sum)
		m.filesV = true
	}
	got := 0
	for _, sum := range sortedKeys(lack) {
		if m.noFile[sum] {
			continue
		}
		ref, ok, err := n.meetFind(ctx, m, sum, meetName(lack[sum]))
		if err != nil {
			return err
		}
		if !ok { // the author's app did not bring it yet
			continue
		}
		if left == 0 {
			m.More = true
			break
		}
		left--
		if err := n.meetFetchFile(ctx, m, sum, ref); err != nil {
			if errors.Is(err, ErrMeetWait) {
				m.More = true
				return err
			}
			if m.noFile == nil {
				m.noFile = map[string]bool{}
			}
			m.noFile[sum] = true // not again until the app's next start
			continue
		}
		got++
	}
	if got > 0 {
		n.changed()
	}
	return nil
}

// meetFind looks for a file on its author's page, once per version of the page.
func (n *Node) meetFind(ctx context.Context, m *Meet, sum, author string) (meetFileRef, bool, error) {
	e := m.Known[author]
	if e.M == "" {
		return meetFileRef{}, false, nil
	}
	l, ok := m.lists[author]
	if !ok || l.V != e.V {
		msg, err := m.call(ctx, n.now(), http.MethodGet, e.M, "", nil, nil)
		if err != nil && !errors.Is(err, ErrMeetGone) {
			return meetFileRef{}, false, err
		}
		l = meetList{V: e.V}
		if err == nil {
			if _, link := msg.file("files"); link != "" {
				b, err := m.fetch(ctx, n.now(), link)
				if err != nil {
					return meetFileRef{}, false, err
				}
				if err := m.open(b, &l.Files); err != nil {
					return meetFileRef{}, false, err
				}
			}
		}
		if m.lists == nil {
			m.lists = map[string]meetList{}
		}
		m.lists[author] = l
	}
	ref, ok := l.Files[sum]
	return ref, ok, nil
}

func (n *Node) meetFetchFile(ctx context.Context, m *Meet, sum string, ref meetFileRef) error {
	msg, err := m.call(ctx, n.now(), http.MethodGet, ref.M, "", nil, nil)
	if err != nil {
		return err
	}
	_, link := msg.file("file")
	if link == "" {
		return errBadRecord
	}
	b, err := m.fetch(ctx, n.now(), link)
	if err != nil {
		return err
	}
	g, err := ref.aead()
	if err != nil {
		return err
	}
	data, err := openWith(g, b, meetFileUse)
	if err != nil {
		return err
	}
	return n.keepFile(data, sum)
}

var errRefused = errors.New("p2p: file refused")

// keepFile stores a file that came from another member after the same checks as on upload: nobody's app can slip
// anything but real audio or pictures in.
func (n *Node) keepFile(data []byte, sum string) error {
	kind := ""
	doc, _ := n.Store.Doc()
	for _, it := range doc.Media {
		if it.Sum == sum {
			kind = it.Kind
		}
	}
	code := ""
	if kind != "" {
		_, _, code = media.Check(kind, data, media.Default)
	} else {
		_, code = media.CheckPicture(data)
	}
	if code != "" {
		return fmt.Errorf("%w: %s", errRefused, code)
	}
	_, err := n.Blobs.PutExpect(data, sum)
	return err
}

func (r meetFileRef) aead() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(r.K)
	if err != nil || len(key) != 32 {
		return nil, errBadRecord
	}
	return newGCM(key)
}
