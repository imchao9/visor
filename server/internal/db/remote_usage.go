package db

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// RemoteUsageEvent represents a single aggregated, privacy-safe count increment
// (never contains typed text, URLs, or screen contents).
type RemoteUsageEvent struct {
	ActionKey  string `json:"action_key"`
	Label      string `json:"label,omitempty"`
	Source     string `json:"source,omitempty"` // gesture | button | trackpad | canvas | hotkey
	Count      int    `json:"count"`
	LastUsedAt int64  `json:"last_used_at,omitempty"`
}

type RemoteUsageRankItem struct {
	ActionKey  string  `json:"action_key"`
	Label      string  `json:"label"`
	Count      int     `json:"count"`
	GestureCnt int     `json:"gesture_count"`
	ButtonCnt  int     `json:"button_count"`
	SharePct   float64 `json:"share_pct"`
	TopSource  string  `json:"top_source"`
	LastUsedAt int64   `json:"last_used_at"`
}

type RemoteUsageSuggestion struct {
	ActionKey string `json:"action_key"`
	Label     string `json:"label"`
	Count     int    `json:"count"`
	Reason    string `json:"reason"`
}

type RemoteUsageSummary struct {
	Days               int                     `json:"days"`
	TotalEvents        int                     `json:"total_events"`
	GestureEvents      int                     `json:"gesture_events"`
	BySource           map[string]int          `json:"by_source"`
	TopActions         []RemoteUsageRankItem   `json:"top_actions"`
	GestureSuggestions []RemoteUsageSuggestion `json:"gesture_suggestions"`
	UpdatedAt          int64                   `json:"updated_at"`
}

func sanitizeUsageKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 48 {
		s = s[:48]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == ':' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeUsageSource(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "gesture", "button", "trackpad", "canvas", "hotkey":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "button"
	}
}

func defaultUsageLabel(actionKey string) string {
	labels := map[string]string{
		"click":            "左键单击",
		"double_click":     "双击",
		"right_click":      "鼠标右键",
		"drag":             "拖拽 / 框选",
		"scroll_vertical":  "上下滚屏",
		"scroll_horizontal":"左右横向滚屏",
		"mission_control":  "调度中心",
		"show_desktop":     "显示桌面",
		"app_windows":      "应用窗口",
		"space_prev":       "上一桌面空间",
		"space_next":       "下一桌面空间",
		"spotlight":        "Spotlight 搜索",
		"cmd_tab":          "⌘Tab 切换应用",
		"esc":              "Esc 返回/取消",
		"cmd_z":            "⌘Z 撤销",
		"cmd_c":            "⌘C 复制",
		"cmd_v":            "⌘V 粘贴",
		"cmd_w":            "⌘W 关闭标签/窗口",
		"browser_back":     "浏览器后退",
		"browser_forward":  "浏览器前进",
		"enter":            "回车确认",
		"backspace":        "退格删除",
		"switch_display":   "切换显示器",
		"open_keyboard":    "呼出输入键盘",
		"open_terminal":    "打开远程终端",
		"rotate_screen":    "切换横竖屏",
	}
	if l, ok := labels[actionKey]; ok {
		return l
	}
	return actionKey
}

