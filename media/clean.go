package media

import (
	"bytes"
	"encoding/binary"
	"net/http"
)

// CleanPicture takes a player's picture (PNG, JPEG, WebP) apart and leaves only what is needed to draw it. A photo also
// tells where and when it was taken and with which device, can hold a second picture (the one before it was cut) or a
// film, and the whole crew gets the file. What is not known to be needed goes. Of a photo's notes only the way it is
// turned stays, else it would lie on its side. ext is "" for everything else, and for a file that cannot be read to its
// end: what is in it cannot be told.
//
// The app's page draws a picture anew before it sends it (fitPic in app.js); this is for everybody who comes another way.
func CleanPicture(b []byte) (clean []byte, ext string) {
	ok := false
	switch http.DetectContentType(b) {
	case "image/png":
		clean, ok = cleanPNG(b)
		ext = "png"
	case "image/jpeg":
		clean, ok = cleanJPEG(b)
		ext = "jpg"
	case "image/webp":
		clean, ok = cleanWebP(b)
		ext = "webp"
	}
	if !ok {
		return nil, ""
	}
	return clean, ext
}

// pngParts are the chunks that belong to the picture: size, colours, pixels, what is see-through, the frames of a moving one.
var pngParts = map[string]bool{"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true, "tRNS": true, "cHRM": true, "gAMA": true,
	"iCCP": true, "sBIT": true, "sRGB": true, "cICP": true, "mDCV": true, "cLLI": true, "bKGD": true, "pHYs": true,
	"acTL": true, "fcTL": true, "fdAT": true}

func cleanPNG(b []byte) ([]byte, bool) {
	out := bytes.Clone(b[:8])
	pixels := false
	for b = b[8:]; len(b) >= 12; {
		n := uint64(binary.BigEndian.Uint32(b)) + 12
		if n > uint64(len(b)) {
			return nil, false
		}
		part := string(b[4:8])
		if pngParts[part] {
			out = append(out, b[:n]...)
		}
		pixels = pixels || part == "IDAT"
		if part == "IEND" { // what comes after it is no part of the picture
			return out, pixels
		}
		b = b[n:]
	}
	return nil, false
}

func cleanJPEG(b []byte) ([]byte, bool) {
	const startOfScan, end, app0, app1, app2, app14 = 0xDA, 0xD9, 0xE0, 0xE1, 0xE2, 0xEE
	var first, rest []byte // the header, and everything from there on; a note about the turn goes between them
	turn := byte(0)
	pixels := false
	for i := 2; i+1 < len(b) && b[i] == 0xFF; {
		m := b[i+1]
		if m == 0xFF { // may stand before a marker
			i++
			continue
		}
		if m == end { // some phones put a second picture or a film after it
			if !pixels {
				return nil, false
			}
			out := append([]byte{0xFF, 0xD8}, first...)
			if turn > 1 {
				out = append(out, turnNote(turn)...)
			}
			return append(append(out, rest...), 0xFF, end), true
		}
		i += 2
		if i+2 > len(b) {
			return nil, false
		}
		n := int(binary.BigEndian.Uint16(b[i:]))
		if n < 2 || i+n > len(b) {
			return nil, false
		}
		body, whole := b[i+2:i+n], b[i-2:i+n]
		i += n
		switch {
		case m == app0 && bytes.HasPrefix(body, []byte("JFIF\x00")) && len(body) >= 14 && first == nil:
			first = append([]byte{0xFF, app0, 0, 16}, body[:12]...)
			first = append(first, 0, 0) // without its small preview
		case m == app1 && turn == 0:
			turn = exifTurn(body)
		case m == app2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")), // colours
			m == app14 && bytes.HasPrefix(body, []byte("Adobe")),  // how the colours are stored
			m >= 0xC0 && m <= 0xCF, m >= startOfScan && m <= 0xDD: // size, tables, pixels
			rest = append(rest, whole...)
		}
		if m != startOfScan {
			continue
		}
		pixels = true
		from := i
		for { // the pixels go on to the next marker; FF 00 and FF D0–D7 belong to them
			k := bytes.IndexByte(b[i:], 0xFF)
			if k < 0 || i+k+1 >= len(b) {
				return nil, false
			}
			i += k
			if c := b[i+1]; c != 0 && (c < 0xD0 || c > 0xD7) {
				break
			}
			i += 2
		}
		rest = append(rest, b[from:i]...)
	}
	return nil, false
}

// exifTurn reads from a photo's notes how it has to be turned (1–8), or 0.
func exifTurn(b []byte) byte {
	b, ok := bytes.CutPrefix(b, []byte("Exif\x00\x00"))
	if !ok || len(b) < 8 {
		return 0
	}
	var o binary.ByteOrder = binary.BigEndian
	if b[0] == 'I' {
		o = binary.LittleEndian
	}
	at := uint64(o.Uint32(b[4:]))
	if at+2 > uint64(len(b)) {
		return 0
	}
	for n := o.Uint16(b[at:]); n > 0; n-- {
		e := at + 2 + 12*uint64(n-1)
		if e+12 > uint64(len(b)) {
			continue
		}
		if o.Uint16(b[e:]) == 0x0112 && o.Uint16(b[e+2:]) == 3 {
			if v := o.Uint16(b[e+8:]); v >= 1 && v <= 8 {
				return byte(v)
			}
		}
	}
	return 0
}

// turnNote is a photo's note with nothing in it but how the photo has to be turned.
func turnNote(turn byte) []byte {
	return append([]byte{0xFF, 0xE1, 0, 34}, "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"+
		string([]byte{turn})+"\x00\x00\x00\x00\x00\x00"...)
}

func cleanWebP(b []byte) ([]byte, bool) {
	size := uint64(binary.LittleEndian.Uint32(b[4:])) + 8
	if size > uint64(len(b)) || size < 12 {
		return nil, false
	}
	out := bytes.Clone(b[:12])
	pixels := false
	for b = b[12:size]; len(b) >= 8; {
		n := uint64(binary.LittleEndian.Uint32(b[4:])) + 8
		if n > uint64(len(b)) {
			return nil, false
		}
		part, at := string(b[:4]), len(out)
		switch part {
		case "VP8 ", "VP8L", "ANMF":
			pixels = true
			out = append(out, b[:n]...)
		case "VP8X": // says which parts there are; the notes (0x08 Exif, 0x04 XMP) are gone
			if n < 18 {
				return nil, false
			}
			out = append(out, b[:n]...)
			out[at+8] &^= 0x0C
		case "ALPH", "ANIM", "ICCP":
			out = append(out, b[:n]...)
		}
		if len(out)%2 == 1 {
			out = append(out, 0)
		}
		b = b[min(n+n%2, uint64(len(b))):]
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, pixels
}
