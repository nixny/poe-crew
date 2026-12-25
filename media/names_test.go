package media

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"1":                     "1",
		"  Rick \t Roll\n":      "Rick Roll",
		"a<b>c\x00\x7f":         "abc",
		"\xff\xfe":              "",
		" ":                     "",
		"":                      "",
		strings.Repeat("a", 60): strings.Repeat("a", 60),
		strings.Repeat("a", 61): strings.Repeat("a", 60),
		strings.Repeat("ä", 80): strings.Repeat("ä", 60),
		strings.Repeat("死", 60): strings.Repeat("死", 40),
	} {
		got := CleanName(in)
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
		if len(got) > MaxNameBytes || !utf8.ValidString(got) {
			t.Errorf("%q: %d bytes", got, len(got))
		}
	}
}
