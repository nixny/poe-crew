//go:build !windows

package main

import "errors"

// openFirewall: only Windows has a place the app can open (firewall_windows.go); elsewhere the note's text names
// the way and the page shows no button.
func openFirewall() error { return errors.ErrUnsupported }
