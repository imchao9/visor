use super::{curl_local_daemon_api, visor_dir, pick_files_with_macos_dialog, UserEvent};
use std::time::{Duration, Instant};
use tao::event_loop::EventLoopProxy;
use tray_icon::{
    menu::{CheckMenuItem, Menu, MenuEvent, MenuItem, Submenu},
    TrayIcon, TrayIconBuilder,
};

pub struct Status {
    _icon: TrayIcon,
    mini: CheckMenuItem,
    openai: CheckMenuItem,
    last: Option<Instant>,
}

impl Status {
    pub fn install(proxy: EventLoopProxy<UserEvent>) -> Result<Self, Box<dyn std::error::Error>> {
        let menu = Menu::new();
        let engines = Submenu::new("🎙 默认 Skydive 引擎", true);
        let mini = CheckMenuItem::with_id("mini", "MiniSkydive", true, false, None);
        let openai = CheckMenuItem::with_id("openai", "OpenAI Skydive", true, false, None);
        engines.append_items(&[&mini, &openai])?;
        menu.append_items(&[
            &MenuItem::with_id("handoff", "⚡ 甩当前所见到手机    ⌥⌘S", true, None),
            &MenuItem::with_id("files", "📂 选择文件发到手机…", true, None),
            &engines,
            &MenuItem::with_id("show", "🖥 打开灵镜主控制台", true, None),
            &MenuItem::with_id("quit", "退出灵镜", true, None),
        ])?;
        let icon = TrayIconBuilder::new()
            .with_icon(template_icon(include_bytes!("../assets/Tray@2x.png"))?)
            .with_icon_as_template(true)
            .with_tooltip("灵镜 Visor")
            .with_menu(Box::new(menu))
            .build()?;
        MenuEvent::set_event_handler(Some(move |event: MenuEvent| {
            let _ = proxy.send_event(UserEvent::Tray(event.id.0));
        }));
        let mut status = Self {
            _icon: icon,
            mini,
            openai,
            last: None,
        };
        status.sync(true);
        Ok(status)
    }

    pub fn sync(&mut self, force: bool) {
        if !force
            && self
                .last
                .is_some_and(|t| t.elapsed() < Duration::from_millis(500))
        {
            return;
        }
        self.last = Some(Instant::now());
        let mini = std::fs::read_to_string(visor_dir().join("skydive-engine"))
            .map(|s| s.trim() == "mini")
            .unwrap_or_else(|_| std::path::Path::new("/Applications/MiniSkydive.app").exists());
        self.mini.set_checked(mini);
        self.openai.set_checked(!mini);
    }
}

pub fn perform(id: String, proxy: EventLoopProxy<UserEvent>) {
    std::thread::spawn(move || {
        let path = visor_dir().join("host_state.json");
        let result = match id.as_str() {
            "handoff" => curl_local_daemon_api(&path, "POST", "/local/handoff-to-phone", None),
            "files" => match pick_files_with_macos_dialog() {
                Ok(paths) if paths.is_empty() => return,
                Ok(paths) => curl_local_daemon_api(
                    &path,
                    "POST",
                    "/local/send",
                    Some(&serde_json::json!({"paths":paths})),
                ),
                Err(_) => return,
            },
            "mini" | "openai" => curl_local_daemon_api(
                &path,
                "POST",
                "/local/skydive",
                Some(&serde_json::json!({"engine":id})),
            ),
            _ => return,
        };
        if !matches!(result, Ok((200..=299, _))) {
            let _ = std::process::Command::new("/usr/bin/osascript")
                .args([
                    "-e",
                    r#"display notification "操作失败，请检查本机连接" with title "灵镜""#,
                ])
                .status();
        }
        let _ = proxy.send_event(UserEvent::Tray("refresh".into()));
    });
}

fn template_icon(data: &[u8]) -> Result<tray_icon::Icon, Box<dyn std::error::Error>> {
    let mut reader = png::Decoder::new(data).read_info()?;
    let mut rgba = vec![0; reader.output_buffer_size()];
    let info = reader.next_frame(&mut rgba)?;
    Ok(tray_icon::Icon::from_rgba(rgba, info.width, info.height)?)
}

#[test]
fn both_template_sizes_decode() {
    template_icon(include_bytes!("../assets/Tray.png")).unwrap();
    template_icon(include_bytes!("../assets/Tray@2x.png")).unwrap();
}
