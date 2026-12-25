package hub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

var ErrInvalidClipboard = errors.New("invalid clipboard payload")

func (h *Hub) IngestClipboard(push protocol.ClipboardPushPayload) (protocol.ClipboardItem, bool, error) {
	item, image, relPath, err := prepareClipboardItem(push)
	if err != nil {
		return protocol.ClipboardItem{}, false, err
	}

	// Keep deduplication, history updates and notifications in the same order.
	h.clipboardMu.Lock()
	defer h.clipboardMu.Unlock()
	item.CreatedAt = model.NowUnix()
	latest, found, err := h.store.LatestClipboardItem()
	if err != nil {
		return protocol.ClipboardItem{}, false, err
	}
	if push.OpenURL == "" && !(push.SourceNodeID != "" && !push.AutoSync) && found && latest.SHA256 == item.SHA256 &&
		(push.AutoSync || (!push.AlsoPaste && item.CreatedAt-latest.CreatedAt <= 5)) {
		return latest, true, nil
	}

	if relPath != "" {
		if err := h.writeClipboardImage(relPath, image); err != nil {
			return protocol.ClipboardItem{}, false, err
		}
	}
	pruned, err := h.store.SaveClipboardItem(item, relPath, protocol.MaxClipboardHistoryItems)
	if err != nil {
		h.removeClipboardImages([]string{relPath})
		return protocol.ClipboardItem{}, false, err
	}
	h.removeClipboardImages(pruned)
	h.BroadcastEvent(protocol.EventClipboardUpdated, "", "", "", "", item)

	payload, _ := json.Marshal(protocol.ClipboardSyncPayload{Item: item, OpenURL: item.OpenURL, AlsoPaste: push.AlsoPaste})
	targets := []string{push.TargetNodeID}
	if push.TargetNodeID == "" {
		targets = h.OnlineNodeIDs()
	}
	for _, nodeID := range targets {
		if nodeID != push.SourceNodeID || (push.TargetNodeID != "" && push.AlsoPaste) {
			_ = h.SendToNode(nodeID, protocol.WSEnvelope{
				Type:    protocol.MsgClipboardSync,
				NodeID:  nodeID,
				Payload: payload,
			})
		}
	}
	return item, false, nil
}

func prepareClipboardItem(push protocol.ClipboardPushPayload) (protocol.ClipboardItem, []byte, string, error) {
	item := protocol.ClipboardItem{
		ID:           uuid.NewString(),
		Kind:         push.Kind,
		SourceDevice: push.SourceDevice,
		SourceNodeID: push.SourceNodeID,
		SourceName:   push.SourceName,
		TargetNodeID: push.TargetNodeID,
		AutoSync:     push.AutoSync,
	}
	if push.OpenURL != "" {
		if push.SourceDevice != "android" || push.SourceNodeID != "" || push.TargetNodeID == "" || push.AutoSync || push.AlsoPaste || push.Kind != "text" || protocol.FirstWebURL(push.Text) != push.OpenURL {
			return item, nil, "", ErrInvalidClipboard
		}
		item.OpenURL = push.OpenURL
	}
	switch push.Kind {
	case protocol.ClipboardKindText:
		if len(push.Text) == 0 || len(push.Text) > protocol.MaxClipboardTextBytes {
			return item, nil, "", fmt.Errorf("%w: text must contain 1 to 256 KiB of bytes", ErrInvalidClipboard)
		}
		item.Text = push.Text
		item.Preview = protocol.ClipboardTextPreview(push.Text, 120)
		item.MimeType = "text/plain"
		item.SizeBytes = int64(len(push.Text))
		item.SHA256 = protocol.ClipboardSHA256([]byte(push.Text))
		return item, nil, "", nil

	case protocol.ClipboardKindImage:
		raw, err := decodeClipboardImage(push.ImageB64)
		if err != nil {
			return item, nil, "", err
		}
		item.MimeType = http.DetectContentType(raw)
		var ext string
		switch item.MimeType {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		case "image/webp":
			ext = ".webp"
		case "image/gif":
			ext = ".gif"
		default:
			return item, nil, "", fmt.Errorf("%w: unsupported image type", ErrInvalidClipboard)
		}
		item.Width = max(0, push.Width)
		item.Height = max(0, push.Height)
		item.SizeBytes = int64(len(raw))
		item.SHA256 = protocol.ClipboardSHA256(raw)
		item.Preview = "[图片]"
		if item.Width > 0 && item.Height > 0 {
			item.Preview = fmt.Sprintf("[图片 %d×%d]", item.Width, item.Height)
		}
		relPath := "clipboard/" + item.ID + ext
		item.ImageURL = "/artifacts/" + relPath
		item.NodeImageURL = "/api/v1/node/clipboard/" + item.ID + "/image"
		return item, raw, relPath, nil
	default:
		return item, nil, "", fmt.Errorf("%w: kind must be text or image", ErrInvalidClipboard)
	}
}

