package media

import (
	"encoding/binary"
	"testing"
)

// fakeMP3 builds n MPEG-1 Layer III frames at 128 kbit/s, 44.1 kHz (each 1152 samples).
func fakeMP3(n int) []byte {
	const flen = 144 * 128000 / 44100
	var b []byte
	for range n {
		f := make([]byte, flen)
		binary.BigEndian.PutUint32(f, 0xFFFB9000)
		b = append(b, f...)
	}
	return b
}

func TestCheck(t *testing.T) {
	if ext, secs, code := Check("sound", fakeMP3(383), Default); ext != "mp3" || code != "" || secs < 9.9 || secs > 10.1 {
		t.Fatalf("10 s sound: %s %.2f %s", ext, secs, code)
	}
	if _, _, code := Check("sound", fakeMP3(1750), Default); code != "media.too_long" { // ~46 s
		t.Fatalf("31 s sound: %s", code)
	}
	if _, _, code := Check("song", fakeMP3(1200), Default); code != "" {
		t.Fatalf("31 s song: %s", code)
	}
	if _, _, code := Check("sound", []byte("not audio"), Default); code != "file.type" {
		t.Fatalf("text as sound: %s", code)
	}
	if _, _, code := Check("gif", []byte("GIF89a......"), Default); code != "" {
		t.Fatalf("gif: %s", code)
	}
	gif := append([]byte("GIF89a"), make([]byte, 10<<20-6)...) // 10 MB since 25.12.; songs stay at 4
	if _, _, code := Check("gif", gif, Default); code != "" {
		t.Fatalf("gif of 10 MB: %s", code)
	}
	if _, _, code := Check("gif", append(gif, 0), Default); code != "file.too_big" {
		t.Fatalf("a larger one: %s", code)
	}
	if _, _, code := Check("song", append(fakeMP3(100), make([]byte, 4<<20)...), Default); code != "file.too_big" {
		t.Fatalf("song over 4 MB: %s", code)
	}
	if KindOf("song_good") != "song" || KindOf("nope") != "" || !ValidSlot("sound", "death_random") {
		t.Fatal("slot lookup")
	}
}

// Files of the lists until 24.12. have a place in a pool of the same kind, or none; nothing new goes into those lists.
func TestListsBefore(t *testing.T) {
	for id, to := range before {
		if KindOf(id) != "" || Now(id) != to || KindThen(id) == "" || to != "" && KindThen(to) != KindThen(id) {
			t.Errorf("%s → %q: takes %q, was %q", id, to, KindOf(id), KindThen(id))
		}
	}
	for _, id := range []string{"death_random", "song_death", "song_milestone", "gif:tod100", "song_good", "gif:serie", "gif:none", "streak:CS", "mapserie:Go", "streak:std-ouch"} {
		if Now(id) != id || KindThen(id) != KindOf(id) || KindOf(id) == "" {
			t.Errorf("%s is no list of today", id)
		}
	}
	if Now("nope") != "" || KindThen("nope") != "" {
		t.Error("an unknown list is known")
	}
}

// Songs end where the overlay stops them (45 s, as in version 1).
func TestSongLimit(t *testing.T) {
	if _, _, code := Check("song", fakeMP3(1700), Default); code != "" { // ~44 s
		t.Fatalf("44 s song: %s", code)
	}
	if _, _, code := Check("song", fakeMP3(1750), Default); code != "media.too_long" { // ~46 s
		t.Fatalf("46 s song: %s", code)
	}
}

// A page gets a file with its real type, whether or not an MP3 has an ID3 header.
func TestType(t *testing.T) {
	mp3 := fakeMP3(10)
	ogg := append([]byte("OggS"), make([]byte, 40)...)
	for _, c := range []struct {
		name string
		b    []byte
		want string
	}{
		{"MP3 without a header", mp3, "audio/mpeg"},
		{"MP3 with one", append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), mp3...), "audio/mpeg"},
		{"Ogg", ogg, "audio/ogg"},
		{"GIF", []byte("GIF89a......"), "image/gif"},
		{"JPEG", []byte("\xFF\xD8\xFF\xE0\x00\x10JFIF"), "image/jpeg"},
		{"PNG", []byte("\x89PNG\x0D\x0A\x1A\x0A"), "image/png"},
		{"one frame is no MP3", fakeMP3(1), "application/octet-stream"},
	} {
		if got := Type(c.b); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
