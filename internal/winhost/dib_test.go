package winhost

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"testing"
)

func TestBitmapBitfields(t *testing.T) {
	for _, tc := range []struct {
		header, depth uint32
		masks         [4]uint32
		pixel         uint32
		want          color.NRGBA
	}{
		{40, 16, [4]uint32{0xf800, 0x7e0, 31}, 0xf81f, color.NRGBA{255, 0, 255, 255}},
		{40, 32, [4]uint32{255, 65280, 0xff0000}, 0x00332211, color.NRGBA{17, 34, 51, 255}},
		{108, 32, [4]uint32{0xff0000, 65280, 255, 0xff000000}, 0x80402010, color.NRGBA{64, 32, 16, 128}},
	} {
		offset := max(tc.header, 52) + 4
		b := make([]byte, offset+4)
		le := binary.LittleEndian
		for k, v := range map[uint32]uint32{0: tc.header, 4: 1, 8: 0xffffffff, 12: tc.depth<<16 | 1, 16: 3, 32: 1, 40: tc.masks[0], 44: tc.masks[1], 48: tc.masks[2], 52: tc.masks[3], offset: tc.pixel} {
			le.PutUint32(b[k:], v)
		}
		raw, _, _, err := DecodeDIB(b)
		if err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := color.NRGBAModel.Convert(im.At(0, 0)); got != tc.want {
			t.Fatal(got, tc.want)
		}
		if _, _, _, e := DecodeDIB(b[:len(b)-1]); e == nil {
			t.Fatal("truncated palette/pixels")
		}
		le.PutUint32(b[44:], tc.masks[0])
		if _, _, _, e := DecodeDIB(b); e == nil {
			t.Fatal("overlapping masks")
		}
	}
}
