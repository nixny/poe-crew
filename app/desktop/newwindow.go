package main

import (
	"net/url"
	"strings"
)

// What happens to a page that wants a window of its own (a link with target=_blank, or window.open).
const (
	newWindowDrop    = iota // no web address: not opened at all
	newWindowBrowser        // the user's default browser
	newWindowApp            // a page of this app: a window of the app
)

// newWindowTarget decides that for the address u; own is the address of the window the link is in. The app's own pages
// (the overlay examples) and the local dashboard stay with the app: another browser has no key for them. Of all other
// addresses only web pages are opened. Anything else (file:, another app's scheme) would open a file or start a program
// because of a link somebody else wrote.
func newWindowTarget(u, own string) int {
	p, err := url.Parse(u)
	if err != nil || p.Hostname() == "" || (p.Scheme != "http" && p.Scheme != "https") { // Parse makes the scheme lower case
		return newWindowDrop
	}
	for _, o := range []string{own, dashURL()} {
		if o, err := url.Parse(o); err == nil && p.Scheme == o.Scheme && strings.EqualFold(p.Host, o.Host) {
			return newWindowApp
		}
	}
	return newWindowBrowser
}