func decodeClipboardImage(encoded string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	if strings.HasPrefix(encoded, "data:") {
		prefix, data, ok := strings.Cut(encoded, ",")
		if !ok || !strings.HasPrefix(prefix, "data:image/") || !strings.HasSuffix(prefix, ";base64") {
			return nil, fmt.Errorf("%w: invalid image data URL", ErrInvalidClipboard)
		}
		encoded = data
	}
	encoding := base64.RawStdEncoding
	if strings.HasSuffix(strings.TrimRight(encoded, "\r\n"), "=") {
		encoding = base64.StdEncoding
	}
	raw, err := io.ReadAll(io.LimitReader(base64.NewDecoder(encoding, strings.NewReader(encoded)), protocol.MaxClipboardImageBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > protocol.MaxClipboardImageBytes {
		return nil, fmt.Errorf("%w: expected a nonempty base64 image up to 5 MiB", ErrInvalidClipboard)
	}
	return raw, nil
}

func (h *Hub) writeClipboardImage(relPath string, image []byte) error {
	root, err := os.OpenRoot(h.artifactsDir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.OpenFile(filepath.FromSlash(relPath), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(image)
	err = errors.Join(writeErr, file.Close())
	if err != nil {
		_ = root.Remove(filepath.FromSlash(relPath))
	}
	return err
}

func (h *Hub) removeClipboardImages(paths []string) {
	for _, relPath := range paths {
		if relPath == "" {
			continue
		}
		_, _, err := protocol.ResolveContainedFile(h.artifactsDir, relPath)
		if err == nil {
			// Remove the directory entry, even if it has become a symlink.
			root, openErr := os.OpenRoot(h.artifactsDir)
			if openErr == nil {
				err = root.Remove(filepath.FromSlash(relPath))
				_ = root.Close()
			} else {
				err = openErr
			}
		}
		if err != nil && !errors.Is(err, protocol.ErrPathNotFound) && !os.IsNotExist(err) {
			log.Print("[hub] clipboard image cleanup failed")
		}
	}
}

func (h *Hub) DeleteClipboardItem(id string) error {
	h.clipboardMu.Lock()
	defer h.clipboardMu.Unlock()
	relPath, err := h.store.DeleteClipboardItem(id)
	if err != nil {
		return err
	}
	h.removeClipboardImages([]string{relPath})
	h.BroadcastEvent(protocol.EventClipboardCleared, "", "", "", "", protocol.ClipboardClearedEvent{DeletedID: id})
	return nil
}

func (h *Hub) ClearClipboardItems() error {
	h.clipboardMu.Lock()
	defer h.clipboardMu.Unlock()
	relPaths, err := h.store.ClearClipboardItems()
	if err != nil {
		return err
	}
	h.removeClipboardImages(relPaths)
	h.BroadcastEvent(protocol.EventClipboardCleared, "", "", "", "", protocol.ClipboardClearedEvent{})
	return nil
}

func (h *Hub) PullNodeClipboard(ctx context.Context, nodeID string, includeImage bool) (protocol.ClipboardPullRespPayload, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return protocol.ClipboardPullRespPayload{}, err
	}
	reqID := "clip_" + uuid.NewString()
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.clipboardPullNodes[reqID] = nodeID
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		delete(h.clipboardPullNodes, reqID)
		h.diagMu.Unlock()
	}()

	payload, _ := json.Marshal(protocol.ClipboardPullReqPayload{IncludeImage: includeImage})
	if err := h.SendToNode(nodeID, protocol.WSEnvelope{
		Type:    protocol.MsgClipboardPullReq,
		ReqID:   reqID,
		NodeID:  nodeID,
		Payload: payload,
	}); err != nil {
		return protocol.ClipboardPullRespPayload{}, err
	}
	select {
	case raw := <-ch:
		var resp protocol.ClipboardPullRespPayload
		if err := json.Unmarshal(raw, &resp); err != nil {
			return resp, err
		}
		if resp.Error != "" {
			return resp, errors.New("node clipboard read failed")
		}
		return resp, nil
	case <-ctx.Done():
		return protocol.ClipboardPullRespPayload{}, ctx.Err()
	}
}
