package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestLocalAgentManualStatusOverrideAndAutoReopen(t *testing.T) {
	ts, _, h := setupTestServer(t)

	nodeID := "node_mac_1"
	convID := "conv_release_123"
	now := time.Now().Unix()

	putStatus := func(body map[string]any) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/nodes/"+nodeID+"/antigravity/conversations/"+convID+"/status", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Mark conversation done
	resp := putStatus(map[string]any{"status": "done", "step_count": 95, "updated_at": now})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "idle", 95, now); got != "done" {
		t.Fatalf("expected manual_status=done, got %q", got)
	}

	// 2. Auto-clear when session resumes running
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "running", 95, now); got != "" {
		t.Fatalf("expected auto-clear when running, got %q", got)
	}
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "idle", 95, now); got != "" {
		t.Fatalf("expected override removed after auto-clear, got %q", got)
	}

	// 3. Re-mark done, then advance step_count -> auto-clears
	resp2 := putStatus(map[string]any{"status": "done", "step_count": 95, "updated_at": now})
	resp2.Body.Close()
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "idle", 96, now); got != "" {
		t.Fatalf("expected auto-clear on step advance, got %q", got)
	}

	// 4. Mark attention, then clear back to auto explicitly
	resp3 := putStatus(map[string]any{"status": "attention", "step_count": 96, "updated_at": now})
	resp3.Body.Close()
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "idle", 96, now); got != "attention" {
		t.Fatalf("expected attention, got %q", got)
	}
	resp4 := putStatus(map[string]any{"status": "auto"})
	resp4.Body.Close()
	if got := h.ResolveLocalAgentManualStatus(nodeID, convID, "idle", 96, now); got != "" {
		t.Fatalf("expected cleared override, got %q", got)
	}

	// 5. Invalid status rejected with 400
	resp5 := putStatus(map[string]any{"status": "bogus_state"})
	resp5.Body.Close()
	if resp5.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", resp5.StatusCode)
	}
}
