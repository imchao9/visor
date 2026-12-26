//go:build darwin

package client

import (
	"bytes"
	"context"
	"fmt"
	"github.com/imchao9/visor/daemon/internal/stream"
	"log"
	"os/exec"
	"time"
)

func fallbackImage(ctx context.Context, data []byte) {
	// The existing sync bridge and Swift helper cap payloads at 5 MiB.
	// Pass larger local images as binary stdin, never as shell source or argv.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", `ObjC.import("AppKit")
 const data = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile
 const image = $.NSImage.alloc.initWithData(data)
 if (!image.isNil()) {
 const pb = $.NSPasteboard.generalPasteboard
 pb.clearContents
 pb.writeObjects([image])
 }`)
	cmd.Stdin = bytes.NewReader(data)
	if cmd.Run() != nil {
		log.Print("transfer clipboard write failed")
	}
}

func notifyReceived(info stream.ReceivedFileInfo) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := fmt.Sprintf("%s · %d B", info.Filename, info.SizeBytes)
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `on run argv
 display notification (item 1 of argv) with title "灵镜 Visor · 收到文件"
 end run`, "--", body).Run()
}
