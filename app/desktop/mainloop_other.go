//go:build !(darwin && cgo)

package main

// mainLoop keeps the app running; the Windows tray and everything else run in their own goroutines. The Mac app
// runs its menu bar icon here instead (mac_darwin.go), because macOS wants all window work on the main thread.
func (a *app) mainLoop() { select {} }
