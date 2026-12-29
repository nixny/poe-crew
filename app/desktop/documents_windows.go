package main

import "golang.org/x/sys/windows"

// documentsDir is the player's documents folder, also where OneDrive or the player moved it.
func documentsDir() string {
	d, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}
	return d
}
