use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet, VecDeque};
use std::process::Command;
use std::sync::{Arc, Mutex};
use std::time::{SystemTime, UNIX_EPOCH};

/// Payload sent from WebView IPC (`notify_blocked_task`) when a task newly enters blocked state.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct BlockedNotificationPayload {
    pub uid: String,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub task_title: String,
    #[serde(default)]
    pub project: String,
    #[serde(default = "default_priority")]
    pub priority: String, // P0 | P1 | P2
    #[serde(default)]
    pub blocked_type: String,
    #[serde(default)]
    pub reason: String,
    #[serde(default)]
    pub action_required: String,
    #[serde(default)]
    pub source: String, // local_agent | task | approval | summary
    #[serde(default)]
    pub node_id: String,
    #[serde(default)]
    pub task_id: String,
    #[serde(default)]
    pub subtask_id: String,
    #[serde(default)]
    pub conv_id: String,
    #[serde(default)]
    pub approval_id: String,
    #[serde(default)]
    pub force: bool,
}

fn default_priority() -> String {
    "P1".to_string()
}

/// Deep-link target passed back to the WebView when the user clicks a macOS notification.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct NotificationTarget {
    pub uid: String,
    #[serde(default)]
    pub source: String,
    #[serde(default)]
    pub node_id: String,
    #[serde(default)]
    pub task_id: String,
    #[serde(default)]
    pub subtask_id: String,
    #[serde(default)]
    pub conv_id: String,
    #[serde(default)]
    pub approval_id: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ThrottleDecision {
    Allow,
    SkipDuplicate,
    SkipCooldown,
    SkipBurstLimit,
}

impl ThrottleDecision {
    pub fn as_str(self) -> &'static str {
        match self {
            ThrottleDecision::Allow => "allowed",
            ThrottleDecision::SkipDuplicate => "dedup_same_state",
            ThrottleDecision::SkipCooldown => "throttled_cooldown",
            ThrottleDecision::SkipBurstLimit => "throttled_burst",
        }
    }
}

#[derive(Debug, Clone)]
struct TaskNotifyRecord {
    fingerprint: String,
    priority_rank: u8,
    last_sent_at: u64,
    currently_blocked: bool,
}

const MAX_NOTIFY_RECORDS: usize = 500;

/// Per-task deduplication, cooldown, escalation bypass, and global burst limiter.
pub struct NotificationThrottle {
    cooldown_secs: u64,
    burst_window_secs: u64,
    burst_max: usize,
    records: HashMap<String, TaskNotifyRecord>,
    recent_sends: VecDeque<u64>,
}

impl NotificationThrottle {
    pub fn new(cooldown_secs: u64, burst_window_secs: u64, burst_max: usize) -> Self {
        Self {
            cooldown_secs,
            burst_window_secs,
            burst_max,
            records: HashMap::new(),
            recent_sends: VecDeque::new(),
        }
    }

    pub fn default_policy() -> Self {
        // 30 min (1800s) per-blocker cooldown; max 3 individual alerts per 15s burst window
        Self::new(1800, 15, 3)
    }

    fn priority_rank(p: &str) -> u8 {
        match p.trim().to_ascii_uppercase().as_str() {
            "P0" => 0,
            "P1" => 1,
            "P2" => 2,
            _ => 9,
        }
    }

    fn fingerprint(p: &BlockedNotificationPayload) -> String {
        format!(
            "{}|{}|{}",
            p.blocked_type.trim(),
            p.priority.trim().to_ascii_uppercase(),
            p.reason.trim()
        )
    }

