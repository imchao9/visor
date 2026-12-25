package macos

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const agyHookBundle = "visor-status"

var agyHookFileMu sync.Mutex

// InstallAgyHooks installs the observer without rewriting any other named bundle.
func InstallAgyHooks(configPath, scriptPath, endpointPath string) error {
	agyHookFileMu.Lock()
	defer agyHookFileMu.Unlock()
	bundles, err := readAgyHookBundles(configPath)
	if err != nil {
		return err
	}
	events := make(map[string]any)
	for _, event := range []string{"PreInvocation", "PostInvocation", "Stop", "PreToolUse", "PostToolUse"} {
		handler := map[string]any{
			"type": "command", "timeout": 2,
			"command": "/bin/sh -c " + agyShellQuote("VISOR_AGY_HOOK_EVENT="+event+" "+agyShellQuote(scriptPath)),
		}
		if event == "PreToolUse" || event == "PostToolUse" {
			events[event] = []any{map[string]any{"matcher": ".*", "hooks": []any{handler}}}
		} else {
			events[event] = []any{handler}
		}
	}
	bundle, err := json.Marshal(events)
	if err != nil {
		return err
	}
	script := "#!/bin/sh\nendpoint=" + agyShellQuote(endpointPath) + "\n" + agyHookScript
	if err := WriteAgyPrivateFile(scriptPath, []byte(script), 0o700); err != nil {
		return err
	}
	bundles[agyHookBundle] = bundle
	return writeAgyHookBundles(configPath, bundles)
}

func UninstallAgyHooks(configPath string) error {
	agyHookFileMu.Lock()
	defer agyHookFileMu.Unlock()
	bundles, err := readAgyHookBundles(configPath)
	if err != nil {
		return err
	}
	if _, exists := bundles[agyHookBundle]; !exists {
		return nil
	}
	delete(bundles, agyHookBundle)
	return writeAgyHookBundles(configPath, bundles)
}

func readAgyHookBundles(path string) (map[string]json.RawMessage, error) {
	bundles := make(map[string]json.RawMessage)
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return bundles, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const maxSize = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSize {
		return nil, errors.New("Antigravity hooks.json 过大")
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &bundles); err != nil {
		return nil, err
	}
	if bundles == nil {
		return nil, errors.New("Antigravity hooks.json 必须为 JSON 对象")
	}
	return bundles, nil
}

func writeAgyHookBundles(path string, bundles map[string]json.RawMessage) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(bundles); err != nil {
		return err
	}
	return WriteAgyPrivateFile(path, buffer.Bytes(), 0o600)
}

// WriteAgyPrivateFile replaces a managed file atomically in its destination directory.
func WriteAgyPrivateFile(path string, content []byte, mode os.FileMode) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".visor-agy-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(mode); err == nil {
		_, err = file.Write(content)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func agyShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

const agyHookScript = `
case "${VISOR_AGY_HOOK_EVENT-}" in
  PreToolUse) ;;
  Stop) printf '%s\n' '{"decision":""}' ;;
  PreInvocation|PostInvocation|PostToolUse) printf '%s\n' '{}' ;;
  *) exit 0 ;;
esac

[ -r "$endpoint" ] || exit 0
{
  IFS= read -r port || exit 0
  IFS= read -r token || exit 0
} < "$endpoint"
port=${port#VISOR_AGY_HOOK_PORT=}
token=${token#VISOR_AGY_HOOK_TOKEN=}
case "$port" in ''|*[!0-9]*) exit 0 ;; esac
case "$token" in ''|*[!0-9a-f]*) exit 0 ;; esac
[ "${#token}" -eq 64 ] || exit 0
exec 3<&0
printf 'header = "Authorization: Bearer %s"\n' "$token" |
  /usr/bin/curl -q --config - --silent --noproxy '*' --connect-timeout 0.5 --max-time 1 \
    -H 'Content-Type: application/json' -H "X-Visor-Hook-Event: $VISOR_AGY_HOOK_EVENT" \
    --data-binary @/dev/fd/3 "http://127.0.0.1:$port/hook/antigravity" >/dev/null 2>&1
exit 0
`

type AgyHookEvent struct {
	Name           string
	ConversationID string
	ParentID       string
	WorkingDir     string
	FullyIdle      *bool
	Continuation   bool
	ToolName       string
	ToolID         string
	ToolArgs       map[string]any
}

