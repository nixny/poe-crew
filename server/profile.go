// The caller's own account: profile, language, characters with build links, picture, and deleting the account.
// All of this is edited in the dashboard (decision C); the app only suggests characters it finds in the game log.
package server

import (
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/titles"
)

func (s *Server) profileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/me", s.wrap(auth, s.handleMe))
	mux.HandleFunc("POST /api/v2/me", s.wrap(auth, s.handleMeUpdate))
	mux.HandleFunc("POST /api/v2/me/characters", s.wrap(auth, s.handleCharacters))
	mux.HandleFunc("POST /api/v2/me/characters/remove", s.wrap(auth, s.handleCharacterRemove))
	mux.HandleFunc("POST /api/v2/me/claim-v1", s.wrap(auth, s.handleClaimV1))
	mux.HandleFunc("POST /api/v2/me/avatar", s.wrapBody(auth, DefaultLimits.AvatarMaxBytes, s.handleAvatar))
	mux.HandleFunc("POST /api/v2/me/avatar/delete", s.wrap(auth, s.handleAvatarDelete))
	mux.HandleFunc("POST /api/v2/me/delete", s.wrap(auth, s.handleAccountDelete))
	mux.HandleFunc("GET /avatars/{file}", s.handleAvatarFile)
	mux.HandleFunc("GET /api/v2/langs", Langs)
	mux.HandleFunc("GET /api/v2/titles", Titles)
}

// uploadsAtOnce bounds the memory uploads take: the files are read whole.
const uploadsAtOnce = 4

// wrapBody reads a raw request body (an uploaded file) before taking the server lock, then runs the handler
// like wrap does. Uploads send the file itself as the body; small fields travel in the query string. Who may not upload
// is refused before the file is read.
func (s *Server) wrapBody(level int, max int64, h func(w http.ResponseWriter, r *http.Request, c *reqCtx, body []byte) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-PoeCrew") != "1" {
			writeErr(w, fail(http.StatusForbidden, "csrf"))
			return
		}
		if r.ContentLength > max {
			writeErr(w, fail(http.StatusRequestEntityTooLarge, "file.too_big"))
			return
		}
		if err := s.mayCall(level, r); err != nil {
			writeErr(w, err)
			return
		}
		select {
		case s.loads <- struct{}{}:
			defer func() { <-s.loads }()
		case <-r.Context().Done():
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
		if err != nil {
			writeErr(w, fail(http.StatusRequestEntityTooLarge, "file.too_big"))
			return
		}
		if len(body) == 0 {
			writeErr(w, fail(http.StatusBadRequest, "file.empty"))
			return
		}
		r.Body = http.NoBody
		s.wrap(level, func(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
			return h(w, r, c, body)
		})(w, r)
	}
}

