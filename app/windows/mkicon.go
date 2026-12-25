//go:build ignore

// mkicon writes the Windows program icon as linker input: app/desktop/rsrc_windows_<arch>.syso. The Go linker puts
// such a file into the program by itself, so the .exe shows the app's sign in Explorer, on a shortcut and in the
// taskbar instead of the placeholder. Run from the module root after the icon files changed:
//
//	go run app/windows/mkicon.go
//
// The pictures are the design's: the tray sizes (app/desktop/icons) for 16 to 48 px, the app icon (app/mac) for 64
// and 256 px. Nothing here is drawn or changed, only packed: an icon group (RT_GROUP_ICON) with its pictures
// (RT_ICON) in a COFF object with one .rsrc section. No tool from outside is needed for it.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

func main() {
	var pics [][]byte // the icon's pictures as Windows keeps them, small to large
	var sizes []int
	for _, n := range []int{16, 24, 32, 48} {
		pics, sizes = append(pics, dib(load(fmt.Sprintf("app/desktop/icons/zeichen-%d.png", n)))), append(sizes, n)
	}
	big := load("app/mac/appicon-512.png")
	pics, sizes = append(pics, dib(shrink(big, 8))), append(sizes, 64)
	var p256 bytes.Buffer
	if err := png.Encode(&p256, shrink(big, 2)); err != nil { // 256 px is kept as PNG, as Windows expects it
		fail(err)
	}
	pics, sizes = append(pics, p256.Bytes()), append(sizes, 256)

	sec, relocs := resources(pics, sizes)
	for arch, m := range map[string]struct{ machine, reloc uint16 }{
		"amd64": {0x8664, 3}, // IMAGE_REL_AMD64_ADDR32NB
		"arm64": {0xaa64, 2}, // IMAGE_REL_ARM64_ADDR32NB
	} {
		name := "app/desktop/rsrc_windows_" + arch + ".syso"
		if err := os.WriteFile(name, coff(m.machine, m.reloc, sec, relocs), 0o644); err != nil {
			fail(err)
		}
		fmt.Println("wrote", name)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "mkicon:", err)
	os.Exit(1)
}

func load(path string) *image.NRGBA {
	f, err := os.Open(path)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		fail(fmt.Errorf("%s: %v", path, err))
	}
	b := src.Bounds()
	if b.Dx() != b.Dy() {
		fail(fmt.Errorf("%s is not square", path))
	}
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return out
}

// shrink makes the picture by times smaller: every pixel is the mean of by × by pixels, the colours weighed by how
// solid they are, so a transparent edge does not turn dark.
func shrink(src *image.NRGBA, by int) *image.NRGBA {
	n := src.Bounds().Dx() / by
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < by; dy++ {
				for dx := 0; dx < by; dx++ {
					c := src.NRGBAAt(x*by+dx, y*by+dy)
					r, g, b, a = r+uint32(c.R)*uint32(c.A), g+uint32(c.G)*uint32(c.A), b+uint32(c.B)*uint32(c.A), a+uint32(c.A)
				}
			}
			if a == 0 {
				continue
			}
			out.SetNRGBA(x, y, color.NRGBA{uint8((r + a/2) / a), uint8((g + a/2) / a), uint8((b + a/2) / a), uint8((a + uint32(by*by)/2) / uint32(by*by))})
		}
	}
	return out
}

// dib is a picture as an icon holds it below 256 px: a bitmap header, the pixels from the bottom line up as blue,
// green, red, alpha, then a mask of one bit a pixel (set where nothing is to be seen).
func dib(img *image.NRGBA) []byte {
	n := img.Bounds().Dx()
	maskRow := (n + 31) / 32 * 4
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le(uint32(40))
	le(int32(n))
	le(int32(2 * n)) // picture and mask
	le(uint16(1))
	le(uint16(32))
	le(uint32(0))
	le(uint32(n*n*4 + n*maskRow))
	le([4]uint32{})
	for y := n - 1; y >= 0; y-- {
		for x := 0; x < n; x++ {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	for y := n - 1; y >= 0; y-- {
		row := make([]byte, maskRow)
		for x := 0; x < n; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				row[x/8] |= 0x80 >> (x % 8)
			}
		}
		b.Write(row)
	}
	return b.Bytes()
}

