package main

// A build of its own that runs next to the installed Crew, to try something out while the real one goes on:
// -ldflags "-X 'main.sideName=Crew Werkzeuge'". It has settings, windows and entries in Windows of its own, so neither
// takes the other for itself. Its version ends in -dev: it does not install itself (install.go). Empty in every release.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"poecrew/app/core"
)

var sideName = ""

// appName is the app's name in Windows' registry and of its settings folder.
func appName() string {
	if sideName != "" {
		return sideName
	}
	return "PoE Crew"
}

// windowClass names the app's windows for Windows ("tray", "app", "overlay", …).
func windowClass(kind string) string {
	if sideName != "" {
		return "PoECrewSide_" + kind
	}
	return "PoECrew_" + kind
}

// usualSettings is where the settings live without -settings. A build at the side gets its own the first time: the
// assistant done, no crew, silent, in the other corner and with keys that leave the installed app's alone.
func usualSettings() (string, error) {
	p, err := core.SettingsPath()
	if err != nil || sideName == "" {
		return p, err
	}
	p = filepath.Join(filepath.Dir(filepath.Dir(p)), sideName, "settings.json")
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	b, err := json.MarshalIndent(core.Settings{Lang: "de", Overlay: true, OverlayMuted: true, OverlayAnyTime: true, OverlayCorner: "tl", UpdateMode: "notify",
		Onboarded: true, WelcomeSeen: true, Hotkeys: map[string]string{"show": "Ctrl+Shift+F8", "sound": "Ctrl+Shift+F9", "menu": "Ctrl+Shift+F10"}}, "", " ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o700)
	}
	if err == nil {
		err = os.WriteFile(p, b, 0o600)
	}
	if err != nil {
		log.Printf("settings: %v", err)
	}
	return p, nil
}
