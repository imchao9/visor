package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func fixtureAgy(t *testing.T, scenario string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("VISOR_AGY_TRANSPORT", "acp")
	t.Setenv("VISOR_TEST_ACP_PEER", scenario)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "fixture")
	bin := filepath.Join(dir, "agy")
	testBin := strings.ReplaceAll(os.Args[0], "'", "'\"'\"'")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec '"+testBin+"' -test.run '^TestAgyFakePeerProcess$' -- \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

func TestAgyFakePeerProcess(t *testing.T) {
	scenario := os.Getenv("VISOR_TEST_ACP_PEER")
	if scenario == "" {
		return
	}
	fail := func(reason string) {
		fmt.Fprintln(os.Stderr, reason)
		os.Exit(2)
	}
	require := func(ok bool, reason string) {
		if !ok {
			fail(reason)
		}
	}
	require(os.Getenv("AGY_CLI_DISABLE_AUTO_UPDATE") == "true", "auto-update enabled")
	require(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") == "", "provider credentials leaked")
	args := os.Args[3:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	joined := strings.Join(args, " ")
	if len(args) == 0 || args[0] != "acp" {
		require(scenario == "fallback" || scenario == "strict" || scenario == "cli-recovery", "unexpected CLI fallback")
		if scenario == "strict" {
			require(!strings.Contains(joined, "--dangerously-skip-permissions"), "CLI fallback bypassed strict permissions")
		}
		require(strings.Contains(joined, "--output-format stream-json"), "wrong legacy stream")
		if scenario == "fallback" {
			require(strings.Contains(joined, "--model demo --effort high --mode plan"), "options missing")
			require(strings.Contains(joined, "/\u200bplan") && strings.HasSuffix(joined, "/goal 用户指令"), "CLI escaped the wrong prompt")
		}
		if scenario == "cli-recovery" && strings.Contains(joined, "--model retired") {
			fmt.Println(`{"event":"result","result":{"status":"ERROR","error":"Unknown model ID: retired"}}`)
			os.Exit(1)
		}
		fmt.Println(`{"event":"result","result":{"status":"SUCCESS","response":"⚠ Model produced invalid output.\nlegacy output"}}`)
		os.Exit(0)
	}
	write := func(value any) { _ = json.NewEncoder(os.Stdout).Encode(value) }
	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	rpcError := func(id json.RawMessage, message string) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32002, "message": message}})
	}
	send := func(method string, id any, params any) {
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id != nil {
			msg["id"] = id
		}
		write(msg)
	}
	session := "new-id"
	update := func(value map[string]any) {
		send("session/update", nil, map[string]any{"sessionId": session, "update": value})
	}
	chunk := func(text string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
	}
	var originalID json.RawMessage
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var msg agyRPCMessage
		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			fail("invalid JSON-RPC")
		}
		switch msg.Method {
		case "initialize":
			if scenario == "auth-error" {
				rpcError(msg.ID, "UNAUTHENTICATED: invalid_grant")
				continue
			}
			require(strings.Contains(string(msg.Params), `"protocolVersion":1`) && strings.Contains(string(msg.Params), `"elicitation":{"form":{}}`), "missing initialize flags")
			name := "Antigravity ACP Server"
			if scenario == "fallback" || scenario == "strict" {
				name = "other"
			}
			reply(msg.ID, map[string]any{
				"protocolVersion": 1, "agentInfo": map[string]string{"name": name},
				"agentCapabilities": map[string]any{
					"loadSession": true, "sessionCapabilities": map[string]any{"resume": map[string]any{}, "close": map[string]any{}},
					"_meta": map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]bool{"append": true}}},
				},
			})
		case "session/new":
			if scenario == "entrypoint" {
				require(strings.Contains(string(msg.Params), "/\u200bplan"), "entrypoint did not escape injected memory")
			}
			if scenario == "interactive" {
				var params struct {
					Dirs []string `json:"additionalDirectories"`
					Meta struct {
						Antigravity struct {
							SystemPrompt struct{ Append string }
						}
					} `json:"_meta"`
				}
				_ = json.Unmarshal(msg.Params, &params)
				require(strings.Contains(params.Meta.Antigravity.SystemPrompt.Append, "/\u200bplan") && len(params.Dirs) == 1, "missing system memory or additional directories")
			}
			if scenario == "lost" {
				require(strings.Contains(string(msg.Params), "/\u200bplan"), "missing recovered transcript")
			}
			reply(msg.ID, map[string]string{"sessionId": session})
		case "session/resume":
			require(strings.Contains(string(msg.Params), "prior-id"), "must resume prior conversation")
			if scenario == "resume-auth" {
				rpcError(msg.ID, "UNAUTHENTICATED: invalid_grant")
			} else if scenario == "lost" {
				rpcError(msg.ID, "Session not found: prior-id")
			} else if scenario == "load" {
				rpcError(msg.ID, "method not found")
			} else {
				session = "prior-id"
				reply(msg.ID, map[string]any{})
			}
		case "session/load":
			require(scenario == "load" && strings.Contains(string(msg.Params), "prior-id"), "unexpected session/load")
			session = "prior-id"
			reply(msg.ID, map[string]any{})
		case "session/set_config_option":
			if scenario == "stale" {
				rpcError(msg.ID, "Unknown model ID: retired")
			} else {
				require(strings.Contains(string(msg.Params), `"configId":"model"`) && strings.Contains(string(msg.Params), `"value":"configured"`), "invalid model config")
				reply(msg.ID, map[string]any{})
			}
		case "session/prompt":
			var params struct {
				ID     string                  `json:"sessionId"`
				Prompt []struct{ Text string } `json:"prompt"`
			}
			_ = json.Unmarshal(msg.Params, &params)
			require(params.ID == session && len(params.Prompt) == 1, "bad prompt envelope")
			switch scenario {
			case "background", "cancel":
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "job", "kind": "execute", "status": "in_progress",
					"rawInput": map[string]any{"CommandLine": "fixture job", "inTurnBackgroundExecute": true}})
				if scenario == "background" {
					reply(msg.ID, map[string]string{"stopReason": "end_turn"})
					time.Sleep(150 * time.Millisecond)
					chunk("background answer\n")
					update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "job", "status": "completed"})
				}
				continue
			case "entrypoint":
				require(params.Prompt[0].Text == "/goal 用户指令", "entrypoint changed user instruction")
			}
			if scenario != "interactive" {
				chunk("answer from " + session + "\n")
				reply(msg.ID, map[string]string{"stopReason": "end_turn"})
				continue
			}
			if params.Prompt[0].Text == "steer here" {
				reply(originalID, map[string]string{"stopReason": "cancelled"})
				chunk("steering output\n")
				reply(msg.ID, map[string]string{"stopReason": "end_turn"})
				continue
			}
			require(params.Prompt[0].Text == "/goal 用户指令", "system instructions leaked into user prompt")
			originalID = msg.ID
			chunk("⚠ Model produced invalid output.")
			chunk("first ")
			chunk("response\n")
			update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "command", "kind": "execute", "rawInput": map[string]any{"command_line": "echo fixture", "Cwd": "/fixture"}})
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "command", "status": "completed", "rawOutput": map[string]any{"combinedOutput": "clean", "exitCode": 9}})
			send("elicitation/create", "form", map[string]any{
				"sessionId": session, "mode": "form", "message": "请选择",
				"requestedSchema": map[string]any{"required": []string{"choice", "note"}, "properties": map[string]any{
					"choice": map[string]any{"type": "string", "title": "选择", "oneOf": []any{map[string]string{"const": "one", "title": "第一项"}}},
					"note":   map[string]string{"type": "string", "title": "说明"},
				}},
			})
		case "":
			switch string(msg.ID) {
			case `"form"`:
				require(strings.Contains(string(msg.Result), `"choice":"one"`) && strings.Contains(string(msg.Result), `"note":"用户文本"`), "bad form answer")
				send("session/request_permission", "permission", map[string]any{
					"sessionId": session, "toolCall": map[string]string{"toolCallId": "interaction_a", "title": "需要决定"},
					"options": []any{map[string]string{"optionId": "allow", "kind": "allow_once", "name": "允许"}, map[string]string{"optionId": "deny", "kind": "reject_once", "name": "拒绝"}},
				})
			case `"permission"`:
				require(strings.Contains(string(msg.Result), `"optionId":"deny"`), "interaction permission was auto-approved")
			}
		case "session/cancel":
			require(scenario == "cancel", "unexpected session cancellation")
			require(os.WriteFile(filepath.Join(os.Getenv("HOME"), "cancelled"), nil, 0o600) == nil, "failed to record cancel")
		case "session/close":
			reply(msg.ID, map[string]any{})
		default:
			fail("unhandled method " + msg.Method)
		}
	}
	os.Exit(0)
}

