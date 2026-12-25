package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const (
	fakeCodexThread   = "019a0000-0000-7000-8000-000000000001"
	fakeMissingThread = "019a0000-0000-7000-8000-000000000002"
)

func fakeCodexSetup(t *testing.T, scenario string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("CODEX_HOME", filepath.Join(dir, "codex-home"))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("VISOR_CODEX_TRANSPORT", "")
	t.Setenv("CODEX_THREAD_ID", "foreign-codex")
	t.Setenv("CLAUDE_CODE_MESSAGING_TOKEN", "synthetic")
	t.Setenv("ANTIGRAVITY_PARENT", "foreign-agy")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("VISOR_FAKE_SCENARIO", scenario)
	t.Setenv("VISOR_FAKE_TRACE", filepath.Join(dir, "trace.jsonl"))
	installFakeAgent(t, dir, "codex")
	return dir
}

func installFakeAgent(t *testing.T, dir, name string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quoted := "'" + strings.ReplaceAll(executable, "'", "'\\''") + "'"
	script := "#!/bin/sh\nexec " + quoted + " -test.run='^TestCodexFakeAgent$' -- " + name + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}

type fakeCodexRecord struct {
	Agent, Kind, Cwd string
	Args             []string
	Frame            json.RawMessage
	Env              map[string]string
}

func fakeCodexTrace(t *testing.T) []fakeCodexRecord {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("VISOR_FAKE_TRACE"))
	if err != nil {
		t.Fatal(err)
	}
	var records []fakeCodexRecord
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var record fakeCodexRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
	}
	return records
}

