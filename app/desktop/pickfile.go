package main

// Choosing the game log with the system's file dialog (wish from the Mac test, 21.12.): a page cannot learn a
// file's path, so the app opens the dialog itself. pickFile is set by the system's part (pickfile_windows.go, the
// Mac version); without one the page keeps the text field.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"poecrew/app/core"
)

var errNoPicker = errors.New("no file dialog on this system")

// pickFile opens the system's dialog for one file and returns its path, "" when the player cancelled.
var pickFile = func(title, startDir string) (string, error) { return "", errNoPicker }

// handlePickLog lets the player point at Client.txt; the chosen file becomes the game log at once.
func (a *app) handlePickLog(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	userPath, lang := a.set.LogPath, a.set.Lang
	a.mu.Unlock()
	start := ""
	if p := core.FindGameLog(userPath); p != "" {
		start = filepath.Dir(p)
	}
	title := "Choose the game log (Client.txt)"
	if strings.HasPrefix(lang, "de") {
		title = "Spiel-Log wählen (Client.txt)"
	}
	path, err := pickFile(title, start)
	if errors.Is(err, errNoPicker) {
		return map[string]string{"error": "settings.no_picker"}
	}
	if err != nil {
		return map[string]string{"error": "settings.no_picker"}
	}
	if path == "" {
		return map[string]bool{"cancelled": true}
	}
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return map[string]string{"error": "settings.log_missing"}
	}
	a.mu.Lock()
	a.set.LogPath = path
	a.save()
	a.mu.Unlock()
	a.nudge()
	return map[string]string{"path": path}
}
