package executor

import (
	"strings"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestBuildDesktopFallbackSummaryNeverClaimsDoneOnNoActivityTimeout(t *testing.T) {
	timeoutMsg := buildDesktopFallbackSummary("Visor", true, true, nil, nil)
	if strings.Contains(timeoutMsg, "执行完成") || strings.Contains(timeoutMsg, "请点击跳到对应对话") {
		t.Fatalf("no-activity timeout must not falsely claim completion or emit unclickable click text, got %q", timeoutMsg)
	}
	if !strings.Contains(timeoutMsg, "暂未捕获到新回复") || !strings.Contains(timeoutMsg, "Visor") {
		t.Fatalf("expected honest timeout message with project name, got %q", timeoutMsg)
	}

	stepMsg := buildDesktopFallbackSummary("Visor", true, false,
		[]string{"Step 4: 读取 handler.go", "Step 5: 执行单测"},
		[]protocol.RunStoryFileChange{{Path: "server/internal/api/handler.go", Status: "M"}},
	)
	if strings.Contains(stepMsg, "请点击跳到对应对话") {
		t.Fatalf("fallback summary should not emit unclickable click prompt, got %q", stepMsg)
	}
	if !strings.Contains(stepMsg, "handler.go") || !strings.Contains(stepMsg, "共推进 2 步") {
		t.Fatalf("expected synthesized file/step details, got %q", stepMsg)
	}
}
