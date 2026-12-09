package types

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
)

// ProfilePNG encodes a width x height truecolour PNG inside the storage
// file profile (8-bit RGB, no interlace, no ancillary chunks), taking each
// pixel from at(x, y). It is the smallest encoder that produces a file
// MsgInscribe accepts; simulations and tests use it to make inscriptions.
func ProfilePNG(width, height int, at func(x, y int) [3]byte) []byte {
	var raw bytes.Buffer
	for y := 0; y < height; y++ {
		raw.WriteByte(0) // filter: none
		for x := 0; x < width; x++ {
			px := at(x, y)
			raw.Write(px[:])
		}
	}
	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	// Writes to a bytes.Buffer cannot fail.
	_, _ = zw.Write(raw.Bytes())
	_ = zw.Close()

	var out bytes.Buffer
	out.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	chunk := func(typ string, body []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(body))) //nolint:gosec // bounded by the image size
		out.Write(n[:])
		tagged := append([]byte(typ), body...)
		out.Write(tagged)
		binary.BigEndian.PutUint32(n[:], crc32.ChecksumIEEE(tagged))
		out.Write(n[:])
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))  //nolint:gosec // caller-chosen dimensions
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height)) //nolint:gosec // caller-chosen dimensions
	ihdr[8], ihdr[9] = 8, 2                               // 8-bit, truecolour
	chunk("IHDR", ihdr)
	chunk("IDAT", idat.Bytes())
	chunk("IEND", nil)
	return out.Bytes()
}
