package executor_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/executor"
	"github.com/imchao9/visor/shared/protocol"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestMemoryPackDiscoveryPriorityAndAssembly(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "apps", "web")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}

	// Place rule files across 3 directory levels with mixed filenames
	writeTestFile(t, filepath.Join(root, "AGENTS.md"), "ROOT_AGENTS_RULE: always keep logs clean")
	writeTestFile(t, filepath.Join(root, "apps", "CLAUDE.md"), "APPS_CLAUDE_RULE: run go test")
	writeTestFile(t, filepath.Join(child, "CLAUDE.md"), "WEB_CLAUDE_RULE: prefer semantic html")
	writeTestFile(t, filepath.Join(child, "AGENTS.md"), "WEB_AGENTS_RULE: mobile first")
	writeTestFile(t, filepath.Join(child, ".cursor", "rules", "02-style.mdc"), "WEB_CURSOR_02: use css vars")
	writeTestFile(t, filepath.Join(child, ".cursor", "rules", "01-a11y.md"), "WEB_CURSOR_01: keep aria labels")
	writeTestFile(t, filepath.Join(child, ".cursorrules"), "WEB_LEGACY_CURSOR: no inline eval")

	prompt := "请帮我修复登录按钮对齐问题"
	finalPrompt, block, rep := executor.AssembleMemoryPack(prompt, child, executor.MemoryPackOptions{
		Config:  protocol.DefaultDispatchPolicy().MemoryPack,
		StopDir: root,
		Source:  "daemon",
	})

	if !rep.Enabled || !rep.Injected || rep.Truncated || rep.Deduplicated {
		t.Fatalf("unexpected report flags: %+v", rep)
	}
	if len(rep.MatchedFiles) != 7 {
		t.Fatalf("expected 7 matched files, got %d: %v", len(rep.MatchedFiles), rep.MatchedFiles)
	}

	// Verify strict ordering: near-to-far + filename priority (AGENTS.md -> CLAUDE.md -> .cursor/rules sorted -> .cursorrules)
	wantOrder := []string{
		filepath.Join(child, "AGENTS.md"),
		filepath.Join(child, "CLAUDE.md"),
		filepath.Join(child, ".cursor", "rules", "01-a11y.md"),
		filepath.Join(child, ".cursor", "rules", "02-style.mdc"),
		filepath.Join(child, ".cursorrules"),
		filepath.Join(root, "apps", "CLAUDE.md"),
		filepath.Join(root, "AGENTS.md"),
	}
	for i, want := range wantOrder {
		if rep.MatchedFiles[i] != want {
			t.Fatalf("order[%d]: want %s, got %s", i, want, rep.MatchedFiles[i])
		}
	}

	// Memory pack MUST appear BEFORE user original instruction with clear framing markers
	beginIdx := strings.Index(finalPrompt, protocol.MemoryPackBeginMarker)
	endIdx := strings.Index(finalPrompt, protocol.MemoryPackEndMarker)
	userMarkerIdx := strings.Index(finalPrompt, protocol.UserInstructionMarker)
	promptIdx := strings.Index(finalPrompt, prompt)
	if beginIdx != 0 || endIdx <= beginIdx || userMarkerIdx <= endIdx || promptIdx <= userMarkerIdx {
		t.Fatalf("invalid prompt layout: begin=%d end=%d userMarker=%d prompt=%d", beginIdx, endIdx, userMarkerIdx, promptIdx)
	}
	if !strings.Contains(block, "--- [规则来源: "+wantOrder[0]+"] ---") {
		t.Fatalf("missing source path annotation in memory block: %s", block)
	}
	if rep.TotalChars != utf8.RuneCountInString(block) {
		t.Fatalf("total_chars mismatch: report=%d actual=%d", rep.TotalChars, utf8.RuneCountInString(block))
	}
}