func ParseAgyHookEvent(name string, body []byte) (AgyHookEvent, error) {
	var event struct {
		ConversationID string         `json:"conversationId"`
		SnakeID        string         `json:"conversation_id"`
		ParentID       string         `json:"parentConversationId"`
		CWD            string         `json:"cwd"`
		FullyIdle      *bool          `json:"fullyIdle"`
		Continuation   bool           `json:"continuationActive"`
		StepIdx        *int           `json:"stepIdx"`
		ToolName       string         `json:"tool_name"`
		ToolInput      map[string]any `json:"tool_input"`
		ToolCall       struct {
			Name string         `json:"name"`
			ID   string         `json:"id"`
			Args map[string]any `json:"args"`
		} `json:"toolCall"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return AgyHookEvent{}, err
	}
	switch name {
	case "PreInvocation", "PostInvocation", "Stop", "PreToolUse", "PostToolUse":
	default:
		return AgyHookEvent{}, errors.New("不支持的 Antigravity Hook 事件")
	}
	id := event.ConversationID
	if id == "" {
		id = event.SnakeID
	}
	if strings.TrimSpace(id) == "" || len(id) > 128 {
		return AgyHookEvent{}, errors.New("缺少有效的 Antigravity 会话 ID")
	}
	tool := event.ToolCall.Name
	if tool == "" {
		tool = event.ToolName
	}
	args := event.ToolCall.Args
	if args == nil {
		args = event.ToolInput
	}
	toolID := event.ToolCall.ID
	if toolID == "" && event.StepIdx != nil {
		toolID = strconv.Itoa(*event.StepIdx)
	}
	return AgyHookEvent{Name: name, ConversationID: id, ParentID: event.ParentID, WorkingDir: event.CWD,
		FullyIdle: event.FullyIdle, Continuation: event.Continuation, ToolName: strings.ToLower(tool), ToolID: toolID, ToolArgs: args}, nil
}

const agyHookTTL = 10 * time.Minute

type agyHookActivity struct {
	at           time.Time
	cwd          string
	parent       string
	invoking     bool
	continuing   bool
	commands     map[string]time.Time
	delegating   map[string]time.Time
	waiting      map[string]agyHookDecision
	lastDecision time.Time
}

type agyHookDecision struct {
	at        time.Time
	questions []protocol.PendingQuestion
}

type agyHookCache struct {
	mu       sync.Mutex
	sessions map[string]*agyHookActivity
}

var agyHooks agyHookCache

func RecordAgyHookEvent(event AgyHookEvent) bool {
	return agyHooks.record(event, time.Now())
}

func (c *agyHookCache) prune(now time.Time) {
	for id, activity := range c.sessions {
		if now.Sub(activity.at) >= agyHookTTL {
			delete(c.sessions, id)
			continue
		}
		for id, at := range activity.commands {
			if now.Sub(at) >= agyHookTTL {
				delete(activity.commands, id)
			}
		}
		for id, at := range activity.delegating {
			if now.Sub(at) >= agyHookTTL {
				delete(activity.delegating, id)
			}
		}
		for id, wait := range activity.waiting {
			if now.Sub(wait.at) >= agyHookTTL {
				delete(activity.waiting, id)
			}
		}
	}
}

func (c *agyHookCache) running(id string, depth int) bool {
	state := c.sessions[id]
	if state == nil || depth > 12 {
		return false
	}
	if state.invoking || state.continuing || len(state.commands) > 0 || len(state.delegating) > 0 || len(state.waiting) > 0 {
		return true
	}
	for child, childState := range c.sessions {
		if child != id && childState.parent == id && c.running(child, depth+1) {
			return true
		}
	}
	return false
}

func (c *agyHookCache) record(event AgyHookEvent, now time.Time) bool {
	if event.ConversationID == "" {
		return false
	}
	tool := strings.ToLower(event.ToolName)
	if event.Name == "PreToolUse" || event.Name == "PostToolUse" {
		switch tool {
		case "run_command":
			for _, key := range []string{"IsDaemon", "isDaemon", "is_daemon", "RunPersistent"} {
				if daemon, _ := event.ToolArgs[key].(bool); daemon {
					return false
				}
			}
		case "ask_question", "ask_permission", "invoke_subagent", "swarm", "manage_task":
		default:
			return false
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prune(now)
	if c.sessions == nil {
		c.sessions = make(map[string]*agyHookActivity)
	}
	id := event.ConversationID
	state := c.sessions[id]
	wasRunning := c.running(id, 0)
	if state == nil {
		state = &agyHookActivity{
			commands: make(map[string]time.Time), delegating: make(map[string]time.Time),
			waiting: make(map[string]agyHookDecision),
		}
		c.sessions[id] = state
	}
	state.at = now
	if tool == "ask_question" || tool == "ask_permission" || (event.Name == "Stop" && len(state.waiting) > 0) {
		state.lastDecision = now
	}
	if event.WorkingDir != "" {
		state.cwd = event.WorkingDir
	}
	if event.ParentID != "" && event.ParentID != id {
		state.parent = event.ParentID
		if parent := c.sessions[event.ParentID]; parent != nil {
			// The actual child invocation replaces the parent's provisional spawn marker.
			clear(parent.delegating)
			parent.at = now
		}
	}
	key := event.ToolID
	if key == "" {
		key = tool
	}
	switch event.Name {
	case "PreInvocation", "PostInvocation":
		state.invoking = true
		state.continuing = false
	case "Stop":
		state.invoking = false
		state.continuing = event.Continuation
		if event.FullyIdle == nil || *event.FullyIdle {
			clear(state.waiting)
			clear(state.delegating)
		}
	case "PreToolUse":
		switch tool {
		case "run_command":
			state.commands[key] = now
		case "invoke_subagent", "swarm":
			state.delegating[key] = now
		case "ask_question", "ask_permission":
			qs := protocol.ParsePendingQuestionsFromArgs(event.ToolArgs)
			if len(qs) == 0 {
				label := "Antigravity 正在等待用户决策"
				if tool == "ask_permission" {
					label = "Antigravity 正在等待工具授权"
				}
				qs = []protocol.PendingQuestion{{Question: label, RecommendedIndex: -1}}
			}
			state.waiting[key] = agyHookDecision{at: now, questions: qs}
		}
	case "PostToolUse":
		switch tool {
		case "run_command":
			delete(state.commands, key)
		case "ask_question", "ask_permission":
			delete(state.waiting, key)
		case "manage_task":
			if action, _ := event.ToolArgs["Action"].(string); strings.EqualFold(action, "kill") {
				if taskID, _ := event.ToolArgs["TaskId"].(string); strings.HasPrefix(taskID, id+"/task-") {
					delete(state.commands, strings.TrimPrefix(taskID, id+"/task-"))
				}
			}
		}
	default:
		return false
	}
	return event.Name == "Stop" || tool == "ask_question" || tool == "ask_permission" || wasRunning != c.running(id, 0)
}

func (c *agyHookCache) overlay(tasks []protocol.LocalAgentTask, now time.Time) []protocol.LocalAgentTask {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prune(now)
	index := make(map[string]int, len(tasks))
	for i, task := range tasks {
		if task.Agent == protocol.ToolAntigravity {
			index[task.ID] = i
		}
	}
	for id, hook := range c.sessions {
		i, exists := index[id]
		running := c.running(id, 0)
		if !exists {
			if !running {
				continue
			}
			i = len(tasks)
			tasks = append(tasks, protocol.LocalAgentTask{
				ID: id, Agent: protocol.ToolAntigravity, Title: "Antigravity 会话", ProjectPath: hook.cwd,
				ParentID: hook.parent,
			})
		}
		task := &tasks[i]
		if task.UpdatedAt > hook.at.Unix() {
			continue
		}
		task.Status = "idle"
		if running {
			task.Status = "running"
		}
		dbUpdatedAt := task.UpdatedAt
		task.UpdatedAt = hook.at.Unix()
		if len(hook.waiting) != 0 {
			var first agyHookDecision
			var firstKey string
			for key, wait := range hook.waiting {
				if first.at.IsZero() || wait.at.Before(first.at) || (wait.at.Equal(first.at) && key < firstKey) {
					first, firstKey = wait, key
				}
			}
			task.PendingQuestions = first.questions
			blocker := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
				Agent: protocol.ToolAntigravity, Status: task.Status, NowUnix: now.Unix(), UpdatedAt: first.at.Unix(),
				HasPendingAskQuestion: true, PendingQuestionText: protocol.SummarizePendingQuestions(first.questions),
			})
			applyLocalAgentBlocker(task, blocker)
		} else if !hook.lastDecision.IsZero() && hook.lastDecision.Unix() >= dbUpdatedAt &&
			(task.BlockedType == protocol.BlockerNeedDecision || len(task.PendingQuestions) > 0) {
			task.PendingQuestions = nil
			task.Blocked, task.IsBlocked = false, false
			task.BlockedType, task.BlockedReason, task.BlockedPriority = "", "", ""
			task.ActionRequired, task.WaitingOn, task.BlockedSince = "", "", 0
		}
	}
	return tasks
}
