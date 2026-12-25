package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/daemon/internal/stream"
	"github.com/imchao9/visor/shared/protocol"
)

type transferState struct {
	server     *stream.TransferServer
	transport  http.RoundTripper
	notify     func(stream.ReceivedFileInfo)
	writeImage func(context.Context, string, []byte, string) error
	mu         sync.Mutex
	downloads  map[string]time.Time
	imageMu    sync.Mutex
}

func (d *Daemon) startTransfers(ctx context.Context) (*stream.TransferServer, error) {
	dir, err := stream.ReceiveDirectory()
	if err != nil {
		return nil, err
	}
	opts := stream.TransferOptions{NodeID: d.cfg.NodeID, Directory: dir, Proxy: http.HandlerFunc(d.proxyLocal),
		Handoff:     func(s *stream.TransferServer) error { return d.handoff(ctx, s) },
		OnLocalSend: func(item protocol.TransferItem, path string) error { return d.sendTransfer(ctx, item, path) },
		OnFileReceived: func(info stream.ReceivedFileInfo) {
			go func() {
				if strings.TrimSpace(d.cfg.ServerURL) == "" {
					return
				}
				if err := d.registerTransfer(ctx, info.TransferItem); err != nil {
					log.Print("LAN transfer history sync failed")
				}
			}()
			d.afterReceive(ctx, info)
		}}
	if d.udpSrv != nil {
		opts.Token = d.udpSrv.TransferToken()
	}
	srv, err := stream.NewTransferServer(opts)
	if err != nil {
		return nil, err
	}
	d.transfers.server = srv
	if d.udpSrv != nil {
		d.udpSrv.SetTransferPort(srv.Port())
	} else {
		srv.PublishStandaloneState()
	}
	return srv, nil
}

func (d *Daemon) nodeRequest(ctx context.Context, method, path, typ string, body io.Reader) (*http.Response, error) {
	if strings.TrimSpace(d.cfg.ServerURL) == "" {
		return nil, errors.New("请先配置中继服务")
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(d.cfg.ServerURL, "/")+"/api/v1/node/"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	client := http.Client{Transport: d.transfers.transport, Timeout: 30 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Do(req)
}

func (d *Daemon) proxyLocal(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/local/")
	if path != "transfers" && path != "clipboard" {
		http.NotFound(w, r)
		return
	}
	if limit := r.URL.Query().Get("limit"); limit != "" {
		path += "?limit=" + url.QueryEscape(limit)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var body io.Reader
	if r.Method == "POST" {
		body = http.MaxBytesReader(w, r.Body, 8<<20)
	}
	resp, err := d.nodeRequest(ctx, r.Method, path, "application/json", body)
	if err != nil {
		http.Error(w, "center unavailable", 502)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (d *Daemon) registerTransfer(ctx context.Context, item protocol.TransferItem) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	resp, err := d.nodeRequest(ctx, "POST", "transfers", "application/json", bytes.NewReader(data))
	if err != nil {
		return errors.New("无法连接中心服务器")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("登记失败 HTTP %d", resp.StatusCode)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return err
}

func (d *Daemon) sendTransfer(ctx context.Context, item protocol.TransferItem, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("无法打开文件")
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != item.SizeBytes || st.Size() > protocol.MaxTransferFileBytes {
		f.Close()
		return errors.New("文件已变化")
	}
	if err = d.registerTransfer(ctx, item); err != nil {
		f.Close()
		return err
	}
	go func() {
		defer f.Close()
		resp, err := d.nodeRequest(ctx, "POST", "transfers?transfer_id="+url.QueryEscape(item.ID), "application/octet-stream", io.LimitReader(f, item.SizeBytes))
		if err != nil {
			log.Print("cloud transfer upload failed")
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode/100 != 2 {
			log.Printf("cloud transfer upload failed HTTP %d", resp.StatusCode)
		}
	}()
	return nil
}

func (d *Daemon) receiveTransfer(ctx context.Context, item protocol.TransferItem) {
	if !protocol.ValidTransferID(item.ID) || item.NodeID != d.cfg.NodeID || item.Direction != protocol.TransferDirectionPhoneToMac || !item.CloudReady || item.SizeBytes < 0 || item.SizeBytes > protocol.MaxTransferFileBytes || item.ExpiresAt > 0 && item.ExpiresAt <= time.Now().UnixMilli() {
		return
	}
	state := &d.transfers
	state.mu.Lock()
	if state.downloads == nil {
		state.downloads = make(map[string]time.Time)
	}
	now := time.Now()
	for id, until := range state.downloads {
		if now.After(until) {
			delete(state.downloads, id)
		}
	}
	if _, ok := state.downloads[item.ID]; ok {
		state.mu.Unlock()
		return
	}
	state.downloads[item.ID] = now.Add(protocol.TransferTTL)
	state.mu.Unlock()
	success := false
	defer func() {
		if !success {
			state.mu.Lock()
			delete(state.downloads, item.ID)
			state.mu.Unlock()
			log.Print("incoming transfer download failed")
		}
	}()
	dir, err := stream.ReceiveDirectory()
	if err != nil {
		return
	}
	resp, err := d.nodeRequest(ctx, "GET", "transfers/"+item.ID+"/download", "", nil)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	info, err := stream.SaveCloudTransfer(dir, item, resp.Body)
	if err != nil {
		return
	}
	success = true
	d.afterReceive(ctx, info)
}

func (d *Daemon) afterReceive(ctx context.Context, info stream.ReceivedFileInfo) {
	notify := d.transfers.notify
	if notify == nil {
		notify = notifyReceived
	}
	go notify(info)
	if !strings.HasPrefix(info.MimeType, "image/") || info.SizeBytes > protocol.MaxAutoClipboardImageBytes || info.BatchCount > 1 || info.SizeBytes <= 0 {
		return
	}
	write := d.transfers.writeImage
	if write == nil && d.clipboard != nil {
		write = d.clipboard.WriteImage
	}
	if write == nil {
		return
	}
	// Only one bounded clipboard image needs to be resident at once.
	d.transfers.imageMu.Lock()
	defer d.transfers.imageMu.Unlock()
	f, err := os.Open(info.SavedPath)
	if err != nil {
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, info.SizeBytes+1))
	if err != nil || int64(len(data)) != info.SizeBytes || protocol.ClipboardSHA256(data) != info.SHA256 {
		return
	}
	if err = write(ctx, info.MimeType, data, info.SHA256); err != nil && runtime.GOOS == "darwin" && d.transfers.writeImage == nil {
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
}

func notifyReceived(info stream.ReceivedFileInfo) {
	if runtime.GOOS != "darwin" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := fmt.Sprintf("%s · %d B", info.Filename, info.SizeBytes)
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `on run argv
 display notification (item 1 of argv) with title "灵镜 Visor · 收到文件"
 end run`, "--", body).Run()
}

func (d *Daemon) handoff(ctx context.Context, s *stream.TransferServer) error {
	h := macos.FrontHandoff(ctx)
	if len(h.Files) > 0 {
		return s.ShareSelection(h.Files)
	}
	snap := macos.ClipboardSnapshot{Kind: "text", Text: h.URL}
	if h.URL != "" {
		if h.Title != "" {
			snap.Text += "\n" + h.Title
		}
	} else {
		if d.clipboard == nil {
			return errors.New("clipboard disabled")
		}
		var err error
		snap, err = d.clipboard.Read(ctx, true)
		if err != nil || snap.Empty {
			return errors.New("clipboard unavailable")
		}
	}
	return d.sendClipboard(snap, false)
}
