package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const ompFixtureID = "00000000-0000-4000-8000-000000000001"
const ompFixtureModel = "google-ai-ultra/gemini-4-neon"

func fixtureOMP(t *testing.T, scenario string) (bin, cwd, trace string) {
	t.Helper()
	cwd = t.TempDir()
	bin = filepath.Join(cwd, "omp")
	trace = filepath.Join(cwd, "events")
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISOR_OMP_TEST_BINARY", testBinary)
	t.Setenv("VISOR_OMP_TEST_SCENARIO", scenario)
	t.Setenv("VISOR_OMP_TEST_TRACE", trace)
	t.Setenv("VISOR_OMP_ACP", "1")
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(cwd, "omp-agent"))
	t.Setenv("PATH", cwd+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec \"$VISOR_OMP_TEST_BINARY\" -test.run '^TestOMPProcessFixture$' -- \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, cwd, trace
}

func readOMPFixtureTrace(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOMPProcessFixture(t *testing.T) {
	scenario := os.Getenv("VISOR_OMP_TEST_SCENARIO")
	if scenario == "" {
		return
	}
	trace, err := os.OpenFile(os.Getenv("VISOR_OMP_TEST_TRACE"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(2)
	}
	args := os.Args[3:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	_, _ = fmt.Fprintln(trace, strings.Join(args, " "))
	write := func(data any) {
		if json.NewEncoder(os.Stdout).Encode(data) != nil {
			os.Exit(2)
		}
	}
	if len(args) > 0 && args[0] == "-p" {
		for _, arg := range args {
			if arg == "--" {
				// OMP parses @file arguments as literal messages after --.
				os.Exit(2)
			}
		}
		fixtureOMPCLI(scenario, trace, write)
		os.Exit(0)
	}

	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	notify := func(method string, params map[string]any) {
		params["sessionId"] = ompFixtureID
		write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	request := func(method, id string, params map[string]any) {
		params["sessionId"] = ompFixtureID
		write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	}
	var pendingPrompt json.RawMessage
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var frame agyRPCMessage
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			os.Exit(2)
		}
		_, _ = fmt.Fprintln(trace, frame.Method, string(frame.ID), string(frame.Params), string(frame.Result))
		switch frame.Method {
		case "initialize":
			if scenario == "handshake" {
				reply(frame.ID, map[string]any{"protocolVersion": 99})
				continue
			}
			haveResume := scenario != "load"
			reply(frame.ID, map[string]any{
				"protocolVersion": 1,
				"agentInfo":       map[string]string{"name": "omp"},
				"agentCapabilities": map[string]any{
					"loadSession": true, "sessionCapabilities": map[string]any{"resume": haveResume, "close": true},
				},
				"_meta": map[string]any{"steering": map[string]bool{"supported": true}},
			})
		case "session/new", "session/resume", "session/load":
			if scenario == "setup-error" {
				write(map[string]any{"jsonrpc": "2.0", "id": frame.ID, "error": map[string]any{"code": -32603, "message": "fixture setup error"}})
			} else if frame.Method == "session/new" {
				reply(frame.ID, map[string]string{"sessionId": ompFixtureID})
			} else {
				reply(frame.ID, map[string]any{})
			}
		case "session/set_config_option":
			reply(frame.ID, map[string]any{})
		case "session/prompt":
			write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
				"sessionId": "wrong-session",
				"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "wrong session output"}},
			}})
			notify("session/update", map[string]any{
				"update": map[string]any{"sessionUpdate": "tool_call", "kind": "read"},
			})
			notify("session/update", map[string]any{
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "OMP streamed"}},
			})
			switch scenario {
			case "crash":
				os.Exit(2)
			case "interactive":
				pendingPrompt = frame.ID
				request("elicitation/create", "form", map[string]any{
					"mode": "form", "message": "Select an environment",
					"requestedSchema": map[string]any{
						"type": "object", "required": []string{"env"},
						"properties": map[string]any{"env": map[string]any{"type": "string", "enum": []string{"staging", "prod"}}},
					},
				})
			case "cancel":
				pendingPrompt = frame.ID
			default:
				reply(frame.ID, map[string]string{"stopReason": "end_turn"})
			}
		case "_session/steering":
			reply(frame.ID, map[string]string{"outcome": "injected"})
		case "":
			switch string(frame.ID) {
			case `"form"`:
				if !strings.Contains(string(frame.Result), `"env":"staging"`) {
					os.Exit(2)
				}
				request("session/request_permission", "permission", map[string]any{
					"toolCall": map[string]string{"toolCallId": "read-file", "title": "Approve file access"},
					"options": []map[string]string{
						{"optionId": "once", "name": "Allow once", "kind": "allow_once"},
						{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
					},
				})
			case `"permission"`:
				if !strings.Contains(string(frame.Result), `"optionId":"once"`) {
					os.Exit(2)
				}
				reply(pendingPrompt, map[string]string{"stopReason": "end_turn"})
			}
		case "session/cancel":
			reply(pendingPrompt, map[string]string{"stopReason": "cancelled"})
		case "session/close":
			reply(frame.ID, map[string]any{})
		default:
			os.Exit(2)
		}
	}
	os.Exit(0)
}

