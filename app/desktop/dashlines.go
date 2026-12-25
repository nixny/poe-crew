package main

// The crew's lines for a crew without a server (dashboard › media): the same addresses and answers as a server
// (server/lines.go). The choice lives in the crew document, so only the creator changes it, and it reaches every
// app with the next exchange.

import (
	"errors"
	"net/http"

	"poecrew/p2p"
	"poecrew/triggers"
)

// dashP2PLines changes the crew's lines: off {id, off}, add {group, text}, delete {id}.
func (a *app) dashP2PLines(w http.ResponseWriter, run *p2pRun, what, id, group, text string, off bool) {
	var newID string
	_, err := run.node.UpdateCrew(func(d *p2p.CrewDoc) error {
		ls := triggers.LineSet{}
		if d.Lines != nil {
			ls = *d.Lines
			ls.Off = append([]string(nil), ls.Off...)
			ls.Own = append([]triggers.OwnLine(nil), ls.Own...)
		}
		var err error
		switch what {
		case "off":
			err = ls.SetOff(id, off)
		case "add":
			newID, err = ls.AddOwn(group, text)
		case "delete":
			err = ls.DeleteOwn(id)
		}
		if err != nil {
			return err
		}
		d.Lines = &ls
		return nil
	})
	switch {
	case err == nil:
		out := map[string]any{"ok": true}
		if newID != "" {
			out["id"] = newID
		}
		writeJSONStatus(w, http.StatusOK, out)
	case errors.Is(err, triggers.ErrLineNotFound):
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case errors.Is(err, triggers.ErrLineGroup), errors.Is(err, triggers.ErrLineText), errors.Is(err, triggers.ErrLineTooMany):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": dashP2PCode(p2pErrCode(err))})
	}
}
