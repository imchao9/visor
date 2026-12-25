package api

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

// ServerErrorCluster aggregates repeated server-side errors/panics without spamming stdout.
type ServerErrorCluster struct {
	Key        string `json:"key"`
	Level      string `json:"level"` // PANIC | ERROR | WARN
	Count      int    `json:"count"`
	FirstAt    int64  `json:"first_at"`
	LastAt     int64  `json:"last_at"`
	SampleMsg  string `json:"sample_msg"`
	StackTrace string `json:"stack_trace,omitempty"`
	Method     string `json:"method,omitempty"`
	Path       string `json:"path,omitempty"`
	StatusCode int    `json:"status_code,omitempty"`
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
	errBuf bytes.Buffer
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCaptureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.status >= 500 && w.errBuf.Len() < 512 {
		remain := 512 - w.errBuf.Len()
		if len(p) <= remain {
			w.errBuf.Write(p)
		} else {
			w.errBuf.Write(p[:remain])
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusCaptureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, fmt.Errorf("hijack unsupported")
}

func (w *statusCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

type serverErrTracker struct {
	mu       sync.Mutex
	clusters map[string]*ServerErrorCluster
	lastLog  map[string]time.Time
}

var globalErrTracker = &serverErrTracker{
	clusters: make(map[string]*ServerErrorCluster),
	lastLog:  make(map[string]time.Time),
}

// RecordServerError records an error/panic cluster and rate-limits identical stdout log lines (max 1 per 60s).
func RecordServerError(level, key, method, path string, status int, msg, stack string) {
	now := time.Now()
	nowUnix := now.Unix()
	if strings.TrimSpace(level) == "" {
		level = "ERROR"
	}
	if strings.TrimSpace(key) == "" {
		key = fmt.Sprintf("%s:%s:%d", level, path, status)
	}

	shouldPrint := false
	suppressedSinceLast := 0

	globalErrTracker.mu.Lock()
	c, exists := globalErrTracker.clusters[key]
	if !exists {
		if len(globalErrTracker.clusters) >= 200 {
			var oldestKey string
			var oldestAt int64
			for k, v := range globalErrTracker.clusters {
				if oldestKey == "" || v.LastAt < oldestAt {
					oldestKey = k
					oldestAt = v.LastAt
				}
			}
			if oldestKey != "" {
				delete(globalErrTracker.clusters, oldestKey)
				delete(globalErrTracker.lastLog, oldestKey)
			}
		}
		c = &ServerErrorCluster{
			Key:        key,
			Level:      level,
			Count:      0,
			FirstAt:    nowUnix,
			LastAt:     nowUnix,
			SampleMsg:  msg,
			StackTrace: stack,
			Method:     method,
			Path:       path,
			StatusCode: status,
		}
		globalErrTracker.clusters[key] = c
	}
	c.Count++
	c.LastAt = nowUnix
	if c.SampleMsg == "" && msg != "" {
		c.SampleMsg = msg
	}
	if c.StackTrace == "" && stack != "" {
		c.StackTrace = stack
	}

	prevPrint, printedBefore := globalErrTracker.lastLog[key]
	if !printedBefore || now.Sub(prevPrint) >= 60*time.Second || level == "PANIC" {
		shouldPrint = true
		if printedBefore && c.Count > 1 {
			suppressedSinceLast = c.Count - 1
		}
		globalErrTracker.lastLog[key] = now
	}
	globalErrTracker.mu.Unlock()

	if shouldPrint {
		if suppressedSinceLast > 0 {
			log.Printf("[api][%s] (%dx total) %s %s status=%d msg=%s", level, c.Count, method, path, status, msg)
		} else {
			log.Printf("[api][%s] %s %s status=%d msg=%s", level, method, path, status, msg)
		}
		if stack != "" {
			log.Printf("[api][STACK] %s\n%s", key, stack)
		}
	}
}

func snapshotServerErrors() []ServerErrorCluster {
	globalErrTracker.mu.Lock()
	defer globalErrTracker.mu.Unlock()
	out := make([]ServerErrorCluster, 0, len(globalErrTracker.clusters))
	for _, c := range globalErrTracker.clusters {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastAt != out[j].LastAt {
			return out[i].LastAt > out[j].LastAt
		}
		return out[i].Count > out[j].Count
	})
	return out
}

func (s *Server) recoverAndErrorMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusCaptureWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				stack := string(debug.Stack())
				if len(stack) > 4000 {
					stack = stack[:4000] + "\n...(truncated)"
				}
				key := fmt.Sprintf("PANIC:%s:%s:%v", r.Method, r.URL.Path, rec)
				RecordServerError("PANIC", key, r.Method, r.URL.Path, http.StatusInternalServerError, fmt.Sprintf("%v", rec), stack)
				if sw.status == 0 {
					writeErr(sw, http.StatusInternalServerError, "internal server error")
				}
			}
		}()

		next.ServeHTTP(sw, r)

		if sw.status >= 500 {
			key := fmt.Sprintf("HTTP_%d:%s:%s", sw.status, r.Method, normalizeErrRoutePath(r.URL.Path))
			msg := strings.TrimSpace(sw.errBuf.String())
			RecordServerError("ERROR", key, r.Method, r.URL.Path, sw.status, msg, "")
		}
	})
}

func normalizeErrRoutePath(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "node_") || strings.HasPrefix(seg, "task_") || strings.HasPrefix(seg, "sub_") ||
			strings.HasPrefix(seg, "run_") || strings.HasPrefix(seg, "diag_") || strings.HasPrefix(seg, "att_") ||
			strings.HasPrefix(seg, "sess_") || len(seg) >= 24 {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}

func (s *Server) handleListServerErrors(w http.ResponseWriter, r *http.Request) {
	clusters := snapshotServerErrors()
	writeJSON(w, http.StatusOK, map[string]any{
		"count":    len(clusters),
		"clusters": clusters,
	})
}
