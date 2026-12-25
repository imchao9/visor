package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// visor-mcp exposes Visor's distributed Mac fleet & task scheduler as a standard MCP Server (JSON-RPC 2.0 over stdio).
// Inspired by DeskFleet's @deskfleet/mcp, this lets Antigravity / Claude Code / Codex act directly as the Master Controller!

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpServer struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func main() {
	defaultURL := os.Getenv("VISOR_SERVER_URL")
	if defaultURL == "" {
		defaultURL = "http://127.0.0.1:8090"
	}
	serverURL := flag.String("server", defaultURL, "Visor center server base URL")
	apiKey := flag.String("api-key", os.Getenv("VISOR_API_KEY"), "Optional Visor API key")
	flag.Parse()

	srv := &mcpServer{
		baseURL: strings.TrimRight(*serverURL, "/"),
		apiKey:  strings.TrimSpace(*apiKey),
		client:  &http.Client{Timeout: 30 * time.Second},
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		resp := srv.handle(req)
		if resp != nil {
			_ = enc.Encode(resp)
		}
	}
}

func (s *mcpServer) handle(req rpcRequest) *rpcResponse {
	switch req.Method {
	case "initialize":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]string{
					"name":    "visor-mcp",
					"version": "0.2.0",
				},
			},
		}

	case "notifications/initialized":
		return nil

	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}
		}
		text, isErr := s.callTool(params.Name, params.Arguments)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]string{{"type": "text", "text": text}},
				"isError": isErr,
			},
		}

	default:
		if req.ID == nil {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (s *mcpServer) callTool(name string, argsRaw json.RawMessage) (string, bool) {
	var args map[string]any
	_ = json.Unmarshal(argsRaw, &args)
	if args == nil {
		args = map[string]any{}
	}

	switch name {
	case "visor_list_nodes":
		return s.doHTTP(http.MethodGet, "/api/v1/nodes", nil)

	case "visor_list_tasks":
		kind := strArg(args, "kind", "all")
		status := strArg(args, "status", "all")
		return s.doHTTP(http.MethodGet, fmt.Sprintf("/api/v1/tasks?kind=%s&status=%s", kind, status), nil)

	case "visor_controller_command":
		return s.doHTTP(http.MethodPost, "/api/v1/controller/command", map[string]any{
			"command":            strArg(args, "command", ""),
			"preferred_tool":     strArg(args, "preferred_tool", "auto"),
			"preferred_executor": strArg(args, "preferred_executor", "auto"),
			"requires_confirm":   boolArg(args, "requires_confirm", false),
			"force_new_session":  boolArg(args, "force_new_session", false),
		})

	case "visor_dispatch_task":
		return s.doHTTP(http.MethodPost, "/api/v1/tasks", args)

	case "visor_get_subtask_runs":
		subID := strArg(args, "subtask_id", "")
		if subID == "" {
			return "subtask_id is required", true
		}
		return s.doHTTP(http.MethodGet, "/api/v1/subtasks/"+subID+"/runs", nil)

	case "visor_review_subtask":
		subID := strArg(args, "subtask_id", "")
		if subID == "" {
			return "subtask_id is required", true
		}
		return s.doHTTP(http.MethodPost, "/api/v1/subtasks/"+subID+"/review", map[string]any{
			"action":  strArg(args, "action", "approve"),
			"comment": strArg(args, "comment", ""),
		})

	case "visor_send_node_message":
		nodeID := strArg(args, "node_id", "")
		if nodeID == "" {
			return "node_id is required", true
		}
		return s.doHTTP(http.MethodPost, "/api/v1/nodes/"+nodeID+"/messages", map[string]any{
			"task_id":    strArg(args, "task_id", ""),
			"subtask_id": strArg(args, "subtask_id", ""),
			"content":    strArg(args, "content", ""),
		})

	default:
		return "unknown tool: " + name, true
	}
}

func (s *mcpServer) doHTTP(method, path string, body any) (string, bool) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.baseURL+path, r)
	if err != nil {
		return err.Error(), true
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.apiKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "request failed: " + err.Error(), true
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(data)), true
	}
	return string(data), false
}

func strArg(m map[string]any, key, fallback string) string {
	if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func boolArg(m map[string]any, key string, fallback bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "visor_list_nodes",
			"description": "List all registered Mac execution nodes (online status, capabilities like antigravity-app/codex-cli/claude-cli, and active tasks).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "visor_list_tasks",
			"description": "List todos and multi-node agent dispatch tasks.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind":   map[string]any{"type": "string", "description": "all | manual | agent"},
					"status": map[string]any{"type": "string", "description": "all | running | pending_review | done"},
				},
			},
		},
		{
			"name":        "visor_controller_command",
			"description": "Send a natural-language instruction to Visor Master Controller to plan and dispatch to one or more Mac nodes (supports Antigravity, Codex, Claude Code in CLI or Desktop mode).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"command"},
				"properties": map[string]any{
					"command":            map[string]any{"type": "string"},
					"preferred_tool":     map[string]any{"type": "string", "description": "auto | antigravity | codex | claude | shell"},
					"preferred_executor": map[string]any{"type": "string", "description": "auto | cli | desktop | computer_use | shell"},
					"requires_confirm":   map[string]any{"type": "boolean"},
					"force_new_session":  map[string]any{"type": "boolean", "description": "Set true to skip automatic session reuse and start a fresh session"},
				},
			},
		},
		{
			"name":        "visor_dispatch_task",
			"description": "Dispatch a structured single-node or multi-node task (supports Git worktree isolation via use_worktree=true and force_new_session=true).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"title", "kind"},
				"properties": map[string]any{
					"title":             map[string]any{"type": "string"},
					"description":       map[string]any{"type": "string"},
					"kind":              map[string]any{"type": "string", "description": "single_agent | multi_fanout | multi_split"},
					"executor_type":     map[string]any{"type": "string", "description": "cli | desktop | computer_use | shell"},
					"agent_tool":        map[string]any{"type": "string", "description": "antigravity | codex | claude | shell"},
					"node_ids":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"capability_tag":    map[string]any{"type": "string"},
					"use_worktree":      map[string]any{"type": "boolean"},
					"requires_confirm":  map[string]any{"type": "boolean"},
					"force_new_session": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "visor_get_subtask_runs",
			"description": "Fetch full execution run logs and screenshot artifacts for a subtask.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"subtask_id"},
				"properties": map[string]any{
					"subtask_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "visor_review_subtask",
			"description": "Approve or reject (auto-redispatch) a completed subtask.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"subtask_id", "action"},
				"properties": map[string]any{
					"subtask_id": map[string]any{"type": "string"},
					"action":     map[string]any{"type": "string", "description": "approve | reject"},
					"comment":    map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "visor_send_node_message",
			"description": "Send a follow-up message or steering instruction to a node's isolated thread.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"node_id", "content"},
				"properties": map[string]any{
					"node_id":    map[string]any{"type": "string"},
					"task_id":    map[string]any{"type": "string"},
					"subtask_id": map[string]any{"type": "string"},
					"content":    map[string]any{"type": "string"},
				},
			},
		},
	}
}