// handleMe returns everything the dashboard and the app need to know about the caller.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	a := c.acc
	out := crewstate.Me{ID: a.ID, Name: a.Name, Lang: a.Lang, Avatar: s.avatarURL(a), Level: mainLevel(a), Rank: a.ActBest,
		OwnAvatar: a.Avatar != "", Discord: discordIDOf(a) != "",
		Characters: nonNil(a.Characters), Suggested: s.suggestedTo(a), Operator: s.isOperator(a),
		CanCreateCrew: s.canCreateCrew(a), DiscordID: discordIDOf(a), Session: c.kind,
		V1Open: a.V1 == nil && s.v1Unclaimed(), // a 1.x crew waits for its players: offer taking over
		V1:     a.V1 != nil, Titles: nonNilMap(a.Titles), TitleChosen: a.TitleChosen, Title: titles.Shown(a.TitleChosen, a.Titles),
		SecretTitles: titles.OwnSecret(a.Titles)}
	if cr := s.st.crewOf(a); cr != nil {
		out.Crew = &crewstate.MeCrew{ID: cr.ID, Name: cr.Name, Role: s.st.roleOf(a), Blocked: cr.Blocked, Rev: s.crewRev(cr)}
	} else {
		out.CrewOut = a.CrewOut
	}
	if a.NameChanged != 0 {
		out.NameChangeFrom = a.NameChanged + int64(s.lim.NameChangeEvery/time.Second)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// handleMeUpdate changes the display name (once per week) and the language, and takes note that the player has seen
// why they are out of their crew.
func (s *Server) handleMeUpdate(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Name  *string `json:"name"`
		Lang  *string `json:"lang"`
		Title *string `json:"title"` // the title shown at the name: "" = the rarest one
		Seen  bool    `json:"crew_out_seen"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Title != nil {
		if err := titles.Choosable(*in.Title, c.acc.Titles); err != "" {
			return fail(http.StatusBadRequest, err)
		}
	}
	if in.Seen {
		c.acc.CrewOut = nil
	}
	now := s.now().Unix()
	if in.Name != nil && *in.Name != c.acc.Name {
		name, ok := cleanName(*in.Name, 32)
		if !ok {
			return fail(http.StatusBadRequest, "name.invalid")
		}
		if c.acc.NameChanged != 0 && now < c.acc.NameChanged+int64(s.lim.NameChangeEvery/time.Second) {
			return fail(http.StatusTooManyRequests, "name.too_soon")
		}
		c.acc.Name, c.acc.NameChanged, c.acc.NameCustom = name, now, true
	}
	if in.Lang != nil {
		l := strings.ToLower(clip(*in.Lang, 10))
		if l != "" && !validLangCode(l) {
			return errBadInput
		}
		c.acc.Lang = l
	}
	if in.Title != nil {
		c.acc.TitleChosen = *in.Title
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleCharacters adds to and updates the caller's character list; it never removes one (nixny's rule, 22.12.:
// "maximal zusätzlich, niemals ersetzen"; a character taken over from version 1 must not get lost when the app
// sends what it found in the game log). Removing is its own call (handleCharacterRemove).
//
// A row matches a listed character by id, else by name (case does not matter); an unknown one is added. Of a known
// one only the fields the row has change (a rename by id too). A row marked main makes that character the main
// one; without one the main stays. Build links must be https. A level is a quiet start value (the app reads it from
// the game log when the assistant finishes): it is taken only for a character with no level yet, with no feed
// entry, card or level history, so it never replaces a level the events told.
func (s *Server) handleCharacters(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Characters []struct {
			ID       string  `json:"id"`
			Name     string  `json:"name"`
			Class    *string `json:"class"`
			Main     bool    `json:"main"`
			Hidden   *bool   `json:"hidden"`
			BuildURL *string `json:"build_url"`
			Level    int     `json:"level"` // start value, see above
		} `json:"characters"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if len(in.Characters) > s.lim.MaxCharacters {
		return fail(http.StatusBadRequest, "characters.too_many")
	}
	// Work on copies, so a refused request changes nothing.
	out := make([]*Character, 0, len(c.acc.Characters)+len(in.Characters))
	for _, ch := range c.acc.Characters {
		cp := *ch
		out = append(out, &cp)
	}
	find := func(id, name string) *Character {
		for _, ch := range out {
			if id != "" && ch.ID == id {
				return ch
			}
		}
		for _, ch := range out {
			if strings.EqualFold(ch.Name, name) {
				return ch
			}
		}
		return nil
	}
	seen, renamed := map[string]bool{}, map[string]string{}
	var main *Character
	for _, row := range in.Characters {
		name, ok := cleanName(row.Name, 32)
		if !ok {
			return fail(http.StatusBadRequest, "character.name_invalid")
		}
		if seen[strings.ToLower(name)] {
			return fail(http.StatusBadRequest, "character.duplicate")
		}
		seen[strings.ToLower(name)] = true
		ch := find(row.ID, name)
		if ch == nil {
			ch = &Character{ID: newID(), Name: name}
			for _, sg := range c.acc.Suggested {
				if strings.EqualFold(sg.Name, name) {
					ch.Char = sg.Char // what it did since it was seen in the game log
				}
			}
			out = append(out, ch)
		} else if !strings.EqualFold(ch.Name, name) { // renamed by id: the new name must be free
			renamed[strings.ToLower(ch.Name)] = strings.ToLower(name)
			for _, o := range out {
				if o != ch && strings.EqualFold(o.Name, name) {
					return fail(http.StatusBadRequest, "character.duplicate")
				}
			}
		}
		ch.Name = name
		if row.Class != nil {
			ch.Class = clip(*row.Class, 32)
		}
		if row.Hidden != nil {
			ch.Hidden = *row.Hidden
		}
		if row.BuildURL != nil {
			u := strings.TrimSpace(*row.BuildURL)
			if u != "" && (!strings.HasPrefix(u, "https://") || len(u) > 300 || strings.ContainsAny(u, " <>\"")) {
				return fail(http.StatusBadRequest, "character.build_url")
			}
			ch.BuildURL = u
		}
		if ch.Level == 0 && row.Level > 0 && row.Level <= 100 {
			ch.Level = row.Level
		}
		if row.Main && main == nil && !ch.Hidden {
			main = ch
		}
	}
	if len(out) > s.lim.MaxCharacters {
		return fail(http.StatusBadRequest, "characters.too_many")
	}
	if main != nil {
		for _, ch := range out {
			ch.Main = ch == main
		}
	}
	c.acc.Characters = out
	c.acc.renameLines(renamed)
	fixMain(c.acc)
	s.dropSuggestions(c.acc)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleCharacterRemove removes one character, by id or name: only ever on the player's own explicit action.
func (s *Server) handleCharacterRemove(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var rest []*Character
	found := false
	for _, ch := range c.acc.Characters {
		if !found && (in.ID != "" && ch.ID == in.ID || in.ID == "" && in.Name != "" && strings.EqualFold(ch.Name, in.Name)) {
			found = true
			delete(c.acc.Lines, strings.ToLower(ch.Name))
			continue
		}
		rest = append(rest, ch)
	}
	if !found {
		return errNotFound
	}
	c.acc.Characters = rest
	fixMain(c.acc)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// fixMain keeps exactly one main character among the visible ones (the first visible one if none is marked).
func fixMain(a *Account) {
	var main *Character
	for _, ch := range a.Characters {
		if ch.Main && !ch.Hidden && main == nil {
			main = ch
		}
	}
	if main == nil {
		for _, ch := range a.Characters {
			if !ch.Hidden {
				main = ch
				break
			}
		}
	}
	for _, ch := range a.Characters {
		ch.Main = ch == main
	}
}

// suggestedTo are the characters the profile page asks the player about.
func (s *Server) suggestedTo(a *Account) []*Character {
	if len(a.Suggested) == 0 {
		return []*Character{}
	}
	g := s.game(s.st.crewOf(a), a)
	return g.SuggestedTo(g.Member(a.ID))
}

// dropSuggestions forgets suggestions that are real characters now.
func (s *Server) dropSuggestions(a *Account) {
	var rest []*Character
	for _, sg := range a.Suggested {
		if a.character(sg.Name) == nil {
			rest = append(rest, sg)
		}
	}
	a.Suggested = rest
}

// ── Profile picture ──────────────────────────────────────────────────────────

func (s *Server) handleAvatar(w http.ResponseWriter, r *http.Request, c *reqCtx, body []byte) error {
	if err := s.strict(r, c, "avatar"); err != nil {
		return err
	}
	body, ext := media.CleanPicture(body) // a photo says where it was taken, and the crew gets the file
	if ext == "" {
		return fail(http.StatusUnsupportedMediaType, "file.type")
	}
	name := hashSecret(string(body))[:32] + "." + ext
	p, err := dataPath(s.cfg.DataDir, "avatars", name)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, body, 0o600); err != nil {
		return err
	}
	old := c.acc.Avatar
	c.acc.Avatar = name
	s.dropAvatarFile(old)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "avatar": s.avatarURL(c.acc)})
	return nil
}