// TestCodexFakeAgent runs only in a subprocess launched through a temp-directory wrapper.
func TestCodexFakeAgent(t *testing.T) {
	separator := slices.Index(os.Args, "--")
	if separator < 0 || len(os.Args) < separator+3 || os.Getenv("VISOR_FAKE_TRACE") == "" {
		return
	}
	agent, args := os.Args[separator+1], os.Args[separator+2:]
	scenario := os.Getenv("VISOR_FAKE_SCENARIO")
	file, err := os.OpenFile(os.Getenv("VISOR_FAKE_TRACE"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(2)
	}
	trace := json.NewEncoder(file)
	cwd, _ := os.Getwd()
	env := make(map[string]string)
	for _, key := range []string{"CODEX_HOME", "CODEX_THREAD_ID", "CLAUDE_CODE_MESSAGING_TOKEN", "ANTIGRAVITY_PARENT", "AGY_CLI_DISABLE_AUTO_UPDATE", "GOOGLE_CLOUD_PROJECT", "GEMINI_API_KEY", "AGY_ACP_PARENT"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
	_ = trace.Encode(fakeCodexRecord{Agent: agent, Kind: "launch", Cwd: cwd, Args: args, Env: env})
	send := func(frame any) { _ = json.NewEncoder(os.Stdout).Encode(frame) }
	if agent == "agy" {
		timeoutIndex := slices.Index(args, "--print-timeout")
		if timeoutIndex < 0 || timeoutIndex+1 >= len(args) {
			os.Exit(2)
		}
		reply := "Gemini 验收摘要"
		if args[timeoutIndex+1] == "4m" {
			reply = "Gemini 工程规格"
		}
		fmt.Fprintln(os.Stderr, "⚠ Model produced invalid output.")
		send(map[string]any{"event": "result", "result": map[string]string{"status": "SUCCESS", "response": reply}})
		os.Exit(0)
	}
	if args[0] == "exec" {
		if scenario == "legacy" {
			fmt.Println("session id:", fakeCodexThread)
			fmt.Println("旧版文本结果")
			os.Exit(0)
		}
		if scenario == "idle" {
			_, _ = bufio.NewReader(os.Stdin).ReadByte()
			time.Sleep(20 * time.Second)
			os.Exit(2)
		}
		send(map[string]string{"type": "thread.started", "thread_id": fakeCodexThread})
		if scenario == "cli-failure" {
			send(map[string]any{"type": "turn.failed", "error": map[string]string{"message": "fake CLI failure"}})
			os.Exit(0)
		}
		if scenario == "cli-no-terminal" {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "fake stderr")
		send(map[string]any{"type": "item.started", "item": map[string]any{"type": "command_execution", "id": "cmd", "command": "go test"}})
		send(map[string]any{"type": "item.completed", "item": map[string]any{"type": "command_execution", "id": "cmd", "exit_code": 7}})
		send(map[string]any{"type": "item.completed", "item": map[string]string{"type": "agent_message", "id": "assistant", "text": "CLI 最终结果"}})
		send(map[string]string{"type": "turn.completed"})
		os.Exit(0)
	}

	var turn int
	turnID := func() string { return fmt.Sprintf("turn-%d", turn) }
	notify := func(method string, params map[string]any) {
		params["threadId"] = fakeCodexThread
		if _, exists := params["turn"]; !exists {
			params["turnId"] = turnID()
		}
		send(map[string]any{"method": method, "params": params})
	}
	reverse := func(id any, method string, params map[string]any) {
		params["threadId"], params["turnId"] = fakeCodexThread, turnID()
		send(map[string]any{"id": id, "method": method, "params": params})
	}
	finish := func(status string) {
		notify("turn/completed", map[string]any{"turn": map[string]string{"id": turnID(), "status": status}})
	}

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 4096), 1<<20)
	for in.Scan() {
		raw := json.RawMessage(in.Bytes())
		_ = trace.Encode(fakeCodexRecord{Agent: agent, Kind: "rpc", Frame: raw})
		var frame codexRPCFrame
		if json.Unmarshal(raw, &frame) != nil {
			os.Exit(3)
		}
		reply := func(result any) { send(map[string]any{"id": frame.ID, "result": result}) }
		switch frame.Method {
		case "initialize":
			if scenario == "fallback" {
				send(map[string]any{"id": frame.ID, "error": map[string]any{"code": -32601, "message": "app-server unsupported"}})
				break
			}
			if scenario == "handshake-timeout" {
				break
			}
			reply(map[string]string{"userAgent": "fake-codex/0.175.0"})
		case "thread/resume":
			if scenario == "resume-missing" || scenario == "thread-failure" {
				message := "thread not found"
				if scenario == "thread-failure" {
					message = "configuration rejected"
				}
				send(map[string]any{"id": frame.ID, "error": map[string]any{"code": -32602, "message": message}})
				break
			}
			fallthrough
		case "thread/start":
			reply(map[string]any{"thread": map[string]string{"id": fakeCodexThread}})
		case "turn/start":
			turn++
			reply(map[string]any{"turn": map[string]string{"id": turnID(), "status": "inProgress"}})
			notify("turn/started", map[string]any{"turn": map[string]string{"id": turnID(), "status": "inProgress"}})
			switch scenario {
			case "interactive":
				reverse("approval", "item/commandExecution/requestApproval", map[string]any{"command": "fake command"})
				reverse(700, "item/tool/requestUserInput", map[string]any{"questions": []map[string]any{{"id": "color", "header": "颜色", "question": "选哪个？", "options": []map[string]string{{"label": "蓝色"}, {"label": "红色"}}}, {"id": "notes", "question": "备注", "isOther": true}}})
				reverse("permissions", "item/permissions/requestApproval", map[string]any{})
				reverse("dynamic", "item/tool/call", map[string]any{})
				reverse("unknown", "attestation/generate", map[string]any{})
			case "plan":
				reverse("approval", "item/commandExecution/requestApproval", map[string]any{"command": "fake command"})
				reverse("file", "item/fileChange/requestApproval", map[string]any{"reason": "fake file approval"})
			case "cancel":
				// Wait for turn/interrupt.
			case "turn-failure":
				notify("error", map[string]any{"error": map[string]string{"message": "fake terminal error"}, "willRetry": false})
				finish("failed")
			default:
				notify("item/started", map[string]any{"item": map[string]string{"type": "commandExecution", "id": "cmd", "command": "go test"}})
				notify("item/completed", map[string]any{"item": map[string]any{"type": "commandExecution", "id": "cmd", "exitCode": 3}})
				notify("error", map[string]any{"error": map[string]string{"message": "fake transient"}, "willRetry": true})
				notify("item/agentMessage/delta", map[string]any{"itemId": "assistant", "delta": "第一"})
				notify("item/agentMessage/delta", map[string]any{"itemId": "assistant", "delta": "行\n/summary 下一行"})
				notify("item/completed", map[string]any{"item": map[string]string{"type": "agentMessage", "id": "assistant", "text": "第一行\n/summary 下一行"}})
				finish("completed")
			}
		case "turn/steer":
			reply(map[string]string{"turnId": turnID()})
		case "turn/interrupt":
			reply(map[string]any{})
			finish("interrupted")
		case "":
			if string(frame.ID) == "700" || string(frame.ID) == `"file"` {
				finish("completed")
			}
		}
	}
	os.Exit(0)
}

