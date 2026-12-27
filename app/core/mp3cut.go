package core

// Cutting a piece out of an MP3 on the player's own computer, before it is uploaded (nixny, 27.12.: whoever puts a
// downloaded song in gets the first crew's times). Nothing is decoded or encoded again: an MP3 is a row of frames of
// about 26 ms each, and the piece is the frames between the two times. That keeps the app small and the sound as it
// was.
//
// Two things a plain copy of frames would get wrong, and what is done about them:
//
//   - A frame's sound data may begin in the frames before it (the "bit reservoir"). Cut off, the first frames would
//     decode to noise or to nothing. So the frames that hold that data are kept in front, switched silent.
//   - A song that starts and stops at full volume clicks. Every frame carries its volume as a number per channel
//     (global_gain, 1.5 dB a step), so fading is a matter of lowering that number over the first and the last frames.
//
// A frame with a checksum (rare) gets a new one, since the checksum covers that number.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"unicode/utf16"
)

// mp3Frame is one audio frame of the file.
type mp3Frame struct {
	off, size int     // where it lies in the file
	dur       float64 // seconds of sound
	v1        bool    // MPEG-1 (two granules), else MPEG-2 or 2.5 (one)
	mono      bool
	crc       bool // a checksum follows the header
}

// side tells where the frame's side information starts and how long it is.
func (f mp3Frame) side() (off, size int) {
	off = 4
	if f.crc {
		off += 2
	}
	switch {
	case f.v1 && f.mono:
		return off, 17
	case f.v1:
		return off, 32
	case f.mono:
		return off, 9
	}
	return off, 17
}

// gains lists the bit positions of the frame's volume numbers, counted from the start of the side information.
func (f mp3Frame) gains() []int {
	ch := 2
	if f.mono {
		ch = 1
	}
	var out []int
	if f.v1 {
		base := 9 + 3 + 4*ch // main_data_begin, private bits, scfsi
		if f.mono {
			base = 9 + 5 + 4
		}
		for i := 0; i < 2*ch; i++ {
			out = append(out, base+i*59+21)
		}
		return out
	}
	base := 8 + 2
	if f.mono {
		base = 8 + 1
	}
	for i := 0; i < ch; i++ {
		out = append(out, base+i*63+21)
	}
	return out
}

var (
	mp3Kbit = map[bool][16]int{
		true:  {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}, // MPEG-1 Layer III
		false: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},     // MPEG-2/2.5 Layer III
	}
	mp3Rate = map[int][3]int{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
)

// mp3Head reads a frame header at b[i:]; ok is false where none is.
func mp3Head(b []byte, i int) (f mp3Frame, ok bool) {
	if i+4 > len(b) {
		return f, false
	}
	h := binary.BigEndian.Uint32(b[i:])
	if h&0xFFE00000 != 0xFFE00000 {
		return f, false
	}
	ver, layer := int(h>>19)&3, int(h>>17)&3 // ver 3 = MPEG-1, 2 = MPEG-2, 0 = MPEG-2.5; layer 1 = Layer III
	bri, sri := int(h>>12)&15, int(h>>10)&3
	if ver == 1 || layer != 1 || bri == 0 || bri == 15 || sri == 3 {
		return f, false
	}
	f.v1 = ver == 3
	samples := 576
	if f.v1 {
		samples = 1152
	}
	rate := mp3Rate[ver][sri]
	f.off = i
	f.size = samples/8*mp3Kbit[f.v1][bri]*1000/rate + int(h>>9)&1
	f.dur = float64(samples) / float64(rate)
	f.mono = int(h>>6)&3 == 3
	f.crc = int(h>>16)&1 == 0
	_, side := f.side()
	return f, f.size >= 4+side
}

// mp3Frames walks the file and returns its audio frames, without the tags around them and without the frame that
// only describes the file (Xing, Info, VBRI). A frame counts only if another one follows it, or the file ends there:
// the two bytes a header starts with also occur inside tags and pictures.
func mp3Frames(b []byte) []mp3Frame {
	i := 0
	if len(b) >= 10 && bytes.HasPrefix(b, []byte("ID3")) {
		i = 10 + (int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f))
		if b[5]&0x10 != 0 { // a footer
			i += 10
		}
	}
	var out []mp3Frame
	misses := 0
	for i+4 <= len(b) {
		f, ok := mp3Head(b, i)
		if ok {
			end := i + f.size
			switch {
			case end > len(b): // cut off in the middle: left out
				ok = false
			case end+4 > len(b): // the file ends with it
			default:
				if _, next := mp3Head(b, end); !next {
					ok = len(out) > 0 && !mp3More(b, end) // the last frame before a tag; anything else is no frame
				}
			}
		}
		if !ok {
			i++
			misses++
			if len(out) == 0 && misses > 64<<10 { // no audio near the start: not an MP3
				return nil
			}
			continue
		}
		if len(out) == 0 && mp3Describes(b[i:i+f.size], f) {
			i += f.size
			continue
		}
		out = append(out, f)
		i += f.size
	}
	return out
}