// resources lays out the .rsrc section: the tree type → number → language, the entries that say where each piece of
// data lies, then the data. relocs are the places in it that hold an address the linker has to fill in.
func resources(pics [][]byte, sizes []int) (sec []byte, relocs []uint32) {
	const (
		rtIcon, rtGroupIcon = 3, 14
		lang                = 0x0409
		dirSize, entSize    = 16, 8
		sub                 = 0x80000000 // the entry points to another directory
	)
	// The group: which pictures there are, by number (1, 2, …).
	var grp bytes.Buffer
	le := func(w *bytes.Buffer, v any) { binary.Write(w, binary.LittleEndian, v) }
	le(&grp, [3]uint16{0, 1, uint16(len(pics))})
	for i, p := range pics {
		side := uint8(sizes[i]) // 256 is written as 0
		grp.Write([]byte{side, side, 0, 0})
		le(&grp, [2]uint16{1, 32})
		le(&grp, uint32(len(p)))
		le(&grp, uint16(i+1))
	}
	type item struct {
		typ, id uint32
		data    []byte
	}
	var items []item
	for i, p := range pics {
		items = append(items, item{rtIcon, uint32(i + 1), p})
	}
	items = append(items, item{rtGroupIcon, 1, grp.Bytes()})

	// Offsets: root, the two type directories, one language directory per item, the data entries, the data.
	n := len(pics)
	root := 0
	icons := root + dirSize + 2*entSize
	groups := icons + dirSize + n*entSize
	langs := groups + dirSize + 1*entSize
	entries := langs + len(items)*(dirSize+entSize)
	data := entries + len(items)*16

	var b bytes.Buffer
	dir := func(count int) { le(&b, [6]uint16{0, 0, 0, 0}); le(&b, [2]uint16{0, uint16(count)}) }
	dir(2)
	le(&b, [2]uint32{rtIcon, sub | uint32(icons)})
	le(&b, [2]uint32{rtGroupIcon, sub | uint32(groups)})
	dir(n)
	for i := 0; i < n; i++ {
		le(&b, [2]uint32{uint32(i + 1), sub | uint32(langs+i*(dirSize+entSize))})
	}
	dir(1)
	le(&b, [2]uint32{1, sub | uint32(langs+n*(dirSize+entSize))})
	for i := range items {
		dir(1)
		le(&b, [2]uint32{lang, uint32(entries + i*16)})
	}
	at := data
	for i, it := range items {
		relocs = append(relocs, uint32(entries+i*16))
		le(&b, [4]uint32{uint32(at), uint32(len(it.data)), 0, 0})
		at += (len(it.data) + 7) &^ 7
	}
	for _, it := range items {
		b.Write(it.data)
		b.Write(make([]byte, (8-len(it.data)%8)%8))
	}
	if b.Len() != at {
		fail(fmt.Errorf("layout: %d bytes written, %d planned", b.Len(), at))
	}
	return b.Bytes(), relocs
}

// coff wraps the section in an object file: header, one section, its relocations, one symbol (the section itself).
func coff(machine, relocType uint16, sec []byte, relocs []uint32) []byte {
	const fileHdr, secHdr = 20, 40
	secAt := fileHdr + secHdr
	relAt := secAt + len(sec)
	symAt := relAt + len(relocs)*10
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le(machine)
	le(uint16(1)) // sections
	le(uint32(0)) // no date: the same input gives the same file
	le(uint32(symAt))
	le(uint32(1)) // symbols
	le(uint16(0))
	le(uint16(0))

	b.Write([]byte(".rsrc\x00\x00\x00"))
	le([2]uint32{0, 0})
	le(uint32(len(sec)))
	le(uint32(secAt))
	le(uint32(relAt))
	le(uint32(0))
	le(uint16(len(relocs)))
	le(uint16(0))
	le(uint32(0x40000040)) // initialized data, readable

	b.Write(sec)
	for _, r := range relocs {
		le(r)
		le(uint32(0)) // the one symbol
		le(relocType)
	}
	b.Write([]byte(".rsrc\x00\x00\x00"))
	le(uint32(0))
	le(uint16(1)) // in section 1
	le(uint16(0))
	b.Write([]byte{3, 0}) // static, no further records
	le(uint32(4))         // an empty table of long names
	return b.Bytes()
}
