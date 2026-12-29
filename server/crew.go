// Crews: create, join with the crew code, leave, hand over, delete.
//
// Rules (v2/FUNKTIONSPLAN.md, section 5):
//   - An account is in at most one crew. To switch, leave first.
//   - Exactly one creator per crew. The creator cannot leave without handing over or deleting the crew.
//   - Every crew has one secret join code (decision 18.12., instead of invite links). Only the creator sees it,
//     and can show, copy and renew it. Anyone with the code can join. Brute force is hopeless: 16 characters
//     from 31 (about 79 bits), and failed attempts are limited per IP and per account.
//   - Only the creator manages: renames the crew, renews the code, removes members, hands the crew over, deletes
//     it (decided 21.12.: no admins, the same with and without a server).
//   - Deleting is final, at once: gone is gone (decided 21.12.; the game logs can always be read in again).
//
// All handlers act on the caller's own crew (Account.CrewID). Crew IDs from the client are never trusted.
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"time"

	"poecrew/crewstate"
	"poecrew/titles"
)

func (s *Server) crewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/crew", s.wrap(auth, s.handleCrewGet))
	mux.HandleFunc("POST /api/v2/crews", s.wrap(auth, s.handleCrewCreate))
	mux.HandleFunc("POST /api/v2/crew/join", s.wrap(auth, s.handleCrewJoin))
	mux.HandleFunc("POST /api/v2/crew/leave", s.wrap(auth, s.handleCrewLeave)) // also from a blocked or deleting crew
	mux.HandleFunc("POST /api/v2/crew/rename", s.wrap(creator, s.handleCrewRename))
	mux.HandleFunc("POST /api/v2/crew/standard", s.wrap(creator, s.handleCrewStandard))
	mux.HandleFunc("POST /api/v2/crew/transfer", s.wrap(creator, s.handleCrewTransfer))
	mux.HandleFunc("POST /api/v2/crew/kick", s.wrap(creator, s.handleCrewKick))
	mux.HandleFunc("POST /api/v2/crew/delete", s.wrap(creator, s.handleCrewDelete))
	mux.HandleFunc("GET /api/v2/crew/code", s.wrap(creator, s.handleJoinCodeGet))
	mux.HandleFunc("POST /api/v2/crew/code/renew", s.wrap(creator, s.handleJoinCodeRenew))
}

// ── Reading ──────────────────────────────────────────────────────────────────

// memberView is one line of the member list ("friends list"): plain facts, no statistics.
type memberView = crewstate.MemberView

// handleCrewGet returns the caller's crew with its member list, or {"crew": null} if the caller has none.
// While the crew is pending deletion it is still returned, with deleted_at set, so the creator can restore it.
func (s *Server) handleCrewGet(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	if cr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"crew": nil})
		return nil
	}
	myRole := s.st.roleOf(c.acc)
	isAdm := myRole == RoleCreator // only the creator manages (decided 21.12., the same without a server)
	out := &crewstate.CrewInfo{ID: cr.ID, Name: cr.Name, Created: cr.Created, MyRole: myRole, Members: []memberView{},
		MaxMembers: s.lim.MaxMembers, Blocked: cr.Blocked, StdOff: cr.StdOff.List(), NoStandard: cr.StdOff.All()}
	for id, m := range cr.Members {
		a := s.st.Accounts[id]
		if a == nil {
			continue
		}
		v := memberView{ID: a.ID, Name: a.Name, Role: m.Role, Joined: m.Joined, LastSeen: a.LastSeen,
			Avatar: s.avatarURL(a), Unclaimed: a.unclaimed(),
			Status: "off", Area: a.LastArea, Rank: a.ActBest, Title: titles.Shown(a.TitleChosen, a.Titles)}
		v.Characters, v.Level = crewstate.CharacterViews(a.Characters, a.LastChar, a.CharSure)
		if a.PlayingAt > 0 && s.now().Unix()-a.PlayingAt < 6*60 { // heartbeats come every few minutes
			v.Status = "live"
			if a.AFK {
				v.Status = "afk"
			}
		}
		if isAdm {
			v.AppVersion = a.AppVersion
		}
		out.Members = append(out.Members, v)
	}
	crewstate.RoleOrder(out.Members)            // the creator first, then the members by name
	out.InactiveDeleteAt = s.inactiveWarnAt(cr) // nobody played for a long time; deleted on this date unless someone plays
	writeJSON(w, http.StatusOK, map[string]any{"crew": out})
	return nil
}

// usableCrew returns the caller's crew if it can be used (not deleted, not blocked).
func (s *Server) usableCrew(c *reqCtx) (*Crew, error) {
	cr := s.st.crewOf(c.acc)
	if cr == nil {
		return nil, errNoCrew
	}
	if cr.DeletedAt != 0 {
		return nil, fail(http.StatusConflict, "crew.deleting")
	}
	if cr.Blocked {
		return nil, fail(http.StatusForbidden, "crew.blocked")
	}
	return cr, nil
}

// ── Create, join, leave ──────────────────────────────────────────────────────

