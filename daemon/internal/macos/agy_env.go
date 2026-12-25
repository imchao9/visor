package macos

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type AgySettings struct {
	ModelProvider  string          `json:"modelProvider"`
	Model          string          `json:"model"`
	ToolPermission json.RawMessage `json:"toolPermission"`
}

func ReadAgySettings(home string) AgySettings {
	if home == "" {
		return AgySettings{}
	}
	file, err := os.Open(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
	if err != nil {
		return AgySettings{}
	}
	defer file.Close()
	const maxSize = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	var settings AgySettings
	if err != nil || len(raw) > maxSize || json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &settings) != nil {
		return AgySettings{}
	}
	return settings
}

func AgyEnvironment(inherited []string, settings AgySettings) []string {
	env := make([]string, 0, len(inherited)+1)
	for _, entry := range inherited {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "AGY_CLI_DISABLE_AUTO_UPDATE", "GCLOUD_PROJECT", "CLOUDSDK_CORE_PROJECT", "AGY_ADC_AUTH", "ANTIGRAVITY_GEMINI_DIR",
			"ANTIGRAVITY_LS_ADDRESS", "ANTIGRAVITY_CSRF_TOKEN":
			continue
		case "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL":
			if settings.ModelProvider == "gemini" {
				env = append(env, entry)
			}
			continue
		}
		if !strings.HasPrefix(key, "GOOGLE_") && !strings.HasPrefix(key, "AGY_ACP_") {
			env = append(env, entry)
		}
	}
	return append(env, "AGY_CLI_DISABLE_AUTO_UPDATE=true")
}
