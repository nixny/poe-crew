//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

// documentsDir is the player's documents folder.
func documentsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Documents")
}
