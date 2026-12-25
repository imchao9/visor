package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	MsgTransferIncoming               = "transfer.incoming"
	EventTransferCreated              = "event.transfer_created"
	EventTransferDeleted              = "event.transfer_deleted"
	TransferDirectionPhoneToMac       = "phone_to_mac"
	TransferDirectionMacToPhone       = "mac_to_phone"
	MaxTransferFileBytes        int64 = 200 * 1024 * 1024
	MaxAutoClipboardImageBytes  int64 = 20 * 1024 * 1024
	TransferTTL                       = 24 * time.Hour
)

type TransferItem struct {
	ID           string `json:"id"`
	NodeID       string `json:"node_id"`
	Direction    string `json:"direction"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256,omitempty"`
	SourceDevice string `json:"source_device,omitempty"`
	LANPath      string `json:"lan_path,omitempty"`
	CloudReady   bool   `json:"cloud_ready"`
	DownloadURL  string `json:"download_url,omitempty"`
	LocalPath    string `json:"local_path,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	ExpiresAt    int64  `json:"expires_at"`
	BatchCount   int    `json:"batch_count,omitempty"`
}

var transferIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func ValidTransferID(id string) bool { return transferIDPattern.MatchString(id) }

func TransferFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." || name == "/" || len(name) > 240 {
		return "file"
	}
	return name
}

func TransferMIME(name, provided string) string {
	typ, _, _ := mime.ParseMediaType(provided)
	if !strings.Contains(typ, "/") || typ == "application/octet-stream" {
		if ext, _, _ := mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(name))); ext != "" {
			return ext
		}
		return "application/octet-stream"
	}
	return typ
}

var ErrTransferTooLarge = errors.New("file exceeds transfer limit")

func CopyTransfer(dst io.Writer, src io.Reader, limit int64) (int64, string, error) {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, limit+1))
	if n > limit {
		return n, "", ErrTransferTooLarge
	}
	return n, hex.EncodeToString(h.Sum(nil)), err
}

type TransferUpload struct {
	Fields map[string]string
	Size   int64
	Hash   string
}

// ReadTransferUpload streams exactly one file. Fields may follow the file part.
func ReadTransferUpload(w http.ResponseWriter, r *http.Request, dst io.Writer, limit int64) (TransferUpload, error) {
	u := TransferUpload{Fields: map[string]string{}}
	f := u.Fields
	for _, k := range []string{"node_id", "direction", "source_device", "filename", "mime_type", "transfer_id", "batch_count"} {
		v := r.URL.Query().Get(k)
		if v == "" {
			v = r.Header.Get("X-Visor-" + strings.ReplaceAll(k, "_", "-"))
		}
		if v == "" {
			v = r.Header.Get("X-" + strings.ReplaceAll(k, "_", "-"))
		}
		if v == "" {
			v = r.Header.Get(k)
		}
		f[k] = v
	}
	ct := r.Header.Get("Content-Type")
	typ, _, err := mime.ParseMediaType(ct)
	if ct != "" && err != nil {
		return u, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if !strings.HasPrefix(typ, "multipart/") {
		if f["mime_type"] == "" {
			f["mime_type"] = typ
		}
		u.Size, u.Hash, err = CopyTransfer(dst, r.Body, limit)
		return u, err
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return u, err
	}
	for i := 0; i < 32; i++ {
		p, e := mr.NextPart()
		if e == io.EOF && u.Hash != "" {
			return u, nil
		}
		if e != nil {
			return u, e
		}
		k := p.FormName()
		if k == "file" {
			if u.Hash != "" {
				return u, errors.New("duplicate file")
			}
			if f["filename"] == "" {
				f["filename"] = p.FileName()
			}
			if f["mime_type"] == "" {
				f["mime_type"] = p.Header.Get("Content-Type")
			}
			u.Size, u.Hash, e = CopyTransfer(dst, p, limit)
			if e != nil {
				return u, e
			}
		} else {
			b, e := io.ReadAll(io.LimitReader(p, 4097))
			if e != nil {
				return u, e
			}
			if len(b) > 4096 {
				return u, errors.New("metadata too large")
			}
			if _, ok := f[k]; ok {
				f[k] = string(b)
			}
		}
	}
	return u, errors.New("too many parts")
}

func TransferErrorStatus(err error) int {
	var maxErr *http.MaxBytesError
	if errors.Is(err, ErrTransferTooLarge) || errors.As(err, &maxErr) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}
