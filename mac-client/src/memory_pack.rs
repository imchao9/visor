use serde::Serialize;
use std::collections::HashSet;
use std::fs::{self, File};
use std::io::Read;
use std::path::{Path, PathBuf};

const DEFAULT_MAX_CHARS: usize = 8000;
const MIN_MAX_CHARS: usize = 512;
const MAX_MAX_CHARS: usize = 64000;
const DEFAULT_MAX_DEPTH: usize = 10;
const MAX_READ_BYTES: usize = 512 * 1024;
const MIN_TRUNCATED_CHARS: usize = 48;

const BEGIN_MARKER: &str = "<<<VISOR_PROJECT_MEMORY_BEGIN>>>";
const END_MARKER: &str = "<<<VISOR_PROJECT_MEMORY_END>>>";
const USER_MARKER: &str = "<<<VISOR_USER_INSTRUCTION>>>";

const DEFAULT_CANDIDATES: [&str; 4] = ["AGENTS.md", "CLAUDE.md", ".cursor/rules", ".cursorrules"];

#[derive(Debug, Clone, Serialize)]
pub struct MemoryPackFileMeta {
    pub path: String,
    pub chars: usize,
    #[serde(skip_serializing_if = "is_zero")]
    pub distance: usize,
    #[serde(skip_serializing_if = "is_zero")]
    pub priority: usize,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub truncated: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub skipped: String,
}

fn is_zero(v: &usize) -> bool {
    *v == 0
}

#[derive(Debug, Clone, Serialize)]
pub struct MemoryPackResult {
    pub enabled: bool,
    pub injected: bool,
    pub source: String,
    pub working_dir: String,
    pub matched_files: Vec<String>,
    pub skipped_files: Vec<String>,
    pub files: Vec<MemoryPackFileMeta>,
    pub total_chars: usize,
    pub max_chars: usize,
    pub truncated: bool,
    pub deduplicated: bool,
    pub memory_block: String,
    pub final_prompt: String,
}

#[derive(Debug, Clone)]
struct DiscoveredRule {
    path: String,
    real_path: String,
    norm_content: String,
    distance: usize,
    priority: usize,
    sub_name: String,
}

fn home_dir_opt() -> Option<PathBuf> {
    std::env::var_os("HOME").map(PathBuf::from)
}

fn is_supported_subfile(name: &str) -> bool {
    if name.starts_with('.') {
        return false;
    }
    match Path::new(name).extension().and_then(|s| s.to_str()) {
        None => true,
        Some(ext) => matches!(ext.to_ascii_lowercase().as_str(), "md" | "mdc" | "txt"),
    }
}

fn load_rule_file(
    full: &Path,
    distance: usize,
    priority: usize,
    sub_name: String,
    seen_real: &mut HashSet<String>,
) -> Option<DiscoveredRule> {
    let meta = fs::metadata(full).ok()?;
    if !meta.is_file() {
        return None;
    }
    let real_path = fs::canonicalize(full)
        .unwrap_or_else(|_| full.to_path_buf())
        .to_string_lossy()
        .to_string();
    if seen_real.contains(&real_path) {
        return None;
    }
    let mut f = File::open(full).ok()?;
    let mut buf = Vec::new();
    let _ = f.by_ref().take(MAX_READ_BYTES as u64).read_to_end(&mut buf);
    if buf.is_empty() || buf.contains(&0) {
        return None;
    }
    let raw = String::from_utf8_lossy(&buf).replace("\r\n", "\n");
    let norm = raw.trim().to_string();
    if norm.is_empty() {
        return None;
    }
    seen_real.insert(real_path.clone());
    Some(DiscoveredRule {
        path: full.to_string_lossy().to_string(),
        real_path,
        norm_content: norm,
        distance,
        priority,
        sub_name,
    })
}

