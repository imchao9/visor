//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/energye/systray"
	"github.com/imchao9/visor/internal/winhost"
	"golang.org/x/sys/windows"
)

type host struct {
	settings
	root     string
	job      windows.Handle
	done     chan struct{}
	launched int64
}

func message(s string) {
	title, _ := windows.UTF16PtrFromString("Visor")
	body, _ := windows.UTF16PtrFromString(s)
	windows.MessageBox(0, body, title, windows.MB_OK|windows.MB_SETFOREGROUND)
}
func open(s string) {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil || windows.ShellExecute(0, nil, p, nil, nil, 1) != nil {
		message("无法打开，请检查系统默认应用。")
	}
}
func (h *host) stop() {
	if h.job != 0 {
		windows.CloseHandle(h.job)
		h.job = 0
		<-h.done
	}
}

// Closing the last job handle terminates both daemon and capture on exit,
// a relay switch or an unexpected tray process termination.
func (h *host) start() error {
	h.stop()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer func() {
		if job != 0 {
			windows.CloseHandle(job)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(h.root, "visor-daemon.exe"), "--config", h.config)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	h.launched = time.Now().UnixMilli()
	if err = cmd.Start(); err != nil {
		return err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, proc)
		windows.CloseHandle(proc)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	h.job, job = job, 0
	done := make(chan struct{})
	h.done = done
	go func() { cmd.Wait(); close(done) }()
	return nil
}
func (h *host) status() (state, string) {
	var s state
	if h.job == 0 {
		return s, "守护进程未启动"
	}
	select {
	case <-h.done:
		return s, "守护进程已退出，请重启"
	default:
	}
	b, err := os.ReadFile(h.paths.status)
	if err != nil || json.Unmarshal(b, &s) != nil || s.Updated < h.launched {
		return state{}, "等待守护进程就绪"
	}
	if s.Streaming {
		return s, "正在串流 · " + s.Peer
	}
	return s, "运行中 · 当前未串流"
}

func (h *host) sendFile() {
	// OPENFILENAMEW, x64. Use a native picker so the HTTP page never accepts
	// arbitrary filesystem paths from a browser.
	var buf [32768]uint16
	var ofn struct {
		Size                                       uint32
		Owner, Instance, Filter, Custom            uintptr
		MaxCustom, FilterIndex                     uint32
		File                                       *uint16
		MaxFile                                    uint32
		FileTitle                                  uintptr
		MaxTitle                                   uint32
		Dir, Title                                 uintptr
		Flags                                      uint32
		Offset, Extension                          uint16
		DefaultExt, Data, Hook, Template, Reserved uintptr
		Unused, FlagsEx                            uint32
	}
	ofn.Size = uint32(unsafe.Sizeof(ofn))
	ofn.File = &buf[0]
	ofn.MaxFile = uint32(len(buf))
	ofn.Flags = 0x1000 | 0x800 | 8
	if ok, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&ofn))); ok == 0 {
		return
	}
	h.Lock()
	s, _ := h.status()
	relay := h.node.Relay
	h.Unlock()
	if relay == "" || s.Token == "" || s.TransferPort <= 0 || s.TransferPort > 65535 {
		message("请先设置中继并等待守护进程就绪。")
		return
	}
	var result struct {
		Errors []string
		Items  []json.RawMessage
	}
	err := post(fmt.Sprintf("http://127.0.0.1:%d/local/send", s.TransferPort), "", s.Token, map[string][]string{"paths": {windows.UTF16ToString(buf[:])}}, &result)
	if err != nil || len(result.Errors) > 0 || len(result.Items) != 1 {
		message("发送失败，请检查中继、文件权限和大小（最多 200 MiB）。")
		return
	}
	message("文件已登记，正在后台上传。请在手机端确认接收。")
}
func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	h := &host{settings: settings{paths: locations(home), route: "/" + rand.Text()}, root: filepath.Dir(exe)}
	h.restart, h.snapshot = h.start, h.status
	icon, err := os.ReadFile(filepath.Join(h.root, "Visor.ico"))
	if err != nil {
		return err
	}
	b, err := os.ReadFile(h.config)
	if errors.Is(err, os.ErrNotExist) {
		h.node, err = configure(h.config, node{}, "", false)
	} else if err == nil {
		err = json.Unmarshal(b, &h.node)
		if _, e := origin(h.node.Relay); e != nil || h.node.ID == "" || h.node.Relay != "" && h.node.Token == "" {
			return errors.New("节点配置无效")
		}
	}
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	h.addr = ln.Addr().String()
	if err = h.start(); err != nil {
		return err
	}
	defer func() { h.Lock(); defer h.Unlock(); h.stop() }()
	srv := http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second}
	defer srv.Close()
	go srv.Serve(ln)
	settings := func() { open("http://" + h.addr + h.route) }
	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip("Visor")
		systray.SetOnClick(func(systray.IMenu) { settings() })
		systray.SetOnRClick(func(m systray.IMenu) { m.ShowMenu() })
		add := func(label string, fn func()) { systray.AddMenuItem(label, "").Click(func() { go fn() }) }
		add("配对与设置", settings)
		add("复制局域网配对地址", func() {
			h.Lock()
			s, _ := h.status()
			n := h.node
			h.Unlock()
			n.Relay = ""
			uri, err := n.pair(s)
			if err == nil {
				_, err = winhost.SetText(context.Background(), uri)
			}
			if err != nil {
				message("复制失败，请检查局域网连接。")
			}
		})
		add("连接状态", func() { h.Lock(); _, status := h.status(); h.Unlock(); message(status) })
		add("配置自建中继", settings)
		systray.AddSeparator()
		add("发送文件到手机", h.sendFile)
		add("打开接收文件夹", func() {
			if os.MkdirAll(h.inbox, 0700) == nil {
				open(h.inbox)
			}
		})
		add("重启守护进程", func() {
			h.Lock()
			err := h.start()
			h.Unlock()
			if err != nil {
				message("启动失败")
			}
		})
		add("退出", systray.Quit)
		time.Sleep(800 * time.Millisecond)
		settings()
	}, func() {})
	return nil
}
func main() {
	name, _ := windows.UTF16PtrFromString("Local\\Visor.Windows.Host")
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		message("Visor 已在运行或无法创建单实例锁。")
		return
	}
	defer windows.CloseHandle(mutex)
	if err = run(); err != nil {
		message("启动失败，请完整解压安装包并检查用户目录权限。\n" + err.Error())
	}
}
