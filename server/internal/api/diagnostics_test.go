package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
)

func setupDiagTestServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	baseDir := t.TempDir()
	artifactsDir := filepath.Join(baseDir, "artifacts")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	h := hub.New(store, artifactsDir)
	srv := NewServer(store, h, artifactsDir)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		h.Close()
		_ = store.Close()
	})
	return ts, srv
}

func TestDiagnosticFixStatusLifecycleAndFiltering(t *testing.T) {
	ts, srv := setupDiagTestServer(t)

	// 1. Submit a new diagnostic report -> defaults to fix_status = "open"
	payload, _ := json.Marshal(DiagnosticReportInput{
		Source:        "android",
		Trigger:       "shake",
		Note:          "发消息后误调用主控大模型而不是直接派发",
		AppVersion:    "0.19.6 (40)",
		ScreenContext: "PROJECTS",
	})
	resp, err := http.Post(ts.URL+"/api/v1/diagnostics/report", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("POST diagnostic report: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST report status=%d", resp.StatusCode)
	}
	var createOut map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&createOut); err != nil {
		t.Fatalf("decode createOut: %v", err)
	}
	reportID, _ := createOut["report_id"].(string)
	if reportID == "" {
		t.Fatalf("expected non-empty report_id")
	}
	if createOut["fix_status"] != DiagStatusOpen {
		t.Fatalf("expected default fix_status=%q, got %v", DiagStatusOpen, createOut["fix_status"])
	}

	// 2. Write a legacy diagnostic JSON without fix_status -> normalized to "open"
	legacyID := "diag_1700000000_legacy"
	legacyJSON := `{"report_id":"` + legacyID + `","received_at":1700000000,"received_at_iso":"2026-11-01T09:00:00+08:00","source":"android","trigger":"manual","note":"历史旧上报无状态字段"}`
	if err := os.WriteFile(filepath.Join(srv.diagnosticsDir(), legacyID+".json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy json: %v", err)
	}

	// Verify GET /api/v1/diagnostics/{id} normalizes legacy report to fix_status="open"
	getLegResp, err := http.Get(ts.URL + "/api/v1/diagnostics/" + legacyID)
	if err != nil {
		t.Fatalf("GET legacy report: %v", err)
	}
	defer getLegResp.Body.Close()
	var legRep StoredDiagnosticReport
	if err := json.NewDecoder(getLegResp.Body).Decode(&legRep); err != nil {
		t.Fatalf("decode legacy report: %v", err)
	}
	if legRep.FixStatus != DiagStatusOpen {
		t.Fatalf("expected legacy report normalized to %q, got %q", DiagStatusOpen, legRep.FixStatus)
	}

	// 3. PATCH status -> in_progress -> fixed
	patchStatus := func(id string, body map[string]any) (*http.Response, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/diagnostics/"+id+"/status", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PATCH status: %v", err)
		}
		var out map[string]any
		_ = json.NewDecoder(r.Body).Decode(&out)
		r.Body.Close()
		return r, out
	}

	r1, out1 := patchStatus(reportID, map[string]any{
		"fix_status": "in_progress",
		"fix_note":   "正在定位派发链路",
		"fixed_by":   "daily-agent",
	})
	if r1.StatusCode != http.StatusOK || out1["fix_status"] != DiagStatusInProgress {
		t.Fatalf("expected 200 in_progress, got %d %+v", r1.StatusCode, out1)
	}
	if out1["fixed_at_iso"] != "" && out1["fixed_at_iso"] != nil {
		t.Fatalf("expected empty fixed_at_iso while in_progress, got %v", out1["fixed_at_iso"])
	}

	r2, out2 := patchStatus(reportID, map[string]any{
		"status":     "resolved", // alias -> fixed
		"fix_note":   "已改为默认直发不触发主控 LLM，测试通过",
		"fix_commit": "abc1234",
		"fixed_by":   "daily-agent",
	})
	if r2.StatusCode != http.StatusOK || out2["fix_status"] != DiagStatusFixed {
		t.Fatalf("expected 200 fixed, got %d %+v", r2.StatusCode, out2)
	}
	if out2["fixed_at_iso"] == "" || out2["fix_commit"] != "abc1234" {
		t.Fatalf("expected fixed_at_iso and fix_commit, got %+v", out2)
	}

	// 4. Invalid status -> 400; missing report -> 404
	rBad, _ := patchStatus(reportID, map[string]any{"fix_status": "bogus_status"})
	if rBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", rBad.StatusCode)
	}
	r404, _ := patchStatus("diag_does_not_exist", map[string]any{"fix_status": "fixed"})
	if r404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown report, got %d", r404.StatusCode)
	}

	// 5. Filter GET /api/v1/diagnostics/latest?status=open vs status=fixed vs status=unresolved
	listByStatus := func(status string) (int, []map[string]any, map[string]int) {
		t.Helper()
		url := ts.URL + "/api/v1/diagnostics/latest?limit=20"
		if status != "" {
			url += "&status=" + status
		}
		r, err := http.Get(url)
		if err != nil {
			t.Fatalf("GET latest?status=%s: %v", status, err)
		}
		defer r.Body.Close()
		var parsed struct {
			Reports []map[string]any `json:"reports"`
			Counts  map[string]int   `json:"counts"`
		}
		_ = json.NewDecoder(r.Body).Decode(&parsed)
		return r.StatusCode, parsed.Reports, parsed.Counts
	}

	code, openReps, counts := listByStatus("open")
	if code != http.StatusOK {
		t.Fatalf("GET open status=%d", code)
	}
	if len(openReps) != 1 || openReps[0]["report_id"] != legacyID {
		t.Fatalf("expected only legacy open report, got %+v", openReps)
	}
	if counts["open"] != 1 || counts["fixed"] != 1 || counts["total"] != 2 {
		t.Fatalf("unexpected counts: %+v", counts)
	}

	_, fixedReps, _ := listByStatus("fixed")
	if len(fixedReps) != 1 || fixedReps[0]["report_id"] != reportID || fixedReps[0]["fix_commit"] != "abc1234" {
		t.Fatalf("expected fixed report %s, got %+v", reportID, fixedReps)
	}

	badCode, _, _ := listByStatus("invalid_filter")
	if badCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid filter, got %d", badCode)
	}
}

