package main

// "Report a problem" (decided 21.12.): every crew, with a server, solo or without one, reaches the developer the
// same way: into the developer's Discord channel (package report), with a prepared GitHub issue as the other way.
// The dashboard on this PC answers it itself; no crew server keeps reports.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/report"
)

// reportWebhook is set by the release build from a GitHub secret (-ldflags "-X main.reportWebhook=…"); empty in a
// build from the source: then the report goes as a GitHub issue.
var reportWebhook = ""

// supportURL is the invitation to the developer's Discord server "nixnyApps" (public; a build may set another with
// -X main.supportURL=…), to talk with the developer.
var supportURL = "https://discord.gg/PHszYkgMQy"

// issuesRepo is where the prepared issue goes.
const issuesRepo = "https://github.com/nixny/poe-crew"

// reportClient sends the reports (a test points it elsewhere).
var reportClient = countedClient("other", 20*time.Second)

// reportsPerDay: at most this many reports a day from one app.
const reportsPerDay = 5

// dashReportInfo answers /local/report: which ways there are, and the name the app knows from its own Discord
// sign-in, as a suggestion for the contact field. The dashboard cannot tell that by itself: a solo account or one
// taken over from version 1 has a name but no Discord (found in the Mac test, 23.12.: the solo name stood there as
// "from your Discord sign-in").
func (a *app) dashReportInfo(w http.ResponseWriter) {
	a.mu.Lock()
	contact := a.set.DiscordName
	a.mu.Unlock()
	writeJSONStatus(w, http.StatusOK, map[string]any{"discord": reportWebhook != "", "support_url": supportURL,
		"issues_url": issuesRepo + "/issues", "contact": contact})
}

// appLog is the app's own log, made fit to send (report.CleanLog: no keys, invitations, addresses, home folder
// or user name). The game's log is never part of a report: it holds the chat.
func (a *app) appLog() string {
	p := filepath.Join(filepath.Dir(a.settingsPath), "app.log")
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	if len(b) < 64<<10 { // just begun anew: why the app was started again stands at the end of the one before (logToFile)
		old, _ := os.ReadFile(p + ".old")
		b = append(old, b...)
	}
	home, name := whoami()
	return report.CleanLog(string(b), home, name)
}

// gameLog is the newest part of the game's log without any chat line (report.FilterGameLog), to compare with the
// app's log: what the game wrote against what the app made of it.
func (a *app) gameLog() string {
	a.mu.Lock()
	userPath := a.set.LogPath
	a.mu.Unlock()
	p := core.FindGameLog(userPath)
	if p == "" {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	const window = 8 << 20 // the game's log grows for months: read only its end
	if st, err := f.Stat(); err == nil && st.Size() > window {
		f.Seek(st.Size()-window, io.SeekStart)
	}
	b, err := io.ReadAll(io.LimitReader(f, window))
	if err != nil {
		return ""
	}
	home, name := whoami()
	return report.FilterGameLog(string(b), home, name)
}

// whoami is the home folder and user name the logs must not show.
func whoami() (home, name string) {
	home, _ = os.UserHomeDir()
	if u, err := user.Current(); err == nil {
		name = u.Username
		if i := strings.LastIndexAny(name, `\/`); i >= 0 { // Windows: DOMAIN\name
			name = name[i+1:]
		}
	}
	return home, name
}

// dashReportLog answers /local/report/log: the app's log and the game's log (without chat) as they would go with
// a report, to look at first.
func (a *app) dashReportLog(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusOK, map[string]string{"log": a.appLog(), "game_log": a.gameLog()})
}

// dashReport sends a report from the dashboard: {"text", "contact", "with_log", "with_game_log", "log"} → {"ok",
// "sent", "issue_url"}. with_log (on unless false): the app's own log goes along; with_game_log (on unless false):
// the game's log without chat, to compare; both as /local/report/log shows them. log: text the player pasted.
// github: only prepare the public issue, also where Discord is possible (the player's choice). When it cannot go to Discord, the answer still carries the prepared issue (which
// never has a log: it is public).
func (a *app) dashReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		Log      string `json:"log"`
		Contact  string `json:"contact"`
		WithLog  *bool  `json:"with_log"`
		WithGame *bool  `json:"with_game_log"`
		GitHub   bool   `json:"github"` // the player chose the public issue instead (no log, nothing is sent)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, report.MaxLog+64<<10)).Decode(&in); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "input.invalid"})
		return
	}
	mode := "server"
	a.mu.Lock()
	switch {
	case a.p2p != nil:
		mode = "p2p"
	case a.set.Solo:
		mode = "solo"
	}
	// The contact is still the name of the player's Discord sign-in (the app's own, or the server's): the report
	// links that profile. Any other contact, or none, goes without it.
	discordID := ""
	if c := strings.TrimSpace(in.Contact); c != "" && !in.GitHub {
		switch {
		case a.set.DiscordID != "" && strings.EqualFold(c, a.set.DiscordName):
			discordID = a.set.DiscordID
		case a.me != nil && a.me.DiscordID != "" && strings.EqualFold(c, a.me.Name):
			discordID = a.me.DiscordID
		}
	}
	a.mu.Unlock()
	if in.GitHub {
		off := false
		in.Log, in.WithLog, in.WithGame = "", &off, &off
	}
	logText := strings.TrimSpace(in.Log)
	if in.WithLog == nil || *in.WithLog {
		own := a.appLog()
		if logText != "" {
			own = "--- pasted by the player ---\n" + logText + "\n\n--- app log ---\n" + own
		}
		logText = own
	}
	if len(logText) > report.MaxLog {
		logText = logText[len(logText)-report.MaxLog:]
	}
	gameText := ""
	if in.WithGame == nil || *in.WithGame {
		gameText = a.gameLog()
	}
	rep, err := report.Report{Text: in.Text, Log: logText, GameLog: gameText, Contact: in.Contact, DiscordID: discordID, Version: version,
		Mode: mode, OS: runtime.GOOS}.Clean()
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "bug.too_short"})
		return
	}
	issue := report.IssueURL(issuesRepo, rep)
	if reportWebhook == "" || in.GitHub {
		writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true, "sent": false, "issue_url": issue})
		return
	}
	now := time.Now().Unix()
	a.mu.Lock()
	recent := a.set.ReportTimes[:0]
	for _, t := range a.set.ReportTimes {
		if now-t < 86400 {
			recent = append(recent, t)
		}
	}
	a.set.ReportTimes = recent
	full := len(recent) >= reportsPerDay
	a.mu.Unlock()
	if full {
		writeJSONStatus(w, http.StatusTooManyRequests, map[string]any{"error": "bug.limit", "issue_url": issue})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := report.Send(ctx, reportClient, reportWebhook, rep); err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{"error": "bug.not_sent", "issue_url": issue})
		return
	}
	a.mu.Lock()
	a.set.ReportTimes = append(a.set.ReportTimes, now)
	a.save()
	a.mu.Unlock()
	writeJSONStatus(w, http.StatusOK, map[string]any{"ok": true, "sent": true, "issue_url": issue})
}
