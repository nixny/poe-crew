//go:build !windows

package main

// allowForeground is a Windows matter (instance_windows.go): elsewhere a window the app opens comes to the front
// by itself.
func allowForeground(int) {}
