//go:build !windows && !darwin

package core

// GameRunning is implemented for Windows and the Mac only.
func GameRunning() (running, ok bool) { return false, false }
