//go:build darwin

package macos

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScreenshotFilter(t *testing.T) {
	for _, s := range []string{"Screen Shot a", "Screenshot 1", "截屏 2"} {
		if !screenshotName(s) || screenshotName("."+s) {
			t.Fatal(s)
		}
	}
	p := filepath.Join(t.TempDir(), "Screenshot.png")
	if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\nbody"), 0600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	seen := map[string]time.Time{}
	for _, want := range []bool{true, false} {
		if _, ok := screenshot(context.Background(), p, st, seen); ok != want {
			t.Fatal("dedup")
		}
	}
}
