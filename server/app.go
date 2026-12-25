// Endpoints for the desktop app (version 2). The app is not built yet; these are the first pieces it needs.
//
// The heartbeat tells the server whether the game is running. Only this counts as "the crew plays" for the
// automatic cleanup (decision 18.12.): a crew nobody has played in for 90 days is deleted, looking at the
// dashboard does not keep it alive.
package server

import (
	"net/http"
)

func (s *Server) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v2/app/heartbeat", s.wrap(auth, s.handleHeartbeat))
}

// handleHeartbeat is sent by the app every few minutes while it runs. {"playing": true} while the game runs.
func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Playing bool `json:"playing"`
		AFK     bool `json:"afk"` // the game runs, but no mouse or keyboard for 5 minutes (as in 1.x)
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	c.acc.AFK = in.Playing && in.AFK
	if in.Playing {
		c.acc.PlayingAt = s.now().Unix()
		if cr := s.st.crewOf(c.acc); cr != nil && cr.DeletedAt == 0 {
			cr.LastPlayed = s.now().Unix()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
