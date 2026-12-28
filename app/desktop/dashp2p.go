package main

// The dashboard on this PC for a crew without a server (P2P-PLAN.md §6): the same pages as with a server,
// answered from the app's own copy of the crew. The numbers come from package crewstate, the same rules a server
// uses (p2p/replay.go), so the dashboard shows either without knowing which it talks to.
//
// Changes a crew without a server knows go to the same actions as the app window (p2p.go); OBS links for OBS on
// this PC are kept here (dashobs.go). What only a server has (join code, viewer links, admins, reports to the
// operator, deleting the crew, leaving with the tailnet clean-up) answers local.p2p, and the dashboard hides it
// (info "p2p").

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"poecrew/crewstate"
	"poecrew/media"
	"poecrew/p2p"
	"poecrew/server"
	"poecrew/titles"
)

// p2pNow is the running crew without a server, or nil.
func (a *app) p2pNow() *p2pRun {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.p2p
}

// dashP2PPic and dashP2PFile are the addresses of the crew's pictures and files on this PC (dashMedia).
func dashP2PPic(sum string) string       { return "/media/p2p/" + sum }
func dashP2PFile(sum, ext string) string { return "/media/p2p/" + sum + "." + ext }

// dashP2P answers the dashboard's /api/ calls from the crew without a server.
func (a *app) dashP2P(w http.ResponseWriter, r *http.Request, run *p2pRun) {
	st, self := run.node.Store, run.node.ID.ID()
	p := r.URL.Path
	if r.Method == http.MethodGet {
		switch p {
		case "/api/v2/info":
			writeJSONStatus(w, http.StatusOK, dashP2PInfo())
		case "/api/v2/langs":
			server.Langs(w, r)
		case "/api/v2/titles":
			server.Titles(w, r)
		case "/api/v2/me":
			// No language here: the dashboard speaks the app's (/local/lang in dash.go).
			me := st.APIMe(self, dashP2PPic)
			a.mu.Lock()
			me.OwnAvatar = a.set.P2PPic != ""
			if a.set.P2PNameAt != 0 { // a new name once a week, as on a server
				me.NameChangeFrom = a.set.P2PNameAt + int64(server.DefaultLimits.NameChangeEvery/time.Second)
			}
			a.mu.Unlock()
			writeJSONStatus(w, http.StatusOK, me)
		case "/api/v2/crew/code":
			a.dashP2PJoinCode(w, run, false)
		case "/api/v2/crew":
			writeJSONStatus(w, http.StatusOK, map[string]any{"crew": st.APICrew(self, time.Now().Unix(), dashP2PPic)})
		case "/api/v2/crew/stats":
			writeJSONStatus(w, http.StatusOK, st.APIStats(server.StatsQuery(r, time.Now().Unix())))
		case "/api/v2/crew/maps":
			writeJSONStatus(w, http.StatusOK, st.APIMaps(server.MapQuery(r)))
		case "/api/v2/crew/feed":
			feed := st.APIFeed(self)
			if only := r.URL.Query().Get("account"); only != "" { // one player's entries, as on a server
				feed = slices.DeleteFunc(feed, func(f crewstate.FeedEntry) bool { return f.Account != only })
			}
			doc, _ := st.Doc()
			writeJSONStatus(w, http.StatusOK, map[string]any{"feed": feed, "std_off": doc.StdOff.List(), "no_standard": doc.NoStandard})
		case "/api/v2/crew/media":
			writeJSONStatus(w, http.StatusOK, st.APIMedia(dashP2PFile))
		case "/api/v2/crew/obs":
			a.dashP2PObsLinks(w, r, run, "", "", false)
		case "/api/v2/crew/lines":
			writeJSONStatus(w, http.StatusOK, st.APILines(r.URL.Query().Get("lang")))
		default:
			dashP2PRefuse(w)
		}
		return
	}
	if r.Method != http.MethodPost {
		dashP2PRefuse(w)
		return
	}
	switch p { // the picture is the body (dashp2pmore.go)
	case "/api/v2/me/avatar":
		a.dashP2PAvatar(w, r, run, false)
		return
	case "/api/v2/me/avatar/delete":
		a.dashP2PAvatar(w, r, run, true)
		return
	}
	if p == "/api/v2/crew/media" { // upload: the file is the body, slot and name in the address
		q := r.URL.Query()
		if code := p2pMediaPut(run, q.Get("slot"), q.Get("name"), q.Get("replaces"), r.Body); code != "" {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": dashP2PCode(code)})
			return
		}
		writeJSONStatus(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	var in struct {
		Name       *string       `json:"name"`
		Title      *string       `json:"title"` // the title shown at the name, "" = the rarest (as on a server)
		Lang       *string       `json:"lang"`
		Account    string        `json:"account"`
		ID         string        `json:"id"`
		Kind       string        `json:"kind"`
		Confirm    string        `json:"confirm"`
		Off        bool          `json:"off"`
		Part       string        `json:"part"` // of what the app brings along (package media)
		Group      string        `json:"group"`
		Text       string        `json:"text"`
		OnlyMe     bool          `json:"only_me"` // an OBS link that shows only this player
		Slot       string        `json:"slot"`
		Items      []media.Giphy `json:"items"`
		IDs        []string      `json:"ids"` // standard files (package media)
		Out        bool          `json:"out"`
		Characters []charRow     `json:"characters"` // only the fields a row has change (server: handleCharacters)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "input.invalid"})
		return
	}
	prof, _ := st.Profile(self)
	var err error
	switch p {
	case "/api/v2/me": // name and shown title; the language is the app's (/local/lang)
		if in.Title != nil {
			if code := titles.Choosable(*in.Title, st.APIMe(self, nil).Titles); code != "" {
				writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": code})
				return
			}
			prof.Title = *in.Title
			if _, err = run.node.SetProfile(prof); err != nil {
				break
			}
		}
		if in.Name == nil {
			break
		}
		_, err = a.p2pAction("profile", p2pIn{Name: *in.Name, Characters: prof.Characters})
	case "/api/v2/me/characters": // adds and updates, never removes (as on a server)
		rows := in.Characters
		if rows == nil {
			rows = []charRow{}
		}
		_, err = a.p2pAction("profile", p2pIn{Name: prof.Name, Rows: rows})
	case "/api/v2/me/characters/remove": // the character's id is its name here
		id := in.ID
		if id == "" && in.Name != nil {
			id = *in.Name
		}
		_, err = a.p2pAction("char_remove", p2pIn{ID: id})
	case "/api/v2/crew/rename":
		name, ok := "", false
		if in.Name != nil {
			name, ok = cleanP2PName(*in.Name, 40)
		}
		if !ok {
			err = errBadCrewName
			break
		}
		_, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Name = name; return nil })
	case "/api/v2/crew/standard": // what the app brings along, off or on for everyone (as on a server)
		_, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) error { return d.SetStdOff(in.Part, in.Off) })
	case "/api/v2/crew/kick":
		_, err = a.p2pAction("remove", p2pIn{ID: in.Account})
	case "/api/v2/crew/transfer":
		_, err = a.p2pAction("handover", p2pIn{ID: in.Account})
	case "/api/v2/crew/media/giphy": // GIFs by their id on Giphy (as on a server)
		n := 0
		if _, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) (err error) {
			d.Giphy, n, err = media.AddGiphy(d.Giphy, in.Slot, in.Items, "", time.Now().Unix(), d.GifRoom(in.Slot))
			return err
		}); err == nil {
			writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true, "added": n})
			return
		}
	case "/api/v2/crew/media/standard": // the app's own files out of the lists and back (as on a server)
		_, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) (err error) {
			d.Std, err = media.ChangeStd(d.Std, in.IDs, in.Out, in.Slot, d.OwnIn())
			return err
		})
	case "/api/v2/crew/media/update": // a file goes to another list; its name stays
		_, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) error { return p2pMediaMove(d, in.ID, in.Slot) })
	case "/api/v2/crew/media/delete":
		if doc, _ := st.Doc(); media.FindGiphy(doc.Giphy, in.ID) != nil {
			_, err = run.node.UpdateCrew(func(d *p2p.CrewDoc) error { d.Giphy = media.DropGiphy(d.Giphy, in.ID); return nil })
			break
		}
		_, err = a.p2pAction("media_remove", p2pIn{Slot: in.ID})
	case "/api/v2/crew/obs", "/api/v2/crew/obs/revoke": // OBS on this PC (dashobs.go)
		a.dashP2PObsLinks(w, r, run, in.Kind, in.ID, in.OnlyMe)
		return
	case "/api/v2/crew/lines/off", "/api/v2/crew/lines/add", "/api/v2/crew/lines/delete": // dashlines.go
		a.dashP2PLines(w, run, strings.TrimPrefix(p, "/api/v2/crew/lines/"), in.ID, in.Group, in.Text, in.Off)
		return
	case "/api/v2/crew/code/renew": // dashp2pmore.go
		a.dashP2PJoinCode(w, run, true)
		return
	case "/api/v2/crew/leave":
		a.dashP2PLeave(w)
		return
	case "/api/v2/crew/delete": // the creator, repeating the crew's name (as with a server): final for everyone
		doc, _ := st.Doc()
		if doc.Creator != self {
			writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "auth.forbidden"})
			return
		}
		if _, err := a.p2pAction("end", p2pIn{Name: in.Confirm}); err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": dashP2PCode(p2pErrCode(err))})
			return
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true, "deleted": true})
		return
	case "/api/v2/crew/media/test":
		a.dashP2PTest(w, run, in.ID)
		return
	default:
		dashP2PRefuse(w)
		return
	}
	if err != nil {
		code := dashP2PCode(p2pErrCode(err))
		for _, e := range []error{media.ErrSlot, media.ErrInput, media.ErrNone} { // the lists' own answers, as on a server
			if errors.Is(err, e) {
				code = e.Error()
			}
		}
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": code})
		return
	}
	writeJSONStatus(w, http.StatusOK, map[string]bool{"ok": true})
}

