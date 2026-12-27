// Package media holds what the server and the app agree on about crew media: the slots an upload can be placed
// on, the limits, and the checks of a file's real type and length (never trusting a file name).
package media

import (
	"bytes"
	"encoding/binary"
	"net/http"
)

// PictureMax is the largest profile picture a crew shares (Discord pictures at 128 px are far smaller).
const PictureMax = 256 << 10

// CheckPicture tells whether b is a small PNG, JPEG, GIF or WebP picture; else an error code as for Check.
func CheckPicture(b []byte) (ext, code string) {
	if len(b) > PictureMax {
		return "", "file.too_big"
	}
	switch http.DetectContentType(b) {
	case "image/png":
		return "png", ""
	case "image/jpeg":
		return "jpg", ""
	case "image/gif":
		return "gif", ""
	case "image/webp":
		return "webp", ""
	}
	return "", "file.type"
}

// Limits are the size and length limits per kind (the server's defaults, infra/PLAN.md section 5).
type Limits struct {
	QuotaBytes   int64
	SoundBytes   int64
	SoundSeconds float64
	SongBytes    int64
	SongSeconds  float64
	GifBytes     int64
}

// Default is what both the hosted server and a crew without a server use.
var Default = Limits{QuotaBytes: 250 << 20, SoundBytes: 2 << 20, SoundSeconds: 45, SongBytes: 4 << 20, SongSeconds: 45, GifBytes: 10 << 20}

// Check looks at a file for kind and returns its type ("mp3", "ogg", "gif", "webp") and length in seconds, or an
// error code as the language files know it ("file.too_big", "file.type", "media.unreadable", "media.too_long").
func Check(kind string, b []byte, lim Limits) (ext string, secs float64, code string) {
	size := int64(len(b))
	switch kind {
	case "sound", "song":
		max, maxSec := lim.SoundBytes, lim.SoundSeconds
		if kind == "song" {
			max, maxSec = lim.SongBytes, lim.SongSeconds
		}
		if size > max {
			return "", 0, "file.too_big"
		}
		ext, secs = AudioInfo(b)
		if ext == "" {
			return "", 0, "file.type"
		}
		if secs <= 0 {
			return "", 0, "media.unreadable"
		}
		if secs > maxSec+0.5 { // half a second of tolerance for encoder padding
			return "", 0, "media.too_long"
		}
		return ext, secs, ""
	case "gif":
		if size > lim.GifBytes {
			return "", 0, "file.too_big"
		}
		switch http.DetectContentType(b) {
		case "image/gif":
			return "gif", 0, ""
		case "image/webp":
			return "webp", 0, ""
		}
		return "", 0, "file.type"
	}
	return "", 0, "media.slot"
}

// Types are the content types of crew files by what Check calls them. The system's own table need not know MP3 or Ogg.
var Types = map[string]string{"mp3": "audio/mpeg", "ogg": "audio/ogg", "gif": "image/gif", "webp": "image/webp"}

// Type is the content type a checked file is served with when only its content is at hand. http.DetectContentType knows
// an MP3 by its ID3 header only; without one (songs the app cut) it would be "application/octet-stream", and a page need
// not play that.
func Type(b []byte) string {
	if ext, _ := AudioInfo(b); ext != "" {
		return Types[ext]
	}
	return http.DetectContentType(b)
}

// ── Audio inspection ─────────────────────────────────────────────────────────

// AudioInfo recognises MP3 and Ogg (Vorbis or Opus) files and measures their length in seconds.
// Returns ("", 0) for anything else.
func AudioInfo(b []byte) (string, float64) {
	if bytes.HasPrefix(b, []byte("OggS")) {
		return "ogg", oggSeconds(b)
	}
	if bytes.HasPrefix(b, []byte("ID3")) || (len(b) > 1 && b[0] == 0xFF && b[1]&0xE0 == 0xE0) {
		if secs := mp3Seconds(b); secs > 0 {
			return "mp3", secs
		}
	}
	return "", 0
}

// mp3Seconds walks the MPEG audio frames and adds up their durations. Works for constant and variable bit rates.
func mp3Seconds(b []byte) float64 {
	i := 0
	if len(b) >= 10 && bytes.HasPrefix(b, []byte("ID3")) {
		size := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
		i = 10 + size
		if b[5]&0x10 != 0 { // footer present
			i += 10
		}
	}
	bitrates := map[int][16]int{ // kbit/s by [version group][index]; 0 = free/bad
		1: {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}, // MPEG-1 Layer III
		2: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},     // MPEG-2/2.5 Layer III
	}
	rates := map[int][3]int{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
	var secs float64
	frames, misses := 0, 0
	for i+4 <= len(b) {
		h := binary.BigEndian.Uint32(b[i:])
		if h&0xFFE00000 != 0xFFE00000 {
			i++
			misses++
			if frames == 0 && misses > 64<<10 { // no audio frame near the start: not an MP3
				return 0
			}
			continue
		}
		ver := int(h>>19) & 3   // 3 = MPEG-1, 2 = MPEG-2, 0 = MPEG-2.5, 1 = reserved
		layer := int(h>>17) & 3 // 1 = Layer III
		bri := int(h>>12) & 15
		sri := int(h>>10) & 3
		pad := int(h>>9) & 1
		if ver == 1 || layer != 1 || bri == 0 || bri == 15 || sri == 3 {
			i++
			continue
		}
		group, samples := 2, 576
		if ver == 3 {
			group, samples = 1, 1152
		}
		rate := rates[ver][sri]
		br := bitrates[group][bri] * 1000
		flen := samples/8*br/rate + pad
		if flen < 4 {
			i++
			continue
		}
		secs += float64(samples) / float64(rate)
		frames++
		i += flen
	}
	if frames < 2 {
		return 0
	}
	return secs
}

// oggSeconds reads the sample rate from the first packet and the last granule position from the last page.
func oggSeconds(b []byte) float64 {
	var rate float64
	var preSkip uint64
	if i := bytes.Index(b, []byte("\x01vorbis")); i >= 0 && i+16 <= len(b) {
		rate = float64(binary.LittleEndian.Uint32(b[i+12:]))
	} else if i := bytes.Index(b, []byte("OpusHead")); i >= 0 && i+12 <= len(b) {
		rate = 48000 // Opus granule positions always count 48 kHz samples
		preSkip = uint64(binary.LittleEndian.Uint16(b[i+10:]))
	}
	if rate <= 0 {
		return 0
	}
	last := bytes.LastIndex(b, []byte("OggS"))
	if last < 0 || last+14 > len(b) {
		return 0
	}
	gran := binary.LittleEndian.Uint64(b[last+6:])
	if gran == ^uint64(0) || gran < preSkip {
		return 0
	}
	return float64(gran-preSkip) / rate
}