    pub fn evaluate_and_record(
        &mut self,
        p: &BlockedNotificationPayload,
        now_sec: u64,
    ) -> ThrottleDecision {
        while self.recent_sends.front().is_some_and(|ts| {
            now_sec.saturating_sub(*ts) >= self.burst_window_secs
        }) {
            self.recent_sends.pop_front();
        }
        self.prune_resolved(now_sec);
        let uid = p.uid.trim();
        if uid.is_empty() {
            return ThrottleDecision::SkipDuplicate;
        }
        let fp = Self::fingerprint(p);
        let rank = Self::priority_rank(&p.priority);

        if !p.force {
            if let Some(prev) = self.records.get(uid) {
                // Same unresolved blocked state -> suppress until cooldown (30 min) has elapsed
                if prev.currently_blocked
                    && prev.fingerprint == fp
                    && prev.last_sent_at > 0
                    && now_sec.saturating_sub(prev.last_sent_at) < self.cooldown_secs
                {
                    return ThrottleDecision::SkipDuplicate;
                }
                // Priority escalation (e.g. P2 -> P0 or P1 -> P0) bypasses cooldown
                let escalated = rank < prev.priority_rank;
                if !escalated
                    && prev.last_sent_at > 0
                    && now_sec.saturating_sub(prev.last_sent_at) < self.cooldown_secs
                {
                    if let Some(rec) = self.records.get_mut(uid) {
                        rec.currently_blocked = true;
                        rec.fingerprint = fp;
                        rec.priority_rank = rank;
                    }
                    return ThrottleDecision::SkipCooldown;
                }
            }

            // Global burst rate-limit (summary notifications and P0 escalations bypass)
            let is_summary = uid == "__attention_summary__";
            if !is_summary && rank > 0 && self.recent_sends.len() >= self.burst_max {
                return ThrottleDecision::SkipBurstLimit;
            }
            if !is_summary && self.recent_sends.len() >= self.burst_max + 2 {
                return ThrottleDecision::SkipBurstLimit;
            }
        }

        if self.records.len() >= MAX_NOTIFY_RECORDS && !self.records.contains_key(uid) {
            let oldest = self.records.iter()
                .min_by_key(|(uid, rec)| (rec.currently_blocked, rec.last_sent_at, *uid))
                .map(|(uid, _)| uid.clone());
            if let Some(oldest) = oldest {
                self.records.remove(&oldest);
            }
        }
        self.records.insert(
            uid.to_string(),
            TaskNotifyRecord {
                fingerprint: fp,
                priority_rank: rank,
                last_sent_at: now_sec,
                currently_blocked: true,
            },
        );
        // Older timestamps cannot affect a decision beyond the highest burst threshold.
        if self.recent_sends.len() >= self.burst_max + 2 {
            self.recent_sends.pop_front();
        }
        self.recent_sends.push_back(now_sec);
        ThrottleDecision::Allow
    }

    fn prune_resolved(&mut self, now_sec: u64) {
        self.records.retain(|_, rec| {
            rec.currently_blocked || now_sec.saturating_sub(rec.last_sent_at) < self.cooldown_secs
        });
    }

    /// Marks tasks no longer in `active_blocked_uids` as recovered (while retaining `last_sent_at`
    /// for anti-flap cooldown protection) and returns their UIDs for delivered-notification cleanup.
    pub fn sync_active_blocked(&mut self, active_blocked_uids: &[String], now_sec: u64) -> Vec<String> {
        let active: HashSet<&str> = active_blocked_uids.iter().map(|s| s.as_str()).collect();
        let mut recovered = Vec::new();
        for (uid, rec) in self.records.iter_mut() {
            if rec.currently_blocked && !active.contains(uid.as_str()) {
                rec.currently_blocked = false;
                recovered.push(uid.clone());
            }
        }
        self.prune_resolved(now_sec);
        recovered
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct NotifyOutcome {
    pub sent: bool,
    pub decision: String,
    pub channel: String,
    pub error: Option<String>,
}

pub fn now_unix_secs() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

pub fn notification_identifier(uid: &str) -> String {
    let safe: String = uid
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '-' || c == '_' || c == '.' {
                c
            } else {
                '_'
            }
        })
        .collect();
    format!("visor.blocked.{}", safe)
}

pub fn format_notification_texts(p: &BlockedNotificationPayload) -> (String, String, String) {
    let prio = if p.priority.trim().is_empty() {
        "P1"
    } else {
        p.priority.trim()
    };
    let header_title = if !p.title.trim().is_empty() {
        p.title.trim().to_string()
    } else {
        format!("灵镜 · 待你处理 [{}]", prio)
    };

    let task_name = if p.task_title.trim().is_empty() {
        "任务等待处理".to_string()
    } else {
        p.task_title.trim().to_string()
    };
    let subtitle = if !p.project.trim().is_empty() {
        format!("[{}] {}", p.project.trim(), task_name)
    } else {
        task_name
    };

    let reason = p.reason.trim();
    let action = p.action_required.trim();
    let body = match (reason.is_empty(), action.is_empty()) {
        (false, false) => format!("{} · {}", reason, action),
        (false, true) => reason.to_string(),
        (true, false) => action.to_string(),
        (true, true) => "任务处于阻塞态，请点击查看并处理".to_string(),
    };

    (header_title, subtitle, body)
}