func (s *Server) handleCrewCreate(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if c.acc.CrewID != "" && s.st.crewOf(c.acc) != nil {
		return fail(http.StatusConflict, "crew.already")
	}
	if !s.canCreateCrew(c.acc) {
		return fail(http.StatusForbidden, "crew.create_closed")
	}
	name, ok := cleanName(in.Name, 40)
	if !ok {
		return fail(http.StatusBadRequest, "name.invalid")
	}
	if err := s.strict(r, c, "crewcreate"); err != nil {
		return err
	}
	if len(s.st.Crews) >= s.cfg.MaxCrews {
		return fail(http.StatusServiceUnavailable, "server.full")
	}
	now := s.now()
	cr := &Crew{
		ID:         newID(),
		Name:       name,
		Members:    map[string]*Member{c.acc.ID: {Role: RoleCreator, Joined: now.Unix()}},
		JoinCode:   s.uniqueJoinCode(),
		Created:    now.Unix(),
		LastActive: now.Unix(),
	}
	s.st.Crews[cr.ID] = cr
	c.acc.CrewID, c.acc.CrewOut = cr.ID, nil
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": cr.ID})
	return nil
}

// uniqueJoinCode makes a new join code that no other crew has.
func (s *Server) uniqueJoinCode() string {
	for {
		code := newCode(16)
		if s.crewByCode(code) == nil {
			return code
		}
	}
}

// crewByCode finds the crew with this join code. Codes are compared without dashes and case.
func (s *Server) crewByCode(code string) *Crew {
	want := normCode(code)
	if len(want) < 16 {
		return nil
	}
	for _, cr := range s.st.Crews {
		if normCode(cr.JoinCode) == want {
			return cr
		}
	}
	return nil
}

// handleCrewJoin joins the crew whose code was entered. Wrong codes count per account (10 per hour); the per-IP
// ceiling is high (200 per hour) because behind Tailscale Funnel or a home router many people can share one address.
// Together with the code's length (about 79 bits) guessing is hopeless.
func (s *Server) handleCrewJoin(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if c.acc.CrewID != "" && s.st.crewOf(c.acc) != nil {
		return fail(http.StatusConflict, "crew.already")
	}
	ip := s.clientIP(r)
	if s.rl.used("joinfail|"+c.acc.ID, time.Hour) >= 10 || s.rl.used("joinfail|"+ip, time.Hour) >= 200 {
		return errTooMany
	}
	cr := s.crewByCode(in.Code)
	if cr == nil || cr.DeletedAt != 0 || cr.Blocked {
		s.rl.allow("joinfail|"+ip, 1<<30, time.Hour)
		s.rl.allow("joinfail|"+c.acc.ID, 1<<30, time.Hour)
		return fail(http.StatusNotFound, "crew.code_invalid")
	}
	if len(cr.Members) >= s.lim.MaxMembers {
		return fail(http.StatusConflict, "crew.full")
	}
	cr.Members[c.acc.ID] = &Member{Role: RoleMember, Joined: s.now().Unix()}
	c.acc.CrewID, c.acc.CrewOut = cr.ID, nil
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "crew": cr.Name})
	return nil
}

