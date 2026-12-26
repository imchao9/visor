//go:build !windows && !darwin

package macos

import (
	"context"

	"github.com/imchao9/visor/shared/protocol"
)

func OpenHandoffURL(context.Context, string) error { return errDesktop }
func ListDisplays() []protocol.DisplayInfo {
	return []protocol.DisplayInfo{{Index: 1, Name: "Primary", Width: 1440, Height: 900}}
}
func GetScreenSize() (int, int) { return 1440, 900 }
func CaptureDisplayJPEG(int, int, int) (string, int, int, []protocol.DisplayInfo, error) {
	return "", 0, 0, nil, errDesktop
}
func GetCursorPosition() (float64, float64, bool)          { return 0, 0, false }
func CollectBasicMetrics() (float64, float64)              { return 0, 0 }
func executeGUIActionNow(protocol.ComputerUseAction) error { return errDesktop }

type ClipboardBridge struct{ context.Context }

func NewClipboardBridge(ctx context.Context, _ func(ClipboardSnapshot)) *ClipboardBridge {
	return &ClipboardBridge{ctx}
}
func (*ClipboardBridge) Read(context.Context, bool) (ClipboardSnapshot, error) {
	return ClipboardSnapshot{}, errDesktop
}
func (*ClipboardBridge) WriteText(context.Context, string, string) error          { return errDesktop }
func (*ClipboardBridge) WriteImage(context.Context, string, []byte, string) error { return errDesktop }
