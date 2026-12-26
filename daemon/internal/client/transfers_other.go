//go:build !darwin

package client

import (
	"context"
	"github.com/imchao9/visor/daemon/internal/stream"
	"log"
)

func fallbackImage(context.Context, []byte)  { log.Print("transfer clipboard write failed") }
func notifyReceived(stream.ReceivedFileInfo) {}
