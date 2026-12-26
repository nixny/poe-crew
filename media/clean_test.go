package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

const secret = "48.137 N 11.575 E" // where a test photo was taken

func testImage() image.Image {
	m := image.NewRGBA(image.Rect(0, 0, 40, 24))
	for i := range m.Pix {
		m.Pix[i] = byte(i * 7)
	}
	for i := 3; i < len(m.Pix); i += 4 {
		m.Pix[i] = 255
	}
	return m
}

func segment(marker byte, body string) string {
	return string([]byte{0xFF, marker}) + string(binary.BigEndian.AppendUint16(nil, uint16(len(body)+2))) + body
}

// exif is a photo's notes: turned, and a second entry behind which the place is.
func exif(turn byte) string {
	return "Exif\x00\x00II*\x00\x08\x00\x00\x00\x02\x00" +
		"\x12\x01\x03\x00\x01\x00\x00\x00" + string([]byte{turn, 0, 0, 0}) +
		"\x25\x88\x04\x00\x01\x00\x00\x00\x26\x00\x00\x00" + "\x00\x00\x00\x00" + secret
}

func sameJPEG(t *testing.T, a, b []byte) {
	t.Helper()
	x, err := jpeg.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	y, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not a picture any more: %v", err)
	}
	for i := range 40 * 24 {
		if x.At(i%40, i/40) != y.At(i%40, i/40) {
			t.Fatalf("pixel %d changed", i)
		}
	}
}

func TestCleanJPEG(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, testImage(), nil); err != nil {
		t.Fatal(err)
	}
	plain := buf.Bytes()
	jfif := "JFIF\x00\x01\x02\x00\x00\x48\x00\x48"
	photo := "\xFF\xD8" + segment(0xE0, jfif+"\x01\x01"+secret[:3]) + segment(0xE1, exif(6)) +
		segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00<gps>"+secret) + segment(0xE2, "ICC_PROFILE\x00\x01\x01colours") +
		segment(0xE2, "MPF\x00"+secret) + segment(0xED, "Photoshop 3.0\x00"+secret) + segment(0xFE, secret) + "\xFF" + // one FF more than needed
		string(plain[2:])
	second := "\xFF\xD8" + segment(0xE1, exif(1)) + string(plain[2:]) // some phones put one behind it
	got, ext := CleanPicture([]byte(photo + second))
	want := "\xFF\xD8" + segment(0xE0, jfif+"\x00\x00") + string(turnNote(6)) + segment(0xE2, "ICC_PROFILE\x00\x01\x01colours") + string(plain[2:])
	if ext != "jpg" || string(got) != want {
		t.Fatalf("%q: %d bytes, want %d\n%q", ext, len(got), len(want), got[:min(len(got), 200)])
	}
	sameJPEG(t, plain, got)
	if exifTurn(turnNote(6)[4:]) != 6 {
		t.Fatal("the note about the turn cannot be read")
	}
	if again, _ := CleanPicture(got); !bytes.Equal(again, got) {
		t.Fatal("cleaning twice changes it again")
	}
	if got, _ := CleanPicture(plain); !bytes.Equal(got, plain) {
		t.Fatal("a picture without notes changed")
	}
	// A photo that is not turned needs no note at all.
	if got, _ := CleanPicture([]byte("\xFF\xD8" + segment(0xE1, exif(1)) + string(plain[2:]))); !bytes.Equal(got, plain) {
		t.Fatalf("not turned: %q", got[:40])
	}
	broken(t, []byte(photo))
}

func chunk(name, body string) string {
	b := append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), name+body...)
	return string(binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:])))
}

func TestCleanPNG(t *testing.T) {
	var buf bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 9, 9), color.Palette{color.NRGBA{1, 2, 3, 0}, color.NRGBA{200, 100, 50, 255}}) // see-through: tRNS
	pal.Pix[4] = 1
	png.Encode(&buf, pal)
	plain := buf.String()
	photo := plain[:33] + chunk("eXIf", exif(1)[6:]) + chunk("tEXt", "Comment\x00"+secret) + chunk("iTXt", secret) + chunk("zTXt", secret) +
		chunk("tIME", "\x07\xEA\x0C\x1A\x01\x02\x03") + chunk("prVt", secret) + plain[33:] + secret
	got, ext := CleanPicture([]byte(photo))
	if ext != "png" || string(got) != plain {
		t.Fatalf("%q: %d bytes, want %d", ext, len(got), len(plain))
	}
	if _, err := png.Decode(bytes.NewReader(got)); err != nil {
		t.Fatal(err)
	}
	broken(t, []byte(photo[:len(photo)-len(secret)]))
}

func riff(parts ...string) []byte {
	all := "WEBP"
	for _, p := range parts {
		all += p
	}
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(all))), all...)
}

func part(name, body string) string {
	s := name + string(binary.LittleEndian.AppendUint32(nil, uint32(len(body)))) + body
	if len(body)%2 == 1 {
		s += "\x00"
	}
	return s
}

func TestCleanWebP(t *testing.T) {
	still, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==") // 1×1
	pixels := string(still[12:])
	size := "\x00\x00\x00\x00\x00\x00\x00" // behind the flags: 3 bytes nothing, 1×1
	photo := append(riff(part("VP8X", "\x3C"+size+"\x00\x00"), part("ICCP", "odd"), pixels, part("EXIF", exif(1)), part("XMP ", secret+"!"), part("mine", secret)), secret...)
	got, ext := CleanPicture(photo)
	if want := riff(part("VP8X", "\x30"+size+"\x00\x00"), part("ICCP", "odd"), pixels); ext != "webp" || !bytes.Equal(got, want) {
		t.Fatalf("%q\n%q\n%q", ext, got, want)
	}
	if got, _ := CleanPicture(still); !bytes.Equal(got, still) {
		t.Fatalf("a picture without notes changed: %q", got)
	}
	broken(t, photo[:len(photo)-len(secret)])
}

// broken: a file that ends early or lies about its lengths is refused or cleaned, never let through with what it says
// about the place, and never brings the program down.
func broken(t *testing.T, b []byte) {
	t.Helper()
	for n := range b {
		if got, ext := CleanPicture(b[:n]); ext != "" {
			t.Fatalf("cut after %d of %d bytes: taken as %s (%d bytes)", n, len(b), ext, len(got))
		}
	}
	for i := range min(len(b), 700) {
		for _, v := range []byte{0, 1, 0x7F, 0xD9, 0xFF} {
			c := bytes.Clone(b)
			c[i] = v
			CleanPicture(c)
		}
	}
}

func TestCleanPictureTakesNothingElse(t *testing.T) {
	for _, s := range []string{"", "GIF89a", "\x89PNG\r\n\x1a\n", "\xFF\xD8\xFF", "\xFF\xD8\xFF\xD9", "RIFF\xFF\xFF\xFF\xFFWEBPVP8 ", "<svg/>", "RIFF\x04\x00\x00\x00WEBPVP"} {
		if _, ext := CleanPicture([]byte(s)); ext != "" {
			t.Errorf("%q taken as %s", s, ext)
		}
	}
}
