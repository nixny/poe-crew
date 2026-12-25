// Statistics for the comparison page (FUNKTIONSLISTE 11): 2 to 4 characters of the crew side by side, each
// player's place in the campaign and endgame numbers, the map crowns and the crew's best times. The numbers come
// from the game log and are kept by package crewstate, which a crew without a server uses the same way.
package server

import (
	"net/http"
	"strconv"

	"poecrew/crewstate"
)

// gamePart sorts the game's area id into a part of the game (package crewstate).
func gamePart(areaID string) string { return crewstate.GamePart(areaID) }

// handleStats returns the crew's visible characters with their statistics.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	writeJSON(w, http.StatusOK, s.game(s.st.crewOf(c.acc), c.acc).StatsFor(StatsQuery(r, s.now().Unix())))
	return nil
}

// handleMaps returns a part of the crew's log of map runs.
func (s *Server) handleMaps(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	writeJSON(w, http.StatusOK, s.game(s.st.crewOf(c.acc), c.acc).MapLog(MapQuery(r)))
	return nil
}

// MapQuery reads ?account=<id>, ?before=<unix> and ?n=<how many> (50) of a request for the log of map runs (also the
// app's own dashboard).
func MapQuery(r *http.Request) crewstate.MapQuery {
	q := crewstate.MapQuery{Account: r.URL.Query().Get("account"), N: 50}
	if v, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil && v > 0 {
		q.Before = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 {
		q.N = v
	}
	return q
}

// StatsQuery reads ?since=<unix> and ?tz=<minutes east of UTC> of a stats request (also the app's own dashboard).
func StatsQuery(r *http.Request, now int64) crewstate.StatsQuery {
	q := crewstate.StatsQuery{Now: now}
	if v, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64); err == nil && v > 0 && v < now {
		q.Since = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("tz")); err == nil && v >= -14*60 && v <= 14*60 {
		q.TZ = v
	}
	return q
}
