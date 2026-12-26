package main

import (
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"sync"

	"github.com/skip2/go-qrcode"
)

//go:embed settings.html
var html string
var page = template.Must(template.New("settings").Parse(html))

type settings struct {
	sync.Mutex
	paths
	node        node
	saving      bool
	addr, route string
	restart     func() error
	snapshot    func() (state, string)
}

func (h *settings) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != h.addr || r.URL.Path != h.route || r.Method != "GET" && r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var action string
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.Header.Get("Origin") != "http://"+h.addr || r.ParseForm() != nil {
			http.Error(w, "Forbidden", 403)
			return
		}
		action = r.PostForm.Get("action")
	}
	h.Lock()
	if action == "save" && h.saving {
		h.Unlock()
		http.Error(w, "设置正在保存，请稍后再试", http.StatusConflict)
		return
	}
	current := h.node
	var notice string
	if action == "save" {
		h.saving = true
		h.Unlock()
		n, err := configure(h.config, current, r.PostForm.Get("relay"), r.PostForm.Has("sync"))
		h.Lock()
		h.saving = false
		if err != nil {
			notice = err.Error()
		} else {
			h.node = n
			current = n
			if h.restart() != nil {
				notice = "守护进程启动失败，请检查安装文件"
			} else {
				notice = "设置已保存。请刷新状态后重新配对。"
			}
		}
	}
	s, status := h.snapshot()
	h.Unlock()
	var qr string
	if action == "pair" || action == "" && current.Relay == "" {
		uri, err := current.pair(s)
		if err != nil {
			notice = err.Error()
		} else if b, e := qrcode.Encode(uri, qrcode.Medium, 256); e == nil {
			qr = base64.StdEncoding.EncodeToString(b)
		}
	}
	page.Execute(w, map[string]any{"Name": current.Name, "Relay": current.Relay, "Sync": current.Sync, "Status": status, "Address": s.address(), "Notice": notice, "QR": qr})
}
