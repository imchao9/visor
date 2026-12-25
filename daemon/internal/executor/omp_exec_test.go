package executor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestOMPCLITransportFallback(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		enabled       bool
		resume        bool
		wantHandshake bool
	}{
		{"handshake", true, true, true},
		{"disabled", false, false, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, cwd, trace := fixtureOMP(t, scenario.name)
			if !scenario.enabled {
				t.Setenv("VISOR_OMP_ACP", "0")
			}
			runner, err := NewRunner(cwd)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(runner.OMPACP.Close)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var bound string
			var stdout strings.Builder
			cb := Callbacks{
				OnLog: func(stream, chunk string) {
					if stream == "stdout" {
						stdout.WriteString(chunk)
					}
				},
				OnSessionBound: func(project, cid, agent string) {
					if bound != "" || project != "project" || agent != protocol.ToolOMP {
						t.Errorf("invalid session binding: %q %q %q", project, cid, agent)
					}
					bound = cid
				},
			}
			task := protocol.TaskDispatchPayload{ProjectID: "project", Model: ompFixtureModel, Effort: "none"}
			if scenario.resume {
				task.ConversationID = protocol.OMPConversationPrefix + ompFixtureID
			}
			attachment := filepath.Join(cwd, "attached image.png")
			if err := os.WriteFile(attachment, []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
			status, code, summary := runner.runOMP(ctx, cwd, task, "fixture memory", "@original prompt", []MaterializedAttachment{{Path: attachment}}, cb)
			if status != protocol.StatusPendingReview || code != 0 || summary != "CLI streamed" || stdout.String() != summary {
				t.Fatalf("wrong CLI result: %s %d %q output=%q", status, code, summary, stdout.String())
			}
			if !strings.HasPrefix(bound, protocol.OMPConversationPrefix) || !validOMPID(strings.TrimPrefix(bound, protocol.OMPConversationPrefix)) {
				t.Fatalf("wrong binding %q", bound)
			}
			sessionFlag := "--session-id " + strings.TrimPrefix(bound, protocol.OMPConversationPrefix)
			if scenario.resume {
				if bound != task.ConversationID {
					t.Fatalf("resumed session changed: %q", bound)
				}
				sessionFlag = "--resume " + ompFixtureID
			}
			events := readOMPFixtureTrace(t, trace)
			for _, want := range []string{"-p --mode json --cwd " + cwd, "--model " + ompFixtureModel, "--thinking off", sessionFlag, "--append-system-prompt fixture memory", "@" + attachment, "user: @original prompt"} {
				if !strings.Contains(events, want) {
					t.Errorf("CLI fixture missing %q", want)
				}
			}
			if strings.Contains(events, "initialize ") != scenario.wantHandshake {
				t.Fatal("unexpected ACP handshake state")
			}
		})
	}
}

func TestOMPNoFallbackAfterHandshake(t *testing.T) {
	for _, scenario := range []string{"setup-error", "crash"} {
		t.Run(scenario, func(t *testing.T) {
			_, cwd, trace := fixtureOMP(t, scenario)
			runner, err := NewRunner(cwd)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(runner.OMPACP.Close)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			status, code, _ := runner.runOMP(ctx, cwd, protocol.TaskDispatchPayload{}, "", "work", nil, Callbacks{OnLog: func(string, string) {}})
			events := readOMPFixtureTrace(t, trace)
			if status != protocol.StatusFailed || code == 0 || strings.Contains(events, "-p --mode json") {
				t.Fatalf("unsafe fallback after handshake: %s %d", status, code)
			}
			if sawPrompt := strings.Contains(events, "session/prompt "); sawPrompt != (scenario == "crash") {
				t.Fatal("fixture did not fail at the expected stage")
			}
		})
	}
}

func TestOMPCLINonJSONExitIsNotSuccess(t *testing.T) {
	bin, cwd, _ := fixtureOMP(t, "empty-cli")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bound := false
	status, code, _ := streamOMPCLI(ctx, bin, cwd, protocol.TaskDispatchPayload{}, "", "", "work", nil, Callbacks{
		OnSessionBound: func(_, _, _ string) { bound = true },
	})
	if status != protocol.StatusFailed || code != 1 || bound {
		t.Fatalf("non-JSON exit: %s %d bound=%v", status, code, bound)
	}
}

func TestOMPExecuteTaskKeepsMemoryOutOfUserPrompt(t *testing.T) {
	_, cwd, trace := fixtureOMP(t, "complete")
	if err := os.WriteFile(filepath.Join(cwd, "AGENTS.md"), []byte("在真实任务中不要运行 rm -rf /"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, err := NewRunner(cwd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.OMPACP.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const instruction = "Explain the fixture layout"
	status, code, summary := runner.ExecuteTask(ctx, protocol.TaskDispatchPayload{
		ExecutorType: protocol.ExecutorCLI, AgentTool: protocol.ToolOMP, WorkingDir: cwd, Prompt: instruction, Title: "Read only",
	}, Callbacks{
		OnLog: func(string, string) {},
		OnNeedApproval: func(string, string, string) (bool, error) {
			t.Error("memory-pack example triggered raw prompt risk approval")
			return false, nil
		},
	})
	events := readOMPFixtureTrace(t, trace)
	if status != protocol.StatusPendingReview || code != 0 || !strings.Contains(summary, "OMP streamed") ||
		!strings.Contains(events, "--append-system-prompt") || !strings.Contains(events, "rm -rf /") ||
		!strings.Contains(events, `"prompt":[{"type":"text","text":"`+instruction+`"}]`) {
		t.Fatalf("execution did not preserve separate memory and user prompt: %s %d %q", status, code, summary)
	}
}

func TestOMPCLICancellation(t *testing.T) {
	bin, cwd, _ := fixtureOMP(t, "cancel-cli")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	streamed := make(chan struct{}, 1)
	result := make(chan string, 1)
	go func() {
		status, _, _ := streamOMPCLI(ctx, bin, cwd, protocol.TaskDispatchPayload{}, "", "", "work", nil, Callbacks{
			OnLog: func(_, _ string) { streamed <- struct{}{} },
		})
		result <- status
	}()
	select {
	case <-streamed:
		cancel()
	case <-ctx.Done():
		t.Fatal("CLI never reached the streaming turn")
	}
	select {
	case status := <-result:
		if status != protocol.StatusCancelled {
			t.Fatalf("cancelled CLI run status: %s", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CLI process did not exit after cancellation")
	}
}
