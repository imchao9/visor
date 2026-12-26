package winhost

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"unsafe"

	"github.com/imchao9/visor/shared/protocol"
)

func TestSendInput(t *testing.T) {
	if unsafe.Sizeof(Input{}) != 40 || unsafe.Offsetof(Input{}.Extra) != 32 {
		t.Fatal("x64 ABI")
	}
	e, err := Events(protocol.ComputerUseAction{Action: "drag", XNorm: -1, YNorm: 0.5, EndXNorm: 2})
	if err != nil || len(e) != 4 || e[0].X != 0 || e[0].Y != 32768 || e[1].Flags != 2 || e[2].X != 65535 || e[3].Flags != 4 {
		t.Fatal(e, err)
	}
	e, err = Events(protocol.ComputerUseAction{Action: "hotkey", Keys: []string{"cmd", "v"}})
	if err != nil || len(e) != 4 || e[0].X != 17 || e[1].X != 'V' || e[2].Y != 2 || e[3].X != 17 {
		t.Fatal(e, err)
	}
	e, err = Events(protocol.ComputerUseAction{Action: "hotkey", Keys: []string{"skydive_mini"}, Text: "猫😀"})
	if err != nil || len(e) != 6 || e[0].Y != 4 || e[1].Y != 6 || uint32(e[2].X)>>16 != 0xd83d || uint32(e[4].X)>>16 != 0xde00 {
		t.Fatal(e, err)
	}
	e, err = Events(protocol.ComputerUseAction{Action: "scroll", XNorm: 0.5, YNorm: 1, DeltaY: -1, DeltaX: 10})
	if err != nil || len(e) != 3 || e[0].X != 32768 || e[0].Y != 65535 || e[0].Flags != 0x8001 || e[1].Flags != 0x800 || int32(e[1].Data) != -12 || e[2].Flags != 0x1000 || int32(e[2].Data) != -120 {
		t.Fatal(e, err)
	}
	if _, err = chord([]string{"cmd", "unknown"}); err == nil {
		t.Fatal("partial shortcut")
	}
}
func TestBitmap(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 3, 2))
	im.SetRGBA(0, 1, color.RGBA{1, 2, 3, 255})
	var b bytes.Buffer
	png.Encode(&b, im)
	dib, err := EncodeDIB(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if dib[40] != 3 || dib[42] != 1 {
		t.Fatal("BGRA orientation")
	}
	data, w, h, err := DecodeDIB(dib)
	if err != nil || w != 3 || h != 2 {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil || decoded.At(0, 1) != im.At(0, 1) {
		t.Fatal("roundtrip")
	}
	for _, size := range []int{0, 39, 40, len(dib) - 1} {
		if _, _, _, e := DecodeDIB(dib[:size]); e == nil {
			t.Fatal(size)
		}
	}
}