fn clip_chars_on_line_boundary(s: &str, max_chars: usize) -> String {
    if max_chars == 0 {
        return String::new();
    }
    let chars: Vec<char> = s.chars().collect();
    if chars.len() <= max_chars {
        return s.to_string();
    }
    let mut cut = max_chars;
    let floor = (max_chars * 3) / 4;
    for i in (floor..max_chars).rev() {
        if chars[i] == '\n' {
            cut = i;
            break;
        }
    }
    chars[..cut]
        .iter()
        .collect::<String>()
        .trim_end_matches(|c| c == ' ' || c == '\t' || c == '\n')
        .to_string()
}

fn is_already_in_prompt(norm_prompt: &str, rule: &DiscoveredRule) -> bool {
    if norm_prompt.is_empty() || rule.norm_content.is_empty() {
        return false;
    }
    if norm_prompt.contains(&rule.norm_content) {
        return true;
    }
    if norm_prompt.contains(BEGIN_MARKER) {
        let tag = format!("[规则来源: {}]", rule.path);
        let real_tag = format!("[规则来源: {}]", rule.real_path);
        if norm_prompt.contains(&tag) || norm_prompt.contains(&real_tag) {
            return true;
        }
    }
    false
}

pub fn collect_memory_pack(payload: &serde_json::Value) -> MemoryPackResult {
    let working_dir_raw = payload
        .get("working_dir")
        .and_then(|v| v.as_str())
        .unwrap_or("")
        .trim();
    let prompt = payload
        .get("prompt")
        .and_then(|v| v.as_str())
        .unwrap_or("");
    let enabled = payload
        .get("enabled")
        .and_then(|v| v.as_bool())
        .unwrap_or(true);
    let max_chars_raw = payload
        .get("max_chars")
        .and_then(|v| v.as_u64())
        .unwrap_or(DEFAULT_MAX_CHARS as u64) as usize;
    let max_chars = if max_chars_raw == 0 {
        DEFAULT_MAX_CHARS
    } else {
        max_chars_raw.clamp(MIN_MAX_CHARS, MAX_MAX_CHARS)
    };
    let max_depth_raw = payload
        .get("max_depth")
        .and_then(|v| v.as_u64())
        .unwrap_or(DEFAULT_MAX_DEPTH as u64) as usize;
    let max_depth = if max_depth_raw == 0 {
        DEFAULT_MAX_DEPTH
    } else {
        max_depth_raw.clamp(1, 32)
    };
    let explicit_stop = payload
        .get("stop_dir")
        .and_then(|v| v.as_str())
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty());

    let mut result = MemoryPackResult {
        enabled,
        injected: false,
        source: "mac_client".to_string(),
        working_dir: working_dir_raw.to_string(),
        matched_files: Vec::new(),
        skipped_files: Vec::new(),
        files: Vec::new(),
        total_chars: 0,
        max_chars,
        truncated: false,
        deduplicated: false,
        memory_block: String::new(),
        final_prompt: prompt.to_string(),
    };

    if !enabled || working_dir_raw.is_empty() {
        return result;
    }

    let mut start_dir = PathBuf::from(working_dir_raw);
    if !start_dir.exists() {
        return result;
    }
    if start_dir.is_file() {
        if let Some(p) = start_dir.parent() {
            start_dir = p.to_path_buf();
        }
    }
    let clean_start = fs::canonicalize(&start_dir).unwrap_or(start_dir);
    result.working_dir = clean_start.to_string_lossy().to_string();

    let stop_dir: Option<PathBuf> = if let Some(s) = explicit_stop {
        let p = PathBuf::from(s);
        Some(fs::canonicalize(&p).unwrap_or(p))
    } else if let Some(home) = home_dir_opt() {
        let canon_home = fs::canonicalize(&home).unwrap_or(home);
        if clean_start.starts_with(&canon_home) {
            Some(canon_home)
        } else {
            None
        }
    } else {
        None
    };

    let mut discovered: Vec<DiscoveredRule> = Vec::new();
    let mut seen_real: HashSet<String> = HashSet::new();
    let mut cur = clean_start.clone();

    for dist in 0..max_depth {
        for (prio, cand) in DEFAULT_CANDIDATES.iter().enumerate() {
            let target = cur.join(cand);
            if !target.exists() {
                continue;
            }
            if target.is_dir() {
                if let Ok(rd) = fs::read_dir(&target) {
                    let mut names: Vec<String> = rd
                        .filter_map(|e| e.ok())
                        .filter(|e| e.path().is_file())
                        .filter_map(|e| e.file_name().into_string().ok())
                        .filter(|name| is_supported_subfile(name))
                        .collect();
                    names.sort();
                    for name in names {
                        let full = target.join(&name);
                        if let Some(rf) = load_rule_file(&full, dist, prio, name, &mut seen_real) {
                            discovered.push(rf);
                        }
                    }
                }
            } else if let Some(rf) = load_rule_file(&target, dist, prio, String::new(), &mut seen_real)
            {
                discovered.push(rf);
            }
        }
        if let Some(ref sd) = stop_dir {
            if cur == *sd {
                break;
            }
        }
        match cur.parent() {
            Some(parent) if parent != cur => cur = parent.to_path_buf(),
            _ => break,
        }
    }

    discovered.sort_by(|a, b| {
        a.distance
            .cmp(&b.distance)
            .then_with(|| a.priority.cmp(&b.priority))
            .then_with(|| a.sub_name.cmp(&b.sub_name))
            .then_with(|| a.path.cmp(&b.path))
    });

    if discovered.is_empty() {
        return result;
    }

    let norm_prompt = prompt.replace("\r\n", "\n");
    let mut seen_contents: HashSet<String> = HashSet::new();
    let mut candidates: Vec<DiscoveredRule> = Vec::new();
    for rf in discovered {
        if seen_contents.contains(&rf.norm_content) || is_already_in_prompt(&norm_prompt, &rf) {
            seen_contents.insert(rf.norm_content.clone());
            result.deduplicated = true;
            result.skipped_files.push(rf.path.clone());
            result.files.push(MemoryPackFileMeta {
                path: rf.path,
                chars: rf.norm_content.chars().count(),
                distance: rf.distance,
                priority: rf.priority,
                truncated: false,
                skipped: "duplicate".to_string(),
            });
            continue;
        }
        seen_contents.insert(rf.norm_content.clone());
        candidates.push(rf);
    }

    if candidates.is_empty() {
        return result;
    }

    let header = format!(
        "{}\n[Visor 项目记忆包 · 请在执行任务前先遵循以下项目约定]\n工作目录: {}",
        BEGIN_MARKER, result.working_dir
    );
    let footer = format!("\n{}", END_MARKER);
    let trunc_notice = format!(
        "\n\n[提示: 记忆包已达上限 ({} 字符)，超出部分已按「近到远 + 文件名优先级」截断，请按需读取原文件]",
        max_chars
    );
    let item_suffix = "\n…[已截断：超出记忆包体积上限，完整规则请查阅原文件]";

    let base_cost = header.chars().count() + footer.chars().count();
    let notice_cost = trunc_notice.chars().count();
    let suffix_cost = item_suffix.chars().count();

    struct Section {
        path: String,
        header: String,
        body: String,
        distance: usize,
        priority: usize,
        truncated: bool,
    }

    let mut sections: Vec<Section> = Vec::new();
    let mut used_chars = base_cost;
    let mut exhausted = false;

    for (idx, rf) in candidates.iter().enumerate() {
        let sec_head = format!("\n\n--- [规则来源: {}] ---\n", rf.path);
        let head_cost = sec_head.chars().count();
        let body_cost = rf.norm_content.chars().count();
        let has_more = idx + 1 < candidates.len();

        if exhausted {
            result.truncated = true;
            result.skipped_files.push(rf.path.clone());
            result.files.push(MemoryPackFileMeta {
                path: rf.path.clone(),
                chars: 0,
                distance: rf.distance,
                priority: rf.priority,
                truncated: false,
                skipped: "budget_exceeded".to_string(),
            });
            continue;
        }

        if used_chars + head_cost + body_cost <= max_chars
            && (!has_more || used_chars + head_cost + body_cost + notice_cost <= max_chars)
        {
            sections.push(Section {
                path: rf.path.clone(),
                header: sec_head,
                body: rf.norm_content.clone(),
                distance: rf.distance,
                priority: rf.priority,
                truncated: false,
            });
            used_chars += head_cost + body_cost;
            continue;
        }

        let needed_overhead = used_chars + notice_cost + head_cost + suffix_cost;
        if max_chars > needed_overhead && max_chars - needed_overhead >= MIN_TRUNCATED_CHARS {
            let avail = max_chars - needed_overhead;
            let clipped = format!(
                "{}{}",
                clip_chars_on_line_boundary(&rf.norm_content, avail),
                item_suffix
            );
            let clipped_len = clipped.chars().count();
            sections.push(Section {
                path: rf.path.clone(),
                header: sec_head,
                body: clipped,
                distance: rf.distance,
                priority: rf.priority,
                truncated: true,
            });
            used_chars += head_cost + clipped_len;
            result.truncated = true;
            exhausted = true;
            continue;
        }

        result.truncated = true;
        exhausted = true;
        result.skipped_files.push(rf.path.clone());
        result.files.push(MemoryPackFileMeta {
            path: rf.path.clone(),
            chars: 0,
            distance: rf.distance,
            priority: rf.priority,
            truncated: false,
            skipped: "budget_exceeded".to_string(),
        });
    }

    if sections.is_empty() {
        return result;
    }

    let mut block = String::new();
    block.push_str(&header);
    for s in sections {
        let c = s.body.chars().count();
        block.push_str(&s.header);
        block.push_str(&s.body);
        result.matched_files.push(s.path.clone());
        result.files.push(MemoryPackFileMeta {
            path: s.path,
            chars: c,
            distance: s.distance,
            priority: s.priority,
            truncated: s.truncated,
            skipped: String::new(),
        });
    }
    if result.truncated {
        block.push_str(&trunc_notice);
    }
    block.push_str(&footer);

    result.injected = true;
    result.total_chars = block.chars().count();
    result.final_prompt = if prompt.trim().is_empty() {
        block.clone()
    } else {
        format!("{}\n\n{}\n{}", block, USER_MARKER, prompt.trim())
    };
    result.memory_block = block;
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn collects_and_truncates_and_deduplicates() {
        let base = std::env::temp_dir().join(format!(
            "visor_mempack_test_{}",
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        let sub = base.join("pkg");
        fs::create_dir_all(sub.join(".cursor/rules")).unwrap();
        fs::write(sub.join("AGENTS.md"), "NEAR_AGENTS_RULE: always test").unwrap();
        fs::write(sub.join("CLAUDE.md"), "NEAR_CLAUDE_RULE: keep ui clean").unwrap();
        fs::write(
            sub.join(".cursor/rules/01.mdc"),
            "NEAR_CURSOR_RULE: use tokens",
        )
        .unwrap();
        fs::write(base.join("AGENTS.md"), "PARENT_AGENTS_RULE: monorepo root").unwrap();

        let res = collect_memory_pack(&serde_json::json!({
            "working_dir": sub.to_string_lossy(),
            "stop_dir": base.to_string_lossy(),
            "prompt": "修复页面样式",
            "enabled": true,
            "max_chars": 4000
        }));

        assert!(res.injected);
        assert!(!res.truncated);
        assert_eq!(res.matched_files.len(), 4);
        assert!(res.matched_files[0].ends_with("pkg/AGENTS.md"));
        assert!(res.matched_files[1].ends_with("pkg/CLAUDE.md"));
        assert!(res.matched_files[2].ends_with(".cursor/rules/01.mdc"));
        assert!(res.matched_files[3].ends_with("AGENTS.md"));
        assert!(res.final_prompt.starts_with(BEGIN_MARKER));
        assert!(res.final_prompt.ends_with("修复页面样式"));

        // Second pass with already injected prompt must deduplicate cleanly
        let res2 = collect_memory_pack(&serde_json::json!({
            "working_dir": sub.to_string_lossy(),
            "stop_dir": base.to_string_lossy(),
            "prompt": res.final_prompt,
            "enabled": true,
            "max_chars": 4000
        }));
        assert!(!res2.injected);
        assert!(res2.deduplicated);

        let _ = fs::remove_dir_all(&base);
    }
}
