package main

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartAvailable() bool { return true }

// setAutostart adds or removes the app in the user's own autostart list (no admin rights, no service). It starts
// with -tray: in the notification area, without opening the window.
func setAutostart(on bool, settingsPath string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("PoE Crew"); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("PoE Crew", autostartCommand(exe, settingsPath))
}

func autostartCommand(exe, settingsPath string) string {
	return `"` + exe + `" -tray -settings "` + settingsPath + `"`
}
