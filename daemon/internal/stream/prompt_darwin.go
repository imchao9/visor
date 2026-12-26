//go:build darwin

package stream

import (
	"context"
	"os/exec"
	"strings"
)

// Device data is passed as argv, never interpolated into AppleScript.
const pairingDialog = `on run argv
 set promptText to "设备「" & (item 1 of argv) & "」请求连接此 Mac。" & return & "来源 IP " & (item 2 of argv) & return & return & "允许后，该设备可远程控制此 Mac，并通过 UDP 接收连接凭据和已配置的 API 密钥。请仅允许可信设备。"
 set answer to display dialog promptText buttons {"拒绝", "允许"} default button "允许" cancel button "拒绝" with title "Visor 连接请求" giving up after 30
 if gave up of answer then return "denied"
 if button returned of answer is "允许" then return "allowed"
 return "denied"
end run`

func confirmPairing(ctx context.Context, device, ip string) bool {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", pairingDialog, "--", device, ip)
	out, err := cmd.Output()
	return err == nil && ctx.Err() == nil && strings.TrimSpace(string(out)) == "allowed"
}
