package macos

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAgySettingsAndEnvironment(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf"+`{"modelProvider":"gemini","model":"test-model","toolPermission":"strict"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := ReadAgySettings(home)
	if settings.Model != "test-model" || string(settings.ToolPermission) != `"strict"` {
		t.Fatalf("unexpected settings: %+v", settings)
	}
	input := []string{
		"HOME=fixture", "GEMINI_API_KEY=fixture", "GOOGLE_GEMINI_BASE_URL=fixture", "GOOGLE_OTHER=fixture",
		"ANTIGRAVITY_LS_ADDRESS=fixture", "ANTIGRAVITY_CSRF_TOKEN=fixture",
		"GCLOUD_PROJECT=fixture", "CLOUDSDK_CORE_PROJECT=fixture", "AGY_ADC_AUTH=fixture",
		"ANTIGRAVITY_GEMINI_DIR=fixture", "AGY_ACP_SOMETHING=fixture", "AGY_CLI_DISABLE_AUTO_UPDATE=1",
	}
	for _, test := range []struct {
		settings AgySettings
		want     []string
	}{
		{settings, []string{"HOME=fixture", "GEMINI_API_KEY=fixture", "GOOGLE_GEMINI_BASE_URL=fixture", "AGY_CLI_DISABLE_AUTO_UPDATE=true"}},
		{AgySettings{}, []string{"HOME=fixture", "AGY_CLI_DISABLE_AUTO_UPDATE=true"}},
	} {
		if got := AgyEnvironment(input, test.settings); !reflect.DeepEqual(got, test.want) {
			t.Fatal("unexpected inherited environment")
		}
	}
	for _, invalid := range []string{`{"model":"test-model"}` + strings.Repeat(" ", 1<<20), `{"modelProvider":"gemini",`} {
		if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ReadAgySettings(home); got.Model != "" || got.ModelProvider != "" {
			t.Fatalf("accepted invalid settings: %+v", got)
		}
	}
}
