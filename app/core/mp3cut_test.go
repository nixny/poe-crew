package core

import (
	"math"
	"os"
	"testing"
)

func mp3File(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The two files are four seconds of a tone with noise, made for this test: MPEG-1 stereo with an ID3 tag and a Xing
// frame, and MPEG-2 mono.
func TestMP3SecondsAndTags(t *testing.T) {
	for name, want := range map[string]float64{"stereo44.mp3": 4.0, "mono22.mp3": 4.0} {
		if got := MP3Seconds(mp3File(t, name)); math.Abs(got-want) > 0.15 {
			t.Errorf("%s: %.3f s, want about %.1f", name, got, want)
		}
	}
	title, artist := MP3Tags(mp3File(t, "stereo44.mp3"))
	if title != "Tést Tone (Official Video)" || artist != "Crew" {
		t.Errorf("tags = %q, %q", title, artist)
	}
	if title, artist := MP3Tags(mp3File(t, "mono22.mp3")); title != "" || artist != "" {
		t.Errorf("a file without a tag has tags: %q, %q", title, artist)
	}
	if MP3Seconds([]byte("no sound in here at all")) != 0 {
		t.Error("text counts as an MP3")
	}
}

func TestCutMP3(t *testing.T) {
	for _, name := range []string{"stereo44.mp3", "mono22.mp3"} {
		b := mp3File(t, name)
		all := mp3Frames(b)
		out, secs, err := CutMP3(b, 1, 3, 0, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fr := mp3Frames(out)
		// The piece is two seconds, a frame more or less, plus the silent frames in front for the bit reservoir.
		if secs < 1.95 || secs > 2.4 || math.Abs(MP3Seconds(out)-secs) > 0.001 {
			t.Errorf("%s: piece of %.3f s (%.3f measured), want about 2", name, secs, MP3Seconds(out))
		}
		// Every frame of the piece is a frame of the file, byte for byte but for the silenced volume in front.
		var same int
		for _, f := range fr {
			for _, g := range all {
				if f.size == g.size && string(out[f.off+8:f.off+f.size]) == string(b[g.off+8:g.off+g.size]) {
					same++
					break
				}
			}
		}
		if same < len(fr)-12 {
			t.Errorf("%s: only %d of %d frames are the file's own", name, same, len(fr))
		}
		// The sound data of the piece's first own frame must lie within the piece: the frames in front hold it.
		own := 0
		var at float64
		for _, g := range all {
			if at+g.dur/2 >= 1 && at+g.dur/2 < 3 {
				own++
			}
			at += g.dur
		}
		lead, have := len(fr)-own, 0
		if lead < 0 || lead > 12 {
			t.Fatalf("%s: %d frames, %d of them the piece's own", name, len(fr), own)
		}
		for i, f := range fr {
			if need := f.reservoir(out[f.off : f.off+f.size]); i >= lead && need > have {
				t.Errorf("%s: frame %d needs %d bytes from before, only %d are there", name, i, need, have)
				break
			}
			off, side := f.side()
			if have += f.size - off - side; have > 511 {
				have = 511
			}
			if i < lead && gain(out, f) != 0 {
				t.Errorf("%s: frame %d in front is not silent", name, i)
			}
		}
	}
}

// gain reads the first volume number of a frame.
func gain(b []byte, f mp3Frame) int {
	off, _ := f.side()
	p := off*8 + f.gains()[0]
	w := int(b[f.off+p/8])<<8 | int(b[f.off+p/8+1])
	return w >> (8 - p%8) & 0xFF
}

func TestCutMP3Fades(t *testing.T) {
	for _, name := range []string{"stereo44.mp3", "mono22.mp3"} {
		b := mp3File(t, name)
		plain, _, _ := CutMP3(b, 0, 3, 0, 0)
		faded, _, err := CutMP3(b, 0, 3, 0.3, 1.5)
		if err != nil || len(faded) != len(plain) {
			t.Fatalf("%s: %v, %d and %d bytes", name, err, len(faded), len(plain))
		}
		p, f := mp3Frames(plain), mp3Frames(faded)
		if len(p) != len(f) || len(p) < 50 {
			t.Fatalf("%s: %d and %d frames", name, len(p), len(f))
		}
		last := len(p) - 1
		mid := len(p) / 3 // after the fade in, before the fade out
		if d := gain(plain, p[0]) - gain(faded, f[0]); d < 10 && gain(faded, f[0]) != 0 {
			t.Errorf("%s: the first frame is only %d steps quieter", name, d)
		}
		if gain(plain, p[mid]) != gain(faded, f[mid]) {
			t.Errorf("%s: the middle is changed", name)
		}
		if d := gain(plain, p[last]) - gain(faded, f[last]); d < 20 && gain(faded, f[last]) != 0 {
			t.Errorf("%s: the last frame is only %d steps quieter", name, d)
		}
		// It gets quieter step by step towards the end, never louder.
		for i := last - 20; i < last; i++ {
			a, z := gain(plain, p[i])-gain(faded, f[i]), gain(plain, p[i+1])-gain(faded, f[i+1])
			if z < a && gain(faded, f[i+1]) != 0 {
				t.Errorf("%s: frame %d is lowered by %d, the next by %d", name, i, a, z)
				break
			}
		}
	}
}

func TestCutMP3Edges(t *testing.T) {
	b := mp3File(t, "stereo44.mp3")
	if _, _, err := CutMP3(b, 10, 20, 0, 0); err != ErrCutEmpty {
		t.Errorf("past the end: %v", err)
	}
	if _, _, err := CutMP3([]byte("ID3 but no sound"), 0, 5, 0, 0); err != ErrNoMP3 {
		t.Errorf("no MP3: %v", err)
	}
	// Up to the end and beyond: what is there.
	if _, secs, err := CutMP3(b, 3, 99, 0, 0); err != nil || secs < 0.9 || secs > 1.4 {
		t.Errorf("the last second: %.3f s, %v", secs, err)
	}
	// The whole file comes back without tag and Xing frame, and as long as it was.
	out, secs, err := CutMP3(b, 0, 99, 0, 0)
	if err != nil || math.Abs(secs-MP3Seconds(b)) > 0.001 || len(out) >= len(b) {
		t.Errorf("the whole file: %.3f s of %.3f, %d of %d bytes, %v", secs, MP3Seconds(b), len(out), len(b), err)
	}
	if title, _ := MP3Tags(out); title != "" {
		t.Error("the piece still has the tag")
	}
}

func TestFadeSteps(t *testing.T) {
	// Half the loudness is 6 dB, a tenth is 20 dB; a step is 1.5 dB.
	for part, want := range map[float64]int{1: 0, 1.5: 0, 0.5: 4, 0.1: 13, 0.01: 27, 0: fadeMax, -1: fadeMax} {
		if got := fadeSteps(part); got != want {
			t.Errorf("fadeSteps(%v) = %d, want %d", part, got, want)
		}
	}
}

// A file whose frames carry checksums (made with lame -p): the checksums are read the way the encoder wrote them, and
// after fading every frame's checksum is right again.
func TestCutMP3Checksums(t *testing.T) {
	b := mp3File(t, "crc22.mp3")
	sums := func(b []byte) (n, good int) {
		for _, f := range mp3Frames(b) {
			if !f.crc {
				continue
			}
			n++
			_, side := f.side()
			fr := b[f.off : f.off+f.size]
			if uint16(fr[4])<<8|uint16(fr[5]) == mp3CRC(fr, side) {
				good++
			}
		}
		return
	}
	if n, good := sums(b); n < 50 || good != n {
		t.Fatalf("the file as it came: %d of %d checksums are right", good, n)
	}
	plain, _, _ := CutMP3(b, 1, 3, 0, 0)
	faded, _, err := CutMP3(b, 1, 3, 0.3, 1.5)
	if err != nil {
		t.Fatal(err)
	}
	if n, good := sums(faded); n < 50 || good != n {
		t.Errorf("after fading: %d of %d checksums are right", good, n)
	}
	p, f := mp3Frames(plain), mp3Frames(faded)
	if last := len(f) - 1; len(p) != len(f) || gain(plain, p[last])-gain(faded, f[last]) < 20 && gain(faded, f[last]) != 0 {
		t.Errorf("the end is not faded: %d and %d frames", len(p), len(f))
	}
	if lead := mp3Frames(plain)[0]; lead.reservoir(plain[lead.off:lead.off+lead.size]) > 0 && gain(plain, lead) != 0 {
		t.Error("the frame in front is not silent")
	}
}
