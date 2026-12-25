//go:build !windows

package main

import "errors"

func installWebView2() error { return errors.New("WebView2 exists only on Windows") }