fn send_via_osascript(title: &str, subtitle: &str, body: &str) -> Result<(), String> {
    if let Ok(out) = Command::new("terminal-notifier")
        .args([
            "-title",
            title,
            "-subtitle",
            subtitle,
            "-message",
            body,
            "-sound",
            "Glass",
        ])
        .output()
    {
        if out.status.success() {
            return Ok(());
        }
    }
    match Command::new("osascript")
        .args([
            "-e",
            "on run argv",
            "-e",
            "display notification (item 3 of argv) with title (item 1 of argv) subtitle (item 2 of argv) sound name \"Glass\"",
            "-e",
            "end run",
            "--",
            title,
            subtitle,
            body,
        ])
        .output()
    {
        Ok(out) if out.status.success() => Ok(()),
        Ok(out) => Err(String::from_utf8_lossy(&out.stderr).trim().to_string()),
        Err(e) => Err(e.to_string()),
    }
}

pub struct Notifier {
    throttle: Arc<Mutex<NotificationThrottle>>,
    use_user_notifications: bool,
}

impl Notifier {
    pub fn new<F>(on_click: F) -> Self
    where
        F: Fn(NotificationTarget) + Send + Sync + 'static,
    {
        let use_un = macos_un::init(on_click);
        Self {
            throttle: Arc::new(Mutex::new(NotificationThrottle::default_policy())),
            use_user_notifications: use_un,
        }
    }

    pub fn channel_name(&self) -> &'static str {
        if self.use_user_notifications {
            "user_notifications"
        } else {
            "osascript"
        }
    }

    pub fn notify_blocked(&self, payload: &BlockedNotificationPayload) -> NotifyOutcome {
        let now = now_unix_secs();
        let decision = {
            let mut guard = self.throttle.lock().unwrap();
            guard.evaluate_and_record(payload, now)
        };
        if decision != ThrottleDecision::Allow {
            return NotifyOutcome {
                sent: false,
                decision: decision.as_str().to_string(),
                channel: self.channel_name().to_string(),
                error: None,
            };
        }

        let (title, subtitle, body) = format_notification_texts(payload);
        if self.use_user_notifications {
            match macos_un::post_notification(payload, &title, &subtitle, &body) {
                Ok(()) => {
                    return NotifyOutcome {
                        sent: true,
                        decision: decision.as_str().to_string(),
                        channel: "user_notifications".to_string(),
                        error: None,
                    };
                }
                Err(un_err) => {
                    // Graceful fallback to osascript if UNUserNotificationCenter fails
                    if send_via_osascript(&title, &subtitle, &body).is_ok() {
                        return NotifyOutcome {
                            sent: true,
                            decision: decision.as_str().to_string(),
                            channel: "osascript_fallback".to_string(),
                            error: Some(un_err),
                        };
                    }
                    return NotifyOutcome {
                        sent: false,
                        decision: "error".to_string(),
                        channel: "user_notifications".to_string(),
                        error: Some(un_err),
                    };
                }
            }
        }

        match send_via_osascript(&title, &subtitle, &body) {
            Ok(()) => NotifyOutcome {
                sent: true,
                decision: decision.as_str().to_string(),
                channel: "osascript".to_string(),
                error: None,
            },
            Err(e) => NotifyOutcome {
                sent: false,
                decision: "error".to_string(),
                channel: "osascript".to_string(),
                error: Some(e),
            },
        }
    }

    pub fn sync_active_blocked(&self, active_uids: &[String]) -> usize {
        let recovered = {
            let mut guard = self.throttle.lock().unwrap();
            guard.sync_active_blocked(active_uids, now_unix_secs())
        };
        if self.use_user_notifications && !recovered.is_empty() {
            let ids: Vec<String> = recovered
                .iter()
                .map(|u| notification_identifier(u))
                .collect();
            macos_un::remove_delivered(&ids);
        }
        recovered.len()
    }
}

pub fn activate_app_foreground() {
    macos_un::activate_app_foreground();
}