func (s *Server) handleAvatarDelete(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	old := c.acc.Avatar
	c.acc.Avatar = ""
	s.dropAvatarFile(old)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// dropAvatarFile deletes a picture file unless another account uses the same picture.
func (s *Server) dropAvatarFile(name string) {
	if name == "" {
		return
	}
	for _, a := range s.st.Accounts {
		if a.Avatar == name {
			return
		}
	}
	if p, err := dataPath(s.cfg.DataDir, "avatars", name); err == nil {
		os.Remove(p)
	}
}

// handleAvatarFile serves pictures to logged-in users only. File names are content hashes, so they can be cached forever.
func (s *Server) handleAvatarFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	c := s.session(r)
	s.mu.Unlock()
	if c.acc == nil {
		http.Error(w, "login required", http.StatusUnauthorized)
		return
	}
	name := r.PathValue("file")
	if len(name) > 40 || strings.ContainsAny(name, "/\\") || imageExtByName(name) == "" {
		http.NotFound(w, r)
		return
	}
	p, err := dataPath(s.cfg.DataDir, "avatars", name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, p)
}

func imageExtByName(n string) string {
	for _, e := range []string{".png", ".jpg", ".webp"} {
		if strings.HasSuffix(n, e) {
			return e
		}
	}
	return ""
}

