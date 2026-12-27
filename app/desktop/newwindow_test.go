package main

import "testing"

func TestNewWindowTarget(t *testing.T) {
	const own = "http://127.0.0.1:50123/#key"
	for _, c := range []struct {
		name, u string
		want    int
	}{
		{"https", "https://giphy.com/", newWindowBrowser},
		{"http", "http://example.org/a?b=c#d", newWindowBrowser},
		{"scheme in capitals", "HTTPS://giphy.com/", newWindowBrowser},
		{"own page", "http://127.0.0.1:50123/overlay-demo.html?lang=de", newWindowApp},
		{"local dashboard", dashURL() + "/", newWindowApp},
		{"another program on this computer", "http://127.0.0.1:50124/", newWindowBrowser},
		{"own address as the user name", "http://127.0.0.1:50123@example.org/", newWindowBrowser},
		{"own address as the start of a name", "http://127.0.0.1.example.org:50123/", newWindowBrowser},
		{"file", "file:///C:/Windows/System32/calc.exe", newWindowDrop},
		{"file on a share", "file://server/share/a.exe", newWindowDrop},
		{"javascript", "javascript:alert(1)", newWindowDrop},
		{"another app", "steam://run/2694490", newWindowDrop},
		{"empty page", "about:blank", newWindowDrop},
		{"no host", "https:///a", newWindowDrop},
		{"not an address", "https://a b\x00", newWindowDrop},
		{"empty", "", newWindowDrop},
	} {
		if got := newWindowTarget(c.u, own); got != c.want {
			t.Errorf("%s: %q gives %d, want %d", c.name, c.u, got, c.want)
		}
	}
	if got := newWindowTarget("https://giphy.com/", ""); got != newWindowBrowser {
		t.Errorf("without an own address: %d", got)
	}
}