#[cfg(target_os = "macos")]
mod macos_un {
    use super::{notification_identifier, NotificationTarget, BlockedNotificationPayload};
    use block2::{Block, RcBlock};
    use objc2::mutability::InteriorMutable;
    use objc2::rc::{autoreleasepool, Id};
    use objc2::runtime::{AnyClass, AnyObject, Bool, NSObject};
    use objc2::{declare_class, msg_send, msg_send_id, ClassType, DeclaredClass};
    use objc2_app_kit::NSApplication;
    use objc2_foundation::{MainThreadMarker, NSArray, NSBundle, NSString};
    use std::ptr::NonNull;
    use std::sync::OnceLock;

    #[link(name = "UserNotifications", kind = "framework")]
    extern "C" {}

    // Exact macOS SDK bitmasks (verified in UserNotifications/UNUserNotificationCenter.h)
    const UN_AUTH_BADGE: usize = 1 << 0;
    const UN_AUTH_SOUND: usize = 1 << 1;
    const UN_AUTH_ALERT: usize = 1 << 2;

    const UN_PRESENT_SOUND: usize = 1 << 1;
    const UN_PRESENT_LIST: usize = 1 << 3;
    const UN_PRESENT_BANNER: usize = 1 << 4;

    static CLICK_HANDLER: OnceLock<Box<dyn Fn(NotificationTarget) + Send + Sync>> = OnceLock::new();
    // Retain delegate for the lifetime of the process since UNUserNotificationCenter holds a weak ref.
    static DELEGATE_RETAINED: OnceLock<usize> = OnceLock::new();

    declare_class!(
        struct VisorNotificationDelegate;

        unsafe impl ClassType for VisorNotificationDelegate {
            type Super = NSObject;
            type Mutability = InteriorMutable;
            const NAME: &'static str = "VisorNotificationDelegate";
        }

        impl DeclaredClass for VisorNotificationDelegate {}

        unsafe impl VisorNotificationDelegate {
            #[method(userNotificationCenter:willPresentNotification:withCompletionHandler:)]
            fn will_present(
                &self,
                _center: *mut AnyObject,
                _notification: *mut AnyObject,
                completion_handler: *const Block<dyn Fn(usize)>,
            ) {
                if !completion_handler.is_null() {
                    let options = UN_PRESENT_BANNER | UN_PRESENT_LIST | UN_PRESENT_SOUND;
                    unsafe { (*completion_handler).call((options,)) };
                }
            }

            #[method(userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:)]
            fn did_receive_response(
                &self,
                _center: *mut AnyObject,
                response: *mut AnyObject,
                completion_handler: *const Block<dyn Fn()>,
            ) {
                if !response.is_null() {
                    let target = autoreleasepool(|_| unsafe { extract_target_from_response(response) });
                    if let Some(target) = target {
                        if let Some(cb) = CLICK_HANDLER.get() {
                            cb(target);
                        }
                    }
                }
                if !completion_handler.is_null() {
                    unsafe { (*completion_handler).call(()) };
                }
            }
        }
    );

    unsafe fn dict_get_string(dict: *mut AnyObject, key: &str) -> String {
        if dict.is_null() {
            return String::new();
        }
        let ns_key = NSString::from_str(key);
        let val: *mut AnyObject = msg_send![dict, objectForKey: &*ns_key];
        if val.is_null() {
            return String::new();
        }
        let desc: Option<Id<NSString>> = msg_send_id![val, description];
        desc.map(|s| s.to_string()).unwrap_or_default()
    }

    unsafe fn extract_target_from_response(response: *mut AnyObject) -> Option<NotificationTarget> {
        let notification: *mut AnyObject = msg_send![response, notification];
        if notification.is_null() {
            return None;
        }
        let request: *mut AnyObject = msg_send![notification, request];
        if request.is_null() {
            return None;
        }
        let content: *mut AnyObject = msg_send![request, content];
        if content.is_null() {
            return None;
        }
        let user_info: *mut AnyObject = msg_send![content, userInfo];
        if user_info.is_null() {
            return None;
        }
        let uid = dict_get_string(user_info, "target_uid");
        if uid.is_empty() {
            return None;
        }
        Some(NotificationTarget {
            uid,
            source: dict_get_string(user_info, "source"),
            node_id: dict_get_string(user_info, "node_id"),
            task_id: dict_get_string(user_info, "task_id"),
            subtask_id: dict_get_string(user_info, "subtask_id"),
            conv_id: dict_get_string(user_info, "conv_id"),
            approval_id: dict_get_string(user_info, "approval_id"),
        })
    }

