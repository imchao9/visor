//go:build !windows

package stream

import "os/exec"

const captureName = "visor-capture"

var captureFallbacks = []string{"./bin/visor-capture", "/Applications/Visor.app/Contents/MacOS/visor-capture"}

func configureCapture(*exec.Cmd)                    {}
func platformOptions(o streamOptions) streamOptions { return o }
