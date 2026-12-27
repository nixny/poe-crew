package main

import (
	"net/http"

	"poecrew/app/core"
)

// handleGiphyID: POST /api/giphy/id {"link": "…"}: the id (and a name, if the link has one) of the GIF a Giphy link
// points at, read from the link alone (core.GiphyID). Giphy is not asked. Errors: "giphy.link", "giphy.short".
func (a *app) handleGiphyID(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Link string `json:"link"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	id, name, err := core.GiphyID(in.Link)
	switch err {
	case nil:
		return map[string]string{"id": id, "name": name}
	case core.ErrGiphyShort:
		return map[string]string{"error": "giphy.short"}
	}
	return map[string]string{"error": "giphy.link"}
}