    pub fn is_bundled_app() -> bool {
        unsafe { NSBundle::mainBundle().bundleIdentifier().is_some() }
    }

    pub fn init<F>(on_click: F) -> bool
    where
        F: Fn(NotificationTarget) + Send + Sync + 'static,
    {
        let _ = CLICK_HANDLER.set(Box::new(on_click));
        if !is_bundled_app() {
            return false;
        }
        unsafe {
            let Some(center_cls) = AnyClass::get("UNUserNotificationCenter") else {
                return false;
            };
            let center: *mut AnyObject = msg_send![center_cls, currentNotificationCenter];
            if center.is_null() {
                return false;
            }

            // Create and retain delegate once
            let delegate_ptr = *DELEGATE_RETAINED.get_or_init(|| {
                let d: Id<VisorNotificationDelegate> =
                    msg_send_id![VisorNotificationDelegate::class(), new];
                let raw = Id::into_raw(d);
                raw as usize
            }) as *mut AnyObject;
            let _: () = msg_send![center, setDelegate: delegate_ptr];

            // Request notification permission asynchronously (Alert | Sound | Badge)
            let auth_block = RcBlock::new(|_granted: Bool, _err: *mut AnyObject| {});
            let options = UN_AUTH_ALERT | UN_AUTH_SOUND | UN_AUTH_BADGE;
            let _: () = msg_send![
                center,
                requestAuthorizationWithOptions: options,
                completionHandler: &*auth_block
            ];
            true
        }
    }

    pub fn post_notification(
        payload: &BlockedNotificationPayload,
        title: &str,
        subtitle: &str,
        body: &str,
    ) -> Result<(), String> {
        autoreleasepool(|_| {
            if !is_bundled_app() {
                return Err("not running in .app bundle".to_string());
            }
            unsafe {
                let center_cls = AnyClass::get("UNUserNotificationCenter")
                    .ok_or_else(|| "UNUserNotificationCenter unavailable".to_string())?;
                let content_cls = AnyClass::get("UNMutableNotificationContent")
                    .ok_or_else(|| "UNMutableNotificationContent unavailable".to_string())?;
                let req_cls = AnyClass::get("UNNotificationRequest")
                    .ok_or_else(|| "UNNotificationRequest unavailable".to_string())?;
                let sound_cls = AnyClass::get("UNNotificationSound");

                let center: *mut AnyObject = msg_send![center_cls, currentNotificationCenter];
                if center.is_null() {
                    return Err("currentNotificationCenter returned null".to_string());
                }

                let content: Id<AnyObject> = msg_send_id![content_cls, new];
                let ns_title = NSString::from_str(title);
                let ns_sub = NSString::from_str(subtitle);
                let ns_body = NSString::from_str(body);
                let _: () = msg_send![&*content, setTitle: &*ns_title];
                let _: () = msg_send![&*content, setSubtitle: &*ns_sub];
                let _: () = msg_send![&*content, setBody: &*ns_body];

                if !payload.project.trim().is_empty() {
                    let ns_thread = NSString::from_str(payload.project.trim());
                    let _: () = msg_send![&*content, setThreadIdentifier: &*ns_thread];
                }

                if let Some(sc) = sound_cls {
                    let sound: *mut AnyObject = msg_send![sc, defaultSound];
                    if !sound.is_null() {
                        let _: () = msg_send![&*content, setSound: sound];
                    }
                }

                // Attach deep-link target metadata in userInfo so clicking focuses the exact task
                if let Some(dict_cls) = AnyClass::get("NSMutableDictionary") {
                    let user_info: Id<AnyObject> = msg_send_id![dict_cls, new];
                    let pairs = [
                        ("target_uid", payload.uid.as_str()),
                        ("source", payload.source.as_str()),
                        ("node_id", payload.node_id.as_str()),
                        ("task_id", payload.task_id.as_str()),
                        ("subtask_id", payload.subtask_id.as_str()),
                        ("conv_id", payload.conv_id.as_str()),
                        ("approval_id", payload.approval_id.as_str()),
                    ];
                    for (k, v) in pairs {
                        let ns_k = NSString::from_str(k);
                        let ns_v = NSString::from_str(v);
                        let _: () = msg_send![&*user_info, setObject: &*ns_v, forKey: &*ns_k];
                    }
                    let _: () = msg_send![&*content, setUserInfo: &*user_info];
                }

                let req_id = NSString::from_str(&notification_identifier(&payload.uid));
                let nil_trigger: *mut AnyObject = std::ptr::null_mut();
                let req: Option<Id<AnyObject>> = msg_send_id![
                    req_cls,
                    requestWithIdentifier: &*req_id,
                    content: &*content,
                    trigger: nil_trigger
                ];
                let Some(req) = req else {
                    return Err("failed to build UNNotificationRequest".to_string());
                };

                let add_block = RcBlock::new(|_err: *mut AnyObject| {});
                let _: () = msg_send![
                    center,
                    addNotificationRequest: &*req,
                    withCompletionHandler: &*add_block
                ];
                Ok(())
            }
        })
    }

