//go:build !windows && !(darwin && cgo)

package main

// clipboardText: no clipboard here (Linux, or a Mac build without cgo).
func clipboardText(int) string { return "" }

func clipboardCount() int64 { return 0 }