// p2pMediaMove puts a file or a GIF from Giphy into another list, as a server does (server/media.go).
func p2pMediaMove(d *p2p.CrewDoc, id, slot string) (err error) {
	if media.FindGiphy(d.Giphy, id) != nil {
		d.Giphy, err = media.MoveGiphy(d.Giphy, id, slot, d.GifRoom(slot))
		return err
	}
	it, ok := d.Media[id]
	to := slot + "#"
	if ok {
		to += it.Sum[:12]
	}
	_, there := d.Media[to]
	switch l, _ := media.ListOf(slot); {
	case !ok:
		return media.ErrNone
	case !media.ValidSlot(it.Kind, slot):
		return media.ErrSlot
	case p2p.ListOfKey(id) == slot:
		return nil
	case there && slot != media.NoPlace:
		return errors.New("p2p: media.duplicate")
	case d.GifRoom(slot) == 0:
		return media.ErrListFull
	case l.Mode == media.One:
		maps.DeleteFunc(d.Media, func(key string, _ p2p.MediaItem) bool { return p2p.ListOfKey(key) == slot })
	}
	delete(d.Media, id)
	d.Media[to] = it
	return nil
}

// dashP2PRefuse: what only a crew with a server has.
func dashP2PRefuse(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "local.p2p"})
}