    pub fn remove_delivered(identifiers: &[String]) {
        autoreleasepool(|_| {
            if !is_bundled_app() || identifiers.is_empty() {
                return;
            }
            unsafe {
                let Some(center_cls) = AnyClass::get("UNUserNotificationCenter") else {
                    return;
                };
                let center: *mut AnyObject = msg_send![center_cls, currentNotificationCenter];
                if center.is_null() {
                    return;
                }
                let ns_ids: Vec<Id<NSString>> =
                    identifiers.iter().map(|s| NSString::from_str(s)).collect();
                let arr = NSArray::from_vec(ns_ids);
                let _: () = msg_send![center, removeDeliveredNotificationsWithIdentifiers: &*arr];
            }
        })
    }

    pub fn activate_app_foreground() {
        if let Some(mtm) = MainThreadMarker::new() {
            let app = NSApplication::sharedApplication(mtm);
            #[allow(deprecated)]
            app.activateIgnoringOtherApps(true);
        } else {
            // Best-effort fallback if ever invoked off main thread
            let _ = NonNull::<AnyObject>::dangling();
        }
    }
}

#[cfg(not(target_os = "macos"))]
mod macos_un {
    use super::{BlockedNotificationPayload, NotificationTarget};
    pub fn init<F>(_on_click: F) -> bool
    where
        F: Fn(NotificationTarget) + Send + Sync + 'static,
    {
        false
    }
    pub fn post_notification(
        _payload: &BlockedNotificationPayload,
        _title: &str,
        _subtitle: &str,
        _body: &str,
    ) -> Result<(), String> {
        Err("macOS only".to_string())
    }
    pub fn remove_delivered(_identifiers: &[String]) {}
    pub fn activate_app_foreground() {}
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_payload(uid: &str, prio: &str, btype: &str, reason: &str) -> BlockedNotificationPayload {
        BlockedNotificationPayload {
            uid: uid.to_string(),
            title: String::new(),
            task_title: "修复登录鉴权".to_string(),
            project: "Visor".to_string(),
            priority: prio.to_string(),
            blocked_type: btype.to_string(),
            reason: reason.to_string(),
            action_required: "请检查 API Key 后重试".to_string(),
            source: "task".to_string(),
            node_id: "node_1".to_string(),
            task_id: "task_1".to_string(),
            subtask_id: "sub_1".to_string(),
            conv_id: String::new(),
            approval_id: String::new(),
            force: false,
        }
    }

    #[test]
    fn dedup_cooldown_escalation_and_recovery() {
        let mut th = NotificationThrottle::new(600, 15, 3);
        let p1 = sample_payload("task:t1", "P1", "stalled", "运行超过 5 分钟无进展");

        // 1. First entry -> Allow
        assert_eq!(th.evaluate_and_record(&p1, 1000), ThrottleDecision::Allow);

        // 2. Repeated poll in same blocked state -> SkipDuplicate
        assert_eq!(th.evaluate_and_record(&p1, 1010), ThrottleDecision::SkipDuplicate);

        // 3. Task recovers then rapidly flaps back within cooldown -> SkipCooldown
        let rec = th.sync_active_blocked(&[], 1020);
        assert_eq!(rec, vec!["task:t1".to_string()]);
        assert_eq!(th.evaluate_and_record(&p1, 1050), ThrottleDecision::SkipCooldown);

        // 4. Priority escalates from P1 -> P0 -> bypasses cooldown!
        let p0 = sample_payload("task:t1", "P0", "waiting_approval", "高危命令等待审批");
        assert_eq!(th.evaluate_and_record(&p0, 1060), ThrottleDecision::Allow);

        // 5. After recovery + cooldown elapsed -> Allow again
        let _ = th.sync_active_blocked(&[], 1100);
        assert_eq!(th.evaluate_and_record(&p1, 1700), ThrottleDecision::Allow);
    }

