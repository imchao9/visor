package macos

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/imchao9/visor/shared/protocol"
)

const clipboardWriteTTL = 10 * time.Second

type ClipboardSnapshot struct {
	Empty    bool   `json:"empty,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	ImageB64 string `json:"image_b64,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

type clipboardHelperMessage struct {
	ClipboardSnapshot
	Event string `json:"event"`
	ReqID string `json:"req_id"`
	OK    bool   `json:"ok"`
}

type clipboardCommand struct {
	Cmd          string `json:"cmd"`
	ReqID        string `json:"req_id"`
	IncludeImage bool   `json:"include_image,omitempty"`
	Text         string `json:"text,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	ImageB64     string `json:"image_b64,omitempty"`
}

type clipboardCall struct {
	command clipboardCommand
	reply   chan clipboardHelperMessage
	ctx     context.Context
}

type clipboardSession struct {
	requests chan clipboardCall
	ctx      context.Context
	cancel   context.CancelFunc
}

type ClipboardBridge struct {
	mu      sync.Mutex
	session *clipboardSession
	written map[string]time.Time
	ready   chan struct{}
	changed chan ClipboardSnapshot
	done    chan struct{}
	ctx     context.Context
}

func NewClipboardBridge(ctx context.Context, onChange func(ClipboardSnapshot)) *ClipboardBridge {
	b := &ClipboardBridge{
		ctx: ctx, ready: make(chan struct{}), done: make(chan struct{}),
		written: make(map[string]time.Time), changed: make(chan ClipboardSnapshot, 1),
	}
	if onChange != nil {
		go b.dispatchChanges(onChange)
	}
	go b.supervise()
	return b
}

// Done closes after the helper process has been reaped.
func (b *ClipboardBridge) Done() <-chan struct{} { return b.done }

func (b *ClipboardBridge) dispatchChanges(onChange func(ClipboardSnapshot)) {
	for {
		select {
		case <-b.ctx.Done():
			return
		case snap := <-b.changed:
			if b.ctx.Err() == nil && !b.suppressed(snap.SHA256, time.Now()) {
				onChange(snap)
			}
		}
	}
}

func (b *ClipboardBridge) rememberWrite(hash string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, expiry := range b.written {
		if !now.Before(expiry) {
			delete(b.written, key)
		}
	}
	b.written[hash] = now.Add(clipboardWriteTTL)
}

func (b *ClipboardBridge) suppressed(hash string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return now.Before(b.written[hash])
}

func (b *ClipboardBridge) supervise() {
	defer close(b.done)
	backoff := 250 * time.Millisecond
	var ready sync.Once
	for b.ctx.Err() == nil {
		start := time.Now()
		b.runHelper(func() { ready.Do(func() { close(b.ready) }) })
		if time.Since(start) > 15*time.Second {
			backoff = 250 * time.Millisecond
		}
		timer := time.NewTimer(backoff)
		select {
		case <-b.ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		backoff = min(2*backoff, 5*time.Second)
	}
	ready.Do(func() { close(b.ready) })
}

func (b *ClipboardBridge) runHelper(ready func()) {
	path := findNativeInputHelper()
	if path == "" {
		ready()
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--clipboard-daemon")
	input, err := cmd.StdinPipe()
	if err != nil {
		ready()
		return
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		ready()
		return
	}
	defer output.Close()
	if err := cmd.Start(); err != nil {
		invalidateNativeInputHelperCache()
		ready()
		return
	}

	session := &clipboardSession{ctx: ctx, cancel: cancel, requests: make(chan clipboardCall)}
	b.mu.Lock()
	b.session = session
	b.mu.Unlock()
	ready()

	responses := make(chan clipboardHelperMessage, 1)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		session.runWriter(input, responses)
	}()

	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 4096), 8*1024*1024)
	for scanner.Scan() {
		message, err := parseClipboardMessage(scanner.Bytes())
		if err != nil {
			continue
		}
		switch {
		case message.ReqID != "":
			select {
			case responses <- message:
			case <-ctx.Done():
			}
		case message.Event == "changed" && !b.suppressed(message.SHA256, time.Now()):
			// Keep the latest change while the network callback is busy.
			select {
			case <-b.changed:
			default:
			}
			b.changed <- message.ClipboardSnapshot
		}
	}
	cancel()
	_ = cmd.Wait()
	<-writerDone
	b.mu.Lock()
	b.session = nil
	b.mu.Unlock()
}

func parseClipboardMessage(raw []byte) (clipboardHelperMessage, error) {
	var message clipboardHelperMessage
	if err := json.Unmarshal(raw, &message); err != nil {
		return message, err
	}
	if message.ReqID != "" && (!message.OK || message.Empty || message.Kind == "") {
		return message, nil
	}
	if message.Event != "changed" && message.ReqID == "" {
		return message, errors.New("unexpected clipboard helper message")
	}
	switch message.Kind {
	case protocol.ClipboardKindText:
		if message.Text == "" || len(message.Text) > protocol.MaxClipboardTextBytes {
			return message, errors.New("invalid clipboard helper text")
		}
		message.SHA256 = protocol.ClipboardSHA256([]byte(message.Text))
	case protocol.ClipboardKindImage:
		if message.ImageB64 == "" || len(message.ImageB64) > base64.StdEncoding.EncodedLen(protocol.MaxClipboardImageBytes) ||
			(message.MimeType != "image/png" && message.MimeType != "image/jpeg") ||
			len(message.SHA256) != 64 || message.Width <= 0 || message.Height <= 0 {
			return message, errors.New("invalid clipboard helper image")
		}
	default:
		return message, errors.New("invalid clipboard helper kind")
	}
	return message, nil
}

func (s *clipboardSession) runWriter(input io.Writer, responses <-chan clipboardHelperMessage) {
	encoder := json.NewEncoder(input)
	encoder.SetEscapeHTML(false)
	for {
		select {
		case <-s.ctx.Done():
			return
		case call := <-s.requests:
			if call.ctx.Err() != nil {
				continue
			}
			if err := encoder.Encode(call.command); err != nil {
				return
			}
			if !s.waitForReply(call, responses) {
				return
			}
		}
	}
}

func (s *clipboardSession) waitForReply(call clipboardCall, responses <-chan clipboardHelperMessage) bool {
	for {
		select {
		case <-s.ctx.Done():
			return false
		case <-call.ctx.Done():
			return false
		case message := <-responses:
			if message.ReqID == call.command.ReqID {
				call.reply <- message
				return true
			}
		}
	}
}

func (b *ClipboardBridge) activeSession(ctx context.Context) (*clipboardSession, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.ctx.Done():
		return nil, b.ctx.Err()
	case <-b.ready:
	}
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.session != nil && b.session.ctx.Err() == nil {
		return b.session, nil
	}
	return nil, nil
}

func (s *clipboardSession) request(ctx context.Context, command clipboardCommand) (ClipboardSnapshot, error) {
	command.ReqID = uuid.NewString()
	call := clipboardCall{ctx: ctx, command: command, reply: make(chan clipboardHelperMessage, 1)}
	select {
	case <-ctx.Done():
		return ClipboardSnapshot{}, ctx.Err()
	case <-s.ctx.Done():
		return ClipboardSnapshot{}, errors.New("clipboard helper stopped")
	case s.requests <- call:
	}
	select {
	case response := <-call.reply:
		if !response.OK {
			return ClipboardSnapshot{}, fmt.Errorf("clipboard helper rejected %s", command.Cmd)
		}
		if command.Cmd == "read" && !response.Empty && response.Kind == "" {
			return ClipboardSnapshot{}, errors.New("missing clipboard snapshot")
		}
		return response.ClipboardSnapshot, nil
	case <-ctx.Done():
		s.cancel()
		return ClipboardSnapshot{}, ctx.Err()
	case <-s.ctx.Done():
		return ClipboardSnapshot{}, errors.New("clipboard helper stopped")
	}
}

func (b *ClipboardBridge) Read(ctx context.Context, includeImage bool) (ClipboardSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	session, err := b.activeSession(ctx)
	if err != nil {
		return ClipboardSnapshot{}, err
	}
	if session != nil {
		return session.request(ctx, clipboardCommand{Cmd: "read", IncludeImage: includeImage})
	}

	// pbpaste provides text for explicit reads. It cannot inspect privacy markers for change events.
	cmd := clipboardTextCommand(ctx, "/usr/bin/pbpaste", "-Prefer", "txt")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return ClipboardSnapshot{}, err
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return ClipboardSnapshot{}, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(out, protocol.MaxClipboardTextBytes+1))
	_ = out.Close()
	if len(raw) > protocol.MaxClipboardTextBytes {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ClipboardSnapshot{Empty: true}, nil
	}
	if err := errors.Join(readErr, cmd.Wait()); err != nil {
		return ClipboardSnapshot{}, err
	}
	if len(raw) == 0 || !utf8.Valid(raw) {
		return ClipboardSnapshot{Empty: true}, nil
	}
	return ClipboardSnapshot{Kind: protocol.ClipboardKindText, Text: string(raw), SHA256: protocol.ClipboardSHA256(raw)}, nil
}

func (b *ClipboardBridge) WriteText(ctx context.Context, text, sha256 string) error {
	if text == "" || len(text) > protocol.MaxClipboardTextBytes || !utf8.ValidString(text) {
		return errors.New("clipboard text must contain 1 to 256 KiB of UTF-8")
	}
	hash := protocol.ClipboardSHA256([]byte(text))
	if sha256 != "" && sha256 != hash {
		return errors.New("clipboard text hash mismatch")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	session, err := b.activeSession(ctx)
	if err != nil {
		return err
	}
	b.rememberWrite(hash, time.Now())
	if session != nil {
		_, err := session.request(ctx, clipboardCommand{Cmd: "write_text", Text: text})
		return err
	}

	cmd := clipboardTextCommand(ctx, "/usr/bin/pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func (b *ClipboardBridge) WriteImage(ctx context.Context, mimeType string, rawBytes []byte, sha256 string) error {
	if len(rawBytes) == 0 || len(rawBytes) > protocol.MaxClipboardImageBytes {
		return errors.New("clipboard image must contain 1 byte to 5 MiB")
	}
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return errors.New("unsupported clipboard image type")
	}
	if http.DetectContentType(rawBytes) != mimeType {
		return errors.New("clipboard image type mismatch")
	}
	hash := protocol.ClipboardSHA256(rawBytes)
	if sha256 != "" && sha256 != hash {
		return errors.New("clipboard image hash mismatch")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	session, err := b.activeSession(ctx)
	if err != nil {
		return err
	}
	if session == nil {
		return errors.New("clipboard image requires the native helper")
	}
	b.rememberWrite(hash, time.Now())
	_, err = session.request(ctx, clipboardCommand{
		Cmd: "write_image", MimeType: mimeType, ImageB64: base64.StdEncoding.EncodeToString(rawBytes),
	})
	return err
}

func clipboardTextCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8", "LC_CTYPE=UTF-8",
		"__CF_USER_TEXT_ENCODING=0x1F5:0x8000100:0x8000100")
	return cmd
}

// PressHotkey sends a key combination through the macOS input helper.
func PressHotkey(keys []string) error {
	return pressHotkeyMacOS(keys)
}