func fixtureOMPCLI(scenario string, trace io.Writer, write func(any)) {
	// Reading stdin also proves the task prompt is transported independently of CLI flags.
	user, _ := io.ReadAll(os.Stdin)
	_, _ = fmt.Fprintln(trace, "user:", string(user))
	if scenario == "empty-cli" {
		_, _ = fmt.Fprintln(os.Stdout, "non-JSON startup notice")
		return
	}
	for _, event := range []string{
		`{"type":"agent_start"}`,
		`{"type":"message_start","message":{"role":"assistant"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"CLI "}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"streamed"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"CLI streamed"}]}}`,
		`{"type":"agent_end","messages":[{"role":"assistant","stopReason":"stop"}]}`,
	} {
		write(json.RawMessage(event))
		if scenario == "cancel-cli" && strings.Contains(event, "text_delta") {
			// Yield the process after a nonterminal frame until the parent cancels.
			time.Sleep(time.Minute)
		}
	}
}

func TestOMPACPPersistentSessionAndResume(t *testing.T) {
	for _, scenario := range []string{"resume", "load"} {
		t.Run(scenario, func(t *testing.T) {
			bin, cwd, trace := fixtureOMP(t, scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			opts := ompACPOptions{bin: bin, cwd: cwd, memory: "fixture project memory"}
			var manager OMPACPManager
			t.Cleanup(manager.Close)
			var bound []string
			var logs strings.Builder
			cb := Callbacks{
				OnSessionBound: func(project, cid, agent string) {
					bound = append(bound, project+"|"+cid+"|"+agent)
				},
				OnLog: func(_, chunk string) { logs.WriteString(chunk) },
			}
			task := protocol.TaskDispatchPayload{ProjectID: "project", Title: "test", Model: ompFixtureModel, Effort: "high"}
			prompt := ompPrompt("original question", []MaterializedAttachment{{MimeType: "image/png", DataB64: "aW1hZ2U="}})
			for turn := 0; turn < 3; turn++ {
				if turn == 2 {
					// A different startup memory pack reopens the same durable session.
					opts.memory = "updated project memory"
				}
				status, code, summary, err := manager.run(ctx, opts, task, prompt, cb)
				if err != nil || status != protocol.StatusPendingReview || code != 0 || summary != "OMP streamed" {
					t.Fatalf("turn %d: %s %d %q %v", turn, status, code, summary, err)
				}
				task.ConversationID = protocol.OMPConversationPrefix + ompFixtureID
				if got := bound[turn]; got != "project|"+task.ConversationID+"|omp" {
					t.Fatalf("session binding: %q", got)
				}
			}
			events := readOMPFixtureTrace(t, trace)
			for _, want := range []string{"--mode acp --cwd " + cwd, "--append-system-prompt fixture project memory", "session/" + scenario + " ", `"text":"original question"`, `"type":"image"`, `"configId":"model"`, `"value":"` + ompFixtureModel + `"`, `"configId":"thinking"`, `"value":"high"`} {
				if !strings.Contains(events, want) {
					t.Errorf("missing fixture event %q", want)
				}
			}
			if strings.Count(events, "initialize ") != 2 || strings.Count(events, "session/new ") != 1 ||
				strings.Count(events, "session/"+scenario+" ") != 1 || strings.Contains(logs.String(), "wrong session output") {
				t.Fatalf("incorrect process reuse or stream routing")
			}
		})
	}
}

func waitOMPQuestion(t *testing.T, ctx context.Context, manager *OMPACPManager) protocol.LocalAgentTask {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		for _, task := range manager.LocalTasksSnapshot() {
			if len(task.PendingQuestions) > 0 {
				return task
			}
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("timed out waiting for pending OMP question")
		}
	}
}

