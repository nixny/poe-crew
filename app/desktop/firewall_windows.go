package main

// "Open firewall" in the note "the others cannot reach you" (design §99): Windows' list of the apps its firewall
// lets through. A fixed target with nothing from the page in it; the app itself changes nothing at the firewall.

import (
	"os"
	"os/exec"
	"path/filepath"
)

func openFirewall() error {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return exec.Command(filepath.Join(root, "System32", "control.exe"), "/name", "Microsoft.WindowsFirewall", "/page", "pageConfigureApps").Start()
}
