// The crew's lines (media page, decided 21.12.): standard lines switched off and on, own lines added and deleted.
// Only the creator changes them, and changes count at once. The rules are in package triggers, the answer in
// package crewstate, the same for a crew without a server.
package server

import (
	"errors"
	"net/http"

	"poecrew/crewstate"
	"poecrew/triggers"
)

func (s *Server) lineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/crew/lines", s.wrap(inCrew, s.handleLines))
	mux.HandleFunc("POST /api/v2/crew/lines/off", s.wrap(creator, s.handleLineOff))
	mux.HandleFunc("POST /api/v2/crew/lines/add", s.wrap(creator, s.handleLineAdd))
	mux.HandleFunc("POST /api/v2/crew/lines/delete", s.wrap(creator, s.handleLineDelete))
}

// handleLines lists the crew's lines; the standard ones in the language asked for (?lang=de|en).
func (s *Server) handleLines(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	writeJSON(w, http.StatusOK, crewstate.Lines(&cr.Lines, cr.RoastsUsed, r.URL.Query().Get("lang"), s.soloKey != ""))
	return nil
}

func (s *Server) handleLineOff(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID  string `json:"id"`
		Off bool   `json:"off"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.crewOf(c.acc).Lines.SetOff(in.ID, in.Off); err != nil {
		return lineErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) handleLineAdd(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Group string `json:"group"`
		Text  string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.st.crewOf(c.acc).Lines.AddOwn(in.Group, in.Text)
	if err != nil {
		return lineErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
	return nil
}

func (s *Server) handleLineDelete(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.crewOf(c.acc).Lines.DeleteOwn(in.ID); err != nil {
		return lineErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// lineErr turns the rules' errors into the dashboard's codes.
func lineErr(err error) error {
	switch {
	case errors.Is(err, triggers.ErrLineNotFound):
		return errNotFound
	case errors.Is(err, triggers.ErrLineTooMany):
		return fail(http.StatusConflict, err.Error())
	default:
		return fail(http.StatusBadRequest, err.Error())
	}
}
