package media

import (
	"strings"
	"unicode/utf8"
)

// A file's name: at most this many characters, and at most this many bytes, which is what a crew without a server
// allows in its document (package p2p). A name in Japanese has three bytes for each character.
const (
	MaxName      = 60
	MaxNameBytes = 120
)

// CleanName makes a name for a file out of what the player gave it: in one line, without control characters and angle
// brackets, and cut off where it gets too long. A name is never a reason to refuse a file ("1.mp3" is as good as any).
// It is "" only if nothing is left.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20, r == 0x7f, r == '<', r == '>', r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	n, end := 0, 0
	s = strings.Join(strings.Fields(s), " ")
	for i, r := range s {
		if n++; n > MaxName || i+utf8.RuneLen(r) > MaxNameBytes {
			break
		}
		end = i + utf8.RuneLen(r)
	}
	return strings.TrimSpace(s[:end])
}
