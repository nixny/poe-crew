// Crew media: sounds, songs and animated pictures that admins upload for their crew.
//
// Rules (infra/PLAN.md, section 5): sounds and songs up to 45 s, sounds 2 MB, songs 4 MB, animated pictures up to 10 MB,
// 250 MB per crew, 200 uploads per crew and hour. The type is checked from the content, never from a file name,
// and the length of sounds and songs is measured from the audio data.
//
// Every upload is placed in a list (its slot: package media). Which list plays when, and how likely a random
// sound is, stays fixed in code; crews only choose what plays (v2/FUNKTIONSPLAN.md, section 6).
//
// Files are stored as data/crews/<crew id>/media/<sha256>.<ext> and served at /media/<crew id>/<sha256>.<ext>
// to members of that crew only, with long caching (the name changes whenever the content does).
package server

import (
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/triggers"
)

// mediaSlots lists, per kind, the occasions an upload can be placed on (package media, shared with the app).
var mediaSlots = media.Slots

func validSlot(kind, slot string) bool { return media.ValidSlot(kind, slot) }

func (s *Server) mediaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/media/slots", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"slots": mediaSlots})
	})
	mux.HandleFunc("GET /api/v2/crew/media", s.wrap(inCrew, s.handleMediaList))
	mux.HandleFunc("POST /api/v2/crew/media", s.wrapBody(creator, max(DefaultLimits.SongMaxBytes, DefaultLimits.GifMaxBytes), s.handleMediaUpload))
	mux.HandleFunc("POST /api/v2/crew/media/giphy", s.wrap(creator, s.handleMediaGiphy))
	mux.HandleFunc("POST /api/v2/crew/media/standard", s.wrap(creator, s.handleMediaStandard))
	mux.HandleFunc("POST /api/v2/crew/media/update", s.wrap(creator, s.handleMediaUpdate))
	mux.HandleFunc("POST /api/v2/crew/media/delete", s.wrap(creator, s.handleMediaDelete))
	mux.HandleFunc("POST /api/v2/crew/media/test", s.wrap(creator, s.handleMediaTest))
	mux.HandleFunc("POST /api/v2/media/report", s.wrap(inCrew, s.handleMediaReport))
	mux.HandleFunc("GET /media/{crew}/{file}", s.handleMediaFile)
}

// ── Listing ──────────────────────────────────────────────────────────────────

func (s *Server) handleMediaList(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	out := crewstate.MediaList{Media: []crewstate.MediaEntry{}, Usage: crewstate.NewUsage(), Used: cr.MediaBytes,
		Quota: s.lim.MediaQuotaBytes, Themes: media.Themes, Standard: map[string]string{}}
	maps.Copy(out.Standard, cr.Std)
	for _, m := range s.st.Media {
		if m.CrewID != cr.ID {
			continue
		}
		by := ""
		if a := s.st.Accounts[m.UploadedBy]; a != nil {
			by = a.Name
		}
		out.Media = append(out.Media, crewstate.MediaEntry{ID: m.ID, Kind: m.Kind, Slot: m.Slot, Name: m.Name, Size: m.Size,
			Seconds: m.Seconds, URL: "/media/" + cr.ID + "/" + m.Hash + "." + m.Ext, By: by, Created: m.Created,
			Blocked: m.Blocked})
		if u := out.Usage[m.Kind]; u != nil {
			u["count"]++
			u["bytes"] += m.Size
		}
	}
	out.GiphyEntries(cr.Giphy, func(g media.Giphy) string {
		if a := s.st.Accounts[g.By]; a != nil {
			return a.Name
		}
		return ""
	})
	crewstate.SortMedia(out.Media)
	writeJSON(w, http.StatusOK, out)
	return nil
}

// ── Uploading ────────────────────────────────────────────────────────────────

