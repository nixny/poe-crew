//go:build !windows && !(darwin && cgo)

package main

import "errors"

// Without a web view of its own (Linux, or a Mac build without cgo) the app shows its pages in the normal browser.
// The Mac app uses WKWebView (mac_darwin.go).
var errNoWebView2 = errors.New("WebView2 is only available on Windows")

func webView2Version() string { return "" }

func runWebWindow(kind, url, dataDir string) error { return errNoWebView2 }
