//go:build windows

package macos

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/imchao9/visor/internal/winhost"
	"github.com/imchao9/visor/shared/protocol"
	"golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var sendInput = user32.NewProc("SendInput")

func init() {
	set := user32.NewProc("SetProcessDpiAwarenessContext")
	if set.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4).
		if ok, _, _ := set.Call(^uintptr(3)); ok != 0 {
			return
		}
	}
	user32.NewProc("SetProcessDPIAware").Call()
}
func GetScreenSize() (int, int) {
	proc := user32.NewProc("GetSystemMetrics")
	w, _, _ := proc.Call(0)
	h, _, _ := proc.Call(1)
	return int(w), int(h)
}
func ListDisplays() []protocol.DisplayInfo {
	w, h := GetScreenSize()
	return []protocol.DisplayInfo{{Index: 1, Name: "Primary", Width: float64(w), Height: float64(h)}}
}
func GetCursorPosition() (float64, float64, bool) {
	var pt struct{ X, Y int32 }
	ok, _, _ := user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	return float64(pt.X), float64(pt.Y), ok != 0
}
func executeGUIActionNow(a protocol.ComputerUseAction) error {
	switch a.Action {
	case "wait":
		time.Sleep(time.Duration(max(50, min(10000, a.WaitMs))) * time.Millisecond)
		return nil
	case "open_url":
		return OpenHandoffURL(context.Background(), a.URL)
	}
	events, err := winhost.Events(a)
	if err != nil {
		return err
	}
	for len(events) > 0 {
		n := min(256, len(events))
		sent, _, e := sendInput.Call(uintptr(n), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
		if int(sent) != n {
			return fmt.Errorf("SendInput accepted %d/%d events (check desktop and integrity level): %v", sent, n, e)
		}
		events = events[n:]
	}
	return nil
}
func OpenHandoffURL(ctx context.Context, raw string) error {
	target, err := ValidateOpenURL(raw)
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, u, nil, nil, 1)
}
func CaptureDisplayJPEG(_, quality, width int) (string, int, int, []protocol.DisplayInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", 0, 0, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "visor-capture.exe"), "--snapshot")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := cmd.Output()
	if err != nil {
		return "", 0, 0, nil, err
	}
	if len(raw) < 8 {
		return "", 0, 0, nil, fmt.Errorf("short snapshot")
	}
	w, h := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[4:]))
	raw = raw[8:]
	if w < 1 || h < 1 || w > 16384 || h > 16384 || len(raw) != 4*w*h {
		return "", 0, 0, nil, fmt.Errorf("invalid snapshot")
	}
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+2], raw[i+3] = raw[i+2], raw[i], 255
	}
	im := &image.RGBA{Pix: raw, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	if width > 0 && width < w {
		h = max(1, h*width/w)
		w = width
		resized := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(resized, resized.Bounds(), im, im.Bounds(), draw.Src, nil)
		im = resized
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: quality}); err != nil {
		return "", 0, 0, nil, err
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), w, h, ListDisplays(), nil
}

var cpuSample struct {
	sync.Mutex
	idle, total uint64
}

func cpuLoad() float64 {
	cpuSample.Lock()
	defer cpuSample.Unlock()
	var idle, kernel, user uint64
	ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0
	}
	total := kernel + user
	delta, rest := total-cpuSample.total, idle-cpuSample.idle
	cpuSample.idle, cpuSample.total = idle, total
	if delta == 0 || rest > delta {
		return 0
	}
	return 100 * float64(delta-rest) / float64(delta)
}
func CollectBasicMetrics() (float64, float64) {
	var m struct {
		Size, Load uint32
		Values     [7]uint64
	}
	m.Size = uint32(unsafe.Sizeof(m))
	windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	return cpuLoad(), float64(m.Load)
}
