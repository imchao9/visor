//go:build windows

package stream

import (
	"context"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const captureName = "visor-capture.exe"

var captureFallbacks []string

func configureCapture(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func platformOptions(o streamOptions) streamOptions {
	return streamOptions{codec: "h264", v2: o.v2, fec: o.fec}
}
func confirmPairing(ctx context.Context, device, ip string) bool {
	dialog := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxTimeoutW")
	if ctx.Err() != nil || dialog.Find() != nil {
		return false
	}
	body, _ := windows.UTF16PtrFromString("允许 " + device + " (" + ip + ") 远程控制这台电脑并接收连接凭据？仅允许可信设备。")
	title, _ := windows.UTF16PtrFromString("Visor · 连接请求")
	result, _, _ := dialog.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x40000|0x100|0x34, 0, 30000)
	return result == 6 && ctx.Err() == nil
}
