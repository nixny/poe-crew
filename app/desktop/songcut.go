package main

// Cutting a song before it is uploaded (nixny, 27.12.): the page hands the chosen file to the app, the app says what
// it is and whether the first crew's times are known for it (core.KnownSong), and cuts the piece the player confirmed
// (core.CutMP3). The file never leaves the computer here; what is uploaded afterwards is the piece, the usual way.

import (
	"io"
	"net/http"
	"strconv"

	"poecrew/app/core"
)

// songFileMax is the largest file taken for cutting: an hour of sound at a high bit rate.
const songFileMax = 150 << 20

func songBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, songFileMax))
	return b, err == nil
}

// handleSongProbe: POST /api/media/probe?name=<file name>, the file as the body. It answers with the file's length
// and, for a download the first crew used, the times it took from it.
func (a *app) handleSongProbe(w http.ResponseWriter, r *http.Request) any {
	b, ok := songBody(w, r)
	if !ok {
		return map[string]any{"error": "file.too_big"}
	}
	secs := core.MP3Seconds(b)
	out := map[string]any{"mp3": secs > 0, "seconds": secs}
	if secs <= 0 {
		return out
	}
	title, artist := core.MP3Tags(b)
	if c := core.KnownSong(r.URL.Query().Get("name"), title, artist); c != nil {
		out["known"] = c
	}
	return out
}

// handleSongCut: POST /api/media/cut?from=&to=&fade=1, the file as the body. It answers with the piece as an MP3;
// fade=1 lets it come in over 0.3 s and go out over 1.5 s, as the first crew's songs do.
func (a *app) handleSongCut(w http.ResponseWriter, r *http.Request) {
	fail := func(code string, status int) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		io.WriteString(w, `{"error":"`+code+`"}`)
	}
	b, ok := songBody(w, r)
	if !ok {
		fail("file.too_big", http.StatusRequestEntityTooLarge)
		return
	}
	q := r.URL.Query()
	from, err1 := strconv.ParseFloat(q.Get("from"), 64)
	to, err2 := strconv.ParseFloat(q.Get("to"), 64)
	if err1 != nil || err2 != nil || from < 0 || to <= from {
		fail("media.cut_times", http.StatusBadRequest)
		return
	}
	var in, outSecs float64
	if q.Get("fade") == "1" {
		in, outSecs = 0.3, 1.5
		if to-from < 4 { // a short piece is not mostly fade
			in, outSecs = 0, 0
		}
	}
	piece, secs, err := core.CutMP3(b, from, to, in, outSecs)
	switch err {
	case nil:
	case core.ErrCutEmpty:
		fail("media.cut_times", http.StatusBadRequest)
		return
	default:
		fail("file.type", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("X-Seconds", strconv.FormatFloat(secs, 'f', 3, 64))
	w.Write(piece)
}
