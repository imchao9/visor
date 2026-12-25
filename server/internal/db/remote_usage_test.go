package db

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteUsageEmptySummaryNonNullJSON(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sum, err := store.GetRemoteUsageSummary(30)
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	body := string(raw)
	if strings.Contains(body, ":null") {
		t.Fatalf("expected non-null JSON arrays/maps for Gson safety, got: %s", body)
	}
}

func TestRemoteUsageRecordAndSummary(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.RecordRemoteUsageBatch([]RemoteUsageEvent{
		{ActionKey: "click", Label: "单击左键", Source: "canvas", Count: 25},
		{ActionKey: "cmd_tab", Label: "⌘Tab 切换应用", Source: "button", Count: 6},
		{ActionKey: "scroll_h", Label: "横向滚屏", Source: "trackpad", Count: 12},
		{ActionKey: "mission_control", Label: "调度中心", Source: "gesture", Count: 5},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	// Second incremental flush merges cleanly
	if err := store.RecordRemoteUsageBatch([]RemoteUsageEvent{
		{ActionKey: "cmd_tab", Label: "⌘Tab 切换应用", Source: "button", Count: 4},
	}); err != nil {
		t.Fatalf("second record failed: %v", err)
	}

	sum, err := store.GetRemoteUsageSummary(30)
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if sum.TotalEvents != 52 {
		t.Fatalf("expected 52 total events, got %d", sum.TotalEvents)
	}
	if len(sum.TopActions) < 4 || sum.TopActions[0].ActionKey != "click" || sum.TopActions[0].Count != 25 {
		t.Fatalf("unexpected top actions: %+v", sum.TopActions)
	}
	if len(sum.GestureSuggestions) != 1 || sum.GestureSuggestions[0].ActionKey != "cmd_tab" || sum.GestureSuggestions[0].Count != 10 {
		t.Fatalf("expected cmd_tab suggestion with count 10, got %+v", sum.GestureSuggestions)
	}
}
