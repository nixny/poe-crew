//go:build !windows && !(darwin && cgo)

package main

// singleInstance: no guard against a second start here (Linux, or a Mac build without cgo).
func singleInstance(string) bool { return true }

func focusAppWindow() {}

func focusWindow(string) {}