// handleMediaUpload takes the file as the request body; kind, slot and name come in the query string.
func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request, c *reqCtx, body []byte) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	kind, slot := q.Get("kind"), q.Get("slot")
	if !validSlot(kind, slot) {
		return fail(http.StatusBadRequest, "media.slot")
	}
	name := media.CleanName(q.Get("name"))
	if name == "" {
		return errBadInput
	}
	replaces := q.Get("replaces") // the upload takes over this file of the same list: the old one goes at once
	if replaces != "" {
		if old := s.st.Media[replaces]; old == nil || old.CrewID != cr.ID || old.Slot != slot {
			return errNotFound
		}
	}
	now := s.now()
	if s.soloKey == "" { // not on the player's own computer. A whole playlist at once is no misuse (Mac session, 24.12.)
		if err := s.perAddr(r, "upload"); err != nil {
			return err
		}
		cr.Uploads = within(cr.Uploads, time.Hour, now.Unix())
		if len(cr.Uploads) >= s.lim.UploadsPerHour {
			return fail(http.StatusTooManyRequests, "media.upload_limit")
		}
	}

	size := int64(len(body))
	lim := media.Limits{QuotaBytes: s.lim.MediaQuotaBytes, SoundBytes: s.lim.SoundMaxBytes, SoundSeconds: s.lim.SoundMaxSeconds,
		SongBytes: s.lim.SongMaxBytes, SongSeconds: s.lim.SongMaxSeconds, GifBytes: s.lim.GifMaxBytes}
	ext, secs, code := media.Check(kind, body, lim)
	switch code {
	case "":
	case "file.too_big", "media.too_long":
		return fail(http.StatusRequestEntityTooLarge, code)
	case "file.type", "media.unreadable":
		return fail(http.StatusUnsupportedMediaType, code)
	default:
		return fail(http.StatusBadRequest, code)
	}
	hash := hashSecret(string(body))
	id := mediaID(s.st, cr.ID, hash, slot)
	if id == "" {
		return fail(http.StatusConflict, "media.duplicate")
	}
	if s.gifRoom(cr, slot) == 0 && replaces == "" {
		return fail(http.StatusConflict, media.ErrListFull.Error())
	}
	gone := s.makesWay(cr.ID, slot, replaces)
	used := cr.MediaBytes + size
	for _, old := range gone {
		used -= old.Size
	}
	if used > s.lim.MediaQuotaBytes {
		return fail(http.StatusInsufficientStorage, "media.quota")
	}
	dir, err := s.mediaDir(cr.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	p, err := dataPath(dir, hash+"."+ext)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, body, 0o600); err != nil {
		return err
	}
	s.st.Media[id] = &Media{ID: id, CrewID: cr.ID, Hash: hash, Ext: ext, Kind: kind, Slot: slot, Name: name,
		Size: size, Seconds: secs, UploadedBy: c.acc.ID, Created: now.Unix()} // plays at once (no drafts, 21.12.)
	cr.MediaBytes += size
	for _, old := range gone {
		s.deleteMedia(old)
	}
	if s.soloKey == "" {
		cr.Uploads = append(cr.Uploads, now.Unix())
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "seconds": secs})
	return nil
}

// makesWay are the files that go when another one is put into a list: the one it replaces ("" for none), and all of them
// in a list that holds one file (media.One), as in a crew without a server. "replaces" names one file only, and data
// from before may have two in such a list.
func (s *Server) makesWay(crewID, slot, replaces string) (gone []*Media) {
	l, _ := media.ListOf(slot)
	for _, m := range s.st.Media {
		if m.CrewID == crewID && m.Slot == slot && (l.Mode == media.One || m.ID == replaces) {
			gone = append(gone, m)
		}
	}
	return gone
}

// ownIn counts a crew's own files in a list.
func (s *Server) ownIn(cr *Crew) func(slot string) int {
	n := map[string]int{}
	for _, m := range s.st.Media {
		if m.CrewID == cr.ID {
			n[m.Slot]++
		}
	}
	for _, g := range cr.Giphy {
		n[g.Slot]++
	}
	return func(slot string) int { return n[slot] }
}

