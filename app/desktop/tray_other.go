//go:build !windows && !(darwin && cgo)

package main

// No tray icon here (Linux, or a Mac build without cgo); Windows: tray_windows.go, Mac: macapp_darwin.go.

func trayRunning() bool               { return false }
func (a *app) runTray()               {}
func trayRemove()                     {}
func trayBalloon(_, _ string)         {}
func showRunningApp() bool            { return false }
func setAutostart(bool, string) error { return nil }
func autostartAvailable() bool        { return false }