// mp3More tells whether another frame starts within the next few kilobytes after i.
func mp3More(b []byte, i int) bool {
	for j := i; j < len(b) && j < i+4096; j++ {
		if f, ok := mp3Head(b, j); ok {
			if _, next := mp3Head(b, j+f.size); next {
				return true
			}
		}
	}
	return false
}

// mp3Describes tells whether the frame is the silent one that holds the file's table of contents.
func mp3Describes(frame []byte, f mp3Frame) bool {
	off, side := f.side()
	at := off + side
	if at+4 <= len(frame) {
		if tag := string(frame[at : at+4]); tag == "Xing" || tag == "Info" {
			return true
		}
	}
	return len(frame) >= 40 && string(frame[36:40]) == "VBRI"
}

// MP3Seconds is the length of the file's sound, 0 if it is no MP3.
func MP3Seconds(b []byte) float64 {
	var secs float64
	fr := mp3Frames(b)
	if len(fr) < 2 {
		return 0
	}
	for _, f := range fr {
		secs += f.dur
	}
	return secs
}

// setGain lowers (or with to >= 0 sets) the volume numbers of the frame. A frame with a checksum gets a new one, as
// the checksum covers these numbers; if the one it came with is not right, the frame is left alone.
func (f mp3Frame) setGain(frame []byte, down, to int) {
	off, side := f.side()
	if f.crc && (len(frame) < off+side || binary.BigEndian.Uint16(frame[4:]) != mp3CRC(frame, side)) {
		return
	}
	for _, bit := range f.gains() {
		p := off*8 + bit
		by, sh := p/8, uint(p%8)
		if by+1 >= len(frame) {
			return
		}
		w := uint16(frame[by])<<8 | uint16(frame[by+1])
		mask := uint16(0xFF) << (8 - sh)
		g := int(w&mask) >> (8 - sh)
		if to >= 0 {
			g = to
		} else if g -= down; g < 0 {
			g = 0
		}
		w = w&^mask | uint16(g)<<(8-sh)
		frame[by], frame[by+1] = byte(w>>8), byte(w)
	}
	if f.crc {
		binary.BigEndian.PutUint16(frame[4:], mp3CRC(frame, side))
	}
}

// mp3CRC is a frame's checksum (CRC-16, polynomial 0x8005): over the header's last two bytes and the side information.
func mp3CRC(frame []byte, side int) uint16 {
	crc := uint16(0xFFFF)
	feed := func(b byte) {
		for i := 7; i >= 0; i-- {
			top := crc>>15 ^ uint16(b>>uint(i))&1
			crc <<= 1
			if top == 1 {
				crc ^= 0x8005
			}
		}
	}
	feed(frame[2])
	feed(frame[3])
	for _, b := range frame[6 : 6+side] {
		feed(b)
	}
	return crc
}

// reservoir is how many bytes of this frame's sound lie in the frames before it.
func (f mp3Frame) reservoir(frame []byte) int {
	off, _ := f.side()
	if off+2 > len(frame) {
		return 0
	}
	if f.v1 {
		return int(frame[off])<<1 | int(frame[off+1])>>7 // 9 bits
	}
	return int(frame[off]) // 8 bits
}

// fadeMax is the deepest a fade goes, in steps of 1.5 dB (60 dB: silence).
const fadeMax = 40

// fadeSteps is how far the volume is lowered where the fade has come to part of its way (0 at the quiet end, 1 at full
// volume), so that the loudness itself rises in a straight line, as the first crew's songs were faded.
func fadeSteps(part float64) int {
	if part >= 1 {
		return 0
	}
	if part <= 0.001 {
		return fadeMax
	}
	return min(fadeMax, int(-20*math.Log10(part)/1.5+0.5))
}

var (
	ErrNoMP3    = errors.New("not an MP3 file")
	ErrCutEmpty = errors.New("nothing between these times")
)

