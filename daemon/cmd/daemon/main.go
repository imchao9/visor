package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/imchao9/visor/daemon/internal/client"
	"github.com/imchao9/visor/shared/protocol"
)

func main() {
	home, _ := os.UserHomeDir()
	defaultCfgPath := filepath.Join(home, ".visor", "node.json")
	defaultSandbox := filepath.Join(home, "VisorWorkspace")

	cfgPath := flag.String("config", defaultCfgPath, "Path to persisted node configuration")
	serverURL := flag.String("server", "http://127.0.0.1:8090", "Visor center server URL")
	pairCode := flag.String("pair", "", "One-time 6-digit pair code generated from Android app")
	directToken := flag.String("token", "", "Direct node token (optional, skips pairing)")
	nodeID := flag.String("node-id", "", "Optional node ID when using --token")
	name := flag.String("name", "", "Display name of this node (e.g. 小A)")
	groupName := flag.String("group", "", "Group name of this node (e.g. 主控 / 小A)")
	roleTag := flag.String("role", "技术", "Role tag shown in app (e.g. 技术 / 办公)")
	sandboxRoot := flag.String("sandbox", defaultSandbox, "Sandbox root directory for task execution")
	tagsRaw := flag.String("tags", "", "Comma-separated extra capability tags (e.g. 三端测试,真机)")
	noThumb := flag.Bool("no-thumb", true, "Disable periodic desktop thumbnail in heartbeat to avoid background macOS Screen Recording prompts")
	screenshotPolicyFile := flag.String("screenshot-policy-file", strings.TrimSpace(os.Getenv("VISOR_SCREENSHOT_POLICY_FILE")), "Optional JSON file with per-executor screenshot policy overrides")
	memoryPackFlag := flag.String("memory-pack", strings.TrimSpace(os.Getenv("VISOR_MEMORY_PACK_ENABLED")), "Optional override to enable/disable AGENTS.md memory pack injection (true|false)")
	memoryPackMaxChars := flag.Int("memory-pack-max-chars", 0, "Optional override for memory pack max injected character limit (512..64000)")
	flag.Parse()

	var extraTags []string
	for _, t := range strings.Split(*tagsRaw, ",") {
		if tt := strings.TrimSpace(t); tt != "" {
			extraTags = append(extraTags, tt)
		}
	}

	var (
		cfg client.Config
		err error
	)

	switch {
	case *pairCode != "":
		log.Printf("[visor-daemon] pairing with %s using code %s...", *serverURL, *pairCode)
		cfg, err = client.Pair(*serverURL, *pairCode, *name, *groupName, *roleTag, *sandboxRoot, extraTags)
		if err != nil {
			log.Fatalf("pairing failed: %v", err)
		}
		cfg.HeartbeatThumb = !*noThumb
		if err := client.SaveConfig(*cfgPath, cfg); err != nil {
			log.Fatalf("failed to save config: %v", err)
		}
		log.Printf("[visor-daemon] paired successfully! node_id=%s config=%s", cfg.NodeID, *cfgPath)

	case *directToken != "":
		hostname, _ := os.Hostname()
		nodeName := *name
		if nodeName == "" {
			nodeName = hostname
		}
		grp := *groupName
		if grp == "" {
			grp = nodeName
		}
		cfg = client.Config{
			ServerURL:      strings.TrimRight(*serverURL, "/"),
			NodeID:         *nodeID,
			Token:          *directToken,
			Name:           nodeName,
			GroupName:      grp,
			RoleTag:        *roleTag,
			SandboxRoot:    *sandboxRoot,
			ExtraTags:      extraTags,
			HeartbeatThumb: !*noThumb,
		}

	default:
		cfg, err = client.LoadConfig(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "未找到节点配置文件 %s。\n请先在 Android 端「我的 → 生成节点配对码」获取 6 位配对码，然后运行：\n\n  visor-daemon --server http://<服务器IP>:8090 --pair <6位配对码> --name 小A --tags 三端测试,真机\n\n", *cfgPath)
			os.Exit(1)
		}
		if *noThumb {
			cfg.HeartbeatThumb = false
		}
	}

	if runtime.GOOS == "darwin" {
		log.Printf("[visor-daemon] macOS 提示：如需使用「远程看屏 / Computer Use」，请在「系统设置 → 隐私与安全性」中为当前终端授予「屏幕录制」与「辅助功能」权限。")
	}

	// Optional client-side screenshot policy overrides (file or VISOR_SCREENSHOT_POLICY_JSON env)
	applyOverridesJSON := func(raw []byte, src string) {
		var wrapper struct {
			Rules map[string]protocol.ScreenshotPolicyRuleOverride `json:"rules"`
		}
		var overrides map[string]protocol.ScreenshotPolicyRuleOverride
		if json.Unmarshal(raw, &wrapper) == nil && len(wrapper.Rules) > 0 {
			overrides = wrapper.Rules
		} else if err := json.Unmarshal(raw, &overrides); err != nil {
			log.Printf("[visor-daemon] warning: invalid screenshot policy override from %s: %v", src, err)
			return
		}
		if len(overrides) > 0 {
			if cfg.ScreenshotOverrides == nil {
				cfg.ScreenshotOverrides = map[string]protocol.ScreenshotPolicyRuleOverride{}
			}
			for k, v := range overrides {
				cfg.ScreenshotOverrides[protocol.CanonicalExecutorType(k)] = v
			}
			log.Printf("[visor-daemon] loaded %d local screenshot policy override(s) from %s", len(overrides), src)
		}
	}
	if p := strings.TrimSpace(*screenshotPolicyFile); p != "" {
		if raw, rErr := os.ReadFile(p); rErr == nil {
			applyOverridesJSON(raw, p)
		} else {
			log.Printf("[visor-daemon] warning: failed to read screenshot policy file %s: %v", p, rErr)
		}
	}
	if rawEnv := strings.TrimSpace(os.Getenv("VISOR_SCREENSHOT_POLICY_JSON")); rawEnv != "" {
		applyOverridesJSON([]byte(rawEnv), "VISOR_SCREENSHOT_POLICY_JSON")
	}

	// Optional daemon-local memory pack overrides (CLI flags / env vars)
	if v := strings.ToLower(strings.TrimSpace(*memoryPackFlag)); v != "" {
		if parsed, pErr := strconv.ParseBool(v); pErr == nil {
			if cfg.MemoryPackOverride == nil {
				cfg.MemoryPackOverride = &protocol.MemoryPackOverride{}
			}
			cfg.MemoryPackOverride.Enabled = &parsed
		}
	}
	maxCharsOverride := *memoryPackMaxChars
	if maxCharsOverride <= 0 {
		if envMax := strings.TrimSpace(os.Getenv("VISOR_MEMORY_PACK_MAX_CHARS")); envMax != "" {
			if n, nErr := strconv.Atoi(envMax); nErr == nil && n > 0 {
				maxCharsOverride = n
			}
		}
	}
	if maxCharsOverride > 0 {
		if cfg.MemoryPackOverride == nil {
			cfg.MemoryPackOverride = &protocol.MemoryPackOverride{}
		}
		cfg.MemoryPackOverride.MaxChars = &maxCharsOverride
	}

	d, err := client.NewDaemon(cfg)
	if err != nil {
		log.Fatalf("failed to init daemon: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Printf("[visor-daemon] shutting down...")
		cancel()
	}()

	if err := d.Run(ctx); err != nil {
		log.Fatalf("daemon exited with error: %v", err)
	}
}
