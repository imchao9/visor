package executor

import (
	"strings"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestEscapeAgyContextSlashCommands(t *testing.T) {
	input := "/plan 隔离 /goal\n中文/plan 中文 /plan 中文\u0085/goal\na/b /usr/bin / /a/ http://example.com"
	want := "/\u200bplan 隔离 /\u200bgoal\n中文/plan 中文 /\u200bplan 中文\u0085/\u200bgoal\na/b /usr/bin / /a/ http://example.com"
	if got := EscapeAgyContextSlashCommands(input); got != want {
		t.Fatalf("escaped context = %q, want %q", got, want)
	}
	prompt := spliceMemoryPackIntoPrompt(protocol.MemoryPackBeginMarker+"\n/plan\n"+protocol.MemoryPackEndMarker, "/goal 用户指令")
	memory, original := splitAgyMemory(prompt)
	if original != "/goal 用户指令" || !strings.Contains(EscapeAgyContextSlashCommands(memory), "/\u200bplan") {
		t.Fatal("system rules and original user command were not kept separate")
	}
}

func TestAgyDialectFailures(t *testing.T) {
	cases := []struct {
		wire, text, reset string
		kind              agyErrorKind
	}{
		{wire: "Session not found: convo", kind: agySessionLost},
		{wire: "Failed to rebuild agent: no state", kind: agyPoisoned},
		{wire: "Error 400 INVALID_ARGUMENT: Corrupted thought signature", kind: agyPoisoned},
		{wire: "Unknown model ID: MODEL_PLACEHOLDER_5", kind: agyPoisoned},
		{wire: "missing plan model", kind: agyPoisoned},
		{wire: "Unknown model ID: retired", kind: agyStaleModel},
		{wire: `Cloud Code Assist API error (500): {"error":{"message":"Provider unavailable"}}`, kind: agyProviderError, text: "Provider unavailable"},
		{wire: `Cloud Code Assist API error (403): {"error":{"message":"Account verification required","status":"PERMISSION_DENIED"}}`, kind: agyVerification, text: "Account verification required"},
		{wire: "RESOURCE_EXHAUSTED (code 429): Individual quota reached. Resets in 121h44m54s.", kind: agyQuotaExhausted, reset: "121h44m54s"},
		{wire: "rate limit; reset at 2026-12-11T01:02:03.006Z", kind: agyQuotaExhausted, reset: "2026-12-11T01:02:03.006Z"},
	}
	for _, test := range cases {
		got := classifyAgyError(test.wire)
		if got.Kind != test.kind || got.Reset != test.reset || (test.text != "" && got.Message != test.text) {
			t.Errorf("%q: %+v", test.wire, got)
		}
	}
	if !agyEmptyOutput("\r\n ⚠ Model produced invalid output.  ") ||
		agyEmptyOutput("⚠ Model produced invalid output. still running") {
		t.Fatal("retry warning classification failed")
	}
}
