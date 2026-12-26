//go:build windows

package macos

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/imchao9/visor/internal/winhost"
	"github.com/imchao9/visor/shared/protocol"
)

type ClipboardBridge struct {
	done         chan struct{}
	mu           sync.Mutex
	lastSequence uint32
}

func (b *ClipboardBridge) Done() <-chan struct{} { return b.done }
func NewClipboardBridge(ctx context.Context, push func(ClipboardSnapshot)) *ClipboardBridge {
	b := &ClipboardBridge{done: make(chan struct{})}
	b.lastSequence = winhost.Sequence()
	go func() {
		defer close(b.done)
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if push != nil {
					if snap, ok := b.poll(ctx); ok {
						push(snap)
					}
				}
			}
		}
	}()
	return b
}

// The sequence check, read and write publication share a lock. Never call
// push while holding it, since it may wait on the relay.
func (b *ClipboardBridge) poll(ctx context.Context) (ClipboardSnapshot, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	seq := winhost.Sequence()
	if seq == b.lastSequence {
		return ClipboardSnapshot{}, false
	}
	snap, err := b.Read(ctx, true)
	if err != nil || seq != winhost.Sequence() {
		return ClipboardSnapshot{}, false
	}
	b.lastSequence = seq
	return snap, !snap.Empty
}
func (b *ClipboardBridge) Read(ctx context.Context, images bool) (ClipboardSnapshot, error) {
	text, dib, err := winhost.Read(ctx, images)
	empty := ClipboardSnapshot{Empty: true}
	if err != nil {
		return empty, err
	}
	if text != "" && len(text) <= protocol.MaxClipboardTextBytes {
		return ClipboardSnapshot{Kind: protocol.ClipboardKindText, Text: text, SHA256: protocol.ClipboardSHA256([]byte(text))}, nil
	}
	if len(dib) == 0 {
		return empty, nil
	}
	raw, w, h, err := winhost.DecodeDIB(dib)
	if err != nil || len(raw) > protocol.MaxClipboardImageBytes {
		return empty, nil
	}
	return ClipboardSnapshot{Kind: protocol.ClipboardKindImage, MimeType: "image/png", ImageB64: base64.StdEncoding.EncodeToString(raw), Width: w, Height: h, SHA256: protocol.ClipboardSHA256(raw)}, nil
}
func (b *ClipboardBridge) WriteText(ctx context.Context, text, hash string) error {
	if text == "" || len(text) > protocol.MaxClipboardTextBytes || !utf8.ValidString(text) || hash != "" && hash != protocol.ClipboardSHA256([]byte(text)) {
		return errors.New("invalid clipboard text")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	seq, err := winhost.SetText(ctx, text)
	if err == nil {
		b.lastSequence = seq
	}
	return err
}
func (b *ClipboardBridge) WriteImage(ctx context.Context, mime string, raw []byte, hash string) error {
	if len(raw) == 0 || len(raw) > protocol.MaxClipboardImageBytes || mime != http.DetectContentType(raw) || hash != "" && hash != protocol.ClipboardSHA256(raw) {
		return errors.New("invalid clipboard image")
	}
	dib, err := winhost.EncodeDIB(raw)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	seq, err := winhost.Set(ctx, winhost.Bitmap, dib)
	if err == nil {
		b.lastSequence = seq
	}
	return err
}