// handleCrewLeave: members can leave. The creator must hand over or delete first, unless they are the last member:
// then leaving deletes the crew.
func (s *Server) handleCrewLeave(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	if cr == nil {
		return errNoCrew
	}
	if s.st.roleOf(c.acc) == RoleCreator {
		if len(cr.Members) > 1 {
			return fail(http.StatusConflict, "crew.creator_must_transfer")
		}
		s.purgeCrew(cr, "", "")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": true})
		return nil
	}
	s.removeMember(cr, c.acc.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// removeMember takes an account out of a crew. The account stays and can join or create another crew.
func (s *Server) removeMember(cr *Crew, accID string) {
	delete(cr.Members, accID)
	// Their stream and viewer links end with it (decided 23.12.): who left sees nothing of the crew any more.
	cr.Obs = slices.DeleteFunc(cr.Obs, func(l *ObsLink) bool { return l.CreatedBy == accID })
	if a := s.st.Accounts[accID]; a != nil && a.CrewID == cr.ID {
		a.CrewID = ""
	}
}

// crewOut keeps for an account why it is out of its crew.
func (s *Server) crewOut(a *Account, cr *Crew, why string) {
	if a != nil {
		a.CrewOut = &crewstate.CrewOut{Name: cr.Name, Why: why, At: s.now().Unix()}
	}
}

// crewRev is a short text that is another one after every change of the crew an open page shows (crewstate.MeCrew).
// Worked out from the crew itself, so no way of changing it can forget to say so. The media and the lines are too many to
// be read for every look at the feed; only the creator changes them, and each of these requests counts (Crew.Edits).
func (s *Server) crewRev(cr *Crew) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %q %v %d %d", cr.Name, cr.JoinCode, cr.Blocked, cr.Created, cr.Edits)
	for _, id := range slices.Sorted(maps.Keys(cr.Members)) {
		if a := s.st.Accounts[id]; a != nil {
			fmt.Fprintf(h, " %q %q %q %q %q %v", id, cr.Members[id].Role, a.Name, a.Avatar, a.DiscordPic, a.unclaimed())
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

// ── Managing ─────────────────────────────────────────────────────────────────

func (s *Server) handleCrewRename(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, ok := cleanName(in.Name, 40)
	if !ok {
		return fail(http.StatusBadRequest, "name.invalid")
	}
	cr.Name = name
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleCrewStandard switches what the app brings along off and on for the whole crew {off} (decided 27.12.). The cards
// are decided as before; the apps leave it out when they show them.
func (s *Server) handleCrewStandard(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Part string `json:"part"` // package media; none (an older app): all of them
		Off  bool   `json:"off"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	to, err := cr.StdOff.Set(in.Part, in.Off)
	if err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	cr.StdOff, cr.NoStandard = to, to.All()
	s.settleStd(cr) // the crew may have filled their places meanwhile
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// targetMember returns the member named in a request, refusing the caller themself.
func (s *Server) targetMember(cr *Crew, c *reqCtx, id string) (*Member, error) {
	if id == c.acc.ID {
		return nil, fail(http.StatusBadRequest, "member.self")
	}
	m := cr.Members[id]
	if m == nil {
		return nil, errNotFound
	}
	return m, nil
}

// handleCrewTransfer makes another member the creator; the old one is a member like the others then. Not a player of
// version 1 whom nobody has taken over: no one could manage the crew.
func (s *Server) handleCrewTransfer(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Account string `json:"account"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	m, err := s.targetMember(cr, c, in.Account)
	if err != nil {
		return err
	}
	if a := s.st.Accounts[in.Account]; a == nil || a.unclaimed() {
		return fail(http.StatusConflict, "member.unclaimed")
	}
	m.Role = RoleCreator
	cr.Members[c.acc.ID].Role = RoleMember
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleCrewKick removes someone. Creator only, anyone but themself. The removed player knows the join code, so the crew
// gets a new one, as a crew without a server voids its invitations; with the new code they can come back.
func (s *Server) handleCrewKick(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Account string `json:"account"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	m, err := s.targetMember(cr, c, in.Account)
	if err != nil {
		return err
	}
	if m.Role == RoleCreator {
		return errForbidden
	}
	s.removeMember(cr, in.Account)
	s.crewOut(s.st.Accounts[in.Account], cr, "removed")
	cr.JoinCode = s.uniqueJoinCode()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// ── Delete ───────────────────────────────────────────────────────────────────

func (s *Server) handleCrewDelete(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	var in struct {
		Confirm string `json:"confirm"` // must repeat the crew name, against accidental clicks
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Confirm != cr.Name {
		return fail(http.StatusBadRequest, "crew.confirm_name")
	}
	s.purgeCrew(cr, "deleted", c.acc.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": true})
	return nil
}

// purgeCrew removes a crew for good: members are freed, media files deleted. With a reason (crewstate.CrewOut) the
// members other than by hear of it.
func (s *Server) purgeCrew(cr *Crew, why, by string) {
	for id := range cr.Members {
		if a := s.st.Accounts[id]; a != nil && a.CrewID == cr.ID {
			a.CrewID = ""
			if why != "" && id != by {
				s.crewOut(a, cr, why)
			}
		}
	}
	for k, m := range s.st.Media {
		if m.CrewID == cr.ID {
			delete(s.st.Media, k)
		}
	}
	for _, r := range s.st.Reports {
		if r.CrewID == cr.ID {
			r.Done = true
		}
	}
	if dir, err := dataPath(s.cfg.DataDir, "crews", cr.ID); err == nil {
		os.RemoveAll(dir)
	}
	delete(s.st.Crews, cr.ID)
}

// ── Join code ────────────────────────────────────────────────────────────────

// handleJoinCodeGet shows the crew's join code to its creator.
func (s *Server) handleJoinCodeGet(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	if cr.JoinCode == "" { // crews from before join codes existed
		cr.JoinCode = s.uniqueJoinCode()
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": cr.JoinCode})
	return nil
}

// handleJoinCodeRenew replaces the join code, e.g. after it leaked. The old one stops working at once.
func (s *Server) handleJoinCodeRenew(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	cr.JoinCode = s.uniqueJoinCode()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "code": cr.JoinCode})
	return nil
}

// avatarURL returns where a member's picture can be loaded: own upload first, else the Discord picture.
func (s *Server) avatarURL(a *Account) string {
	if a.Avatar != "" {
		return "/avatars/" + a.Avatar
	}
	if id := discordIDOf(a); id != "" && a.DiscordPic != "" {
		return "https://cdn.discordapp.com/avatars/" + id + "/" + a.DiscordPic + ".png?size=64"
	}
	return ""
}

// mediaDir is where a crew's uploads live.
func (s *Server) mediaDir(crewID string) (string, error) {
	return dataPath(s.cfg.DataDir, "crews", crewID, "media")
}
