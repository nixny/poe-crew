package main

// "Report a problem" (decided 21.12.): every crew, with a server, solo or without one, reaches the developer the
// same way: into the developer's Discord channel (package report), with a prepared GitHub issue as the other way.
// The dashboard on this PC answers it itself; no crew server keeps reports.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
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

// dashReportInfo answers /local/report: which ways there are.
func (a *app) dashReportInfo(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusOK, map[string]any{"discord": reportWebhook != "", "support_url": supportURL, "issues_url": issuesRepo + "/issues"})
}

// reportNames is everybody the app knows by name: the player and their characters, the crew and its members, and where
// the crew's server is. The logs of a report carry numbers instead (report.Names).
func (a *app) reportNames() *report.Names {
	var own []string
	if u, err := user.Current(); err == nil {
		own = append(own, u.Name, filepath.Base(u.HomeDir)) // the account of the computer: often the full name
	}
	a.mu.Lock()
	run := a.p2p
	own = append(own, a.set.DiscordName, a.set.P2PName, a.set.SoloName)
	var others []string
	if c := a.set.LastChar; c != nil {
		own = append(own, c.Name)
	}
	if u, err := url.Parse(a.set.Server); err == nil && !a.set.Solo {
		others = append(others, u.Hostname())
	}
	if me := a.me; me != nil {
		own = append(own, me.Name)
		for _, c := range me.Characters {
			own = append(own, c.Name)
		}
		for _, c := range me.Suggested {
			own = append(own, c.Name)
		}
		if me.Crew != nil {
			others = append(others, me.Crew.Name)
		}
	}
	a.mu.Unlock()
	if run != nil {
		others = append(others, p2pNames(run)...)
	}
	return report.NewNames(own, others)
}

// p2pNames are the members of a crew without a server, their characters and the crew's name.
func p2pNames(run *p2pRun) (names []string) {
	if run.node == nil {
		return nil
	}
	doc, _ := run.node.Store.Doc()
	names = append(names, doc.Name)
	for _, p := range run.node.Store.Players() {
		names = append(names, p.Name)
		for c := range p.Characters {
			names = append(names, c)
		}
	}
	return names
}

// appLog is the app's own log, made fit to send (Names.Clean: no keys, invitations, addresses, home folder
// or user name). The game's log is never part of a report: it holds the chat.
func (a *app) appLog(names *report.Names) string {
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
	return names.Clean(string(b), home, name)
}

// gameLog is the newest part of the game's log without any chat (report.FilterGameLog), to compare with the
// app's log: what the game wrote against what the app made of it.
func (a *app) gameLog(names *report.Names) string {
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
	return report.FilterGameLog(string(b), home, name, names)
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

// reportLogs reads both logs with the same numbers for the same names. The game's log goes first: it names players the
// app does not know, and they are to be missing in the app's log too.
func (a *app) reportLogs(names *report.Names, withApp, withGame bool) (appText, gameText string) {
	gameText = a.gameLog(names)
	if withApp {
		appText = a.appLog(names)
	}
	if !withGame {
		gameText = ""
	}
	return appText, gameText
}

// dashReportLog answers /local/report/log: the app's log and the game's log (without chat) as they would go with
// a report, to look at first.
func (a *app) dashReportLog(w http.ResponseWriter) {
	appText, gameText := a.reportLogs(a.reportNames(), true, true)
	writeJSONStatus(w, http.StatusOK, map[string]string{"log": appText, "game_log": gameText})
}

// dashReport sends a report from the dashboard: {"text", "with_log", "with_game_log"} → {"ok",
// "sent", "issue_url"}. with_log (on unless false): the app's own log goes along; with_game_log (on unless false):
// the game's log without chat, to compare; both as /local/report/log shows them. Nothing else can go along: a log pasted by the player would not pass the
// chat's filter. Known names, addresses and keys are replaced in all of it, the text included.
// github: only prepare the public issue, also where Discord is possible (the player's choice). When it cannot go to Discord, the answer still carries the prepared issue (which
// never has a log: it is public).
func (a *app) dashReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		WithLog  *bool  `json:"with_log"`
		WithGame *bool  `json:"with_game_log"`
		GitHub   bool   `json:"github"` // the player chose the public issue instead (no log, nothing is sent)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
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
	a.mu.Unlock()
	if in.GitHub {
		off := false
		in.WithLog, in.WithGame = &off, &off
	}
	names := a.reportNames()
	home, user := whoami()
	// Also when neither goes along: the game's log names players the text may name too, and a GitHub issue is public.
	logText, gameText := a.reportLogs(names, in.WithLog == nil || *in.WithLog, in.WithGame == nil || *in.WithGame)
	text := in.Text
	if n := len([]rune(text)); n <= report.MaxText { // the player's words too: names the app knows, addresses, keys
		text = names.Clean(text, home, user)
		if r := []rune(text); len(r) > report.MaxText {
			text = string(r[:report.MaxText])
		}
	}
	if len(logText) > report.MaxLog {
		logText = logText[len(logText)-report.MaxLog:]
	}
	rep, err := report.Report{Text: text, Log: logText, GameLog: gameText, Version: version,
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