// RecordRemoteUsageBatch atomically upserts sanitized remote-control action counters.
func (s *Store) RecordRemoteUsageBatch(events []RemoteUsageEvent) error {
	if len(events) == 0 {
		return nil
	}
	now := time.Now()
	dayKey := now.Format("2006-01-02")
	nowUnix := now.Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
INSERT INTO remote_usage_stats (day_key, action_key, source, label, count, last_used_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(day_key, action_key, source) DO UPDATE SET
	count = count + excluded.count,
	label = CASE WHEN excluded.label != '' THEN excluded.label ELSE remote_usage_stats.label END,
	last_used_at = MAX(remote_usage_stats.last_used_at, excluded.last_used_at);`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		key := sanitizeUsageKey(ev.ActionKey)
		if key == "" || ev.Count <= 0 {
			continue
		}
		cnt := ev.Count
		if cnt > 10000 {
			cnt = 10000
		}
		src := sanitizeUsageSource(ev.Source)
		label := strings.TrimSpace(ev.Label)
		if len([]rune(label)) > 24 {
			label = string([]rune(label)[:24])
		}
		if label == "" {
			label = defaultUsageLabel(key)
		}
		ts := ev.LastUsedAt
		if ts <= 0 {
			ts = nowUnix
		}
		if _, err := stmt.Exec(dayKey, key, src, label, cnt, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetRemoteUsageSummary aggregates top remote control actions over the last N days
// and builds tailored gesture-binding suggestions based on the user's real habits.
func (s *Store) GetRemoteUsageSummary(days int) (RemoteUsageSummary, error) {
	if days <= 0 || days > 90 {
		days = 30
	}
	cutoffDay := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := s.db.Query(`
SELECT action_key, source, label, SUM(count) AS total_cnt, MAX(last_used_at) AS last_ts
FROM remote_usage_stats
WHERE day_key >= ?
GROUP BY action_key, source;`, cutoffDay)
	if err != nil {
		return RemoteUsageSummary{}, err
	}
	defer rows.Close()

	byAction := map[string]*RemoteUsageRankItem{}
	topSrcCnt := map[string]int{}
	bySource := map[string]int{}
	totalEvents := 0
	gestureEvents := 0

	for rows.Next() {
		var key, src, label string
		var cnt int
		var lastTs int64
		if err := rows.Scan(&key, &src, &label, &cnt, &lastTs); err != nil {
			continue
		}
		totalEvents += cnt
		bySource[src] += cnt
		if src == "gesture" {
			gestureEvents += cnt
		}
		item, ok := byAction[key]
		if !ok {
			if label == "" {
				label = defaultUsageLabel(key)
			}
			item = &RemoteUsageRankItem{
				ActionKey: key,
				Label:     label,
			}
			byAction[key] = item
		}
		item.Count += cnt
		if cnt > topSrcCnt[key] {
			topSrcCnt[key] = cnt
			item.TopSource = src
		}
		if src == "gesture" {
			item.GestureCnt += cnt
		} else {
			item.ButtonCnt += cnt
		}
		if lastTs > item.LastUsedAt {
			item.LastUsedAt = lastTs
		}
	}

	ranked := make([]RemoteUsageRankItem, 0, len(byAction))
	for _, it := range byAction {
		if totalEvents > 0 {
			it.SharePct = float64((it.Count*1000)/totalEvents) / 10.0
		}
		ranked = append(ranked, *it)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Count != ranked[j].Count {
			return ranked[i].Count > ranked[j].Count
		}
		return ranked[i].LastUsedAt > ranked[j].LastUsedAt
	})
	if len(ranked) > 20 {
		ranked = ranked[:20]
	}

	suggestions := make([]RemoteUsageSuggestion, 0, 4)
	bindableShortcuts := map[string]bool{
		"mission_control": true,
		"show_desktop":    true,
		"app_windows":     true,
		"space_prev":      true,
		"space_next":      true,
		"spotlight":       true,
		"cmd_tab":         true,
		"esc":             true,
		"undo":            true,
		"cmd_z":           true,
		"copy":            true,
		"paste":           true,
		"close_tab":       true,
		"browser_back":    true,
		"browser_forward": true,
		"toggle_keyboard": true,
		"switch_display":  true,
	}
	for _, it := range ranked {
		if len(suggestions) >= 4 {
			break
		}
		if bindableShortcuts[it.ActionKey] && it.ButtonCnt >= 3 && it.ButtonCnt > it.GestureCnt {
			suggestions = append(suggestions, RemoteUsageSuggestion{
				ActionKey: it.ActionKey,
				Label:     it.Label,
				Count:     it.ButtonCnt,
				Reason:    fmt.Sprintf("近 %d 天通过按钮触发 %d 次，推荐绑定到三指手势直达", days, it.ButtonCnt),
			})
		}
	}

	return RemoteUsageSummary{
		Days:               days,
		TotalEvents:        totalEvents,
		GestureEvents:      gestureEvents,
		BySource:           bySource,
		TopActions:         ranked,
		GestureSuggestions: suggestions,
		UpdatedAt:          time.Now().Unix(),
	}, nil
}
