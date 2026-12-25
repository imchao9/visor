package executor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PrepareWorktree creates an isolated detached git worktree under <sandbox>/.visor-worktrees/<subTaskID>
// inspired by DeskFleet's per-session worktree isolation.
func (r *Runner) PrepareWorktree(baseDir, subTaskID string) (worktreeDir string, diffStat func() string, err error) {
	topOut, err := exec.Command("git", "-C", baseDir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return baseDir, func() string { return "" }, fmt.Errorf("not a git repository")
	}
	repoRoot := strings.TrimSpace(string(topOut))
	wtBase := filepath.Join(r.SandboxRoot, ".visor-worktrees")
	if err := os.MkdirAll(wtBase, 0o755); err != nil {
		return baseDir, func() string { return "" }, err
	}

	safeID := strings.NewReplacer("/", "_", "..", "_").Replace(subTaskID)
	if safeID == "" {
		safeID = "default"
	}
	target := filepath.Join(wtBase, safeID)

	// Reuse if already created for a retry run; otherwise add a clean detached worktree at HEAD
	if _, statErr := os.Stat(filepath.Join(target, ".git")); statErr != nil {
		_ = os.RemoveAll(target)
		cmd := exec.Command("git", "-C", repoRoot, "worktree", "add", "--detach", target, "HEAD")
		if out, err := cmd.CombinedOutput(); err != nil {
			return baseDir, func() string { return "" }, fmt.Errorf("git worktree add failed: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}

	getDiff := func() string {
		out, err := exec.Command("git", "-C", target, "status", "--short").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	return target, getDiff, nil
}

// CleanupWorktree removes a clean/unused detached git worktree so `.visor-worktrees` doesn't leak disk or git metadata.
func (r *Runner) CleanupWorktree(baseDir, worktreeDir string) {
	if strings.TrimSpace(worktreeDir) == "" || strings.TrimSpace(baseDir) == "" || worktreeDir == baseDir {
		return
	}
	topOut, err := exec.Command("git", "-C", baseDir, "rev-parse", "--show-toplevel").Output()
	if err == nil {
		repoRoot := strings.TrimSpace(string(topOut))
		_ = exec.Command("git", "-C", repoRoot, "worktree", "remove", "--force", worktreeDir).Run()
		_ = exec.Command("git", "-C", repoRoot, "worktree", "prune").Run()
	}
	_ = os.RemoveAll(worktreeDir)
	// Remove parent `.visor-worktrees` dir if completely empty
	wtBase := filepath.Join(r.SandboxRoot, ".visor-worktrees")
	if entries, err := os.ReadDir(wtBase); err == nil && len(entries) == 0 {
		_ = os.Remove(wtBase)
	}
}

// IsRiskyCommand checks whether a shell/agent command should pause for mobile approval before execution.
func IsRiskyCommand(cmd string) (bool, string) {
	lower := strings.ToLower(cmd)
	patterns := []struct {
		substr string
		reason string
	}{
		{"rm -rf", "包含递归强制删除 (rm -rf)"},
		{"rm -fr", "包含递归强制删除 (rm -fr)"},
		{"sudo ", "需要管理员提权 (sudo)"},
		{"git push --force", "包含强推分支 (git push --force)"},
		{"git push -f", "包含强推分支 (git push -f)"},
		{"git reset --hard", "包含强制重置工作区 (git reset --hard)"},
		{"shutdown", "包含关机/重启系统指令"},
		{"reboot", "包含重启系统指令"},
		{"drop table", "包含删表 SQL"},
	}
	for _, p := range patterns {
		if strings.Contains(lower, p.substr) {
			return true, p.reason
		}
	}
	return false, ""
}