func rpcRecords(t *testing.T, method string) []codexRPCFrame {
	t.Helper()
	var frames []codexRPCFrame
	for _, r := range fakeCodexTrace(t) {
		if r.Kind != "rpc" {
			continue
		}
		var frame codexRPCFrame
		if err := json.Unmarshal(r.Frame, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Method == method {
			frames = append(frames, frame)
		}
	}
	return frames
}

func waitCodexState(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Codex state")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCodexAppServerStreamingMemorySessionPool(t *testing.T) {
	dir := fakeCodexSetup(t, "success")
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.CodexAppServer.Close()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("项目约定：rm -rf 仅用于说明。"), 0600); err != nil {
		t.Fatal(err)
	}
	task := protocol.TaskDispatchPayload{
		AgentTool: protocol.ToolCodex, ExecutorType: protocol.ExecutorCLI, ProjectID: "test-project",
		WorkingDir: dir, Prompt: "修改项目", Model: "gpt-test", Effort: "xhigh", Mode: "accept-edits",
	}
	var logs strings.Builder
	var bindings []string
	cb := Callbacks{
		OnLog:          func(_, chunk string) { logs.WriteString(chunk) },
		OnSessionBound: func(project, id, tool string) { bindings = append(bindings, project+"/"+id+"/"+tool) },
		OnNeedApproval: func(_, _, _ string) (bool, error) { t.Error("memory triggered risky-command gate"); return false, nil },
	}
	for i := 0; i < 2; i++ {
		status, code, summary := r.ExecuteTask(context.Background(), task, cb)
		if status != protocol.StatusPendingReview || code != 0 || summary != "第一行\n/summary 下一行" {
			t.Fatalf("result %s/%d %q", status, code, summary)
		}
		task.ConversationID = "codex_" + fakeCodexThread
	}
	trace := fakeCodexTrace(t)
	if !slices.Equal(trace[0].Args, []string{"app-server"}) || len(trace[0].Env) != 1 {
		t.Fatalf("unexpected app-server launch: %+v", trace[0])
	}
	gotInit, gotStarted := rpcRecords(t, "initialize"), rpcRecords(t, "initialized")
	if len(gotInit) != 1 || !strings.Contains(string(gotInit[0].Params), `"experimentalApi":true`) || len(gotStarted) != 1 || gotStarted[0].ID != nil {
		t.Fatalf("initialize handshake: %+v %+v", gotInit, gotStarted)
	}
	starts := rpcRecords(t, "thread/start")
	if len(starts) != 1 || len(rpcRecords(t, "thread/resume")) != 0 {
		t.Fatal("expected pooled app-server and thread")
	}
	for _, term := range []string{`"developerInstructions"`, "rm -rf", `"approvalPolicy":"on-request"`, `"sandbox":"workspace-write"`, `"model":"gpt-test"`} {
		if !strings.Contains(string(starts[0].Params), term) {
			t.Errorf("thread/start missing %s", term)
		}
	}
	for _, turn := range rpcRecords(t, "turn/start") {
		p := string(turn.Params)
		if strings.Contains(p, "rm -rf") || strings.Contains(p, "VISOR_PROJECT_MEMORY") || !strings.Contains(p, `"text":"修改项目"`) || !strings.Contains(p, `"effort":"xhigh"`) {
			t.Errorf("unexpected turn request: %s", p)
		}
	}
	if len(bindings) != 2 || bindings[0] != "test-project/codex_"+fakeCodexThread+"/codex" {
		t.Fatalf("bindings: %v", bindings)
	}
	for _, term := range []string{"[MemoryPack]", "[MemoryPackJSON]", "Step 1: 执行命令", "Command exited with code 3", "正在自动重试", "第一行\n", "/summary 下一行\n"} {
		if !strings.Contains(logs.String(), term) {
			t.Errorf("missing %q in logs", term)
		}
	}
}

