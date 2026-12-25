package protocol

import (
	"strings"
	"testing"
)

func TestCleanTaskTitle_RealEntriesAndEdgeCases(t *testing.T) {
	cases := []struct {
		name        string
		rawTitle    string
		fallback    string
		projName    string
		projPath    string
		wantTitle   string
		wantProject string
		wantPath    string
	}{
		{
			name:        "feature_extension_with_abs_path",
			rawTitle:    "",
			fallback:    "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力，并优先采用「新增选项卡（Tab）」的入口形态落地。",
			wantTitle:   "为 App 增加「助理」和「导师」两个能力",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "ui_bug_with_abs_path_and_colon",
			rawTitle:    "",
			fallback:    "在项目 /Users/demo/projects/Visor 中排查并修复一个 UI 交互 bug：远程控屏界面上的「展示窗口」按钮和「显示所有窗口」按钮，点击后没有任何反应（既不弹窗/不切换视图，也没有任何报错提示）。",
			wantTitle:   "修复：远程控屏界面上的「展示窗口」按钮和「显示所有窗口」按钮…",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "interaction_bug_with_abs_path",
			rawTitle:    "",
			fallback:    "在项目 /Users/demo/projects/Visor 中排查并修复一个交互 bug：在「任务界面」（任务详情 / 会话详情页）里，用户没有办法直接在该对话框里继续发送消息。",
			wantTitle:   "修复：在「任务界面」里，用户没有办法直接在该对话框里继续发送消息",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "short_bug_no_colon",
			rawTitle:    "",
			fallback:    "在项目 /Users/demo/projects/Visor 中排查并修复一个前端 UI 状态 bug。",
			wantTitle:   "排查并修复一个前端 UI 状态 bug",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "template_prefix_current_project_issue_report",
			rawTitle:    "",
			fallback:    "请在当前 Visor 项目中处理用户刚刚提交的一条「问题上报」：",
			wantTitle:   "处理用户刚刚提交的一条「问题上报」",
			wantProject: "Visor",
		},
		{
			name:        "template_prefix_current_project_feature",
			rawTitle:    "",
			fallback:    "请在当前 Visor 项目中实现「手机远程控屏 - 竖屏模式上下滚动」能力。",
			wantTitle:   "实现「手机远程控屏 - 竖屏模式上下滚动」能力",
			wantProject: "Visor",
		},
		{
			name:        "screenshot_attachment_prompt",
			rawTitle:    "",
			fallback:    "用户刚发来一张截图附件，文件名为 remote_disp1_1700000000000.jpg（远程控屏实时画面截图）。请你先读取并查看这张图片，然后用中文简要说明：1) 画面中显示的是什么界面",
			projName:    "Visor",
			wantTitle:   "截图分析：远程控屏实时画面截图",
			wantProject: "Visor",
		},
		{
			name:        "genuine_semantic_title_preserved",
			rawTitle:    "System Workflow Testing Feedback",
			fallback:    "System Workflow Testing Feedback",
			projName:    "Visor",
			wantTitle:   "System Workflow Testing Feedback",
			wantProject: "Visor",
		},
		{
			name:        "only_long_path_fallback_no_semantic_title",
			rawTitle:    "在项目 /Users/demo/projects/Visor 中",
			fallback:    "",
			wantTitle:   "Visor 任务",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "truncated_raw_title_recovers_from_fallback",
			rawTitle:    "在项目 /Users/demo/projects/Visor 中完成一项功能…",
			fallback:    "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力。",
			wantTitle:   "为 App 增加「助理」和「导师」两个能力",
			wantProject: "Visor",
			wantPath:    "/Users/demo/projects/Visor",
		},
		{
			name:        "english_project_prefix_with_path",
			rawTitle:    "In project /Users/demo/workspace/my-service: optimize database connection pooling",
			wantTitle:   "optimize database connection pooling",
			wantProject: "my-service",
			wantPath:    "/Users/demo/workspace/my-service",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CleanTaskTitle(tc.rawTitle, tc.fallback, tc.projName, tc.projPath)
			if got.CleanTitle != tc.wantTitle {
				t.Errorf("CleanTitle mismatch:\n  got:  %q\n  want: %q", got.CleanTitle, tc.wantTitle)
			}
			if tc.wantProject != "" && got.ExtractedProject != tc.wantProject {
				t.Errorf("ExtractedProject mismatch: got %q, want %q", got.ExtractedProject, tc.wantProject)
			}
			if tc.wantPath != "" && got.ExtractedPath != tc.wantPath {
				t.Errorf("ExtractedPath mismatch: got %q, want %q", got.ExtractedPath, tc.wantPath)
			}
			if strings.Contains(got.CleanTitle, "/Users/") {
				t.Errorf("CleanTitle must not contain raw absolute path: %q", got.CleanTitle)
			}
		})
	}
}

func TestCleanTaskSummary_DeduplicatesAndTruncates(t *testing.T) {
	// 1. Raw prompt with long path repeating clean title -> only remaining detail or empty
	clean := CleanTaskTitle("", "在项目 /Users/demo/projects/Visor 中排查并修复一个前端 UI 状态 bug。", "", "")
	sum := CleanTaskSummary(
		"在项目 /Users/demo/projects/Visor 中排查并修复一个前端 UI 状态 bug。",
		clean.CleanTitle,
		clean.ExtractedProject,
		clean.ExtractedPath,
		120,
	)
	if sum != "" {
		t.Errorf("expected duplicate summary to be deduplicated to empty, got %q", sum)
	}

	// 2. Super-long summary containing absolute paths -> scrubs paths and truncates cleanly
	longSummary := "在项目 /Users/demo/projects/Visor 中已完成全部改动：重构了标题清洗管道，移除了冗长的 /Users/demo/projects/Visor 本地路径前缀，补充了后端 clean_title 入库与兼容迁移，并在 Android 与 Mac 客户端统一展示简洁语义标题、项目小标签以及可点击查看的完整路径详情，且验证了超长摘要不会导致列表行高溢出或文本撑爆。"
	gotSum := CleanTaskSummary(longSummary, "优化任务列表标题展示", "Visor", "/Users/demo/projects/Visor", 90)
	if strings.Contains(gotSum, "/Users/") {
		t.Errorf("CleanTaskSummary leaked raw path: %q", gotSum)
	}
	if !strings.HasSuffix(gotSum, "…") {
		t.Errorf("expected truncated summary to end with ellipsis, got %q", gotSum)
	}
	if len([]rune(gotSum)) > 92 {
		t.Errorf("summary exceeded maxRunes: len=%d, text=%q", len([]rune(gotSum)), gotSum)
	}
}