func TestMemoryPackTruncationByPriorityAndLimit(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "svc")
	writeTestFile(t, filepath.Join(child, "AGENTS.md"), "NEAR_HIGH_PRIORITY:\n"+strings.Repeat("规范内容条目A。\n", 35))
	writeTestFile(t, filepath.Join(child, "CLAUDE.md"), "NEAR_SECOND_PRIORITY:\n"+strings.Repeat("次级规则B。\n", 40))
	writeTestFile(t, filepath.Join(root, "AGENTS.md"), "FAR_LOW_PRIORITY:\n"+strings.Repeat("远层父级规则C。\n", 40))

	maxChars := 640
	finalPrompt, block, rep := executor.AssembleMemoryPack("修复接口超时", child, executor.MemoryPackOptions{
		Config: protocol.MemoryPackConfig{
			Enabled:  true,
			MaxChars: maxChars,
			MaxDepth: 5,
		},
		StopDir: root,
	})

	if !rep.Injected || !rep.Truncated {
		t.Fatalf("expected injected=true and truncated=true, got %+v", rep)
	}
	gotRunes := utf8.RuneCountInString(block)
	if gotRunes > maxChars {
		t.Fatalf("memory block exceeded max_chars: got %d runes > limit %d\n%s", gotRunes, maxChars, block)
	}
	if !strings.Contains(block, "NEAR_HIGH_PRIORITY") {
		t.Fatalf("expected highest priority near AGENTS.md to be retained")
	}
	if strings.Contains(block, "FAR_LOW_PRIORITY") {
		t.Fatalf("expected far parent rule to be omitted when budget exhausted")
	}
	if !strings.Contains(block, "已达上限") {
		t.Fatalf("expected explicit truncation hint in block: %s", block)
	}
	if len(rep.SkippedFiles) == 0 {
		t.Fatalf("expected low-priority skipped files recorded in report: %+v", rep)
	}
	if !strings.HasSuffix(finalPrompt, "修复接口超时") {
		t.Fatalf("user prompt must remain intact after truncation")
	}
}

func TestMemoryPackDisabledAndIdempotentDedup(t *testing.T) {
	root := t.TempDir()
	ruleContent := "STRICT_RULE_X: never hardcode secrets in repo"
	writeTestFile(t, filepath.Join(root, "AGENTS.md"), ruleContent)
	// Duplicate content in CLAUDE.md should also be deduplicated
	writeTestFile(t, filepath.Join(root, "CLAUDE.md"), ruleContent+"\n")

	// 1. Disabled config -> no injection
	orig := "检查配置文件"
	outDisabled, blockDisabled, repDisabled := executor.AssembleMemoryPack(orig, root, executor.MemoryPackOptions{
		Config:  protocol.MemoryPackConfig{Enabled: false, MaxChars: 4000},
		StopDir: root,
	})
	if outDisabled != orig || blockDisabled != "" || repDisabled.Injected || repDisabled.Enabled {
		t.Fatalf("disabled memory pack should be no-op, got rep=%+v", repDisabled)
	}

	// 2. First injection deduplicates identical CLAUDE.md content
	firstOut, _, rep1 := executor.AssembleMemoryPack(orig, root, executor.MemoryPackOptions{
		Config:  protocol.DefaultDispatchPolicy().MemoryPack,
		StopDir: root,
	})
	if !rep1.Injected || len(rep1.MatchedFiles) != 1 || !rep1.Deduplicated || len(rep1.SkippedFiles) != 1 {
		t.Fatalf("expected 1 injected + 1 deduplicated file, got %+v", rep1)
	}

	// 3. Re-running injection on already-injected prompt must be strictly idempotent
	secondOut, secondBlock, rep2 := executor.AssembleMemoryPack(firstOut, root, executor.MemoryPackOptions{
		Config:  protocol.DefaultDispatchPolicy().MemoryPack,
		StopDir: root,
	})
	if secondOut != firstOut || secondBlock != "" || rep2.Injected || !rep2.Deduplicated {
		t.Fatalf("expected idempotent skip on second pass, got rep=%+v", rep2)
	}

	// 4. User prompt already manually pasted the exact rule content -> do not re-inject
	manualPrompt := "背景规则：\n" + ruleContent + "\n请按规则修改代码"
	outManual, _, repManual := executor.AssembleMemoryPack(manualPrompt, root, executor.MemoryPackOptions{
		Config:  protocol.DefaultDispatchPolicy().MemoryPack,
		StopDir: root,
	})
	if outManual != manualPrompt || repManual.Injected || !repManual.Deduplicated {
		t.Fatalf("expected dedup when user prompt already contains rule content, got rep=%+v", repManual)
	}

	// 5. Pre-injected Mac client block idempotency
	preOut, preRep, ok := executor.ApplyPreInjectedMemoryPack(orig, "<<<VISOR_PROJECT_MEMORY_BEGIN>>>\n规则内容\n<<<VISOR_PROJECT_MEMORY_END>>>", &protocol.MemoryPackReport{
		MatchedFiles: []string{filepath.Join(root, "AGENTS.md")},
	}, protocol.DefaultDispatchPolicy().MemoryPack)
	if !ok || !preRep.Injected || !strings.Contains(preOut, protocol.UserInstructionMarker) {
		t.Fatalf("expected pre-injected memory pack to splice cleanly: ok=%v rep=%+v", ok, preRep)
	}
	preOut2, preRep2, ok2 := executor.ApplyPreInjectedMemoryPack(preOut, "<<<VISOR_PROJECT_MEMORY_BEGIN>>>\n规则内容\n<<<VISOR_PROJECT_MEMORY_END>>>", nil, protocol.DefaultDispatchPolicy().MemoryPack)
	if !ok2 || preRep2.Injected || !preRep2.Deduplicated || preOut2 != preOut {
		t.Fatalf("expected second ApplyPreInjectedMemoryPack to be idempotent: rep=%+v", preRep2)
	}
}

