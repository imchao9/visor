package notifier

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
)

// SendFunc delivers one desktop notification (title, subtitle, message, groupID).
type SendFunc func(title, subtitle, message, groupID string) error

// BlockerNotifier sends deduplicated, rate-limited macOS native notifications for blocked items.
type BlockerNotifier struct {
	store    *db.Store
	mu       sync.Mutex
	cooldown time.Duration // optional override; <=0 uses store notification settings (default 30m)
	nowFn    func() time.Time
	sendFn   SendFunc
}

func New(store *db.Store) *BlockerNotifier {
	return &BlockerNotifier{
		store:  store,
		nowFn:  time.Now,
		sendFn: SendMacOSNotification,
	}
}

// SetSendFunc overrides the notification delivery backend (useful for unit tests).
func (n *BlockerNotifier) SetSendFunc(fn SendFunc) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if fn == nil {
		n.sendFn = SendMacOSNotification
	} else {
		n.sendFn = fn
	}
}

// SetClock overrides the current time source (useful for unit tests).
func (n *BlockerNotifier) SetClock(fn func() time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if fn == nil {
		n.nowFn = time.Now
	} else {
		n.nowFn = fn
	}
}

// SetCooldown overrides the minimum interval between repeated notifications for the same blocker.
func (n *BlockerNotifier) SetCooldown(d time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cooldown = d
}

// IsNativeAvailable reports whether this host can natively push macOS notifications.
func IsNativeAvailable() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	if _, err := exec.LookPath("terminal-notifier"); err == nil {
		return true
	}
	if _, err := exec.LookPath("osascript"); err == nil {
		return true
	}
	return false
}

// FormatNotification builds the title, subtitle, and body containing 标题 + 项目名 + 阻塞原因.
func FormatNotification(item model.BlockerItem) (title, subtitle, message string) {
	project := strings.TrimSpace(item.ProjectName)
	if project == "" {
		project = "Visor"
	}
	sessionTitle := strings.TrimSpace(item.SessionTitle)
	if sessionTitle == "" {
		sessionTitle = "未命名会话"
	}
	reason := strings.TrimSpace(item.BlockedReason)
	if reason == "" {
		reason = "会话处于阻塞状态，等待你处理"
	}
	if lbl := strings.TrimSpace(item.WaitingOnLabel); lbl != "" && !strings.Contains(reason, lbl) {
		reason = fmt.Sprintf("[%s] %s", lbl, reason)
	}
	title = truncateRunes(fmt.Sprintf("灵镜待处理 · %s", project), 64)
	subtitle = truncateRunes(sessionTitle, 80)
	message = truncateRunes(oneLine(reason), 180)
	return title, subtitle, message
}

