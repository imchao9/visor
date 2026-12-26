package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

func TestManifest(t *testing.T) {
	for i, list := range [][]string{manifest, manifest[:4], append(manifest, "node.json"), append(manifest, "Visor.exe")} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, name := range list {
			w, e := z.Create(name)
			if e != nil {
				t.Fatal(e)
			}
			w.Write([]byte("sample"))
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		r, e := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if e != nil || (validate(r) == nil) != (i == 0) {
			t.Fatal(i)
		}
	}
}
func TestIcon(t *testing.T) {
	f, err := os.Open("../../assets/visor-icon-1024.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := icon(f)
	if err != nil {
		t.Fatal(err)
	}
	if b[2] != 1 || b[4] != 6 {
		t.Fatal("header")
	}
	for i := 0; i < 6; i++ {
		e := b[6+i*16:]
		off := binary.LittleEndian.Uint32(e[12:])
		if string(b[off+1:off+4]) != "PNG" {
			t.Fatal("icon frame")
		}
	}
}
