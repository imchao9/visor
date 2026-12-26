// Portable release tooling used by build-windows.ps1.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"

	"golang.org/x/image/draw"
)

func icon(src io.Reader) ([]byte, error) {
	im, err := png.Decode(src)
	if err != nil {
		return nil, err
	}
	sizes := []int{16, 32, 48, 64, 128, 256}
	b := make([]byte, 6+16*len(sizes))
	b[2] = 1
	b[4] = byte(len(sizes))
	for i, size := range sizes {
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(dst, dst.Bounds(), im, im.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err = png.Encode(&buf, dst); err != nil {
			return nil, err
		}
		entry := b[6+16*i:]
		entry[0], entry[1], entry[4], entry[6] = byte(size), byte(size), 1, 32
		binary.LittleEndian.PutUint32(entry[8:], uint32(buf.Len()))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(b)))
		b = append(b, buf.Bytes()...)
	}
	return b, nil
}

var manifest = []string{"Visor.exe", "Visor.ico", "visor-daemon.exe", "visor-capture.exe", "README-Windows.txt"}

func validate(r *zip.Reader) error {
	want := map[string]bool{}
	for _, name := range manifest {
		want[name] = true
	}
	for _, f := range r.File {
		if !want[f.Name] || f.UncompressedSize64 == 0 {
			return fmt.Errorf("unexpected or empty file %s", f.Name)
		}
		delete(want, f.Name)
		rc, e := f.Open()
		if e != nil {
			return e
		}
		_, e = io.Copy(io.Discard, rc)
		rc.Close()
		if e != nil {
			return e
		}
	}
	if len(want) != 0 {
		return fmt.Errorf("missing %v", want)
	}
	return nil
}
func main() {
	switch os.Args[1] {
	case "icon":
		src, err := os.Open("assets/visor-icon-1024.png")
		if err != nil {
			panic(err)
		}
		defer src.Close()
		data, err := icon(src)
		if err != nil {
			panic(err)
		}
		if err = os.WriteFile(os.Args[2], data, 0644); err != nil {
			panic(err)
		}
	case "check":
		r, err := zip.OpenReader(os.Args[2])
		if err != nil {
			panic(err)
		}
		defer r.Close()
		if err = validate(&r.Reader); err != nil {
			panic(err)
		}
	default:
		panic("use icon or check")
	}
}
