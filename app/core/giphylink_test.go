package core

import "testing"

func TestGiphyID(t *testing.T) {
	ok := []struct{ in, id, name string }{
		{"https://giphy.com/gifs/star-trek-facepalm-picard-o14YPU6vooy0o", "o14YPU6vooy0o", "star trek facepalm picard"},
		{"https://giphy.com/gifs/o14YPU6vooy0o", "o14YPU6vooy0o", ""},
		{"giphy.com/gifs/theoffice-no-1T96TRBBGYThC", "1T96TRBBGYThC", "theoffice no"},
		{"https://giphy.com/gifs/theoffice/michael-scott-no-1T96TRBBGYThC", "1T96TRBBGYThC", "michael scott no"},
		{"https://giphy.com/stickers/party-9yJFbNYA0NiE6Agh14", "9yJFbNYA0NiE6Agh14", "party"},
		{"https://giphy.com/embed/b2VxjMhx8nnjy", "b2VxjMhx8nnjy", ""},
		{"https://media.giphy.com/media/o14YPU6vooy0o/giphy.gif", "o14YPU6vooy0o", ""},
		{"https://media3.giphy.com/media/v1.Y2lkPTc5MGI3NjExaGx4/o14YPU6vooy0o/giphy.webp?cid=790b7611&ep=v1&rid=giphy.webp", "o14YPU6vooy0o", ""},
		{"https://media0.giphy.com/media/o14YPU6vooy0o/200w.gif", "o14YPU6vooy0o", ""},
		{"https://i.giphy.com/o14YPU6vooy0o.webp", "o14YPU6vooy0o", ""},
		{"https://i.giphy.com/media/o14YPU6vooy0o/giphy.webp", "o14YPU6vooy0o", ""},
		{"  https://giphy.com/gifs/o14YPU6vooy0o?utm_source=copy#x  ", "o14YPU6vooy0o", ""},
		{"o14YPU6vooy0o", "o14YPU6vooy0o", ""},
	}
	for _, c := range ok {
		id, name, err := GiphyID(c.in)
		if err != nil || id != c.id || name != c.name {
			t.Errorf("%q: %q %q %v, want %q %q", c.in, id, name, err, c.id, c.name)
		}
	}
	bad := map[string]error{
		"":                                  ErrGiphyLink,
		"hello":                             ErrGiphyLink, // too short for an id
		"https://giphy.com/":                ErrGiphyLink,
		"https://giphy.com/search/facepalm": ErrGiphyLink,
		"https://giphy.com/gifs/a-b!":       ErrGiphyLink,
		"https://example.com/gifs/x-o14YPU6vooy0o":         ErrGiphyLink,
		"https://notgiphy.com/gifs/o14YPU6vooy0o":          ErrGiphyLink,
		"https://giphy.com.example.com/gifs/o14YPU6vooy0o": ErrGiphyLink,
		"javascript:alert(1)":                              ErrGiphyLink,
		"https://media.giphy.com/media/o14YPU6vooy0o":      ErrGiphyLink,
		"https://gph.is/g/abc123":                          ErrGiphyShort,
		"http://gph.is/2abcDEF":                            ErrGiphyShort,
		"https://giphy.com/go/abc123":                      ErrGiphyShort,
	}
	for in, want := range bad {
		if id, _, err := GiphyID(in); err != want {
			t.Errorf("%q: %q %v, want %v", in, id, err, want)
		}
	}
	long, _, _ := GiphyID("https://giphy.com/gifs/" + "word-word-word-word-word-word-word-word-word-word-word-word-word-word-o14YPU6vooy0o")
	if _, name, _ := GiphyID("https://giphy.com/gifs/" + "word-word-word-word-word-word-word-word-word-word-word-word-word-word-o14YPU6vooy0o"); long != "o14YPU6vooy0o" || len(name) != 60 {
		t.Errorf("a long name: %q, %d letters", long, len(name))
	}
}

func TestGiphyRef(t *testing.T) {
	for in, want := range map[string]bool{"giphy:o14YPU6vooy0o": true, "giphy:abcde": true, "giphy:": false, "giphy:a/b": false,
		"o14YPU6vooy0o": false, "": false, "builtin": false, "giphy:abcd": false} {
		if got := GiphyRef(in); got != want {
			t.Errorf("GiphyRef(%q) = %v", in, got)
		}
	}
}