    #[test]
    fn burst_limit_caps_flood_but_allows_summary() {
        let mut th = NotificationThrottle::new(600, 15, 2);
        let a = sample_payload("task:a", "P1", "stalled", "停滞 A");
        let b = sample_payload("task:b", "P2", "pending_review", "待验收 B");
        let c = sample_payload("task:c", "P1", "stalled", "停滞 C");
        let sum = sample_payload("__attention_summary__", "P1", "summary", "另有 3 个任务进入阻塞态");

        assert_eq!(th.evaluate_and_record(&a, 2000), ThrottleDecision::Allow);
        assert_eq!(th.evaluate_and_record(&b, 2001), ThrottleDecision::Allow);
        assert_eq!(th.evaluate_and_record(&c, 2002), ThrottleDecision::SkipBurstLimit);
        assert_eq!(th.evaluate_and_record(&sum, 2003), ThrottleDecision::Allow);
    }

    #[test]
    fn forced_notifications_prune_expired_sends_and_resolved_records() {
        let mut th = NotificationThrottle::new(60, 15, 2);
        let old = sample_payload("old", "P1", "stalled", "old");
        assert_eq!(th.evaluate_and_record(&old, 100), ThrottleDecision::Allow);
        assert_eq!(th.sync_active_blocked(&[], 101), ["old".to_owned()]);
        assert!(th.records.contains_key("old"));

        let mut forced = sample_payload("forced", "P1", "stalled", "forced");
        forced.force = true;
        for _ in 0..20 {
            assert_eq!(th.evaluate_and_record(&forced, 160), ThrottleDecision::Allow);
        }
        assert!(!th.records.contains_key("old"));
        assert_eq!(th.recent_sends.len(), 4);
        th.evaluate_and_record(&forced, 175);
        assert_eq!(th.recent_sends, [175]);
        // A recovery sync still reports delivered notifications before evicting their records.
        assert_eq!(th.sync_active_blocked(&[], 235), ["forced".to_owned()]);
        assert!(th.records.is_empty());
    }

    #[test]
    fn record_cap_evicts_oldest_resolved_then_oldest_active() {
        let mut th = NotificationThrottle::new(3600, 15, 2);
        let mut p = sample_payload("", "P1", "stalled", "waiting");
        p.force = true;
        for i in 0..MAX_NOTIFY_RECORDS {
            p.uid = format!("task:{i}");
            th.evaluate_and_record(&p, 100 + i as u64);
        }
        let active: Vec<_> = (0..MAX_NOTIFY_RECORDS)
            .filter(|i| *i != 1 && *i != 2)
            .map(|i| format!("task:{i}"))
            .collect();
        th.sync_active_blocked(&active, 700);
        for (uid, time) in [("new:first", 701), ("new:second", 702), ("new:third", 703)] {
            p.uid = uid.to_owned();
            th.evaluate_and_record(&p, time);
            assert_eq!(th.records.len(), MAX_NOTIFY_RECORDS);
            assert!(th.records.contains_key(uid));
            match time {
                701 => {
                    assert!(!th.records.contains_key("task:1"));
                    assert!(th.records.contains_key("task:2"));
                    assert!(th.records.contains_key("task:0"));
                }
                702 => {
                    assert!(!th.records.contains_key("task:2"));
                    assert!(th.records.contains_key("task:0"));
                }
                _ => assert!(!th.records.contains_key("task:0")),
            }
        }
    }

    #[test]
    fn formats_notification_texts_cleanly() {
        let p = sample_payload("task:t1", "P0", "missing_auth", "缺少 API Key");
        let (title, sub, body) = format_notification_texts(&p);
        assert_eq!(title, "灵镜 · 待你处理 [P0]");
        assert_eq!(sub, "[Visor] 修复登录鉴权");
        assert!(body.contains("缺少 API Key"));
        assert!(body.contains("请检查 API Key 后重试"));
    }
}