// dashP2PCode turns the app's error codes into the dashboard's (err.… in server/web/lang).
func dashP2PCode(code string) string {
	switch code {
	case "p2p.name", "p2p.crew_name":
		return "name.invalid"
	case "p2p.too_many_characters":
		return "characters.too_many"
	case "p2p.build_link":
		return "character.build_url"
	case "p2p.not_creator":
		return "auth.forbidden"
	case "p2p.unknown_player":
		return "not_found"
	case "p2p.failed", "p2p.not_running":
		return "local.p2p_failed"
	}
	// Why a new invitation code could not be made goes through as it is: only the app's own page asks for codes, and
	// its texts say what to do. "It did not work, try again in the Crew app" said nothing there (found by the Mac
	// session, 24.12.: Tailscale was not reachable).
	switch code {
	case "p2p.invite_tailnet", "p2p.setup_offline", "p2p.tailnet_admin_refused", "p2p.meet_gone":
		return code
	case "p2p.meet_failed": // asked just now, nothing tries again by itself (the page's joinErr says the same)
		return "p2p.meet_failed_now"
	}
	if strings.HasPrefix(code, "p2p.") {
		return "local.p2p_failed"
	}
	return code
}

// dashP2PInfo is /api/v2/info for a crew without a server: no Discord login through the dashboard, no server to
// report to, the same limits for files.
func dashP2PInfo() map[string]any {
	lim := server.DefaultLimits
	return map[string]any{
		"name": "Crew", "version": version, "api": 2, "local": true, "p2p": true,
		"discord": false, "solo": false, "open_crews": false,
		"source_url": "https://github.com/nixny/poe-crew", "issues_url": "https://github.com/nixny/poe-crew/issues",
		"notice": "Not affiliated with or endorsed by Grinding Gear Games.",
		"limits": map[string]any{
			"members":       p2p.MaxMembers,
			"media_quota":   media.Default.QuotaBytes,
			"sound_bytes":   lim.SoundMaxBytes,
			"sound_seconds": lim.SoundMaxSeconds,
			"song_bytes":    lim.SongMaxBytes,
			"song_seconds":  lim.SongMaxSeconds,
			"gif_bytes":     lim.GifMaxBytes,
			"avatar_bytes":  lim.AvatarMaxBytes,
		},
	}
}