func TestCodexAppServerResumeRecovery(t *testing.T) {
	for _, scenario := range []string{"resume-missing", "thread-failure", "turn-failure", "force-new"} {
		t.Run(scenario, func(t *testing.T) {
			dir := fakeCodexSetup(t, scenario)
			r := &Runner{}
			defer r.CodexAppServer.Close()
			requestedThread := fakeMissingThread
			if scenario == "turn-failure" {
				requestedThread = fakeCodexThread
			}
			task := protocol.TaskDispatchPayload{ConversationID: requestedThread, ForceNewSession: scenario == "force-new"}
			status, _, summary, id := r.runCodex(context.Background(), dir, task, "", "", "user", Callbacks{})
			if scenario == "thread-failure" || scenario == "turn-failure" {
				if status != protocol.StatusFailed || !strings.Contains(summary, "fake terminal error") && !strings.Contains(summary, "configuration rejected") {
					t.Fatalf("expected non-replayed failure, got %s, %q", status, summary)
				}
				if len(rpcRecords(t, "thread/start")) != 0 {
					t.Fatal("unexpected new thread for unrelated failure")
				}
				for _, record := range fakeCodexTrace(t) {
					if record.Kind == "launch" && record.Args[0] == "exec" {
						t.Fatal("unexpected CLI replay after handshake")
					}
				}
			} else {
				if status != protocol.StatusPendingReview || id != "codex_"+fakeCodexThread || len(rpcRecords(t, "thread/start")) != 1 {
					t.Fatalf("expected one new thread, got %s/%s", status, id)
				}
			}
			resumes := rpcRecords(t, "thread/resume")
			if scenario == "force-new" {
				if len(resumes) != 0 {
					t.Fatal("ForceNewSession resumed")
				}
			} else if len(resumes) != 1 || !strings.Contains(string(resumes[0].Params), requestedThread) {
				t.Fatal("expected one resume with raw thread ID")
			}
		})
	}
}