func TestExecuteTaskMemoryPackObservabilityAndRiskyRuleIsolation(t *testing.T) {
	sandbox := t.TempDir()
	projDir := filepath.Join(sandbox, "demo_proj")
	// AGENTS.md mentions "rm -rf" as prose; must NEVER falsely trigger IsRiskyCommand approval gate!
	writeTestFile(t, filepath.Join(projDir, "AGENTS.md"), "# 规范\n严禁在脚本里使用 rm -rf 删除生产目录。\n所有 Go 测试必须加 GOTOOLCHAIN=local。")

	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	// Shell tasks must NOT have markdown injected into their command
	var shellLogs strings.Builder
	st, code, _ := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		RunID:        "run_shell_01",
		Title:        "shell echo",
		Prompt:       "echo ok_shell_clean",
		ExecutorType: protocol.ExecutorShell,
		WorkingDir:   "demo_proj",
	}, executor.Callbacks{
		OnLog:      func(_, chunk string) { shellLogs.WriteString(chunk) },
		OnArtifact: func(_, _, _ string) {},
	})
	if st != protocol.StatusDone || code != 0 || strings.Contains(shellLogs.String(), protocol.MemoryPackLogJSONTag) {
		t.Fatalf("shell task should not inject memory pack: st=%s code=%d logs=%s", st, code, shellLogs.String())
	}

	// Non-shell task (computer_use without vision key/actions) executes memory pack injection + structured log + diag
	approvalCalled := false
	var cuLogs strings.Builder
	// Inject stub screen capture so computer_use fallback succeeds deterministically without touching macOS display
	_, _, _ = runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		TaskID:       "task_mp_1",
		SubTaskID:    "sub_mp_1",
		RunID:        "run_mp_1",
		Title:        "检查页面",
		Prompt:       "请检查当前页面布局是否正常",
		ExecutorType: protocol.ExecutorComputerUse,
		WorkingDir:   "demo_proj",
		SessionReuse: &protocol.SessionReuseDecision{
			Mode:         protocol.SessionModeReused,
			Reused:       true,
			SessionID:    "conv-abc123",
			SessionTitle: "首页布局优化",
			Score:        0.84,
			Threshold:    0.55,
			Label:        "复用自会话「首页布局优化」",
		},
	}, executor.Callbacks{
		OnLog:      func(_, chunk string) { cuLogs.WriteString(chunk) },
		OnArtifact: func(_, _, _ string) {},
		OnNeedApproval: func(_, _, _ string) (bool, error) {
			approvalCalled = true
			return false, nil
		},
	})
	if approvalCalled {
		t.Fatalf("AGENTS.md prose containing rm -rf must NOT falsely trigger approval gate")
	}

	rawLog := cuLogs.String()
	parsedRep := protocol.ExtractMemoryPackReportFromLog(rawLog)
	if parsedRep == nil || !parsedRep.Injected || len(parsedRep.MatchedFiles) != 1 {
		t.Fatalf("expected structured memory pack report in run logs, got %+v\nlogs:\n%s", parsedRep, rawLog)
	}
	if !strings.HasSuffix(parsedRep.MatchedFiles[0], filepath.Join("demo_proj", "AGENTS.md")) {
		t.Fatalf("unexpected matched file: %v", parsedRep.MatchedFiles)
	}
	if !strings.Contains(rawLog, protocol.SessionReuseLogTag) {
		t.Fatalf("expected session reuse log line, got:\n%s", rawLog)
	}

	// Verify diag breadcrumb recorded
	foundDiag := false
	for _, ev := range diag.Snapshot() {
		if ev.Cat == "memory_pack" && ev.Fields != nil && ev.Fields["run_id"] == "run_mp_1" {
			foundDiag = true
			break
		}
	}
	if !foundDiag {
		t.Fatalf("expected diag breadcrumb for memory_pack run_mp_1")
	}
}
