//go:build !windows && !darwin

package core

// gameDirs knows Windows and the Mac only; on other systems the user sets the log path in the settings.
func gameDirs() []string { return nil }
