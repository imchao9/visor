//go:build windows

package winhost

import (
	"context"
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	Text   = 13
	Bitmap = 8
)

var user = windows.NewLazySystemDLL("user32.dll")
var kernel = windows.NewLazySystemDLL("kernel32.dll")

// GlobalLock returns a native address. Keep it as uintptr and copy while
// locked, passing Go buffers directly to the synchronous Win32 call.
var moveMemory = kernel.NewProc("RtlMoveMemory")

func Sequence() uint32 {
	v, _, _ := user.NewProc("GetClipboardSequenceNumber").Call()
	return uint32(v)
}

// Clipboard ownership belongs to an HWND on the calling thread. Opening
// with NULL would leave no owner after EmptyClipboard and prevent writes.
func clipboard(ctx context.Context, fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		return err
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	for i := 0; i < 12; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if opened, _, _ := user.NewProc("OpenClipboard").Call(hwnd); opened != 0 {
			defer user.NewProc("CloseClipboard").Call()
			return fn()
		}
		time.Sleep(15 * time.Millisecond)
	}
	return errors.New("clipboard busy")
}
func Set(ctx context.Context, format uintptr, b []byte) (uint32, error) {
	if len(b) == 0 {
		return 0, errors.New("empty clipboard data")
	}
	var seq uint32
	err := clipboard(ctx, func() error {
		h, _, err := kernel.NewProc("GlobalAlloc").Call(2, uintptr(len(b)))
		if h == 0 {
			return err
		}
		defer func() {
			if h != 0 {
				kernel.NewProc("GlobalFree").Call(h)
			}
		}()
		p, _, err := kernel.NewProc("GlobalLock").Call(h)
		if p == 0 {
			return err
		}
		moveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		kernel.NewProc("GlobalUnlock").Call(h)
		if ok, _, e := user.NewProc("EmptyClipboard").Call(); ok == 0 {
			return e
		}
		if ok, _, e := user.NewProc("SetClipboardData").Call(format, h); ok == 0 {
			return e
		}
		h = 0
		seq = Sequence()
		return nil
	})
	return seq, err
}
func SetText(ctx context.Context, s string) (uint32, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	return Set(ctx, Text, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), 2*len(u)))
}
func Read(ctx context.Context, images bool) (text string, dib []byte, err error) {
	err = clipboard(ctx, func() error {
		for _, format := range []uintptr{Text, Bitmap} {
			if !images && format == Bitmap {
				break
			}
			h, _, _ := user.NewProc("GetClipboardData").Call(format)
			if h == 0 {
				continue
			}
			n, _, _ := kernel.NewProc("GlobalSize").Call(h)
			if n == 0 || n > 68<<20 || format == Text && n > 1<<20 {
				continue
			}
			p, _, e := kernel.NewProc("GlobalLock").Call(h)
			if p == 0 {
				return e
			}
			defer kernel.NewProc("GlobalUnlock").Call(h)
			if format == Text {
				if n < 2 {
					return errors.New("short UTF-16 clipboard data")
				}
				u := make([]uint16, n/2)
				moveMemory.Call(uintptr(unsafe.Pointer(&u[0])), p, n&^1)
				text = windows.UTF16ToString(u)
			} else {
				dib = make([]byte, n)
				moveMemory.Call(uintptr(unsafe.Pointer(&dib[0])), p, n)
			}
			break
		}
		return nil
	})
	return
}