func TestOMPACPDecisionAndSteering(t *testing.T) {
	bin, cwd, trace := fixtureOMP(t, "interactive")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var manager OMPACPManager
	t.Cleanup(manager.Close)
	done := make(chan error, 1)
	go func() {
		status, code, _, err := manager.run(ctx, ompACPOptions{bin: bin, cwd: cwd}, protocol.TaskDispatchPayload{}, ompPrompt("work", nil), Callbacks{})
		if err == nil && (status != protocol.StatusPendingReview || code != 0) {
			err = fmt.Errorf("status %s exit %d", status, code)
		}
		done <- err
	}()
	card := waitOMPQuestion(t, ctx, &manager)
	if !card.IsBlocked || card.Status != "running" || card.Agent != protocol.ToolOMP || card.Transport != "acp" {
		t.Fatalf("wrong decision card state: %+v", card)
	}
	_, _, _, err := manager.run(ctx, ompACPOptions{bin: bin, cwd: cwd}, protocol.TaskDispatchPayload{ConversationID: card.ID}, ompPrompt("parallel prompt", nil), Callbacks{})
	if !errors.Is(err, errOMPACPBusy) {
		t.Fatalf("concurrent prompt: %v", err)
	}
	handled, err := manager.trySteer(ctx, cwd, protocol.TaskDispatchPayload{ConversationID: card.ID}, "", ompPrompt("steer here", nil))
	if !handled || err != nil {
		t.Fatalf("steering: %v %v", handled, err)
	}
	answer := protocol.AgyConvAnswerReqPayload{
		RequestID: "stale", Answers: []protocol.PendingQuestionAnswer{{QuestionIndex: 0, SelectedOptions: []string{"staging"}}},
	}
	if resp, handled := manager.AnswerPendingQuestion(card.ID, answer); !handled || resp.Delivered || resp.Error == "" {
		t.Fatalf("stale answer: %+v", resp)
	}
	answer.RequestID = card.PendingQuestions[0].RequestID
	if resp, handled := manager.AnswerPendingQuestion(card.ID, answer); !handled || !resp.Delivered || resp.Method != "acp_elicitation" {
		t.Fatalf("form answer: %+v", resp)
	}
	permission := waitOMPQuestion(t, ctx, &manager)
	if permission.PendingQuestions[0].RequestID == answer.RequestID {
		t.Fatal("permission reused the previous card identifier")
	}
	answer.RequestID = permission.PendingQuestions[0].RequestID
	answer.Answers[0].SelectedOptions = []string{"Allow once"}
	if resp, handled := manager.AnswerPendingQuestion(card.ID, answer); !handled || !resp.Delivered {
		t.Fatalf("permission answer: %+v", resp)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if events := readOMPFixtureTrace(t, trace); !strings.Contains(events, "_session/steering ") || !strings.Contains(events, "steer here") {
		t.Fatal("steering was not sent to ACP")
	}
}

func TestOMPACPCancellation(t *testing.T) {
	bin, cwd, trace := fixtureOMP(t, "cancel")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var manager OMPACPManager
	t.Cleanup(manager.Close)
	started := make(chan struct{}, 1)
	done := make(chan string, 1)
	go func() {
		status, _, _, _ := manager.run(ctx, ompACPOptions{bin: bin, cwd: cwd}, protocol.TaskDispatchPayload{}, ompPrompt("work", nil), Callbacks{
			OnLog: func(_, chunk string) {
				if chunk == "OMP streamed" {
					started <- struct{}{}
				}
			},
		})
		done <- status
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case status := <-done:
		if status != protocol.StatusCancelled {
			t.Fatalf("cancelled run status = %s", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not release the run")
	}
	if events := readOMPFixtureTrace(t, trace); !strings.Contains(events, "session/cancel ") || !strings.Contains(events, "session/close ") {
		t.Fatal("active session was not cancelled and closed")
	}
}
