package notifier

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestBlockerNotifierDedupThrottleAndSwitch(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	n := New(store)
	curTime := time.Unix(1760000000, 0)
	n.SetClock(func() time.Time { return curTime })

	type sentMsg struct {
		title, subtitle, message, groupID string
	}
	var sent []sentMsg
	n.SetSendFunc(func(title, subtitle, message, groupID string) error {
		sent = append(sent, sentMsg{title: title, subtitle: subtitle, message: message, groupID: groupID})
		return nil
	})

	blocker := model.BlockerItem{
		ID:             "sub_test001",
		ProjectName:    "Visor",
		SessionTitle:   "修复 WebSocket 断线重连",
		Blocked:        true,
		BlockedReason:  "高危操作待授权：git push --force",
		WaitingOn:      protocol.WaitingOnUserApproval,
		WaitingOnLabel: protocol.WaitingOnLabel(protocol.WaitingOnUserApproval),
	}

	// 1. First notification fires immediately and contains title + project + reason
	ok, st, err := n.NotifyBlocker(blocker)
	if err != nil || !ok || st != "sent" || len(sent) != 1 {
		t.Fatalf("expected immediate first notification, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}
	if !strings.Contains(sent[0].title, "Visor") || !strings.Contains(sent[0].subtitle, "修复 WebSocket 断线重连") || !strings.Contains(sent[0].message, "git push --force") {
		t.Fatalf("notification missing expected fields: %+v", sent[0])
	}

	// 2. Repeated attempt 10 minutes later is deduplicated/throttled
	curTime = curTime.Add(10 * time.Minute)
	ok, st, err = n.NotifyBlocker(blocker)
	if err != nil || ok || st != "throttled" || len(sent) != 1 {
		t.Fatalf("expected throttled at +10m, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}

	// 3. Repeated attempt at +29m59s is still throttled
	curTime = curTime.Add(19*time.Minute + 59*time.Second)
	ok, st, err = n.NotifyBlocker(blocker)
	if err != nil || ok || st != "throttled" || len(sent) != 1 {
		t.Fatalf("expected throttled at +29m59s, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}

	// 4. At +30m, reminder fires once more
	curTime = curTime.Add(1 * time.Second)
	ok, st, err = n.NotifyBlocker(blocker)
	if err != nil || !ok || st != "sent" || len(sent) != 2 {
		t.Fatalf("expected reminder at +30m, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}

	// 5. Turning off notification setting suppresses all notifications
	if _, err := store.SaveNotificationSettings(model.NotificationSettings{Enabled: false, CooldownMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	curTime = curTime.Add(2 * time.Hour)
	ok, st, err = n.NotifyBlocker(blocker)
	if err != nil || ok || st != "disabled" || len(sent) != 2 {
		t.Fatalf("expected disabled when switch off, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}

	// 6. Re-enabling switch and clearing notification state (as on resolve) allows fresh notification
	if _, err := store.SaveNotificationSettings(model.NotificationSettings{Enabled: true, CooldownMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	_ = store.ClearBlockerNotificationState(blocker.ID)
	ok, st, err = n.NotifyBlocker(blocker)
	if err != nil || !ok || st != "sent" || len(sent) != 3 {
		t.Fatalf("expected fresh notification after resolve + re-enable, got ok=%v st=%s err=%v sent=%d", ok, st, err, len(sent))
	}
}