// NotifyBlocker sends a native notification for one blocker if notifications are enabled
// and the blocker has not been notified within the configured cooldown (default 30 min).
func (n *BlockerNotifier) NotifyBlocker(item model.BlockerItem) (sent bool, status string, err error) {
	if n == nil || n.store == nil || strings.TrimSpace(item.ID) == "" || !item.Blocked {
		return false, "ignored", nil
	}
	cfg := n.store.GetNotificationSettings()
	if !cfg.Enabled {
		return false, "disabled", nil
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	now := n.nowFn()
	nowSec := now.Unix()
	cd := n.cooldown
	if cd <= 0 {
		mins := cfg.CooldownMinutes
		if mins <= 0 {
			mins = 30
		}
		cd = time.Duration(mins) * time.Minute
	}

	if lastNotified, _, exists := n.store.GetBlockerNotificationState(item.ID); exists {
		if nowSec-lastNotified < int64(cd.Seconds()) {
			return false, "throttled", nil
		}
	}

	title, subtitle, message := FormatNotification(item)
	sendFn := n.sendFn
	if sendFn == nil {
		sendFn = SendMacOSNotification
	}
	if sendErr := sendFn(title, subtitle, message, "visor-blocker-"+item.ID); sendErr != nil {
		log.Printf("[notifier] failed to notify blocker %s: %v", item.ID, sendErr)
		return false, "error", sendErr
	}
	_ = n.store.RecordBlockerNotified(item.ID, item.BlockedReason, nowSec)
	log.Printf("[notifier] notified blocker %s: title=%q subtitle=%q", item.ID, title, subtitle)
	return true, "sent", nil
}

// NotifyBlockerByID loads the active blocker from SQLite and dispatches a notification if eligible.
func (n *BlockerNotifier) NotifyBlockerByID(blockerID string) (bool, string, error) {
	if n == nil || n.store == nil || strings.TrimSpace(blockerID) == "" {
		return false, "ignored", nil
	}
	item, err := n.store.GetBlockerByID(blockerID, n.nowFn().Unix())
	if err != nil {
		return false, "not_found", nil
	}
	return n.NotifyBlocker(item)
}

// SweepAndNotify scans all currently unresolved blockers and reminds any whose cooldown has elapsed.
func (n *BlockerNotifier) SweepAndNotify() int {
	if n == nil || n.store == nil {
		return 0
	}
	cfg := n.store.GetNotificationSettings()
	if !cfg.Enabled {
		return 0
	}
	items, err := n.store.ListBlockers(n.nowFn().Unix())
	if err != nil || len(items) == 0 {
		return 0
	}
	sentCount := 0
	for _, it := range items {
		if sent, _, _ := n.NotifyBlocker(it); sent {
			sentCount++
		}
	}
	return sentCount
}

// SendTest delivers a single test notification immediately (ignoring dedup) to verify OS setup.
func (n *BlockerNotifier) SendTest(projectName, sessionTitle, reason string) error {
	if strings.TrimSpace(projectName) == "" {
		projectName = "Visor"
	}
	if strings.TrimSpace(sessionTitle) == "" {
		sessionTitle = "阻塞提醒测试"
	}
	if strings.TrimSpace(reason) == "" {
		reason = "本机通知通道正常，新增阻塞项时将自动提醒（同一项最多每 30 分钟一次）"
	}
	title, subtitle, msg := FormatNotification(model.BlockerItem{
		ProjectName:   projectName,
		SessionTitle:  sessionTitle,
		BlockedReason: reason,
	})
	n.mu.Lock()
	sendFn := n.sendFn
	n.mu.Unlock()
	if sendFn == nil {
		sendFn = SendMacOSNotification
	}
	return sendFn(title, subtitle, msg, "visor-blocker-test")
}

// SendMacOSNotification sends a real macOS Notification Center banner via terminal-notifier (if installed)
// or native osascript using safe argv parameter passing (zero AppleScript injection risk).
func SendMacOSNotification(title, subtitle, message, groupID string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if tnPath, err := exec.LookPath("terminal-notifier"); err == nil {
		args := []string{
			"-title", title,
			"-subtitle", subtitle,
			"-message", message,
			"-sound", "Glass",
		}
		if strings.TrimSpace(groupID) != "" {
			args = append(args, "-group", groupID)
		}
		cmd := exec.CommandContext(ctx, tnPath, args...)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("terminal-notifier failed: %w (%s)", runErr, strings.TrimSpace(string(out)))
		}
		return nil
	}

	osaPath, err := exec.LookPath("osascript")
	if err != nil {
		osaPath = "/usr/bin/osascript"
	}
	cmd := exec.CommandContext(
		ctx,
		osaPath,
		"-e", "on run argv",
		"-e", `display notification (item 3 of argv) with title (item 1 of argv) subtitle (item 2 of argv) sound name "Glass"`,
		"-e", "end run",
		"--",
		title,
		subtitle,
		message,
	)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		return fmt.Errorf("osascript notification failed: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	return nil
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func truncateRunes(s string, max int) string {
	rs := []rune(s)
	if max <= 0 || len(rs) <= max {
		return s
	}
	return strings.TrimSpace(string(rs[:max])) + "…"
}