func TestPruneOldDiagnosticsPrefersResolved(t *testing.T) {
	dir := t.TempDir()
	// Create 4 reports: oldest is open, next two are fixed, newest is open; keep=2 -> should prune the 2 fixed ones first!
	entries := []struct {
		id     string
		status string
	}{
		{"diag_1001_open_old", DiagStatusOpen},
		{"diag_1002_fixed_1", DiagStatusFixed},
		{"diag_1003_wontfix", DiagStatusWontFix},
		{"diag_1004_open_new", DiagStatusOpen},
	}
	for _, e := range entries {
		rep := StoredDiagnosticReport{ReportID: e.id, FixStatus: e.status}
		if err := writeDiagnosticReportAtomic(filepath.Join(dir, e.id+".json"), rep); err != nil {
			t.Fatalf("write %s: %v", e.id, err)
		}
	}

	pruneOldDiagnostics(dir, 2)

	for _, id := range []string{"diag_1001_open_old", "diag_1004_open_new"} {
		if _, err := os.Stat(filepath.Join(dir, id+".json")); err != nil {
			t.Fatalf("expected unresolved report %s to be preserved: %v", id, err)
		}
	}
	for _, id := range []string{"diag_1002_fixed_1", "diag_1003_wontfix"} {
		if _, err := os.Stat(filepath.Join(dir, id+".json")); !os.IsNotExist(err) {
			t.Fatalf("expected resolved report %s to be pruned, stat err=%v", id, err)
		}
	}

	// Ensure pruning still enforces cap when all remaining are open
	for i := 5; i <= 7; i++ {
		id := fmt.Sprintf("diag_100%d_open", i)
		_ = writeDiagnosticReportAtomic(filepath.Join(dir, id+".json"), StoredDiagnosticReport{ReportID: id, FixStatus: DiagStatusOpen})
	}
	pruneOldDiagnostics(dir, 2)
	rem, _ := os.ReadDir(dir)
	if len(rem) != 2 {
		t.Fatalf("expected 2 reports after cap enforcement, got %d", len(rem))
	}
}