// ── Deleting the account ─────────────────────────────────────────────────────

// handleAccountDelete removes everything about the caller at once. If they created a crew, it passes to the
// longest-standing admin (or member); if they were alone, the crew is deleted too.
func (s *Server) handleAccountDelete(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Confirm string `json:"confirm"` // must repeat the display name
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Confirm != c.acc.Name {
		return fail(http.StatusBadRequest, "account.confirm_name")
	}
	s.deleteAccount(c.acc)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.secureCookies(), SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// deleteAccount removes an account with its sessions, codes and picture, handing over its crew if needed.
func (s *Server) deleteAccount(a *Account) {
	if cr := s.st.Crews[a.CrewID]; cr != nil {
		if m := cr.Members[a.ID]; m != nil && m.Role == RoleCreator {
			if next := s.st.successor(cr, a.ID); next != "" {
				cr.Members[next].Role = RoleCreator
			} else {
				s.purgeCrew(cr, "", "") // nobody left
			}
		}
		s.removeMember(cr, a.ID)
		cr.Feed = slices.DeleteFunc(cr.Feed, func(f FeedItem) bool { return f.Account == a.ID }) // has their characters' names
		for i := range cr.Feed {
			cr.Feed[i].Forget(a.ID, a.Name)
		}
		for id := range cr.Members { // nor is anybody asked whether these characters are theirs
			if o := s.st.Accounts[id]; o != nil {
				o.Suggested = slices.DeleteFunc(o.Suggested, func(ch *Character) bool {
					theirs := slices.ContainsFunc(a.Characters, func(own *Character) bool { return strings.EqualFold(own.Name, ch.Name) })
					if theirs {
						delete(o.Lines, strings.ToLower(ch.Name))
					}
					return theirs
				})
			}
		}
	}
	for k, se := range s.st.Sessions {
		if se.AccountID == a.ID {
			delete(s.st.Sessions, k)
		}
	}
	delete(s.st.Accounts, a.ID)
	s.dropAvatarFile(a.Avatar)
}

// ── Languages ────────────────────────────────────────────────────────────────

// Langs lists the language packs that exist in web/lang/. Adding a language means adding one file; no code
// changes. Each file carries its own display name in "_name". The app's local dashboard answers with it too.
// Titles is the list of titles (package titles), the same for every crew: groups and titles with their rules.
func Titles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "max-age=3600")
	writeJSON(w, http.StatusOK, map[string]any{"groups": titles.Groups, "titles": titles.Public()})
}

func Langs(w http.ResponseWriter, r *http.Request) {
	entries, _ := webFS.ReadDir("web/lang")
	var list []map[string]string
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".json") {
			continue
		}
		code := strings.TrimSuffix(n, ".json")
		list = append(list, map[string]string{"code": code, "name": langDisplayName(code)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"langs": list, "fallback": "en"})
}

// validLangCode accepts codes of language files that exist.
func validLangCode(code string) bool {
	_, err := webFS.ReadFile("web/lang/" + code + ".json")
	return err == nil && !strings.ContainsAny(code, "./\\")
}

// langDisplayName reads "_name" from a language file, e.g. "Deutsch".
func langDisplayName(code string) string {
	b, err := webFS.ReadFile("web/lang/" + code + ".json")
	if err != nil {
		return code
	}
	var m map[string]any
	if jsonUnmarshal(b, &m) != nil {
		return code
	}
	if n, ok := m["_name"].(string); ok {
		return n
	}
	return code
}

func nonNil(c []*Character) []*Character {
	if c == nil {
		return []*Character{}
	}
	return c
}

// discordIDOf is the account's Discord user ID, shown only to the account itself (an operator needs it for
// POECREW_OPERATORS). Empty for dev and solo accounts.
func discordIDOf(a *Account) string {
	if a.DiscordID == "" || strings.Trim(a.DiscordID, "0123456789") != "" {
		return "" // Discord IDs are numbers; "solo" and players of version 1 ("v1:…") are none
	}
	return a.DiscordID
}

// mainLevel is the level of the main character (else the highest), for the own picture's frame in the header.
func mainLevel(a *Account) int { return crewstate.MainLevel(a.Characters) }

func nonNilMap(m map[string]int64) map[string]int64 {
	if m == nil {
		return map[string]int64{}
	}
	return m
}
