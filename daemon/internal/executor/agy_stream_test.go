package executor

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestStreamAgyProcessParsesStreamJSON(t *testing.T) {
	r, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	script := `
printf '%s\n' '{"event":"init","conversation_id":"abc12345-dead-beef"}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":3,"state":"ACTIVE","step_type":"tool","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"AbsolutePath":"/tmp/RemoteControlScreen.kt"}}}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":3,"state":"DONE","step_type":"tool","tool_name":"view_file","duration_seconds":0.2}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":4,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."}}}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":5,"state":"ACTIVE","step_type":"agent_response","text_delta":"已定位问题并"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":5,"state":"DONE","step_type":"agent_response","text_delta":"修复完成。\n"}}'
printf '%s\n' '{"event":"result","result":{"status":"SUCCESS","response":"已定位问题并修复完成。"}}'
`
	cmd := exec.Command("/bin/sh", "-c", script)
	var logs []string
	var mu sync.Mutex
	status, code, summary := r.streamAgyProcess(context.Background(), cmd, Callbacks{
		OnLog: func(_, chunk string) {
			mu.Lock()
			logs = append(logs, chunk)
			mu.Unlock()
		},
	})

	if status != protocol.StatusPendingReview || code != 0 {
		t.Fatalf("unexpected result: status=%s code=%d summary=%s", status, code, summary)
	}
	joined := strings.Join(logs, "")
	if !strings.Contains(joined, "Step 1: 读取文件 — RemoteControlScreen.kt") {
		t.Fatalf("missing parsed view_file step in logs:\n%s", joined)
	}
	if !strings.Contains(joined, "Step 2: 执行命令 — go test ./...") {
		t.Fatalf("missing parsed run_command step in logs:\n%s", joined)
	}
	if !strings.Contains(summary, "已定位问题并修复完成") {
		t.Fatalf("unexpected summary: %q", summary)
	}
}

func TestStreamAgyProcessBgStallWatchdog(t *testing.T) {
	r, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.BgTaskStallTimeout = 300 * time.Millisecond
	r.CLIIdleTimeout = 5 * time.Second

	script := `
printf '%s\n' 'root agent idle; waiting for 1 background task(s) to finish'
sleep 30
`
	cmd := exec.Command("/bin/sh", "-c", script)
	start := time.Now()
	var logs strings.Builder
	status, code, summary := r.streamAgyProcess(context.Background(), cmd, Callbacks{
		OnLog: func(_, chunk string) {
			logs.WriteString(chunk)
		},
	})
	elapsed := time.Since(start)
	if status != protocol.StatusFailed || code != 124 {
		t.Fatalf("expected failed(124) on bg stall, got status=%s code=%d summary=%s", status, code, summary)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("bg stall watchdog took too long: %v", elapsed)
	}
	if !strings.Contains(logs.String(), "超时保护") {
		t.Fatalf("expected watchdog log message, got: %s", logs.String())
	}
}

func TestStreamProcessKillsOrphanedChildGroup(t *testing.T) {
	r, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.CLIIdleTimeout = 5 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	// Spawn a background grandchild inheriting stdout/stderr, then wait
	cmd := exec.Command("/bin/sh", "-c", "(sleep 30) & echo started; wait")
	started := make(chan struct{}, 1)
	go func() {
		<-started
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	status, code, _ := r.streamProcess(ctx, cmd, Callbacks{
		OnLog: func(_, chunk string) {
			if strings.Contains(chunk, "started") {
				select {
				case started <- struct{}{}:
				default:
				}
			}
		},
	})
	elapsed := time.Since(start)
	if status != protocol.StatusCancelled || code != 130 {
		t.Fatalf("expected cancelled(130), got status=%s code=%d", status, code)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("process group kill hung waiting on grandchild pipe: %v", elapsed)
	}
}

func TestWorkDirLockSerializesAndHonorsCancel(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatal(err)
	}

	release1, err := r.acquireWorkDirLock(context.Background(), dir, "任务A", Callbacks{OnLog: func(_, _ string) {}})
	if err != nil {
		t.Fatal(err)
	}

	// Second task waits and gets cancelled immediately when ctx cancels
	ctx2, cancel2 := context.WithCancel(context.Background())
	var waitLog strings.Builder
	done2 := make(chan error, 1)
	go func() {
		_, lErr := r.acquireWorkDirLock(ctx2, dir, "任务B", Callbacks{
			OnLog: func(_, chunk string) { waitLog.WriteString(chunk) },
		})
		done2 <- lErr
	}()

	time.Sleep(80 * time.Millisecond)
	cancel2()
	select {
	case err2 := <-done2:
		if err2 == nil {
			t.Fatal("expected context canceled error for queued task B")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("queued task B did not abort promptly on cancel")
	}
	if !strings.Contains(waitLog.String(), "排队等待中") || !strings.Contains(waitLog.String(), "任务A") {
		t.Fatalf("expected queue wait log referencing 任务A, got: %s", waitLog.String())
	}

	// Third task waits and acquires immediately once task A releases
	done3 := make(chan func(), 1)
	go func() {
		rel, lErr := r.acquireWorkDirLock(context.Background(), dir, "任务C", Callbacks{OnLog: func(_, _ string) {}})
		if lErr == nil {
			done3 <- rel
		}
	}()
	time.Sleep(60 * time.Millisecond)
	release1()
	select {
	case rel3 := <-done3:
		rel3()
	case <-time.After(1 * time.Second):
		t.Fatal("task C did not acquire lock after task A released")
	}
}