// CutMP3 returns the sound of b from one time to the other (seconds) as an MP3 of its own, and its length. fadeIn and
// fadeOut are the seconds over which it gets louder at the start and quieter at the end; 0 leaves the edge as it is.
// The piece starts and ends on a frame, so it may be up to 26 ms off; with frames in front for the bit reservoir it
// may start a few silent frames earlier.
func CutMP3(b []byte, from, to, fadeIn, fadeOut float64) ([]byte, float64, error) {
	fr := mp3Frames(b)
	if len(fr) < 2 {
		return nil, 0, ErrNoMP3
	}
	first, last := -1, -1 // the frames whose middle lies in [from, to)
	var at float64
	for i, f := range fr {
		if at+f.dur/2 >= from && at+f.dur/2 < to {
			if first < 0 {
				first = i
			}
			last = i
		}
		at += f.dur
	}
	if first < 0 {
		return nil, 0, ErrCutEmpty
	}
	// The frames in front that hold the first frame's sound data: kept, but silent.
	lead := first
	need := fr[first].reservoir(b[fr[first].off : fr[first].off+fr[first].size])
	for need > 0 && lead > 0 {
		lead--
		off, side := fr[lead].side()
		need -= fr[lead].size - off - side
	}
	var out bytes.Buffer
	var secs, pos float64
	var total float64
	for _, f := range fr[first : last+1] {
		total += f.dur
	}
	for i := lead; i <= last; i++ {
		f := fr[i]
		frame := append([]byte(nil), b[f.off:f.off+f.size]...)
		switch {
		case i < first:
			f.setGain(frame, 0, 0)
		default:
			down := 0
			if fadeIn > 0 {
				down = fadeSteps((pos + f.dur/2) / fadeIn)
			}
			if fadeOut > 0 {
				down = max(down, fadeSteps((total-pos-f.dur/2)/fadeOut))
			}
			if down > 0 {
				f.setGain(frame, down, -1)
			}
			pos += f.dur
		}
		out.Write(frame)
		secs += f.dur
	}
	return out.Bytes(), secs, nil
}

// MP3Tags reads the title and the artist from the file's ID3v2 tag (both may be empty).
func MP3Tags(b []byte) (title, artist string) {
	if len(b) < 10 || !bytes.HasPrefix(b, []byte("ID3")) {
		return "", ""
	}
	ver := b[3]
	end := 10 + (int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f))
	if end > len(b) {
		end = len(b)
	}
	if ver < 3 || ver > 4 || b[5]&0x80 != 0 { // v2.2 and unsynchronised tags are left alone
		return "", ""
	}
	for i := 10; i+10 <= end; {
		id := string(b[i : i+4])
		var size int
		if ver == 4 {
			size = int(b[i+4]&0x7f)<<21 | int(b[i+5]&0x7f)<<14 | int(b[i+6]&0x7f)<<7 | int(b[i+7]&0x7f)
		} else {
			size = int(binary.BigEndian.Uint32(b[i+4:]))
		}
		i += 10
		if id[0] == 0 || size <= 0 || i+size > end {
			break
		}
		switch id {
		case "TIT2":
			title = id3Text(b[i : i+size])
		case "TPE1":
			artist = id3Text(b[i : i+size])
		}
		i += size
	}
	return title, artist
}

// id3Text decodes a text frame: the first byte names the encoding.
func id3Text(v []byte) string {
	if len(v) < 2 {
		return ""
	}
	enc, v := v[0], v[1:]
	var s string
	switch enc {
	case 1, 2: // UTF-16 with a byte order mark, or big-endian without
		big := enc == 2
		if len(v) >= 2 && v[0] == 0xFF && v[1] == 0xFE {
			v = v[2:]
		} else if len(v) >= 2 && v[0] == 0xFE && v[1] == 0xFF {
			big, v = true, v[2:]
		}
		u := make([]uint16, 0, len(v)/2)
		for i := 0; i+1 < len(v); i += 2 {
			if big {
				u = append(u, uint16(v[i])<<8|uint16(v[i+1]))
			} else {
				u = append(u, uint16(v[i+1])<<8|uint16(v[i]))
			}
		}
		s = string(utf16.Decode(u))
	case 0: // Latin-1
		r := make([]rune, len(v))
		for i, c := range v {
			r[i] = rune(c)
		}
		s = string(r)
	default: // UTF-8
		s = string(v)
	}
	if i := bytes.IndexByte([]byte(s), 0); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}