func TestCodexAppServerInteractiveAndSteering(t *testing.T) {
	for _, scenario := range []string{"interactive", "plan"} {
		t.Run(scenario, func(t *testing.T) {
			dir := fakeCodexSetup(t, scenario)
			r, err := NewRunner(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.CodexAppServer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			id := "codex_" + fakeCodexThread
			task := protocol.TaskDispatchPayload{AgentTool: protocol.ToolCodex, WorkingDir: dir, Prompt: "实现功能", Title: "fake"}
			if scenario == "plan" {
				task.Mode = "plan"
			}
			response := make(chan string, 1)
			go func() {
				status, code, summary := r.ExecuteTask(ctx, task, Callbacks{OnLog: func(_, _ string) {}})
				response <- fmt.Sprintf("%s/%d/%s", status, code, summary)
			}()
			waitQuestion := func(header string) {
				waitCodexState(t, func() bool {
					tasks := r.CodexAppServer.LocalTasksSnapshot()
					return len(tasks) == 1 && tasks[0].ID == id && tasks[0].IsBlocked &&
						len(tasks[0].PendingQuestions) > 0 && tasks[0].PendingQuestions[0].Header == header
				})
			}
			if scenario == "plan" {
				waitQuestion("Codex 审批")
				if state := r.CodexAppServer.LocalTasksSnapshot()[0]; state.BlockedType != protocol.BlockerWaitingApproval {
					t.Fatalf("incorrect blocker: %+v", state)
				}
				if got := rpcRecords(t, "thread/start"); !strings.Contains(string(got[0].Params), `"sandbox":"read-only"`) {
					t.Fatal("plan did not use read-only")
				}
				resp, _ := r.CodexAppServer.AnswerPendingQuestion(id, protocol.AgyConvAnswerReqPayload{Answers: []protocol.PendingQuestionAnswer{{SelectedOptions: []string{"本会话允许"}}}})
				if !resp.Delivered || resp.Method != "codex_app_server" {
					t.Fatalf("approval failed: %+v", resp)
				}
				waitCodexState(t, func() bool {
					state := r.CodexAppServer.LocalTasksSnapshot()
					return len(state) == 1 && len(state[0].PendingQuestions) == 1 && state[0].PendingQuestions[0].Question == "fake file approval"
				})
				replyTask := task
				replyTask.ConversationID, replyTask.SourceLabel = id, "决策卡片回复"
				replyTask.Prompt = "Q1: previous approval\nA1: 拒绝"
				if status, _, _ := r.ExecuteTask(ctx, replyTask, Callbacks{OnLog: func(_, _ string) {}}); status != protocol.StatusFailed {
					t.Fatal("a stale decision answered the current approval")
				}
				replyTask.Prompt = "Q1: fake file approval\nA1: 拒绝"
				if status, code, summary := r.ExecuteTask(ctx, replyTask, Callbacks{OnLog: func(_, _ string) {}}); status != protocol.StatusPendingReview || code != 0 {
					t.Fatalf("legacy decision dispatch failed: %s/%d %q", status, code, summary)
				}
			} else {
				waitQuestion("颜色")
				// A follow-up uses the normal Runner entry point while the original task owns the workdir lock.
				followUp := task
				followUp.ConversationID, followUp.Prompt = id, "先检查边界"
				status, code, summary := r.ExecuteTask(ctx, followUp, Callbacks{OnLog: func(_, _ string) {}})
				if status != protocol.StatusPendingReview || code != 0 || !strings.Contains(summary, "纠偏") {
					t.Fatalf("steer failed: %s/%d %q", status, code, summary)
				}
				steers := rpcRecords(t, "turn/steer")
				if len(steers) != 1 || !strings.Contains(string(steers[0].Params), `"expectedTurnId":"turn-1"`) ||
					!strings.Contains(string(steers[0].Params), "先检查边界") {
					t.Fatalf("incorrect steer request: %+v", steers)
				}
				req := protocol.AgyConvAnswerReqPayload{Answers: []protocol.PendingQuestionAnswer{
					{SelectedIndices: []int{1}}, {QuestionIndex: 1, OtherText: "说明"},
				}}
				if resp, handled := r.CodexAppServer.AnswerPendingQuestion(id, req); !handled || !resp.Delivered || resp.Method != "codex_app_server" {
					t.Fatalf("question response failed: %+v", resp)
				}
			}
			select {
			case got := <-response:
				if !strings.HasPrefix(got, protocol.StatusPendingReview+"/0/") {
					t.Fatal(got)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if state := r.CodexAppServer.LocalTasksSnapshot(); len(state) != 1 || state[0].Blocked || state[0].Status != "idle" {
				t.Fatalf("question remained after completion: %+v", state)
			}
			replies := make(map[string]string)
			for _, frame := range rpcRecords(t, "") {
				replies[string(frame.ID)] = string(frame.Result)
				if frame.Error != nil {
					replies[string(frame.ID)] = fmt.Sprintf("error:%d", frame.Error.Code)
				}
			}
			want := map[string]string{`"approval"`: `{"decision":"acceptForSession"}`, `"file"`: `{"decision":"decline"}`}
			if scenario == "interactive" {
				want = map[string]string{`"approval"`: `{"decision":"accept"}`, "700": `{"answers":{"color":{"answers":["红色"]},"notes":{"answers":["说明"]}}}`,
					`"permissions"`: `{"permissions":{},"scope":"turn"}`, `"unknown"`: "error:-32601"}
				if !strings.Contains(replies[`"dynamic"`], `"success":false`) {
					t.Error("dynamic tool request not rejected")
				}
			}
			for id, expected := range want {
				if replies[id] != expected {
					t.Errorf("server request %s: got %q, want %q", id, replies[id], expected)
				}
			}
		})
	}
}

func TestCodexAppServerInterrupt(t *testing.T) {
	dir := fakeCodexSetup(t, "cancel")
	r := &Runner{}
	defer r.CodexAppServer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan string, 1)
	var started = make(chan struct{}, 1)
	r.CodexAppServer.SetStateChangeCallback(func() {
		select {
		case started <- struct{}{}:
		default:
		}
	})
	go func() {
		status, code, _, _ := r.runCodex(ctx, dir, protocol.TaskDispatchPayload{}, "", "", "user", Callbacks{})
		done <- fmt.Sprintf("%s/%d", status, code)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Codex failed to bind")
	}
	waitCodexState(t, func() bool { return len(rpcRecords(t, "turn/start")) == 1 })
	cancel()
	select {
	case result := <-done:
		if result != protocol.StatusCancelled+"/130" {
			t.Fatal(result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel stalled")
	}
	calls := rpcRecords(t, "turn/interrupt")
	if len(calls) != 1 || !strings.Contains(string(calls[0].Params), `"turnId":"turn-1"`) {
		t.Fatalf("expected graceful interrupt: %+v", calls)
	}
	if state := r.CodexAppServer.LocalTasksSnapshot(); len(state) != 0 {
		t.Fatalf("cancelled app-server remained in pool: %+v", state)
	}
}
