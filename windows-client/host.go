package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

type node struct {
	ID    string `json:"node_id"`
	Token string `json:"token"`
	Relay string `json:"server_url"`
	Name  string `json:"name"`
	Sync  bool   `json:"clipboard_sync_enabled"`
}
type state struct {
	Addresses    []string `json:"lan_addrs"`
	Streaming    bool     `json:"streaming"`
	Peer         string   `json:"peer"`
	TransferPort int      `json:"transfer_port"`
	Token        string   `json:"lan_token"`
	Updated      int64    `json:"updated_at"`
}

func (s state) address() string {
	for _, v := range s.Addresses {
		if a, e := netip.ParseAddrPort(v); e == nil && a.Addr().Is4() && a.Addr().IsPrivate() && a.Port() != 0 {
			return v
		}
	}
	return ""
}

type paths struct{ config, status, inbox string }

func locations(home string) paths {
	return paths{filepath.Join(home, ".visor", "node.json"), filepath.Join(home, ".visor", "host_state.json"), filepath.Join(home, "Downloads", "Visor")}
}
func origin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return "", errors.New("请输入 HTTPS 中继根地址，留空使用直连")
	}
	return "https://" + u.Host, nil
}
func post(endpoint, key, local string, body, result any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	r, err := http.NewRequest("POST", endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if local != "" {
		r.Header.Set("X-Visor-Token", local)
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(r)
	if err != nil {
		return errors.New("无法连接，请检查地址、证书和网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("请求失败 HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
}
func configure(path string, old node, raw string, sync bool) (node, error) {
	base, err := origin(raw)
	if err != nil {
		return old, err
	}
	n := old
	if old.ID == "" || old.Relay != base {
		name, _ := os.Hostname()
		n = node{Relay: base, Name: name}
		if base == "" {
			n.ID = uuid.NewString()
		} else {
			var reply struct {
				ID    string `json:"node_id"`
				Token string `json:"token"`
			}
			err = post(base+"/api/v1/nodes/register", "", "", map[string]string{"hostname": name, "name": name, "os": "windows", "arch": "amd64", "role_tag": "宿主机", "group_name": "个人设备"}, &reply)
			if err != nil {
				return old, err
			}
			if reply.ID == "" || reply.Token == "" {
				return old, errors.New("中继未返回完整凭据")
			}
			n.ID, n.Token = reply.ID, reply.Token
		}
	}
	n.Sync = sync
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return old, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".node-*")
	if err != nil {
		return old, err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(n)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return old, err
	}
	return n, nil
}
func (n node) pair(s state) (string, error) {
	if n.Relay == "" {
		if s.address() == "" {
			return "", errors.New("尚无可用的局域网地址，请连上 Wi-Fi 后刷新")
		}
		return "visor://bind?direct=" + url.QueryEscape(n.ID) + "&l=" + s.address(), nil
	}
	var reply struct{ Code string }
	if err := post(n.Relay+"/api/v1/node/bind-codes", n.Token, "", nil, &reply); err != nil {
		return "", err
	}
	if len(reply.Code) != 6 || strings.Trim(reply.Code, "0123456789") != "" {
		return "", errors.New("配对码无效")
	}
	return "visor://bind?c=" + reply.Code + "&s=" + n.Relay, nil
}
