package macos

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOMPModelCatalogCachesAndRetainsLastGoodResult(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("VISOR_OMP_MODEL_FIXTURE_ROOT", root)
	bin := filepath.Join(root, "omp")
	script := `#!/bin/sh
[ "$1 $2" = "models --json" ] || exit 2
printf 'called\n' >> "$VISOR_OMP_MODEL_FIXTURE_ROOT/calls"
if [ -f "$VISOR_OMP_MODEL_FIXTURE_ROOT/fail" ]; then
  printf '{}\n'
else
  printf '%s\n' '{"models":[{"selector":"minimax/MiniMax-M2"},{"provider":"google-ai-ultra","id":"gemini-4-neon"},{"selector":"minimax/MiniMax-M2"}]}'
fi
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var catalog OMPModelCatalog
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			catalog.Snapshot()
			catalog.mu.Lock()
			ready := !catalog.refreshing && !catalog.expiry.IsZero()
			catalog.mu.Unlock()
			if ready {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("catalog refresh timed out")
	}
	wait()
	expect := []string{"google-ai-ultra/gemini-4-neon", "minimax/MiniMax-M2"}
	for i := 0; i < 15; i++ {
		got := catalog.Snapshot()
		if got == nil || !slices.Equal(*got, expect) {
			t.Fatalf("wrong model catalog: %v", got)
		}
		(*got)[0] = "snapshot mutation"
	}
	if err := os.WriteFile(filepath.Join(root, "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.mu.Lock()
	catalog.expiry = time.Time{}
	catalog.mu.Unlock()
	wait()
	if got := catalog.Snapshot(); got == nil || !slices.Equal(*got, expect) {
		t.Fatalf("failed refresh lost the last valid catalog: %v", got)
	}
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil || strings.Count(string(calls), "called") != 2 {
		t.Fatalf("catalog process ran more than once per cache window: %q %v", calls, err)
	}
}
