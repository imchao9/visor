package winhost

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math/bits"

	_ "golang.org/x/image/webp"
)

var errDIB = errors.New("invalid or unsupported clipboard bitmap")

func dimensions(w, h int) bool { return w > 0 && h > 0 && w <= 16384 && h <= 16384 && w*h <= 16<<20 }
func EncodeDIB(raw []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || !dimensions(cfg.Width, cfg.Height) {
		return nil, errDIB
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	w, h := cfg.Width, cfg.Height
	b := make([]byte, 40+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(b, 40)
	le.PutUint32(b[4:], uint32(w))
	le.PutUint32(b[8:], uint32(h))
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], 32)
	le.PutUint32(b[20:], uint32(len(b)-40))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, blue, _ := im.At(x, y).RGBA()
			i := 40 + 4*((h-y-1)*w+x)
			b[i], b[i+1], b[i+2], b[i+3] = byte(blue>>8), byte(g>>8), byte(r>>8), 255
		}
	}
	return b, nil
}

type channel struct {
	shift int
	max   uint32
}

func (c channel) value(pixel uint32) uint8 {
	if c.max == 0 {
		return 255
	} // no alpha mask
	v := pixel >> c.shift & c.max
	return uint8((uint64(v)*255 + uint64(c.max)/2) / uint64(c.max))
}

func DecodeDIB(b []byte) ([]byte, int, int, error) {
	if len(b) < 40 {
		return nil, 0, 0, errDIB
	}
	le := binary.LittleEndian
	header := int(le.Uint32(b))
	w, h := int(int32(le.Uint32(b[4:]))), int(int32(le.Uint32(b[8:])))
	top := h < 0
	if top {
		h = -h
	}
	depth := int(le.Uint16(b[14:]))
	compression := le.Uint32(b[16:])
	if !dimensions(w, h) || le.Uint16(b[12:]) != 1 || header > len(b) || header < 40 {
		return nil, 0, 0, errDIB
	}
	offset := header
	var channels [4]channel
	switch compression {
	case 0:
		if depth != 24 && depth != 32 {
			return nil, 0, 0, errDIB
		}
	case 3: // BI_BITFIELDS: INFO has trailing RGB masks, V2+ embeds them.
		if depth != 16 && depth != 32 {
			return nil, 0, 0, errDIB
		}
		if header == 40 {
			offset += 12
		} else if header < 52 {
			return nil, 0, 0, errDIB
		}
		if offset > len(b) {
			return nil, 0, 0, errDIB
		}
		var used uint32
		for i := range channels {
			if i == 3 && header < 56 {
				break
			}
			mask := le.Uint32(b[40+4*i:])
			if i == 3 && mask == 0 {
				break
			}
			shift := bits.TrailingZeros32(mask)
			limit := mask >> shift
			if mask == 0 || used&mask != 0 || mask>>depth != 0 || limit&(limit+1) != 0 {
				return nil, 0, 0, errDIB
			}
			used |= mask
			channels[i] = channel{shift, limit}
		}
	default:
		return nil, 0, 0, errDIB
	}
	// biClrUsed counts RGBQUAD entries after the header and any external masks.
	colors := uint64(le.Uint32(b[32:]))
	if colors > uint64(len(b)-offset)/4 {
		return nil, 0, 0, errDIB
	}
	offset += int(colors) * 4
	stride := (w*(depth/8) + 3) &^ 3
	if h*stride > len(b)-offset {
		return nil, 0, 0, errDIB
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := h - y - 1
		if top {
			row = y
		}
		for x := 0; x < w; x++ {
			i := offset + row*stride + x*(depth/8)
			if compression == 0 {
				im.SetNRGBA(x, y, color.NRGBA{b[i+2], b[i+1], b[i], 255})
				continue
			}
			pixel := uint32(le.Uint16(b[i:]))
			if depth == 32 {
				pixel = le.Uint32(b[i:])
			}
			im.SetNRGBA(x, y, color.NRGBA{channels[0].value(pixel), channels[1].value(pixel), channels[2].value(pixel), channels[3].value(pixel)})
		}
	}
	var out bytes.Buffer
	err := png.Encode(&out, im)
	return out.Bytes(), w, h, err
}