// gifRoom is how many GIFs a list of the crew still takes (package media).
func (s *Server) gifRoom(cr *Crew, slot string) int {
	return media.GifRoom(slot, s.ownIn(cr)(slot), cr.Std, cr.StdOff.Has(media.StdGifs))
}

// settleStd takes standard files out of lists the crew's own have filled. While the crew has them switched off they are
// in nobody's way.
func (s *Server) settleStd(cr *Crew) {
	if !cr.StdOff.Has(media.StdGifs) {
		cr.Std = media.SettleStd(cr.Std, s.ownIn(cr))
	}
}

// crewMedia finds an upload of the caller's crew.
func (s *Server) crewMedia(c *reqCtx, id string) (*Media, error) {
	m := s.st.Media[id]
	if m == nil || m.CrewID != c.acc.CrewID {
		return nil, errNotFound
	}
	return m, nil
}

func (s *Server) handleMediaUpdate(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID   string `json:"id"`
		Slot string `json:"slot"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	cr := s.st.crewOf(c.acc)
	if media.FindGiphy(cr.Giphy, in.ID) != nil && in.Slot != "" {
		list, err := media.MoveGiphy(cr.Giphy, in.ID, in.Slot, s.gifRoom(cr, in.Slot))
		if err != nil {
			return fail(http.StatusConflict, err.Error())
		}
		cr.Giphy = list
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	}
	m, err := s.crewMedia(c, in.ID)
	if err != nil {
		return err
	}
	if in.Slot != "" && in.Slot != m.Slot {
		if !validSlot(m.Kind, in.Slot) {
			return fail(http.StatusBadRequest, "media.slot")
		}
		if s.st.inList(m.CrewID, m.Hash, in.Slot) != nil {
			if in.Slot != media.NoPlace {
				return fail(http.StatusConflict, "media.duplicate")
			}
			s.deleteMedia(m) // it is there already: once is enough
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return nil
		}
		if s.gifRoom(cr, in.Slot) == 0 {
			return fail(http.StatusConflict, media.ErrListFull.Error())
		}
		for _, old := range s.makesWay(m.CrewID, in.Slot, "") {
			if old != m {
				s.deleteMedia(old)
			}
		}
		m.Slot = in.Slot
	}
	if in.Name != "" {
		name := media.CleanName(in.Name)
		if name == "" {
			return errBadInput
		}
		m.Name = name
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleMediaStandard takes standard files out of the crew's lists {ids, out: true} or puts them back {ids}; a GIF goes
// where slot says (package media: std.go).
func (s *Server) handleMediaStandard(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		IDs  []string `json:"ids"`
		Out  bool     `json:"out"`
		Slot string   `json:"slot"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	std, err := media.ChangeStd(cr.Std, in.IDs, in.Out, in.Slot, s.ownIn(cr))
	if err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	cr.Std = std
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleMediaGiphy puts GIFs into a list by their id on Giphy {slot, items: [{giphy, name}]} (package media: giphy.go).
func (s *Server) handleMediaGiphy(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Slot  string        `json:"slot"`
		Items []media.Giphy `json:"items"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	list, n, err := media.AddGiphy(cr.Giphy, in.Slot, in.Items, c.acc.ID, s.now().Unix(), s.gifRoom(cr, in.Slot))
	if err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	cr.Giphy = list
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": n})
	return nil
}

func (s *Server) handleMediaDelete(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if cr := s.st.crewOf(c.acc); media.FindGiphy(cr.Giphy, in.ID) != nil {
		cr.Giphy = media.DropGiphy(cr.Giphy, in.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	}
	m, err := s.crewMedia(c, in.ID)
	if err != nil {
		return err
	}
	s.deleteMedia(m) // gone at once, for everyone
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleMediaTest plays one file on the whole crew's overlays as a test card. It counts nowhere.
func (s *Server) handleMediaTest(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	cr := s.st.crewOf(c.acc)
	var card triggers.Card
	if g := media.FindGiphy(cr.Giphy, in.ID); g != nil {
		card = triggers.TestCard("gif", g.Sum(), g.Name)
	} else if it := media.StdOf(in.ID); it != nil {
		card = triggers.TestCard(it.Kind, it.Ref(), it.Title["en"])
	} else if m, err := s.crewMedia(c, in.ID); err != nil {
		return err
	} else {
		card = triggers.TestCard(m.Kind, m.Hash, m.Name)
	}
	if !s.rl.allow("mediatest|"+c.acc.ID, 20, time.Hour) {
		return fail(http.StatusTooManyRequests, "rate.limited")
	}
	cr.Feed = append(cr.Feed, FeedItem{At: s.now().Unix(), Account: c.acc.ID, Kind: "test", Area: card.Area, Cards: []triggers.Card{card}})
	if len(cr.Feed) > feedMax {
		cr.Feed = cr.Feed[len(cr.Feed)-feedMax:]
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// settleDrafts puts what data files from before 21.12. still hold as drafts live, as the release did: there are no
// drafts any more (decided 21.12.: an upload plays at once).
func (s *Server) settleDrafts() {
	var gone []*Media
	for _, m := range s.st.Media {
		switch m.State {
		case "new":
			if old := s.st.Media[m.Replaces]; old != nil && old.CrewID == m.CrewID {
				gone = append(gone, old)
			}
		case "del":
			gone = append(gone, m)
		}
		m.State, m.Replaces = "", ""
	}
	for _, m := range gone {
		s.deleteMedia(m)
	}
}

// settleLists puts the files of the lists until 24.12. where they belong now: into their pool, or away if the list has
// none, so nothing takes up space that no page shows. The GIFs of the two pools until 27.12. go to the stages.
func (s *Server) settleLists() {
	for _, m := range s.st.Media {
		now := media.Now(m.Slot)
		if now == m.Slot || now == "" && media.KindThen(m.Slot) == "" {
			continue // where it belongs, or in a list of a newer version: whoever goes back a version loses no file
		}
		twin := s.st.inList(m.CrewID, m.Hash, now) // the same song was in two of the lists
		if twin != nil {
			twin.Blocked = twin.Blocked || m.Blocked
		}
		if now == "" || twin != nil {
			s.deleteMedia(m)
			continue
		}
		m.Slot = now
	}
	gifs := map[string][]media.GifAt{}
	for _, m := range s.st.Media {
		if m.Kind == "gif" {
			gifs[m.CrewID] = append(gifs[m.CrewID], media.GifAt{Key: m.ID, Slot: m.Slot, Created: m.Created})
		}
	}
	for _, cr := range s.st.Crews {
		l := gifs[cr.ID]
		for _, g := range cr.Giphy {
			l = append(l, media.GifAt{Key: g.ID(), Slot: g.Slot, Created: g.Created})
		}
		to := media.SettleGifs(l)
		for _, g := range l {
			slot, moves := to[g.Key]
			switch m := s.st.Media[g.Key]; {
			case !moves:
			case m == nil:
				cr.Giphy, _ = media.MoveGiphy(cr.Giphy, g.Key, slot, 1)
			case s.st.inList(cr.ID, m.Hash, slot) != nil: // it was in both pools
				s.deleteMedia(m)
			default:
				m.Slot = slot
			}
		}
		s.settleStd(cr)
	}
}

// deleteMedia removes an upload and its file, and gives the space back to the crew.
func (s *Server) deleteMedia(m *Media) {
	delete(s.st.Media, m.ID)
	for _, r := range s.st.Reports {
		if r.MediaID == m.ID { // nothing left to look at
			r.Done = true
		}
	}
	if cr := s.st.Crews[m.CrewID]; cr != nil {
		cr.MediaBytes -= m.Size
		if cr.MediaBytes < 0 {
			cr.MediaBytes = 0
		}
	}
	if s.st.crewHas(m.CrewID, m.Hash) {
		return // the same file is still in another list of the crew
	}
	if dir, err := s.mediaDir(m.CrewID); err == nil {
		if p, err := dataPath(dir, m.Hash+"."+m.Ext); err == nil {
			os.Remove(p)
		}
	}
}

// handleMediaReport lets any member flag an upload of their crew for the server operator.
func (s *Server) handleMediaReport(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.strict(r, c, "report"); err != nil {
		return err
	}
	m, err := s.crewMedia(c, in.ID)
	if err != nil {
		return err
	}
	for _, rp := range s.st.Reports {
		if rp.MediaID == m.ID && rp.By == c.acc.ID && !rp.Done {
			return fail(http.StatusConflict, "report.already")
		}
	}
	s.st.Reports = append(s.st.Reports, &Report{ID: newID(), MediaID: m.ID, CrewID: m.CrewID, By: c.acc.ID,
		Reason: clip(in.Reason, 500), Created: s.now().Unix()})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// mediaID is the ID for a crew's file in a list, or "" if that file is in that list already. The same file may be in
// several lists (as in version 1, where a clip was in a death streak and a map streak playlist): it is stored once,
// each list has its own entry.
func mediaID(st *State, crewID, hash, slot string) string {
	if st.inList(crewID, hash, slot) != nil {
		return ""
	}
	id := crewID + "-" + hash[:20]
	if st.Media[id] == nil {
		return id
	}
	id += "-" + hashSecret(slot)[:8]
	if st.Media[id] != nil {
		return ""
	}
	return id
}

// inList is the entry of a file in a crew's list, or nil.
func (st *State) inList(crewID, hash, slot string) *Media {
	for _, m := range st.Media {
		if m.CrewID == crewID && m.Hash == hash && m.Slot == slot {
			return m
		}
	}
	return nil
}

// crewFile is an entry of the crew with this file, or nil if there is none or one of them is blocked (blocking a
// file blocks it in every list).
func (st *State) crewFile(crewID, hash string) *Media {
	var found *Media
	for _, m := range st.Media {
		if m.CrewID == crewID && m.Hash == hash {
			if m.Blocked {
				return nil
			}
			found = m
		}
	}
	return found
}

// crewHas tells whether any entry of the crew (blocked or not) holds this file.
func (st *State) crewHas(crewID, hash string) bool {
	for _, m := range st.Media {
		if m.CrewID == crewID && m.Hash == hash {
			return true
		}
	}
	return false
}

// handleMediaFile serves an upload to members of its crew.
func (s *Server) handleMediaFile(w http.ResponseWriter, r *http.Request) {
	crewID, file := r.PathValue("crew"), r.PathValue("file")
	dot := strings.LastIndexByte(file, '.')
	if dot < 0 || len(file) > 80 || strings.ContainsAny(file, "/\\") {
		http.NotFound(w, r)
		return
	}
	hash := file[:dot]
	s.mu.Lock()
	c := s.session(r)
	m := s.st.crewFile(crewID, hash)
	cr := s.st.crewOf(c.acc)
	ok := cr != nil && cr.ID == crewID && !cr.Blocked && m != nil && m.Hash == hash && !m.Blocked &&
		file == m.Hash+"."+m.Ext
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r) // the same answer whether it exists or not: nothing leaks about other crews
		return
	}
	dir, err := s.mediaDir(crewID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := dataPath(dir, file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+hash+`"`)
	if t := media.Types[file[dot+1:]]; t != "" {
		w.Header().Set("Content-Type", t)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, p)
}

// ── Audio inspection ─────────────────────────────────────────────────────────

// audioInfo recognises MP3 and Ogg files and measures them; shared with the app (package media).
func audioInfo(b []byte) (string, float64) { return media.AudioInfo(b) }