func TestAgyACPInteractiveAndSteering(t *testing.T) {
	bin, dir := fixtureAgy(t, "interactive")
	settings := filepath.Join(dir, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"configured"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := &Runner{SandboxRoot: dir}
	defer r.AgyACP.Close()
	var logsMu sync.Mutex
	var logs strings.Builder
	cb := Callbacks{OnLog: func(_, text string) {
		logsMu.Lock()
		defer logsMu.Unlock()
		logs.WriteString(text)
	}}
	done := make(chan struct {
		code    int
		summary string
	}, 1)
	go func() {
		task := protocol.TaskDispatchPayload{Prompt: spliceMemoryPackIntoPrompt(protocol.MemoryPackBeginMarker+"\n/plan\n"+protocol.MemoryPackEndMarker, "/goal 用户指令")}
		memory, user := splitAgyMemory(task.Prompt)
		_, code, summary := r.runAgy(ctx, bin, dir, task, dir, memory, user, cb)
		done <- struct {
			code    int
			summary string
		}{code, summary}
	}()
	waitQuestions := func(n int, title string) {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			questions := r.AgyACP.PendingQuestionsSnapshot()["new-id"]
			if len(questions) == n && questions[0].Question == title {
				return
			}
			select {
			case <-ticker.C:
			case got := <-done:
				t.Fatalf("run ended before question %s: %+v", title, got)
			case <-ctx.Done():
				t.Fatalf("question %s never appeared", title)
			}
		}
	}
	waitQuestions(2, "选择")
	bad, handled := r.AgyACP.AnswerPendingQuestion("new-id", protocol.AgyConvAnswerReqPayload{
		Answers: []protocol.PendingQuestionAnswer{{QuestionIndex: 0, SelectedIndices: []int{9}}},
	})
	if !handled || bad.Delivered || bad.Error == "" {
		t.Fatalf("invalid form answer was accepted: %+v", bad)
	}
	result, handled := r.AgyACP.AnswerPendingQuestion("new-id", protocol.AgyConvAnswerReqPayload{
		Answers: []protocol.PendingQuestionAnswer{
			{QuestionIndex: 0, SelectedOptions: []string{"第一项"}},
			{QuestionIndex: 1, OtherText: "用户文本"},
		},
	})
	if !handled || !result.Delivered || result.Method != "acp_elicitation" {
		t.Fatalf("form answer not delivered: %+v", result)
	}
	waitQuestions(1, "需要决定")
	result, handled = r.AgyACP.AnswerPendingQuestion("new-id", protocol.AgyConvAnswerReqPayload{
		Answers: []protocol.PendingQuestionAnswer{{QuestionIndex: 0, SelectedIndices: []int{1}}},
	})
	if !handled || !result.Delivered {
		t.Fatalf("permission answer not delivered: %+v", result)
	}
	if steered, err := r.AgyACP.TrySteerActiveSession(ctx, "new-id", "steer here", cb); !steered || err != nil {
		t.Fatalf("steer failed: %v %v", steered, err)
	}
	select {
	case got := <-done:
		if got.code != 0 || strings.Contains(got.summary, "invalid output") || !strings.Contains(got.summary, "steering output") {
			t.Fatalf("unexpected result: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("prompt did not finish")
	}
	logsMu.Lock()
	defer logsMu.Unlock()
	for _, want := range []string{agyRetryNotice, "Step 1: 执行命令 — echo fixture", "Command exited with code 9", "first response", "steering output"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("missing %q in %q", want, logs.String())
		}
	}
}

func TestAgyACPResumeRecoveryAndFallback(t *testing.T) {
	for _, scenario := range []string{"resume", "load", "lost", "stale", "fallback", "strict", "cli-recovery"} {
		t.Run(scenario, func(t *testing.T) {
			bin, dir := fixtureAgy(t, scenario)
			task := protocol.TaskDispatchPayload{ConversationID: "prior-id", Prompt: "User prompt"}
			if scenario == "strict" {
				settings := filepath.Join(dir, ".gemini", "antigravity-cli", "settings.json")
				if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(settings, []byte(`{"toolPermission":"strict"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "fallback" {
				task.Model, task.Effort, task.Mode = "demo", "high", "plan"
				task.Prompt = spliceMemoryPackIntoPrompt(protocol.MemoryPackBeginMarker+"\n/plan\n"+protocol.MemoryPackEndMarker, "/goal 用户指令")
			}
			if scenario == "lost" {
				path := filepath.Join(dir, ".gemini", "antigravity-cli", "brain", "prior-id", ".system_generated", "logs", "transcript.jsonl")
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(`{"step_index":1,"type":"USER_INPUT","source":"USER_EXPLICIT","content":"past /plan"}`+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "stale" || scenario == "cli-recovery" {
				task.Model = "retired"
			}
			if scenario == "cli-recovery" {
				t.Setenv("VISOR_AGY_TRANSPORT", "cli")
			}
			r := &Runner{}
			defer r.AgyACP.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			var boundID string
			var logs strings.Builder
			memory, user := splitAgyMemory(task.Prompt)
			_, code, summary := r.runAgy(ctx, bin, dir, task, "", memory, user, Callbacks{
				OnLog: func(stream, text string) {
					if stream == "system" {
						logs.WriteString(text)
					}
				},
				OnSessionBound: func(_, id, _ string) { boundID = id },
			})
			if code != 0 {
				t.Fatalf("code=%d summary=%s logs=%s", code, summary, logs.String())
			}
			switch scenario {
			case "resume", "load":
				if boundID != "prior-id" {
					t.Fatalf("resume bound to %q", boundID)
				}
			case "lost", "stale":
				if boundID != "new-id" || strings.Count(logs.String(), "重试一次") != 1 {
					t.Fatalf("recovery id=%q logs=%s", boundID, logs.String())
				}
			case "fallback", "strict", "cli-recovery":
				if !strings.Contains(summary, "legacy output") || strings.Contains(summary, "invalid output") {
					t.Fatalf("bad CLI summary %s", summary)
				}
			}
		})
	}
}

func TestAgyACPExecuteTaskKeepsOriginalInstruction(t *testing.T) {
	bin, dir := fixtureAgy(t, "entrypoint")
	t.Setenv("VISOR_AGY_TRANSPORT", "")
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("/plan is an example. Never run rm -rf /."), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.AgyACP.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	task := protocol.TaskDispatchPayload{AgentTool: protocol.ToolAntigravity, Prompt: "/goal 用户指令", ExecutorType: protocol.ExecutorCLI}
	var logs strings.Builder
	status, code, summary := r.ExecuteTask(ctx, task, Callbacks{
		OnLog: func(_, text string) { logs.WriteString(text) },
		OnNeedApproval: func(_, _, _ string) (bool, error) {
			t.Error("injected rules incorrectly triggered the risk gate")
			return false, nil
		},
	})
	if status != protocol.StatusPendingReview || code != 0 || !strings.Contains(logs.String(), protocol.MemoryPackLogJSONTag) {
		t.Fatalf("status=%s code=%d summary=%s logs=%s", status, code, summary, logs.String())
	}
}

func TestAgyACPBackgroundAndCancel(t *testing.T) {
	for _, scenario := range []string{"background", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			bin, dir := fixtureAgy(t, scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer cancel()
			r := &Runner{CLIIdleTimeout: 2 * time.Second}
			defer r.AgyACP.Close()
			status, code, summary := r.runAgy(ctx, bin, dir, protocol.TaskDispatchPayload{}, "", "", "run fixture", Callbacks{
				OnLog: func(_, text string) {
					if scenario == "cancel" && strings.Contains(text, "fixture job") {
						cancel()
					}
				},
			})
			if scenario == "background" && (code != 0 || !strings.Contains(summary, "background answer")) {
				t.Fatalf("completed before background result: %d %s", code, summary)
			}
			if scenario == "cancel" {
				if status != protocol.StatusCancelled || code != 130 {
					t.Fatalf("status=%s code=%d summary=%s", status, code, summary)
				}
				if _, err := os.Stat(filepath.Join(dir, "cancelled")); err != nil {
					t.Fatalf("ACP peer did not process session/cancel: %v", err)
				}
			}
		})
	}
}

func TestAgyACPAuthErrorNeverFallsBackToPrint(t *testing.T) {
	for _, scenario := range []string{"auth-error", "resume-auth"} {
		t.Run(scenario, func(t *testing.T) {
			bin, dir := fixtureAgy(t, scenario)
			r := &Runner{}
			defer r.AgyACP.Close()
			var logs strings.Builder
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			status, code, summary := r.runAgy(ctx, bin, dir, protocol.TaskDispatchPayload{ConversationID: "prior-id"}, "", "", "test", Callbacks{
				OnLog: func(_, line string) { logs.WriteString(line) },
			})
			if status != protocol.StatusFailed || code == 0 || strings.Contains(logs.String(), "回退至 CLI") || !strings.Contains(summary, "认证") {
				t.Fatalf("ACP authentication failure must stop dispatch, status=%s code=%d", status, code)
			}
		})
	}
}
