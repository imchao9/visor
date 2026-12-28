mod memory_pack;
mod notifier;

use notifier::{BlockedNotificationPayload, NotificationTarget, Notifier};
use qrcode::render::svg;
use qrcode::QrCode;
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet, VecDeque};
use std::fs::{self, OpenOptions};
use std::io::{self, BufRead, BufReader, Read, Seek, SeekFrom};
use std::path::{Component, Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{SystemTime, UNIX_EPOCH};
use tao::dpi::LogicalSize;
use tao::event::{Event, WindowEvent};
use tao::event_loop::{ControlFlow, EventLoopBuilder};
#[cfg(target_os = "macos")]
use tao::platform::macos::WindowBuilderExtMacOS;
use tao::window::{Theme, WindowBuilder};
use wry::{DragDropEvent, WebViewBuilder};

const UI_HTML: &str = include_str!("../ui/index.html");

#[derive(Debug, Clone)]
enum UserEvent {
    #[cfg(target_os = "macos")]
    Tray(String),
    EvalJs(String),
    FocusBlockedTarget(NotificationTarget),
    DragWindow,
    SetTheme(Option<Theme>),
}

#[derive(Deserialize)]
struct IpcMessage {
    id: Option<String>,
    cmd: String,
    #[serde(default)]
    payload: serde_json::Value,
}

#[derive(Serialize)]
struct IpcReply {
    id: Option<String>,
    ok: bool,
    data: serde_json::Value,
    error: Option<String>,
}

struct DaemonManager {
    child: Option<Child>,
}

impl DaemonManager {
    fn new() -> Self {
        Self { child: None }
    }

    fn is_running(&mut self) -> bool {
        if let Some(ref mut c) = self.child {
            match c.try_wait() {
                Ok(None) => return true,
                _ => {
                    self.child = None;
                    return false;
                }
            }
        }
        false
    }

    fn stop(&mut self) {
        if let Some(mut c) = self.child.take() {
            let _ = c.kill();
            let _ = c.wait();
        }
    }
}

struct VirtualDisplayManager {
    child: Option<Child>,
    spec: String,
    display_id: u32,
}

impl VirtualDisplayManager {
    fn new() -> Self {
        Self {
            child: None,
            spec: "2560x1440@2".to_string(),
            display_id: 0,
        }
    }

    fn is_active(&mut self) -> bool {
        if let Some(ref mut c) = self.child {
            match c.try_wait() {
                Ok(None) => return true,
                _ => {
                    self.child = None;
                    self.display_id = 0;
                    return false;
                }
            }
        }
        false
    }

    fn stop(&mut self) {
        if let Some(mut c) = self.child.take() {
            // Closing stdin lets --display-holder release CGVirtualDisplay cleanly; fallback kill if needed.
            drop(c.stdin.take());
            let _ = c.kill();
            let _ = c.wait();
        }
        self.display_id = 0;
    }

    fn start(&mut self, capture_bin: &Path, spec: &str) -> Result<u32, String> {
        self.stop();
        let mut child = Command::new(capture_bin)
            .args(["--display-holder", spec])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("无法启动虚拟扩展屏: {}", e))?;
        let stdout = child.stdout.take().ok_or_else(|| "虚拟扩展屏输出管道异常".to_string())?;
        let mut reader = BufReader::new(stdout);
        let mut line = String::new();
        reader
            .read_line(&mut line)
            .map_err(|e| format!("读取扩展屏 ID 失败: {}", e))?;
        let disp_id = line
            .trim()
            .parse::<u32>()
            .ok()
            .filter(|&v| v > 0)
            .ok_or_else(|| {
                let _ = child.kill();
                let _ = child.wait();
                "macOS 未允许创建虚拟扩展屏（请检查系统版本与屏幕录制权限）".to_string()
            })?;
        self.child = Some(child);
        self.spec = spec.to_string();
        self.display_id = disp_id;
        Ok(disp_id)
    }
}

fn find_capture_binary() -> Option<PathBuf> {
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            let bundled = dir.join("visor-capture");
            if bundled.exists() {
                return Some(bundled);
            }
        }
    }
    let local = PathBuf::from("./bin/visor-capture");
    local.is_file().then_some(local)
}

fn autostart_plist_path() -> PathBuf {
    home_dir().join("Library/LaunchAgents/com.visor.desktop.plist")
}

fn finder_quick_action_path() -> PathBuf {
    home_dir().join("Library/Services/发送到手机 (灵镜 Visor).workflow")
}

fn is_finder_quick_action_installed() -> bool {
    let base = finder_quick_action_path().join("Contents");
    base.join("Info.plist").exists() && base.join("document.wflow").exists()
}

fn install_finder_quick_action() -> Result<PathBuf, String> {
    let wf = finder_quick_action_path();
    let contents = wf.join("Contents");
    fs::create_dir_all(&contents).map_err(|e| format!("创建访达快速操作目录失败: {}", e))?;

    let info_plist = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>NSServices</key>
	<array>
		<dict>
			<key>NSBackgroundColorName</key>
			<string>background</string>
			<key>NSIconName</key>
			<string>NSActionTemplate</string>
			<key>NSMenuItem</key>
			<dict>
				<key>default</key>
				<string>发送到手机 (灵镜 Visor)</string>
			</dict>
			<key>NSMessage</key>
			<string>runWorkflowAsService</string>
			<key>NSRequiredContext</key>
			<dict>
				<key>NSApplicationIdentifier</key>
				<string>com.apple.finder</string>
			</dict>
			<key>NSSendFileTypes</key>
			<array>
				<string>public.item</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
"#;

    let document_wflow = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>AMApplicationBuild</key>
	<string>523</string>
	<key>AMApplicationVersion</key>
	<string>2.10</string>
	<key>AMDocumentVersion</key>
	<string>2</string>
	<key>actions</key>
	<array>
		<dict>
			<key>action</key>
			<dict>
				<key>AMAccepts</key>
				<dict>
					<key>Container</key>
					<string>List</string>
					<key>Optional</key>
					<true/>
					<key>Types</key>
					<array>
						<string>com.apple.cocoa.string</string>
					</array>
				</dict>
				<key>AMActionVersion</key>
				<string>2.0.3</string>
				<key>AMApplication</key>
				<array>
					<string>Automator</string>
				</array>
				<key>AMParameterProperties</key>
				<dict>
					<key>COMMAND_STRING</key>
					<dict/>
					<key>CheckedForUserDefaultShell</key>
					<dict/>
					<key>inputMethod</key>
					<dict/>
					<key>shell</key>
					<dict/>
					<key>source</key>
					<dict/>
				</dict>
				<key>AMProvides</key>
				<dict>
					<key>Container</key>
					<string>List</string>
					<key>Types</key>
					<array>
						<string>com.apple.cocoa.string</string>
					</array>
				</dict>
				<key>ActionBundlePath</key>
				<string>/System/Library/Automator/Run Shell Script.action</string>
				<key>ActionName</key>
				<string>Run Shell Script</string>
				<key>ActionParameters</key>
				<dict>
					<key>COMMAND_STRING</key>
					<string>/usr/bin/python3 - "$@" &lt;&lt;'PYEOF'
import json, os, subprocess, sys, time, urllib.request, urllib.error

paths = [os.path.abspath(p) for p in sys.argv[1:] if os.path.isfile(p)]
if not paths:
    subprocess.run(["/usr/bin/osascript", "-e", 'display notification "请选择文件（暂不支持直接发送文件夹）" with title "灵镜 Visor"'])
    sys.exit(0)

state_path = os.path.expanduser("~/.visor/host_state.json")

def read_endpoint():
    try:
        with open(state_path, "r", encoding="utf-8") as f:
            st = json.load(f)
        port = int(st.get("transfer_port") or 0)
        tok = str(st.get("lan_token") or "").strip()
        return (port, tok) if port &gt; 0 and tok else None
    except Exception:
        return None

def post_send(port, tok):
    body = json.dumps({"paths": paths}).encode("utf-8")
    req = urllib.request.Request(
        f"http://127.0.0.1:{port}/local/send",
        data=body,
        headers={"Content-Type": "application/json", "X-Visor-Token": tok},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read().decode("utf-8"))

ep = read_endpoint()
res = None
err_msg = ""
for attempt in range(2):
    if ep:
        try:
            res = post_send(ep[0], ep[1])
            break
        except Exception as e:
            err_msg = str(e)
    if attempt == 0:
        subprocess.run(["/usr/bin/open", "-g", "-a", "/Applications/Visor.app"], check=False)
        for _ in range(10):
            time.sleep(0.4)
            ep = read_endpoint()
            if ep:
                break

if res and isinstance(res.get("items"), list) and len(res["items"]) &gt; 0:
    n = len(res["items"])
    first_name = res["items"][0].get("filename", "文件")
    msg = f"已发送 {first_name} 等 {n} 个文件到手机" if n &gt; 1 else f"已发送 {first_name} 到手机"
    safe_msg = msg.replace("\\", "\\\\").replace('"', '\\"')
    subprocess.run(["/usr/bin/osascript", "-e", f'display notification "{safe_msg}" with title "灵镜 Visor · 快传"'])
else:
    reason = err_msg or "请先打开灵镜 Visor 宿主机应用"
    safe_err = reason[:120].replace("\\", "\\\\").replace('"', '\\"')
    subprocess.run(["/usr/bin/osascript", "-e", f'display notification "发送失败：{safe_err}" with title "灵镜 Visor · 快传"'])
PYEOF</string>
					<key>CheckedForUserDefaultShell</key>
					<true/>
					<key>inputMethod</key>
					<integer>1</integer>
					<key>shell</key>
					<string>/bin/zsh</string>
					<key>source</key>
					<string></string>
				</dict>
				<key>BundleIdentifier</key>
				<string>com.apple.RunShellScript</string>
				<key>CFBundleVersion</key>
				<string>2.0.3</string>
				<key>CanShowSelectedItemsWhenRun</key>
				<false/>
				<key>CanShowWhenRun</key>
				<true/>
				<key>Category</key>
				<array>
					<string>AMCategoryUtilities</string>
				</array>
				<key>Class Name</key>
				<string>RunShellScriptAction</string>
				<key>InputUUID</key>
				<string>4A5A1C32-6F38-4D9E-8F7E-9A4B3C2D1E0F</string>
				<key>Keywords</key>
				<array>
					<string>Shell</string>
					<string>Script</string>
					<string>Command</string>
					<string>Run</string>
					<string>Unix</string>
				</array>
				<key>OutputUUID</key>
				<string>5B6B2D43-7A49-5E0F-9A8F-0B5C4D3E2F1A</string>
				<key>UUID</key>
				<string>6C7C3E54-8B5A-6F10-AB90-1C6D5E4F302B</string>
				<key>UnlocalizedApplications</key>
				<array>
					<string>Automator</string>
				</array>
				<key>arguments</key>
				<dict>
					<key>0</key>
					<dict>
						<key>default value</key>
						<integer>1</integer>
						<key>name</key>
						<string>inputMethod</string>
						<key>required</key>
						<string>0</string>
						<key>type</key>
						<string>0</string>
						<key>uuid</key>
						<string>0</string>
					</dict>
					<key>1</key>
					<dict>
						<key>default value</key>
						<string></string>
						<key>name</key>
						<string>source</string>
						<key>required</key>
						<string>0</string>
						<key>type</key>
						<string>0</string>
						<key>uuid</key>
						<string>1</string>
					</dict>
					<key>2</key>
					<dict>
						<key>default value</key>
						<false/>
						<key>name</key>
						<string>CheckedForUserDefaultShell</string>
						<key>required</key>
						<string>0</string>
						<key>type</key>
						<string>0</string>
						<key>uuid</key>
						<string>2</string>
					</dict>
					<key>3</key>
					<dict>
						<key>default value</key>
						<string></string>
						<key>name</key>
						<string>COMMAND_STRING</string>
						<key>required</key>
						<string>0</string>
						<key>type</key>
						<string>0</string>
						<key>uuid</key>
						<string>3</string>
					</dict>
					<key>4</key>
					<dict>
						<key>default value</key>
						<string>/bin/zsh</string>
						<key>name</key>
						<string>shell</string>
						<key>required</key>
						<string>0</string>
						<key>type</key>
						<string>0</string>
						<key>uuid</key>
						<string>4</string>
					</dict>
				</dict>
				<key>isViewVisible</key>
				<integer>1</integer>
			</dict>
			<key>isViewVisible</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>connectors</key>
	<dict/>
	<key>workflowMetaData</key>
	<dict>
		<key>applicationBundleID</key>
		<string>com.apple.finder</string>
		<key>applicationBundleIDsByPath</key>
		<dict>
			<key>/System/Library/CoreServices/Finder.app</key>
			<string>com.apple.finder</string>
		</dict>
		<key>applicationPath</key>
		<string>/System/Library/CoreServices/Finder.app</string>
		<key>applicationPaths</key>
		<array>
			<string>/System/Library/CoreServices/Finder.app</string>
		</array>
		<key>inputTypeIdentifier</key>
		<string>com.apple.Automator.fileSystemObject</string>
		<key>outputTypeIdentifier</key>
		<string>com.apple.Automator.nothing</string>
		<key>presentationMode</key>
		<integer>15</integer>
		<key>processesInput</key>
		<integer>0</integer>
		<key>serviceApplicationBundleID</key>
		<string>com.apple.finder</string>
		<key>serviceApplicationPath</key>
		<string>/System/Library/CoreServices/Finder.app</string>
		<key>serviceInputTypeIdentifier</key>
		<string>com.apple.Automator.fileSystemObject</string>
		<key>serviceOutputTypeIdentifier</key>
		<string>com.apple.Automator.nothing</string>
		<key>serviceProcessesInput</key>
		<integer>0</integer>
		<key>systemImageName</key>
		<string>NSActionTemplate</string>
		<key>useAutomaticInputType</key>
		<integer>0</integer>
		<key>workflowTypeIdentifier</key>
		<string>com.apple.Automator.servicesMenu</string>
	</dict>
</dict>
</plist>
"#;

    fs::write(contents.join("Info.plist"), info_plist)
        .map_err(|e| format!("写入 Info.plist 失败: {}", e))?;
    fs::write(contents.join("document.wflow"), document_wflow)
        .map_err(|e| format!("写入 document.wflow 失败: {}", e))?;

    let _ = Command::new("/System/Library/CoreServices/pbs")
        .arg("-update")
        .output();
    Ok(wf)
}

fn read_host_transfer_endpoint(host_state_path: &Path) -> Option<(u16, String)> {
    let v: serde_json::Value = fs::read_to_string(host_state_path)
        .ok()
        .and_then(|s| serde_json::from_str(&s).ok())?;
    let port = v.get("transfer_port")?.as_u64()? as u16;
    let tok = v.get("lan_token")?.as_str()?.trim().to_string();
    if port == 0 || tok.is_empty() {
        return None;
    }
    Some((port, tok))
}

fn curl_local_daemon_api(
    host_state_path: &Path,
    method: &str,
    path: &str,
    body: Option<&serde_json::Value>,
) -> Result<(u16, serde_json::Value), String> {
    let Some((port, tok)) = read_host_transfer_endpoint(host_state_path) else {
        return Err("守护进程快传通道尚未就绪，请稍候或重启守护".to_string());
    };
    let url = format!("http://127.0.0.1:{}{}", port, path);
    let mut cmd = Command::new("/usr/bin/curl");
    cmd.args(["-sS", "--max-time", "15", "-X", method, "-w", "\n%{http_code}"]);
    cmd.args(["-H", "Content-Type: application/json"]);
    cmd.args(["-H", &format!("X-Visor-Token: {}", tok)]);
    if let Some(b) = body {
        cmd.args(["-d", &b.to_string()]);
    }
    cmd.arg(&url);
    let out = cmd.output().map_err(|e| format!("调用本机守护失败: {}", e))?;
    if !out.status.success() {
        let stderr = String::from_utf8_lossy(&out.stderr).trim().to_string();
        return Err(if stderr.is_empty() {
            "无法连接本机快传通道".to_string()
        } else {
            format!("本机快传通道异常: {}", stderr)
        });
    }
    let raw = String::from_utf8_lossy(&out.stdout);
    let (body_str, code_str) = raw.rsplit_once('\n').unwrap_or((raw.as_ref(), "0"));
    let status = code_str.trim().parse::<u16>().unwrap_or(0);
    let parsed: serde_json::Value = serde_json::from_str(body_str.trim())
        .unwrap_or_else(|_| serde_json::json!({"raw": body_str.trim()}));
    Ok((status, parsed))
}

fn pick_files_with_macos_dialog() -> Result<Vec<String>, String> {
    let script = r#"
ObjC.import('Foundation');
var app = Application.currentApplication();
app.includeStandardAdditions = true;
try {
  var chosen = app.chooseFile({ withPrompt: '选择要发送到手机的图片、视频或文件', multipleSelectionsAllowed: true });
  var arr = Array.isArray(chosen) ? chosen : [chosen];
  JSON.stringify(arr.map(function(p) { return p.toString(); }));
} catch (e) {
  '[]';
}
"#;
    let out = Command::new("/usr/bin/osascript")
        .args(["-l", "JavaScript", "-e", script])
        .output()
        .map_err(|e| format!("打开文件选择器失败: {}", e))?;
    let stdout = String::from_utf8_lossy(&out.stdout).trim().to_string();
    let paths: Vec<String> = serde_json::from_str(&stdout).unwrap_or_default();
    Ok(paths)
}

fn render_qr_svg(data: &str) -> Result<String, String> {
    let code = QrCode::new(data.as_bytes()).map_err(|e| format!("生成二维码失败: {}", e))?;
    Ok(code
        .render::<svg::Color>()
        .min_dimensions(208, 208)
        .dark_color(svg::Color("#090b0f"))
        .light_color(svg::Color("#ffffff"))
        .quiet_zone(true)
        .build())
}

fn read_node_credentials(cfg_path: &Path) -> Option<(String, String, String, String)> {
    let v: serde_json::Value = fs::read_to_string(cfg_path)
        .ok()
        .and_then(|s| serde_json::from_str(&s).ok())?;
    let server = v.get("server_url")?.as_str()?.trim_end_matches('/').to_string();
    let token = v.get("token")?.as_str()?.trim().to_string();
    let node_id = v.get("node_id").and_then(|x| x.as_str()).unwrap_or("").to_string();
    let name = v.get("name").and_then(|x| x.as_str()).unwrap_or("Mac 宿主机").to_string();
    if server.is_empty() || token.is_empty() {
        return None;
    }
    Some((server, token, node_id, name))
}

fn curl_json_api(
    method: &str,
    url: &str,
    bearer: Option<&str>,
    body: Option<&serde_json::Value>,
) -> Result<(u16, serde_json::Value), String> {
    let mut cmd = Command::new("/usr/bin/curl");
    cmd.args(["-sS", "--max-time", "8", "-X", method, "-w", "\n%{http_code}"]);
    cmd.args(["-H", "Content-Type: application/json"]);
    if let Some(tok) = bearer {
        cmd.args(["-H", &format!("Authorization: Bearer {}", tok)]);
    }
    if let Some(b) = body {
        cmd.args(["-d", &b.to_string()]);
    }
    cmd.arg(url);
    let out = cmd.output().map_err(|e| format!("网络请求失败: {}", e))?;
    if !out.status.success() {
        let stderr = String::from_utf8_lossy(&out.stderr).trim().to_string();
        return Err(if stderr.is_empty() {
            "无法连接服务器".to_string()
        } else {
            format!("网络请求异常: {}", stderr)
        });
    }
    let raw = String::from_utf8_lossy(&out.stdout);
    let (body_str, code_str) = raw.rsplit_once('\n').unwrap_or((raw.as_ref(), "0"));
    let status = code_str.trim().parse::<u16>().unwrap_or(0);
    let parsed: serde_json::Value =
        serde_json::from_str(body_str.trim()).unwrap_or_else(|_| serde_json::json!({"raw": body_str.trim()}));
    Ok((status, parsed))
}

const DEFAULT_SERVER_URL: &str = "";

fn direct_address(addresses: &serde_json::Value, tailscale: bool) -> Option<&str> {
    addresses.as_array()?.iter().filter_map(|a| a.as_str()).find(|a| {
        let Ok(socket) = a.parse::<std::net::SocketAddrV4>() else { return false };
        let [first, second, ..] = socket.ip().octets();
        socket.port() != 0 && if tailscale { first == 100 && (64..128).contains(&second) }
            else { socket.ip().is_private() }
    })
}

#[test]
fn direct_routes_are_private_and_explicit() {
    let list = serde_json::json!(["8.8.8.8:80", "192.168.1.2:18912", "100.64.0.5:18912"]);
    assert_eq!(direct_address(&list, false), Some("192.168.1.2:18912"));
    assert_eq!(direct_address(&list, true), Some("100.64.0.5:18912"));
    assert!(direct_address(&serde_json::json!(["127.0.0.1:42"]), false).is_none());
}

fn ensure_host_registered(
    cfg_path: &Path,
    server_url: &str,
    mgr: &Arc<Mutex<DaemonManager>>,
    vd_mgr: &Arc<Mutex<VirtualDisplayManager>>,
    notifier: &Arc<Notifier>,
) -> Result<(String, String, String, String), String> {
    let base = server_url.trim().trim_end_matches('/');
    if let Some(creds) = read_node_credentials(cfg_path) {
        if creds.0 == base { return Ok(creds); }
    } else if base.is_empty() && cfg_path.exists() {
        let raw = fs::read_to_string(cfg_path).map_err(|e| e.to_string())?;
        let cfg: serde_json::Value = serde_json::from_str(&raw).map_err(|e| e.to_string())?;
        if cfg["server_url"].as_str() != Some("") { return Err("节点配置异常".into()); }
        let id = cfg["node_id"].as_str().ok_or("缺少节点标识")?;
        return Ok((String::new(), String::new(), id.into(), String::new()));
    }
    let computer_name = Command::new("/usr/sbin/scutil")
        .args(["--get", "ComputerName"])
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "Mac 宿主机".to_string());
    let (node_id, token) = if base.is_empty() {
        let output = Command::new("/usr/bin/uuidgen").output().map_err(|e| e.to_string())?;
        let id = String::from_utf8_lossy(&output.stdout).trim().to_owned();
        if id.is_empty() { return Err("无法创建本机标识".into()); }
        (id, String::new())
    } else {
    let url = url::Url::parse(base).map_err(|_| "中继地址无效")?;
    if !matches!(url.scheme(), "http" | "https") || url.host().is_none() ||
        !url.username().is_empty() || url.password().is_some() || url.query().is_some() || url.fragment().is_some() {
        return Err("中继地址无效".into());
    }
    let register_url = format!("{}/api/v1/nodes/register", base);
    let payload = serde_json::json!({
        "name": computer_name,
        "hostname": computer_name,
        "group_name": "个人设备",
        "role_tag": "宿主机",
        "os": "macos",
        "arch": std::env::consts::ARCH,
    });
    let (status, resp) = curl_json_api("POST", &register_url, None, Some(&payload))?;
    if status < 200 || status >= 300 {
        let msg = resp.get("error").and_then(|v| v.as_str()).unwrap_or("自动注册本机失败");
        return Err(format!("{} (HTTP {})", msg, status));
    }
    let node_id = resp.get("node_id").and_then(|v| v.as_str()).unwrap_or("").to_string();
    let token = resp.get("token").and_then(|v| v.as_str()).unwrap_or("").to_string();
    if node_id.is_empty() || token.is_empty() {
        return Err("服务端返回的节点凭证不完整".to_string());
    }
    (node_id, token)
    };
    let node_cfg = serde_json::json!({
        "server_url": base,
        "node_id": node_id,
        "token": token,
        "name": computer_name,
        "group_name": "个人设备",
        "role_tag": "宿主机",
        "sandbox_root": home_dir().to_string_lossy(),
        "extra_tags": [],
        "heartbeat_thumb": false
    });
    use std::os::unix::fs::OpenOptionsExt;
    let tmp = cfg_path.with_extension("new");
    let file = OpenOptions::new().write(true).create(true).truncate(true).mode(0o600)
        .open(&tmp).map_err(|e| e.to_string())?;
    serde_json::to_writer_pretty(file, &node_cfg).map_err(|e| e.to_string())?;
    fs::rename(tmp, cfg_path).map_err(|e| e.to_string())?;
    mgr.lock().unwrap().stop();
    let started = handle_ipc(
        IpcMessage {
            id: None,
            cmd: "daemon_start".into(),
            payload: serde_json::Value::Null,
        },
        mgr,
        vd_mgr,
        notifier,
    );
    if !started.ok { return Err(started.error.unwrap_or_else(|| "无法启动守护进程".into())); }
    Ok((base.to_string(), token, node_id, computer_name))
}

fn is_autostart_enabled() -> bool {
    autostart_plist_path().exists()
}

fn set_autostart_enabled(enabled: bool) -> Result<(), String> {
    let plist = autostart_plist_path();
    if !enabled {
        if plist.exists() {
            fs::remove_file(&plist).map_err(|e| format!("移除开机自启失败: {}", e))?;
        }
        return Ok(());
    }
    if let Some(parent) = plist.parent() {
        fs::create_dir_all(parent).map_err(|e| format!("创建 LaunchAgents 目录失败: {}", e))?;
    }
    let content = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.visor.desktop</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/bin/open</string>
    <string>-g</string>
    <string>-a</string>
    <string>/Applications/Visor.app</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
</dict>
</plist>
"#;
    fs::write(&plist, content).map_err(|e| format!("写入开机自启配置失败: {}", e))
}

fn home_dir() -> PathBuf {
    std::env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("/tmp"))
}

fn visor_dir() -> PathBuf {
    let p = home_dir().join(".visor");
    let _ = fs::create_dir_all(&p);
    p
}

fn find_daemon_binary() -> Option<PathBuf> {
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            let bundled = dir.join("visor-daemon");
            if bundled.exists() {
                return Some(bundled);
            }
        }
    }
    let local = PathBuf::from("./bin/visor-daemon");
    local.is_file().then_some(local)
}

fn base64_encode(input: &[u8]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity((input.len() + 2) / 3 * 4);
    let mut i = 0;
    while i + 3 <= input.len() {
        let n = ((input[i] as u32) << 16) | ((input[i + 1] as u32) << 8) | (input[i + 2] as u32);
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push(TABLE[((n >> 6) & 63) as usize] as char);
        out.push(TABLE[(n & 63) as usize] as char);
        i += 3;
    }
    let rem = input.len() - i;
    if rem == 1 {
        let n = (input[i] as u32) << 16;
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push('=');
        out.push('=');
    } else if rem == 2 {
        let n = ((input[i] as u32) << 16) | ((input[i + 1] as u32) << 8);
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push(TABLE[((n >> 6) & 63) as usize] as char);
        out.push('=');
    }
    out
}

const LOG_READ_LIMIT: u64 = 64 * 1024;
const LOG_REPLY_LIMIT: usize = 16 * 1024;

fn read_log_tail(file: &mut fs::File) -> io::Result<Vec<u8>> {
    let len = file.metadata()?.len();
    let start = len.saturating_sub(LOG_READ_LIMIT);
    file.seek(SeekFrom::Start(start))?;
    let mut bytes = Vec::with_capacity((len - start) as usize);
    file.take(len - start).read_to_end(&mut bytes)?;
    Ok(bytes)
}

fn read_tail_log(path: &Path, max_lines: usize) -> String {
    let Ok(bytes) = fs::File::open(path).and_then(|mut file| read_log_tail(&mut file)) else {
        return String::new();
    };
    let content = String::from_utf8_lossy(&bytes);
    let mut lines: Vec<_> = content.lines().rev().take(max_lines).collect();
    lines.reverse();
    let tail = lines.join("\n");
    let mut start = tail.len().saturating_sub(LOG_REPLY_LIMIT);
    while !tail.is_char_boundary(start) {
        start += 1;
    }
    tail[start..].to_owned()
}

fn parse_theme_mode(mode: &str) -> Option<Theme> {
    match mode.trim().to_ascii_lowercase().as_str() {
        "light" => Some(Theme::Light),
        "dark" => Some(Theme::Dark),
        _ => None,
    }
}

#[cfg(target_os = "macos")]
fn is_left_mouse_button_pressed() -> bool {
    use objc2::msg_send;
    use objc2::runtime::AnyClass;
    unsafe {
        let Some(cls) = AnyClass::get("NSEvent") else {
            return false;
        };
        let buttons: usize = msg_send![cls, pressedMouseButtons];
        (buttons & 1) != 0
    }
}

const MAX_MEDIA_PREVIEW_BYTES: u64 = 8 * 1024 * 1024;
const MAX_TRANSFER_DOWNLOAD_BYTES: u64 = 200 * 1024 * 1024;
const MAX_IMAGE_DIM: u32 = 12_288;
const MAX_IMAGE_PIXELS: u64 = 36_000_000;
const MAX_APPROVED_SEND_ENTRIES: usize = 1024;
const MAX_SHA256_CACHE_ENTRIES: usize = 512;

#[cfg(target_os = "macos")]
const MACOS_O_NOFOLLOW: i32 = 0x0000_0100;

struct Sha256 {
    state: [u32; 8],
    len_bits: u64,
    buf: [u8; 64],
    buf_len: usize,
}

impl Sha256 {
    fn new() -> Self {
        Self {
            state: [
                0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
                0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
            ],
            len_bits: 0,
            buf: [0u8; 64],
            buf_len: 0,
        }
    }

    fn compress(state: &mut [u32; 8], block: &[u8; 64]) {
        const K: [u32; 64] = [
            0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
            0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
            0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
            0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
            0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
            0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
            0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
            0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
        ];
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([
                block[i * 4],
                block[i * 4 + 1],
                block[i * 4 + 2],
                block[i * 4 + 3],
            ]);
        }
        for i in 16..64 {
            let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
            let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16].wrapping_add(s0).wrapping_add(w[i - 7]).wrapping_add(s1);
        }
        let [mut a, mut b, mut c, mut d, mut e, mut f, mut g, mut h] = *state;
        for i in 0..64 {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let t1 = h.wrapping_add(s1).wrapping_add(ch).wrapping_add(K[i]).wrapping_add(w[i]);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let t2 = s0.wrapping_add(maj);
            h = g;
            g = f;
            f = e;
            e = d.wrapping_add(t1);
            d = c;
            c = b;
            b = a;
            a = t1.wrapping_add(t2);
        }
        state[0] = state[0].wrapping_add(a);
        state[1] = state[1].wrapping_add(b);
        state[2] = state[2].wrapping_add(c);
        state[3] = state[3].wrapping_add(d);
        state[4] = state[4].wrapping_add(e);
        state[5] = state[5].wrapping_add(f);
        state[6] = state[6].wrapping_add(g);
        state[7] = state[7].wrapping_add(h);
    }

    fn update(&mut self, mut data: &[u8]) {
        self.len_bits = self.len_bits.wrapping_add((data.len() as u64) * 8);
        if self.buf_len > 0 {
            let take = (64 - self.buf_len).min(data.len());
            self.buf[self.buf_len..self.buf_len + take].copy_from_slice(&data[..take]);
            self.buf_len += take;
            data = &data[take..];
            if self.buf_len == 64 {
                let block = self.buf;
                Self::compress(&mut self.state, &block);
                self.buf_len = 0;
            }
        }
        while data.len() >= 64 {
            let mut block = [0u8; 64];
            block.copy_from_slice(&data[..64]);
            Self::compress(&mut self.state, &block);
            data = &data[64..];
        }
        if !data.is_empty() {
            self.buf[..data.len()].copy_from_slice(data);
            self.buf_len = data.len();
        }
    }

    fn finalize_hex(mut self) -> String {
        let len_bits = self.len_bits;
        self.buf[self.buf_len] = 0x80;
        self.buf_len += 1;
        if self.buf_len > 56 {
            for b in &mut self.buf[self.buf_len..64] {
                *b = 0;
            }
            let block = self.buf;
            Self::compress(&mut self.state, &block);
            self.buf_len = 0;
        }
        for b in &mut self.buf[self.buf_len..56] {
            *b = 0;
        }
        self.buf[56..64].copy_from_slice(&len_bits.to_be_bytes());
        let block = self.buf;
        Self::compress(&mut self.state, &block);
        let mut out = String::with_capacity(64);
        for word in self.state {
            use std::fmt::Write;
            let _ = write!(&mut out, "{:08x}", word);
        }
        out
    }
}

fn sha256_file_bounded(path: &Path, max_bytes: u64) -> Result<(u64, String), String> {
    let (mut file, meta) = open_regular_no_follow(path)?;
    if meta.len() > max_bytes {
        return Err("文件超出哈希校验大小限制".to_string());
    }
    let mut hasher = Sha256::new();
    let mut total: u64 = 0;
    let mut buf = [0u8; 65536];
    loop {
        let n = file.read(&mut buf).map_err(|e| format!("读取文件失败: {}", e))?;
        if n == 0 {
            break;
        }
        total += n as u64;
        if total > max_bytes {
            return Err("文件超出哈希校验大小限制".to_string());
        }
        hasher.update(&buf[..n]);
    }
    Ok((total, hasher.finalize_hex()))
}

fn parse_image_dimensions(bytes: &[u8]) -> Option<(u32, u32)> {
    // PNG: 8-byte signature + IHDR chunk (width @ 16..20, height @ 20..24)
    if bytes.len() >= 24
        && &bytes[0..8] == b"\x89PNG\r\n\x1a\n"
        && &bytes[12..16] == b"IHDR"
    {
        let w = u32::from_be_bytes([bytes[16], bytes[17], bytes[18], bytes[19]]);
        let h = u32::from_be_bytes([bytes[20], bytes[21], bytes[22], bytes[23]]);
        return Some((w, h));
    }
    // GIF: GIF87a / GIF89a (width @ 6..8, height @ 8..10 LE)
    if bytes.len() >= 10 && (&bytes[0..6] == b"GIF87a" || &bytes[0..6] == b"GIF89a") {
        let w = u16::from_le_bytes([bytes[6], bytes[7]]) as u32;
        let h = u16::from_le_bytes([bytes[8], bytes[9]]) as u32;
        return Some((w, h));
    }
    // BMP: BM (width @ 18..22, height @ 22..26 LE i32)
    if bytes.len() >= 26 && &bytes[0..2] == b"BM" {
        let w = i32::from_le_bytes([bytes[18], bytes[19], bytes[20], bytes[21]]);
        let h = i32::from_le_bytes([bytes[22], bytes[23], bytes[24], bytes[25]]).saturating_abs();
        if w > 0 && h > 0 {
            return Some((w as u32, h as u32));
        }
        return None;
    }
    // WebP: RIFF....WEBP (VP8X / VP8L / VP8 )
    if bytes.len() >= 30 && &bytes[0..4] == b"RIFF" && &bytes[8..12] == b"WEBP" {
        let chunk = &bytes[12..16];
        if chunk == b"VP8X" && bytes.len() >= 30 {
            let w = 1 + (bytes[24] as u32 | ((bytes[25] as u32) << 8) | ((bytes[26] as u32) << 16));
            let h = 1 + (bytes[27] as u32 | ((bytes[28] as u32) << 8) | ((bytes[29] as u32) << 16));
            return Some((w, h));
        }
        if chunk == b"VP8L" && bytes.len() >= 25 && bytes[20] == 0x2f {
            let b0 = bytes[21] as u32;
            let b1 = bytes[22] as u32;
            let b2 = bytes[23] as u32;
            let b3 = bytes[24] as u32;
            let w = 1 + (b0 | ((b1 & 0x3f) << 8));
            let h = 1 + (((b1 & 0xc0) >> 6) | (b2 << 2) | ((b3 & 0x0f) << 10));
            return Some((w, h));
        }
        if chunk == b"VP8 " && bytes.len() >= 30 && bytes[23..26] == [0x9d, 0x01, 0x2a] {
            let w = (u16::from_le_bytes([bytes[26], bytes[27]]) & 0x3fff) as u32;
            let h = (u16::from_le_bytes([bytes[28], bytes[29]]) & 0x3fff) as u32;
            return Some((w, h));
        }
    }
    // JPEG: SOI (FF D8), walk markers until SOF
    if bytes.len() >= 4 && bytes[0] == 0xff && bytes[1] == 0xd8 {
        let mut i = 2usize;
        while i + 1 < bytes.len() {
            while i < bytes.len() && bytes[i] != 0xff {
                i += 1;
            }
            while i < bytes.len() && bytes[i] == 0xff {
                i += 1;
            }
            if i >= bytes.len() {
                break;
            }
            let marker = bytes[i];
            i += 1;
            if marker == 0xd9 || marker == 0xda {
                break;
            }
            if marker == 0x01 || (0xd0..=0xd7).contains(&marker) {
                continue;
            }
            if i + 2 > bytes.len() {
                break;
            }
            let seg_len = u16::from_be_bytes([bytes[i], bytes[i + 1]]) as usize;
            if seg_len < 2 || i + seg_len > bytes.len() {
                break;
            }
            let is_sof = matches!(
                marker,
                0xc0..=0xc3 | 0xc5..=0xc7 | 0xc9..=0xcb | 0xcd..=0xcf
            );
            if is_sof && seg_len >= 7 {
                let h = u16::from_be_bytes([bytes[i + 3], bytes[i + 4]]) as u32;
                let w = u16::from_be_bytes([bytes[i + 5], bytes[i + 6]]) as u32;
                return Some((w, h));
            }
            i += seg_len;
        }
    }
    None
}

fn validate_image_dimensions(bytes: &[u8]) -> Result<(u32, u32), String> {
    let (w, h) = parse_image_dimensions(bytes)
        .ok_or_else(|| "无法解析图片尺寸或格式不受支持".to_string())?;
    if w == 0 || h == 0 || w > MAX_IMAGE_DIM || h > MAX_IMAGE_DIM {
        return Err(format!("图片分辨率超出安全限制 ({}×{})", w, h));
    }
    if (w as u64).saturating_mul(h as u64) > MAX_IMAGE_PIXELS {
        return Err(format!("图片总像素超出安全限制 ({}×{})", w, h));
    }
    Ok((w, h))
}

#[derive(Default)]
struct ApprovedSendPaths {
    queue: VecDeque<PathBuf>,
}

impl ApprovedSendPaths {
    fn approve_paths(&mut self, paths: &[PathBuf]) -> Result<Vec<PathBuf>, String> {
        let mut seen = HashSet::new();
        let mut batch = Vec::with_capacity(paths.len());
        for p in paths {
            if verify_regular_non_symlink(p).is_ok() {
                let key = fs::canonicalize(p).unwrap_or_else(|_| p.clone());
                if seen.insert(key.clone()) {
                    batch.push(key);
                }
            }
        }
        if self.queue.len().saturating_add(batch.len()) > MAX_APPROVED_SEND_ENTRIES {
            return Err(format!(
                "待发送队列文件过多（最多 {} 个），请等待当前批次发送完成后再试",
                MAX_APPROVED_SEND_ENTRIES
            ));
        }
        for key in &batch {
            self.queue.push_back(key.clone());
        }
        Ok(batch)
    }

    fn take_approved_paths(&mut self, raw_paths: &[String]) -> Result<Vec<PathBuf>, String> {
        let mut unique_keys = Vec::with_capacity(raw_paths.len());
        let mut seen = HashSet::new();
        for raw in raw_paths {
            let p = PathBuf::from(raw);
            let _ = verify_regular_non_symlink(&p)?;
            let key = fs::canonicalize(&p).unwrap_or(p);
            if !seen.insert(key.clone()) {
                continue;
            }
            if !self.queue.iter().any(|queued| queued == &key) {
                return Err("仅允许发送通过拖拽或系统文件选择器选中的文件".to_string());
            }
            unique_keys.push(key);
        }
        for key in &unique_keys {
            if let Some(pos) = self.queue.iter().position(|queued| queued == key) {
                self.queue.remove(pos);
            }
        }
        Ok(unique_keys)
    }
}

fn approved_send_paths() -> &'static Mutex<ApprovedSendPaths> {
    static APPROVED: OnceLock<Mutex<ApprovedSendPaths>> = OnceLock::new();
    APPROVED.get_or_init(|| Mutex::new(ApprovedSendPaths::default()))
}

fn is_valid_safe_id(id: &str) -> bool {
    let clean = id.trim();
    !clean.is_empty()
        && clean.len() <= 128
        && clean
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
}

fn safe_transfer_filename(raw: &str) -> Option<String> {
    let normalized = raw.replace('\\', "/");
    let base = Path::new(&normalized).file_name()?.to_str()?;
    let cleaned: String = base
        .chars()
        .filter(|c| !c.is_control() && *c != '/' && *c != '\\' && *c != '\0')
        .collect();
    let trimmed = cleaned.trim();
    if trimmed.is_empty() || trimmed == "." || trimmed == ".." {
        return None;
    }
    Some(trimmed.to_string())
}

fn image_mime_for_path(path: &Path) -> Option<&'static str> {
    let ext = path.extension()?.to_str()?.to_ascii_lowercase();
    match ext.as_str() {
        "png" => Some("image/png"),
        "jpg" | "jpeg" => Some("image/jpeg"),
        "webp" => Some("image/webp"),
        "gif" => Some("image/gif"),
        "bmp" => Some("image/bmp"),
        _ => None,
    }
}

fn image_mime_from_hint(mime_hint: &str, filename_hint: &str) -> &'static str {
    match mime_hint.trim().to_ascii_lowercase().as_str() {
        "image/jpeg" | "image/jpg" => "image/jpeg",
        "image/webp" => "image/webp",
        "image/gif" => "image/gif",
        "image/bmp" => "image/bmp",
        "image/png" => "image/png",
        _ => image_mime_for_path(Path::new(filename_hint)).unwrap_or("image/png"),
    }
}

fn is_blocked_open_path(path: &Path) -> bool {
    const BLOCKED_BUNDLE_SUFFIXES: &[&str] = &[
        ".app",
        ".workflow",
        ".action",
        ".bundle",
        ".kext",
        ".plugin",
        ".prefpane",
        ".qlgenerator",
        ".saver",
        ".xpc",
        ".pkg",
        ".mpkg",
    ];
    for comp in path.components() {
        if let Component::Normal(os_str) = comp {
            let lower = os_str.to_string_lossy().to_ascii_lowercase();
            if BLOCKED_BUNDLE_SUFFIXES.iter().any(|s| lower.ends_with(s)) {
                return true;
            }
        }
    }
    const BLOCKED_EXTS: &[&str] = &[
        "app",
        "command",
        "sh",
        "zsh",
        "bash",
        "csh",
        "ksh",
        "fish",
        "terminal",
        "pkg",
        "mpkg",
        "dmg",
        "workflow",
        "action",
        "bin",
        "run",
        "tool",
        "out",
        "exe",
        "bat",
        "cmd",
        "msi",
        "scr",
        "vbs",
        "vbe",
        "js",
        "jse",
        "jar",
        "scpt",
        "scptd",
        "applescript",
        "osascript",
        "platypus",
        "prefpane",
        "qlgenerator",
        "inetloc",
        "webloc",
        "fileloc",
        "mobileconfig",
        "dylib",
        "so",
        "bundle",
        "kext",
        "plugin",
        "saver",
        "xpc",
        "plist",
        "py",
        "rb",
        "pl",
    ];
    match path.extension().and_then(|e| e.to_str()) {
        Some(ext) => {
            let lower = ext.to_ascii_lowercase();
            BLOCKED_EXTS.contains(&lower.as_str())
        }
        None => {
            // Extensionless files with Unix execute permission are treated as executable binaries/scripts.
            #[cfg(unix)]
            {
                use std::os::unix::fs::PermissionsExt;
                if let Ok(meta) = fs::symlink_metadata(path) {
                    if meta.permissions().mode() & 0o111 != 0 {
                        return true;
                    }
                }
            }
            false
        }
    }
}

fn verify_regular_non_symlink(path: &Path) -> Result<fs::Metadata, String> {
    let meta = fs::symlink_metadata(path).map_err(|_| "本地文件不存在或已被移动".to_string())?;
    if meta.file_type().is_symlink() {
        return Err("拒绝访问符号链接文件".to_string());
    }
    if !meta.is_file() {
        return Err("目标不是常规文件".to_string());
    }
    Ok(meta)
}

fn open_regular_no_follow(path: &Path) -> Result<(fs::File, fs::Metadata), String> {
    let _ = verify_regular_non_symlink(path)?;
    let mut opts = OpenOptions::new();
    opts.read(true);
    #[cfg(target_os = "macos")]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.custom_flags(MACOS_O_NOFOLLOW);
    }
    let file = opts
        .open(path)
        .map_err(|e| format!("无法安全打开文件: {}", e))?;
    let meta = file
        .metadata()
        .map_err(|e| format!("无法读取文件句柄信息: {}", e))?;
    if !meta.is_file() {
        return Err("目标不是常规文件".to_string());
    }
    Ok((file, meta))
}

fn read_local_image_data_url_bounded(path: &Path, max_bytes: u64) -> Result<String, String> {
    let mime = image_mime_for_path(path).ok_or_else(|| "不支持的本地图片格式".to_string())?;
    let (file, meta) = open_regular_no_follow(path)?;
    if meta.len() == 0 || meta.len() > max_bytes {
        return Err("图片超出预览大小限制".to_string());
    }
    let mut bytes = Vec::with_capacity((meta.len().min(max_bytes)) as usize);
    file.take(max_bytes + 1)
        .read_to_end(&mut bytes)
        .map_err(|e| format!("读取图片失败: {}", e))?;
    if bytes.is_empty() || bytes.len() as u64 > max_bytes {
        return Err("图片超出预览大小限制".to_string());
    }
    let _ = validate_image_dimensions(&bytes)?;
    Ok(format!("data:{};base64,{}", mime, base64_encode(&bytes)))
}

fn fetch_remote_bytes_bounded(url: &str, bearer: Option<&str>, max_bytes: u64) -> Result<Vec<u8>, String> {
    let mut cmd = Command::new("/usr/bin/curl");
    cmd.args([
        "-sS",
        "-f",
        "--max-time",
        "12",
        "--max-filesize",
        &max_bytes.to_string(),
    ]);
    if let Some(tok) = bearer {
        cmd.args(["-H", &format!("Authorization: Bearer {}", tok)]);
    }
    cmd.arg(url).stdout(Stdio::piped()).stderr(Stdio::piped());

    let mut child = cmd
        .spawn()
        .map_err(|e| format!("拉取远端资源失败: {}", e))?;
    let stdout = child
        .stdout
        .take()
        .ok_or_else(|| "拉取通道异常".to_string())?;
    let mut buf = Vec::new();
    let read_res = stdout.take(max_bytes + 1).read_to_end(&mut buf);
    if buf.len() as u64 > max_bytes {
        let _ = child.kill();
        let _ = child.wait();
        return Err("远端资源超出大小限制".to_string());
    }
    let status = child
        .wait()
        .map_err(|e| format!("等待远端下载失败: {}", e))?;
    read_res.map_err(|e| format!("读取远端数据失败: {}", e))?;
    if !status.success() {
        return Err("远端资源暂不可用或超出大小限制".to_string());
    }
    if buf.is_empty() || buf.len() as u64 > max_bytes {
        return Err("远端资源大小异常".to_string());
    }
    Ok(buf)
}

fn fetch_clipboard_image_data_url(cfg_path: &Path, id: &str, mime_hint: &str) -> Result<String, String> {
    if !is_valid_safe_id(id) {
        return Err("无效的剪贴板图片 ID".to_string());
    }
    let Some((server, token, _, _)) = read_node_credentials(cfg_path) else {
        return Err("本机尚未注册节点".to_string());
    };
    let url = format!("{}/api/v1/node/clipboard/{}/image", server, id.trim());
    let bytes = fetch_remote_bytes_bounded(&url, Some(&token), MAX_MEDIA_PREVIEW_BYTES)?;
    let _ = validate_image_dimensions(&bytes)?;
    let mime = image_mime_from_hint(mime_hint, "");
    Ok(format!("data:{};base64,{}", mime, base64_encode(&bytes)))
}

#[derive(Debug, Clone)]
struct TransferMeta {
    filename: String,
    mime_type: String,
    size_bytes: u64,
    sha256: String,
    cloud_ready: bool,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Hash)]
struct FileIdentity {
    dev: u64,
    ino: u64,
    mtime_sec: i64,
    mtime_nsec: i64,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
struct Sha256CacheKey {
    id: FileIdentity,
    size: u64,
}

#[derive(Default)]
struct Sha256IdentityCache {
    map: HashMap<Sha256CacheKey, String>,
    order: VecDeque<Sha256CacheKey>,
    #[cfg(test)]
    computations: usize,
}

impl Sha256IdentityCache {
    fn get(&self, key: &Sha256CacheKey) -> Option<String> {
        self.map.get(key).cloned()
    }

    fn insert(&mut self, key: Sha256CacheKey, digest: String) {
        if self.map.contains_key(&key) {
            self.map.insert(key, digest);
            return;
        }
        while self.order.len() >= MAX_SHA256_CACHE_ENTRIES {
            if let Some(oldest) = self.order.pop_front() {
                self.map.remove(&oldest);
            }
        }
        self.order.push_back(key);
        self.map.insert(key, digest);
    }
}

fn scan_sha256_cache() -> &'static Mutex<Sha256IdentityCache> {
    static CACHE: OnceLock<Mutex<Sha256IdentityCache>> = OnceLock::new();
    CACHE.get_or_init(|| Mutex::new(Sha256IdentityCache::default()))
}

fn sha256_file_cached_for_scan(
    cache_lock: &Mutex<Sha256IdentityCache>,
    path: &Path,
    fs_meta: &fs::Metadata,
    use_cache: bool,
) -> Result<(u64, String), String> {
    let key = Sha256CacheKey {
        id: read_file_identity(fs_meta),
        size: fs_meta.len(),
    };
    if use_cache && key.id.ino != 0 {
        if let Some(hit) = cache_lock.lock().unwrap().get(&key) {
            return Ok((key.size, hit));
        }
    }
    let res = sha256_file_bounded(path, MAX_TRANSFER_DOWNLOAD_BYTES);
    match res {
        Ok((sz, digest)) => {
            if key.id.ino != 0 {
                let mut guard = cache_lock.lock().unwrap();
                #[cfg(test)]
                {
                    guard.computations += 1;
                }
                if sz == key.size {
                    guard.insert(key, digest.clone());
                } else {
                    guard.map.remove(&key);
                }
            }
            Ok((sz, digest))
        }
        Err(e) => {
            if key.id.ino != 0 {
                cache_lock.lock().unwrap().map.remove(&key);
            }
            Err(e)
        }
    }
}

fn read_file_identity(meta: &fs::Metadata) -> FileIdentity {
    #[cfg(unix)]
    {
        use std::os::unix::fs::MetadataExt;
        FileIdentity {
            dev: meta.dev(),
            ino: meta.ino(),
            mtime_sec: meta.mtime(),
            mtime_nsec: meta.mtime_nsec(),
        }
    }
    #[cfg(not(unix))]
    {
        let _ = meta;
        FileIdentity::default()
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
struct PersistedTransferEntry {
    path: String,
    size_bytes: u64,
    #[serde(default)]
    sha256: String,
    #[serde(default)]
    dev: u64,
    #[serde(default)]
    ino: u64,
    #[serde(default)]
    mtime_sec: i64,
    #[serde(default)]
    mtime_nsec: i64,
}

impl PersistedTransferEntry {
    fn from_verified(path: &Path, size_bytes: u64, sha256: String) -> Self {
        let id = verify_regular_non_symlink(path)
            .map(|m| read_file_identity(&m))
            .unwrap_or_default();
        Self {
            path: path.to_string_lossy().to_string(),
            size_bytes,
            sha256,
            dev: id.dev,
            ino: id.ino,
            mtime_sec: id.mtime_sec,
            mtime_nsec: id.mtime_nsec,
        }
    }
}

#[derive(Default)]
struct TransferRegistry {
    index_path: Option<PathBuf>,
    known_items: HashMap<String, TransferMeta>,
    trusted_entries: HashMap<String, PersistedTransferEntry>,
}

impl TransferRegistry {
    fn load(index_path: PathBuf) -> Self {
        let trusted_entries = fs::read_to_string(&index_path)
            .ok()
            .and_then(|s| serde_json::from_str::<HashMap<String, PersistedTransferEntry>>(&s).ok())
            .unwrap_or_default();
        Self {
            index_path: Some(index_path),
            known_items: HashMap::new(),
            trusted_entries,
        }
    }

    fn persist_index(&self) {
        let Some(ref path) = self.index_path else {
            return;
        };
        if let Some(parent) = path.parent() {
            let _ = fs::create_dir_all(parent);
        }
        if let Ok(json) = serde_json::to_string_pretty(&self.trusted_entries) {
            let tmp = path.with_extension("json.tmp");
            if fs::write(&tmp, json).is_ok() {
                let _ = fs::rename(&tmp, path);
            }
        }
    }

    fn resolve_in_downloads_dir_by_sha256(
        downloads_dir: &Path,
        filename: &str,
        expected_size: u64,
        expected_sha256: &str,
        use_cache: bool,
    ) -> Option<(PathBuf, u64, String)> {
        if expected_sha256.trim().is_empty() {
            return None;
        }
        let safe_name = safe_transfer_filename(filename)?;
        let (stem, ext) = match Path::new(&safe_name).extension().and_then(|s| s.to_str()) {
            Some(e) => {
                let s = Path::new(&safe_name)
                    .file_stem()
                    .and_then(|x| x.to_str())
                    .unwrap_or("file");
                (s.to_string(), format!(".{}", e))
            }
            None => (safe_name.clone(), String::new()),
        };

        for idx in 0..=32u32 {
            let candidate_name = if idx == 0 {
                safe_name.clone()
            } else {
                format!("{} ({}){}", stem, idx, ext)
            };
            let candidate = downloads_dir.join(&candidate_name);
            let Ok(meta) = verify_regular_non_symlink(&candidate) else {
                continue;
            };
            if meta.len() != expected_size {
                continue;
            }
            if let Ok((sz, digest)) =
                sha256_file_cached_for_scan(scan_sha256_cache(), &candidate, &meta, use_cache)
            {
                if sz == expected_size && digest.eq_ignore_ascii_case(expected_sha256.trim()) {
                    return Some((candidate, sz, digest));
                }
            }
        }
        None
    }

    fn verify_entry_metadata_light(
        entry: &PersistedTransferEntry,
        expected_meta: Option<&TransferMeta>,
    ) -> Option<PathBuf> {
        let p = PathBuf::from(&entry.path);
        let fs_meta = verify_regular_non_symlink(&p).ok()?;
        let size_ok = fs_meta.len() == entry.size_bytes
            && expected_meta
                .map(|m| fs_meta.len() == m.size_bytes)
                .unwrap_or(true);
        if !size_ok {
            return None;
        }
        let cur_id = read_file_identity(&fs_meta);
        let identity_unchanged = entry.ino != 0
            && cur_id.dev == entry.dev
            && cur_id.ino == entry.ino
            && cur_id.mtime_sec == entry.mtime_sec
            && cur_id.mtime_nsec == entry.mtime_nsec;
        if !identity_unchanged {
            return None;
        }
        if let Some(exp_h) = expected_meta
            .map(|m| m.sha256.trim())
            .filter(|s| !s.is_empty())
        {
            if entry.sha256.is_empty() || !entry.sha256.eq_ignore_ascii_case(exp_h) {
                return None;
            }
        }
        Some(p)
    }

    fn verify_entry_strong_unlocked(
        entry: &PersistedTransferEntry,
        expected_meta: Option<&TransferMeta>,
    ) -> Option<PathBuf> {
        let p = PathBuf::from(&entry.path);
        let fs_meta = verify_regular_non_symlink(&p).ok()?;
        let size_ok = fs_meta.len() == entry.size_bytes
            && expected_meta
                .map(|m| fs_meta.len() == m.size_bytes)
                .unwrap_or(true);
        if !size_ok {
            return None;
        }
        let cur_id = read_file_identity(&fs_meta);
        let identity_unchanged = entry.ino != 0
            && cur_id.dev == entry.dev
            && cur_id.ino == entry.ino
            && cur_id.mtime_sec == entry.mtime_sec
            && cur_id.mtime_nsec == entry.mtime_nsec;
        let expected_hash = expected_meta
            .map(|m| m.sha256.trim())
            .filter(|s| !s.is_empty())
            .or_else(|| {
                let h = entry.sha256.trim();
                (!h.is_empty()).then_some(h)
            });
        let valid = match expected_hash {
            Some(exp_h) => sha256_file_bounded(&p, MAX_TRANSFER_DOWNLOAD_BYTES)
                .map(|(sz, h)| sz == fs_meta.len() && h.eq_ignore_ascii_case(exp_h))
                .unwrap_or(false),
            None => identity_unchanged,
        };
        valid.then_some(p)
    }

    fn resolve_verified_path_unlocked(
        reg_lock: &Mutex<Self>,
        transfer_id: &str,
        downloads_dir: &Path,
    ) -> Result<PathBuf, String> {
        if !is_valid_safe_id(transfer_id) {
            return Err("无效的传输 ID".to_string());
        }
        let tid = transfer_id.trim();
        let (entry_opt, expected_meta) = {
            let guard = reg_lock.lock().unwrap();
            (
                guard.trusted_entries.get(tid).cloned(),
                guard.known_items.get(tid).cloned(),
            )
        };
        if let Some(entry) = entry_opt {
            if let Some(p) = Self::verify_entry_strong_unlocked(&entry, expected_meta.as_ref()) {
                return Ok(p);
            }
            let mut guard = reg_lock.lock().unwrap();
            if guard.trusted_entries.remove(tid).is_some() {
                guard.persist_index();
            }
        }
        if let Some(meta) = expected_meta {
            if let Some((found, sz, digest)) = Self::resolve_in_downloads_dir_by_sha256(
                downloads_dir,
                &meta.filename,
                meta.size_bytes,
                &meta.sha256,
                false,
            ) {
                let verified = PersistedTransferEntry::from_verified(&found, sz, digest);
                let mut guard = reg_lock.lock().unwrap();
                guard.trusted_entries.insert(tid.to_string(), verified);
                guard.persist_index();
                return Ok(found);
            }
        }
        Err("文件尚未下载到本地或已被移动".to_string())
    }

    fn enrich_list_unlocked(
        reg_lock: &Mutex<Self>,
        downloads_dir: &Path,
        items: &mut [serde_json::Value],
    ) {
        let mut snapshots: Vec<(usize, String, TransferMeta, Option<PersistedTransferEntry>)> =
            Vec::with_capacity(items.len());
        {
            let mut guard = reg_lock.lock().unwrap();
            for (idx, item) in items.iter().enumerate() {
                let Some(obj) = item.as_object() else {
                    continue;
                };
                let id = obj.get("id").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
                if !is_valid_safe_id(&id) {
                    continue;
                }
                let meta = TransferMeta {
                    filename: obj.get("filename").and_then(|v| v.as_str()).unwrap_or("").to_string(),
                    mime_type: obj.get("mime_type").and_then(|v| v.as_str()).unwrap_or("").to_string(),
                    size_bytes: obj.get("size_bytes").and_then(|v| v.as_u64()).unwrap_or(0),
                    sha256: obj.get("sha256").and_then(|v| v.as_str()).unwrap_or("").trim().to_string(),
                    cloud_ready: obj.get("cloud_ready").and_then(|v| v.as_bool()).unwrap_or(false),
                };
                guard.known_items.insert(id.clone(), meta.clone());
                let entry_opt = guard.trusted_entries.get(&id).cloned();
                snapshots.push((idx, id, meta, entry_opt));
            }
        }

        // Perform all filesystem metadata checks completely outside the registry Mutex.
        let mut newly_discovered: Vec<(String, PersistedTransferEntry)> = Vec::new();
        let mut stale_ids: Vec<String> = Vec::new();
        for (idx, id, meta, entry_opt) in snapshots {
            let mut resolved = None;
            if let Some(ref entry) = entry_opt {
                if let Some(p) = Self::verify_entry_metadata_light(entry, Some(&meta)) {
                    resolved = Some(p);
                } else {
                    stale_ids.push(id.clone());
                }
            }
            if resolved.is_none() && !meta.sha256.is_empty() {
                if let Some((found, sz, digest)) = Self::resolve_in_downloads_dir_by_sha256(
                    downloads_dir,
                    &meta.filename,
                    meta.size_bytes,
                    &meta.sha256,
                    true,
                ) {
                    newly_discovered.push((
                        id.clone(),
                        PersistedTransferEntry::from_verified(&found, sz, digest),
                    ));
                    resolved = Some(found);
                }
            }
            if let Some(obj) = items[idx].as_object_mut() {
                let local_ready = resolved.is_some();
                let can_open = resolved.as_ref().is_some_and(|p| !is_blocked_open_path(p));
                obj.insert("local_ready".to_string(), serde_json::Value::Bool(local_ready));
                obj.insert("can_open".to_string(), serde_json::Value::Bool(can_open));
            }
        }

        if !stale_ids.is_empty() || !newly_discovered.is_empty() {
            let mut guard = reg_lock.lock().unwrap();
            let mut changed = false;
            for tid in stale_ids {
                if guard.trusted_entries.remove(&tid).is_some() {
                    changed = true;
                }
            }
            for (tid, entry) in newly_discovered {
                guard.trusted_entries.insert(tid, entry);
                changed = true;
            }
            if changed {
                guard.persist_index();
            }
        }
    }

    fn register_single_sent_unlocked(
        reg_lock: &Mutex<Self>,
        source_path: &Path,
        item: &mut serde_json::Value,
    ) {
        let Some(obj) = item.as_object_mut() else {
            return;
        };
        let id = obj.get("id").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
        if !is_valid_safe_id(&id) {
            return;
        }
        let filename = obj.get("filename").and_then(|v| v.as_str()).unwrap_or("").to_string();
        let mime_type = obj.get("mime_type").and_then(|v| v.as_str()).unwrap_or("").to_string();
        let size_bytes = obj.get("size_bytes").and_then(|v| v.as_u64()).unwrap_or(0);
        let item_sha = obj.get("sha256").and_then(|v| v.as_str()).unwrap_or("").trim().to_string();
        let cloud_ready = obj.get("cloud_ready").and_then(|v| v.as_bool()).unwrap_or(false);

        let Ok((actual_size, computed_sha)) = sha256_file_bounded(source_path, MAX_TRANSFER_DOWNLOAD_BYTES) else {
            return;
        };
        if size_bytes != actual_size {
            return;
        }
        let final_sha = if item_sha.is_empty() {
            computed_sha
        } else if item_sha.eq_ignore_ascii_case(&computed_sha) {
            item_sha
        } else {
            return;
        };
        let persisted = PersistedTransferEntry::from_verified(source_path, actual_size, final_sha.clone());
        let can_open = !is_blocked_open_path(source_path);
        {
            let mut guard = reg_lock.lock().unwrap();
            guard.known_items.insert(
                id.clone(),
                TransferMeta {
                    filename,
                    mime_type,
                    size_bytes: actual_size,
                    sha256: final_sha,
                    cloud_ready,
                },
            );
            guard.trusted_entries.insert(id, persisted);
            guard.persist_index();
        }
        obj.insert("local_ready".to_string(), serde_json::Value::Bool(true));
        obj.insert("can_open".to_string(), serde_json::Value::Bool(can_open));
    }

    fn register_downloaded(&mut self, id: &str, path: PathBuf, size_bytes: u64, sha256: String) {
        if is_valid_safe_id(id) {
            self.trusted_entries.insert(
                id.trim().to_string(),
                PersistedTransferEntry::from_verified(&path, size_bytes, sha256),
            );
            self.persist_index();
        }
    }

    fn get_meta(&self, id: &str) -> Option<TransferMeta> {
        self.known_items.get(id.trim()).cloned()
    }

    fn remove(&mut self, id: &str) {
        let tid = id.trim();
        self.known_items.remove(tid);
        if self.trusted_entries.remove(tid).is_some() {
            self.persist_index();
        }
    }
}

fn transfer_registry() -> &'static Mutex<TransferRegistry> {
    static REG: OnceLock<Mutex<TransferRegistry>> = OnceLock::new();
    REG.get_or_init(|| Mutex::new(TransferRegistry::load(visor_dir().join("mac_transfer_index.json"))))
}

fn downloads_dir_path() -> PathBuf {
    home_dir().join("Downloads/Visor")
}

fn fetch_authoritative_transfer_list(
    host_state_path: &Path,
    cfg_path: &Path,
) -> Result<serde_json::Value, String> {
    if let Ok((status, data)) = curl_local_daemon_api(host_state_path, "GET", "/local/transfers?limit=50", None) {
        if (200..300).contains(&status) {
            return Ok(data);
        }
    }
    let Some((server, token, _, _)) = read_node_credentials(cfg_path) else {
        return Err("本机尚未注册节点".to_string());
    };
    let url = format!("{}/api/v1/node/transfers?limit=50", server);
    match curl_json_api("GET", &url, Some(&token), None) {
        Ok((status, data)) if (200..300).contains(&status) => Ok(data),
        Ok((status, data)) => Err(format!(
            "{} (HTTP {})",
            data.get("error").and_then(|v| v.as_str()).unwrap_or("读取传输列表失败"),
            status
        )),
        Err(e) => Err(e),
    }
}

fn download_transfer_to_dir(
    server: &str,
    token: &str,
    transfer_id: &str,
    filename_hint: &str,
    expected_size: u64,
    expected_sha256: &str,
    downloads_dir: &Path,
) -> Result<(PathBuf, u64, String), String> {
    if !is_valid_safe_id(transfer_id) {
        return Err("无效的传输 ID".to_string());
    }
    if expected_size > MAX_TRANSFER_DOWNLOAD_BYTES {
        return Err("文件超出 200MB 下载限制".to_string());
    }
    fs::create_dir_all(downloads_dir).map_err(|e| format!("创建接收目录失败: {}", e))?;
    let safe_name = safe_transfer_filename(filename_hint)
        .unwrap_or_else(|| format!("visor_{}.bin", transfer_id.trim()));
    let stamp = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    let tmp_path = downloads_dir.join(format!(".visor-dl-{}-{}.part", std::process::id(), stamp));

    let url = format!(
        "{}/api/v1/node/transfers/{}/download",
        server.trim_end_matches('/'),
        transfer_id.trim()
    );
    let mut child = Command::new("/usr/bin/curl")
        .args([
            "-sS",
            "-f",
            "--max-time",
            "120",
            "--max-filesize",
            &MAX_TRANSFER_DOWNLOAD_BYTES.to_string(),
            "-H",
            &format!("Authorization: Bearer {}", token),
            &url,
        ])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| format!("启动下载失败: {}", e))?;

    let mut tmp_file = OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(&tmp_path)
        .map_err(|e| {
            let _ = child.kill();
            let _ = child.wait();
            format!("创建临时文件失败: {}", e)
        })?;

    let mut stdout = child
        .stdout
        .take()
        .ok_or_else(|| {
            let _ = child.kill();
            let _ = child.wait();
            let _ = fs::remove_file(&tmp_path);
            "下载管道异常".to_string()
        })?;

    let mut hasher = Sha256::new();
    let mut written: u64 = 0;
    let mut chunk = [0u8; 65536];
    let mut overflow = false;
    let mut io_err: Option<String> = None;
    {
        use std::io::Write;
        loop {
            match stdout.read(&mut chunk) {
                Ok(0) => break,
                Ok(n) => {
                    written = written.saturating_add(n as u64);
                    if written > MAX_TRANSFER_DOWNLOAD_BYTES {
                        overflow = true;
                        break;
                    }
                    hasher.update(&chunk[..n]);
                    if let Err(e) = tmp_file.write_all(&chunk[..n]) {
                        io_err = Some(format!("写入本地文件失败: {}", e));
                        break;
                    }
                }
                Err(e) => {
                    io_err = Some(format!("读取下载流失败: {}", e));
                    break;
                }
            }
        }
    }
    drop(tmp_file);

    if overflow {
        let _ = child.kill();
        let _ = child.wait();
        let _ = fs::remove_file(&tmp_path);
        return Err("文件超出 200MB 下载限制".to_string());
    }
    if let Some(err) = io_err {
        let _ = child.kill();
        let _ = child.wait();
        let _ = fs::remove_file(&tmp_path);
        return Err(err);
    }

    let status = child
        .wait()
        .map_err(|e| {
            let _ = fs::remove_file(&tmp_path);
            format!("下载进程异常: {}", e)
        })?;
    if !status.success() {
        let _ = fs::remove_file(&tmp_path);
        return Err("下载未完成或远端不可用".to_string());
    }
    if written != expected_size {
        let _ = fs::remove_file(&tmp_path);
        return Err(format!("文件大小校验不一致（期望 {} 字节，实际 {} 字节）", expected_size, written));
    }
    let actual_sha256 = hasher.finalize_hex();
    if !expected_sha256.trim().is_empty() && !actual_sha256.eq_ignore_ascii_case(expected_sha256.trim()) {
        let _ = fs::remove_file(&tmp_path);
        return Err("文件 SHA-256 校验失败，已取消保存".to_string());
    }

    let (stem, ext) = match Path::new(&safe_name).extension().and_then(|s| s.to_str()) {
        Some(e) => {
            let s = Path::new(&safe_name)
                .file_stem()
                .and_then(|x| x.to_str())
                .unwrap_or("file");
            (s.to_string(), format!(".{}", e))
        }
        None => (safe_name.clone(), String::new()),
    };

    for idx in 0..1000u32 {
        let candidate_name = if idx == 0 {
            safe_name.clone()
        } else {
            format!("{} ({}){}", stem, idx, ext)
        };
        let candidate = downloads_dir.join(&candidate_name);
        match fs::hard_link(&tmp_path, &candidate) {
            Ok(_) => {
                let _ = fs::remove_file(&tmp_path);
                return Ok((candidate, written, actual_sha256));
            }
            Err(e) if e.kind() == io::ErrorKind::AlreadyExists => continue,
            Err(e) => {
                let _ = fs::remove_file(&tmp_path);
                return Err(format!("保存文件失败: {}", e));
            }
        }
    }

    let _ = fs::remove_file(&tmp_path);
    Err("接收目录同名文件过多".to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;
    use std::net::TcpListener;

    #[test]
    fn read_tail_log_seeks_to_bounded_suffix_and_returns_last_lines() {
        let path = std::env::temp_dir().join(format!("visor-tail-test-{}.log", std::process::id()));
        let mut fixture = vec![0xff; 150 * 1024];
        fixture.extend_from_slice("\nfirst\r\nsecond\r\n最后一行\n".as_bytes());
        fs::write(&path, &fixture).unwrap();
        let bytes = read_log_tail(&mut fs::File::open(&path).unwrap()).unwrap();
        let tail = read_tail_log(&path, 2);
        let oversized_line = read_tail_log(&path, 4);
        fs::remove_file(&path).unwrap();

        assert_eq!(bytes, fixture[fixture.len() - LOG_READ_LIMIT as usize..]);
        assert_eq!(tail, "second\n最后一行");
        assert!(oversized_line.len() <= LOG_REPLY_LIMIT);
        assert!(oversized_line.starts_with('\u{fffd}'));
        assert!(oversized_line.ends_with("first\nsecond\n最后一行"));
    }

    #[test]
    fn render_qr_svg_outputs_valid_svg_document() {
        let svg = render_qr_svg("visor://bind?c=849201&s=https://relay.example.com").unwrap();
        assert!(svg.contains("<svg"));
        assert!(svg.contains("</svg>"));
        assert!(svg.contains("#090b0f"));
    }

    #[test]
    fn read_host_transfer_endpoint_parses_port_and_token() {
        let path = std::env::temp_dir().join(format!("visor-host-state-{}.json", std::process::id()));
        fs::write(&path, r#"{"transfer_port":18914,"lan_token":"tok_abc123"}"#).unwrap();
        let ep = read_host_transfer_endpoint(&path);
        fs::remove_file(&path).unwrap();
        assert_eq!(ep, Some((18914, "tok_abc123".to_string())));
    }

    #[test]
    fn parse_theme_mode_maps_light_dark_and_system() {
        assert_eq!(parse_theme_mode("light"), Some(Theme::Light));
        assert_eq!(parse_theme_mode("DARK"), Some(Theme::Dark));
        assert_eq!(parse_theme_mode("system"), None);
        assert_eq!(parse_theme_mode(""), None);
    }

    #[test]
    fn is_blocked_open_path_blocks_executables_and_app_bundles() {
        assert!(is_blocked_open_path(Path::new("/Applications/Calculator.app")));
        assert!(is_blocked_open_path(Path::new("/tmp/Evil.app/Contents/MacOS/run")));
        assert!(is_blocked_open_path(Path::new("/tmp/run.command")));
        assert!(is_blocked_open_path(Path::new("/tmp/install.sh")));
        assert!(is_blocked_open_path(Path::new("/tmp/archive.pkg")));
        assert!(is_blocked_open_path(Path::new("/tmp/disk.dmg")));
        assert!(is_blocked_open_path(Path::new("/tmp/test.workflow")));
        assert!(is_blocked_open_path(Path::new("/tmp/payload.bin")));
        assert!(!is_blocked_open_path(Path::new("/tmp/photo.png")));
        assert!(!is_blocked_open_path(Path::new("/tmp/report.pdf")));
        assert!(!is_blocked_open_path(Path::new("/tmp/notes.txt")));
    }

    #[test]
    fn safe_transfer_filename_strips_traversal_and_control_chars() {
        assert_eq!(safe_transfer_filename("../../etc/passwd").as_deref(), Some("passwd"));
        assert_eq!(safe_transfer_filename("folder\\photo.png").as_deref(), Some("photo.png"));
        assert_eq!(safe_transfer_filename(".."), None);
        assert_eq!(safe_transfer_filename("   "), None);
    }

    fn make_png_header(w: u32, h: u32) -> Vec<u8> {
        let mut v = Vec::with_capacity(24);
        v.extend_from_slice(b"\x89PNG\r\n\x1a\n");
        v.extend_from_slice(&13u32.to_be_bytes());
        v.extend_from_slice(b"IHDR");
        v.extend_from_slice(&w.to_be_bytes());
        v.extend_from_slice(&h.to_be_bytes());
        v
    }

    #[test]
    fn sha256_matches_nist_vectors() {
        let h_empty = Sha256::new().finalize_hex();
        assert_eq!(h_empty, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
        let mut h = Sha256::new();
        h.update(b"abc");
        assert_eq!(h.finalize_hex(), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    }

    #[test]
    fn validate_image_dimensions_blocks_pixel_bombs_and_allows_normal_images() {
        // Normal PNG (1920x1080)
        assert_eq!(validate_image_dimensions(&make_png_header(1920, 1080)).unwrap(), (1920, 1080));
        // Over single-dimension limit (12289x100)
        assert!(validate_image_dimensions(&make_png_header(12289, 100)).is_err());
        // Over total pixel limit (7000x7000 = 49M > 36M)
        assert!(validate_image_dimensions(&make_png_header(7000, 7000)).is_err());
        // JPEG SOF0 pixel bomb (12000x4000 = 48M > 36M)
        let mut jpg_bomb = vec![0xff, 0xd8, 0xff, 0xc0, 0x00, 0x11, 0x08];
        jpg_bomb.extend_from_slice(&4000u16.to_be_bytes());
        jpg_bomb.extend_from_slice(&12000u16.to_be_bytes());
        jpg_bomb.extend_from_slice(&[0u8; 10]);
        assert!(validate_image_dimensions(&jpg_bomb).is_err());
        // GIF pixel bomb (10000x4000 = 40M > 36M)
        let mut gif_bomb = b"GIF89a".to_vec();
        gif_bomb.extend_from_slice(&10000u16.to_le_bytes());
        gif_bomb.extend_from_slice(&4000u16.to_le_bytes());
        assert!(validate_image_dimensions(&gif_bomb).is_err());
        // Valid GIF (640x480)
        let mut gif_ok = b"GIF89a".to_vec();
        gif_ok.extend_from_slice(&640u16.to_le_bytes());
        gif_ok.extend_from_slice(&480u16.to_le_bytes());
        assert_eq!(validate_image_dimensions(&gif_ok).unwrap(), (640, 480));
    }

    #[test]
    fn approved_send_paths_rejects_unapproved_and_consumes_approved_once() {
        let dir = std::env::temp_dir().join(format!("visor-approve-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let allowed = dir.join("allowed.txt");
        let forged = dir.join("forged.txt");
        fs::write(&allowed, b"ok").unwrap();
        fs::write(&forged, b"secret").unwrap();

        let mut gate = ApprovedSendPaths::default();
        // Unapproved path is rejected
        assert!(gate.take_approved_paths(&[forged.to_string_lossy().to_string()]).is_err());
        // Approving allows single-use consumption and deduplicates duplicate paths within one batch
        gate.approve_paths(&[allowed.clone(), allowed.clone()]).unwrap();
        let allowed_s = allowed.to_string_lossy().to_string();
        let taken = gate.take_approved_paths(&[allowed_s.clone(), allowed_s.clone()]).unwrap();
        assert_eq!(taken.len(), 1);
        // Second consumption without re-approval is rejected
        assert!(gate.take_approved_paths(&[allowed_s.clone()]).is_err());
        // Two separate approvals grant exactly two consumptions
        gate.approve_paths(&[allowed.clone()]).unwrap();
        gate.approve_paths(&[allowed.clone()]).unwrap();
        assert_eq!(gate.take_approved_paths(&[allowed_s.clone()]).unwrap().len(), 1);
        assert_eq!(gate.take_approved_paths(&[allowed_s.clone()]).unwrap().len(), 1);
        assert!(gate.take_approved_paths(&[allowed_s.clone()]).is_err());
        // Atomic capacity cap (1024) rejects overflow without evicting existing pending grants
        for _ in 0..MAX_APPROVED_SEND_ENTRIES {
            gate.approve_paths(&[allowed.clone()]).unwrap();
        }
        let overflow_err = gate.approve_paths(&[forged.clone()]).unwrap_err();
        assert!(overflow_err.contains("过多"));
        // Existing grant is still intact (not evicted)
        assert_eq!(gate.take_approved_paths(&[allowed_s]).unwrap().len(), 1);

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn read_local_image_data_url_bounded_enforces_limit_and_rejects_symlinks() {
        let dir = std::env::temp_dir().join(format!("visor-img-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();

        let png_path = dir.join("ok.png");
        let bomb_path = dir.join("bomb.png");
        let big_path = dir.join("big.png");
        let txt_path = dir.join("note.txt");
        let sym_path = dir.join("link.png");

        fs::write(&png_path, make_png_header(128, 128)).unwrap();
        fs::write(&bomb_path, make_png_header(9000, 9000)).unwrap();
        fs::write(&big_path, vec![0u8; 64]).unwrap();
        fs::write(&txt_path, b"hello").unwrap();
        #[cfg(unix)]
        std::os::unix::fs::symlink(&png_path, &sym_path).unwrap();

        let data_url = read_local_image_data_url_bounded(&png_path, 64).unwrap();
        assert!(data_url.starts_with("data:image/png;base64,"));

        let bomb_err = read_local_image_data_url_bounded(&bomb_path, 64).unwrap_err();
        assert!(bomb_err.contains("像素"));

        let big_err = read_local_image_data_url_bounded(&big_path, 32).unwrap_err();
        assert!(big_err.contains("超出"));

        let txt_err = read_local_image_data_url_bounded(&txt_path, 32).unwrap_err();
        assert!(txt_err.contains("不支持"));

        #[cfg(unix)]
        {
            let sym_err = read_local_image_data_url_bounded(&sym_path, 64).unwrap_err();
            assert!(sym_err.contains("符号链接"));
        }

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn transfer_registry_resolves_by_exact_binding_index_and_sha256() {
        let dir = std::env::temp_dir().join(format!("visor-reg-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        let dir_a = dir.join("a");
        let dir_b = dir.join("b");
        let dl_dir = dir.join("downloads");
        fs::create_dir_all(&dir_a).unwrap();
        fs::create_dir_all(&dir_b).unwrap();
        fs::create_dir_all(&dl_dir).unwrap();

        // Two identically named & identically sized files in different directories
        let file_a = dir_a.join("same.png");
        let file_b = dir_b.join("same.png");
        fs::write(&file_a, b"AAAAAA").unwrap();
        fs::write(&file_b, b"BBBBBB").unwrap();

        let photo = dl_dir.join("demo.png");
        fs::write(&photo, b"123456").unwrap();
        let (_, photo_sha) = sha256_file_bounded(&photo, 1024).unwrap();

        let script = dl_dir.join("run.command");
        fs::write(&script, b"#!/bin/sh").unwrap();
        let (_, script_sha) = sha256_file_bounded(&script, 1024).unwrap();

        let secret = dl_dir.join("secret.png");
        fs::write(&secret, b"topsecret").unwrap();
        let (_, secret_sha) = sha256_file_bounded(&secret, 1024).unwrap();
        let sym = dl_dir.join("sym.png");
        #[cfg(unix)]
        std::os::unix::fs::symlink(&secret, &sym).unwrap();

        let idx_path = dir.join("mac_transfer_index.json");
        let reg_lock = Mutex::new(TransferRegistry::load(idx_path.clone()));

        // Exact 1-to-1 sent registration binds each transfer_id to its own distinct path
        let mut sent_a = serde_json::json!({"id": "send_a", "filename": "same.png", "size_bytes": 6});
        let mut sent_b = serde_json::json!({"id": "send_b", "filename": "same.png", "size_bytes": 6});
        TransferRegistry::register_single_sent_unlocked(&reg_lock, &file_a, &mut sent_a);
        TransferRegistry::register_single_sent_unlocked(&reg_lock, &file_b, &mut sent_b);
        assert_eq!(TransferRegistry::resolve_verified_path_unlocked(&reg_lock, "send_a", &dl_dir).unwrap(), file_a);
        assert_eq!(TransferRegistry::resolve_verified_path_unlocked(&reg_lock, "send_b", &dl_dir).unwrap(), file_b);

        // Reload from persisted index and confirm exact mapping survives restart
        let reloaded = Mutex::new(TransferRegistry::load(idx_path));
        assert_eq!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "send_a", &dl_dir).unwrap(), file_a);
        assert_eq!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "send_b", &dl_dir).unwrap(), file_b);

        // Replacing file_b with a DIFFERENT file of the EXACT SAME size must be rejected!
        let replaced_tmp = dir_b.join("replacement.tmp");
        fs::write(&replaced_tmp, b"CCCCCC").unwrap();
        fs::rename(&replaced_tmp, &file_b).unwrap();
        assert!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "send_b", &dl_dir).is_err());

        let mut items = vec![
            serde_json::json!({"id": "t_ok", "filename": "demo.png", "size_bytes": 6, "sha256": photo_sha, "cloud_ready": true}),
            serde_json::json!({"id": "t_no_sha", "filename": "demo.png", "size_bytes": 6, "cloud_ready": true}),
            serde_json::json!({"id": "t_bad_sha", "filename": "demo.png", "size_bytes": 6, "sha256": "0000000000000000", "cloud_ready": true}),
            serde_json::json!({"id": "t_exec", "filename": "run.command", "size_bytes": 9, "sha256": script_sha, "cloud_ready": true}),
            serde_json::json!({"id": "t_sym", "filename": "sym.png", "size_bytes": 9, "sha256": secret_sha, "cloud_ready": true}),
            serde_json::json!({"id": "t_missing", "filename": "remote_only.png", "size_bytes": 100, "sha256": photo_sha, "cloud_ready": true}),
        ];
        TransferRegistry::enrich_list_unlocked(&reloaded, &dl_dir, &mut items);

        assert_eq!(items[0]["local_ready"], serde_json::Value::Bool(true));
        assert_eq!(items[0]["can_open"], serde_json::Value::Bool(true));
        // Without SHA-256 or prior persisted index entry, must NOT guess by name+size
        assert_eq!(items[1]["local_ready"], serde_json::Value::Bool(false));
        // Wrong SHA-256 must NOT match
        assert_eq!(items[2]["local_ready"], serde_json::Value::Bool(false));
        // Executable is local_ready=true but can_open=false
        assert_eq!(items[3]["local_ready"], serde_json::Value::Bool(true));
        assert_eq!(items[3]["can_open"], serde_json::Value::Bool(false));
        #[cfg(unix)]
        assert_eq!(items[4]["local_ready"], serde_json::Value::Bool(false));
        assert_eq!(items[5]["local_ready"], serde_json::Value::Bool(false));

        assert_eq!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "t_ok", &dl_dir).unwrap(), photo);
        assert!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "../etc/passwd", &dl_dir).is_err());
        assert!(TransferRegistry::resolve_verified_path_unlocked(&reloaded, "t_unknown", &dl_dir).is_err());

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn sha256_identity_cache_reuses_digest_for_unchanged_identity_and_evicts_at_cap() {
        let dir = std::env::temp_dir().join(format!("visor-shacache-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();

        let cand = dir.join("same_size.bin");
        fs::write(&cand, b"123456").unwrap();
        let meta1 = verify_regular_non_symlink(&cand).unwrap();

        let cache = Mutex::new(Sha256IdentityCache::default());
        let (sz1, d1) = sha256_file_cached_for_scan(&cache, &cand, &meta1, true).unwrap();
        let (sz2, d2) = sha256_file_cached_for_scan(&cache, &cand, &meta1, true).unwrap();
        assert_eq!(sz1, 6);
        assert_eq!(sz2, 6);
        assert_eq!(d1, d2);
        assert_eq!(cache.lock().unwrap().computations, 1);

        // Replacing the file with same size but new content changes identity and recomputes hash
        let tmp = dir.join("replace.tmp");
        fs::write(&tmp, b"654321").unwrap();
        fs::rename(&tmp, &cand).unwrap();
        let meta2 = verify_regular_non_symlink(&cand).unwrap();
        let (_, d3) = sha256_file_cached_for_scan(&cache, &cand, &meta2, true).unwrap();
        assert_ne!(d1, d3);
        assert_eq!(cache.lock().unwrap().computations, 2);

        // Capacity bound holds at <= MAX_SHA256_CACHE_ENTRIES
        {
            let mut guard = cache.lock().unwrap();
            for i in 0..(MAX_SHA256_CACHE_ENTRIES + 20) {
                let k = Sha256CacheKey {
                    id: FileIdentity {
                        dev: 1,
                        ino: (i + 1000) as u64,
                        mtime_sec: 1,
                        mtime_nsec: 1,
                    },
                    size: 6,
                };
                guard.insert(k, format!("{:064x}", i));
            }
            assert_eq!(guard.map.len(), MAX_SHA256_CACHE_ENTRIES);
            assert_eq!(guard.order.len(), MAX_SHA256_CACHE_ENTRIES);
        }

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn resolve_verified_path_rejects_in_place_overwrite_with_preserved_mtime() {
        let dir = std::env::temp_dir().join(format!("visor-mtime-tamper-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();

        let cand = dir.join("tamper.bin");
        fs::write(&cand, b"123456").unwrap();
        let orig_mtime = fs::metadata(&cand).unwrap().modified().unwrap();
        let (_, orig_sha) = sha256_file_bounded(&cand, 1024).unwrap();

        // 1. Pre-warm registry & global scan_sha256_cache via list polling
        let reg_lock = Mutex::new(TransferRegistry::load(dir.join("idx.json")));
        let mut items = vec![serde_json::json!({
            "id": "t_mtime",
            "filename": "tamper.bin",
            "size_bytes": 6,
            "sha256": orig_sha,
            "cloud_ready": true
        })];
        TransferRegistry::enrich_list_unlocked(&reg_lock, &dir, &mut items);
        assert_eq!(items[0]["local_ready"], serde_json::Value::Bool(true));

        // 2. Overwrite file IN-PLACE with same length and restore original mtime (same dev/ino/size/mtime!)
        {
            let mut f = OpenOptions::new().write(true).open(&cand).unwrap();
            f.write_all(b"654321").unwrap();
            f.sync_all().unwrap();
            f.set_modified(orig_mtime).unwrap();
        }

        // 3. Strong resolution MUST reject the tampered file and MUST NOT resurrect it from scan_sha256_cache!
        assert!(TransferRegistry::resolve_verified_path_unlocked(&reg_lock, "t_mtime", &dir).is_err());

        // 4. Subsequent list polling also sees local_ready=false because the cache entry was refreshed
        TransferRegistry::enrich_list_unlocked(&reg_lock, &dir, &mut items);
        assert_eq!(items[0]["local_ready"], serde_json::Value::Bool(false));

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn download_transfer_to_dir_supports_zero_byte_and_enforces_sha256() {
        let dir = std::env::temp_dir().join(format!("visor-dl-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();

        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let handle = std::thread::spawn(move || {
            for _ in 0..3 {
                if let Ok((mut stream, _)) = listener.accept() {
                    let mut req_buf = [0u8; 512];
                    let n = stream.read(&mut req_buf).unwrap_or(0);
                    let req = String::from_utf8_lossy(&req_buf[..n]);
                    if req.contains("/empty_id/") {
                        let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n");
                    } else {
                        let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\nabc");
                    }
                }
            }
        });

        let base = format!("http://{}", addr);
        let empty_sha = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855";
        let abc_sha = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";

        // 1. Legal 0-byte file passes size & SHA-256 verification
        let (p_empty, sz_empty, h_empty) =
            download_transfer_to_dir(&base, "tok", "empty_id", "empty.txt", 0, empty_sha, &dir).unwrap();
        assert_eq!(sz_empty, 0);
        assert_eq!(h_empty, empty_sha);
        assert!(p_empty.exists());

        // 2. Non-empty file with matching SHA-256 succeeds
        let (p_abc, sz_abc, h_abc) =
            download_transfer_to_dir(&base, "tok", "abc_ok", "abc.txt", 3, abc_sha, &dir).unwrap();
        assert_eq!(sz_abc, 3);
        assert_eq!(h_abc, abc_sha);
        assert_eq!(fs::read(&p_abc).unwrap(), b"abc");

        // 3. Mismatched SHA-256 fails and cleans up .part temp file
        let err = download_transfer_to_dir(&base, "tok", "abc_bad", "bad.txt", 3, "deadbeef", &dir).unwrap_err();
        assert!(err.contains("SHA-256"));
        let leftover_parts: Vec<_> = fs::read_dir(&dir)
            .unwrap()
            .filter_map(|e| e.ok())
            .filter(|e| e.file_name().to_string_lossy().ends_with(".part"))
            .collect();
        assert!(leftover_parts.is_empty());

        let _ = handle.join();
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn fetch_remote_bytes_bounded_rejects_oversized_content_length_and_stream() {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        let handle = std::thread::spawn(move || {
            for _ in 0..3 {
                if let Ok((mut stream, _)) = listener.accept() {
                    let mut req_buf = [0u8; 512];
                    let n = stream.read(&mut req_buf).unwrap_or(0);
                    let req = String::from_utf8_lossy(&req_buf[..n]);
                    if req.contains("/ok") {
                        let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nABCD");
                    } else if req.contains("/big-header") {
                        let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 999999\r\n\r\n");
                    } else {
                        // Chunked without Content-Length exceeding bound
                        let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n20\r\n0123456789abcdef0123456789abcdef\r\n0\r\n\r\n");
                    }
                }
            }
        });

        let ok = fetch_remote_bytes_bounded(&format!("http://{}/ok", addr), None, 16).unwrap();
        assert_eq!(ok, b"ABCD");

        let err_header = fetch_remote_bytes_bounded(&format!("http://{}/big-header", addr), None, 16);
        assert!(err_header.is_err());

        let err_stream = fetch_remote_bytes_bounded(&format!("http://{}/big-stream", addr), None, 16);
        assert!(err_stream.is_err());

        let _ = handle.join();
    }
}

fn handle_ipc(
    msg: IpcMessage,
    mgr: &Arc<Mutex<DaemonManager>>,
    vd_mgr: &Arc<Mutex<VirtualDisplayManager>>,
    notifier: &Arc<Notifier>,
) -> IpcReply {
    let cfg_path = visor_dir().join("node.json");
    let client_cfg_path = visor_dir().join("client.json");
    let log_path = visor_dir().join("daemon.log");
    let host_state_path = visor_dir().join("host_state.json");

    match msg.cmd.as_str() {
        "host_overview" => {
            let daemon_running = mgr.lock().unwrap().is_running();
            let raw_cfg: serde_json::Value = fs::read_to_string(&cfg_path)
                .ok()
                .and_then(|s| serde_json::from_str(&s).ok())
                .unwrap_or(serde_json::Value::Null);
            let safe_cfg = if raw_cfg.is_object() {
                serde_json::json!({
                    "node_id": raw_cfg.get("node_id").and_then(|v| v.as_str()).unwrap_or(""),
                    "name": raw_cfg.get("name").and_then(|v| v.as_str()).unwrap_or("MacBook Pro"),
                    "server_url": raw_cfg.get("server_url").and_then(|v| v.as_str()).unwrap_or(DEFAULT_SERVER_URL),
                    "group": raw_cfg.get("group").and_then(|v| v.as_str()).unwrap_or(""),
                })
            } else {
                serde_json::Value::Null
            };
            let stream_state: serde_json::Value = fs::read_to_string(&host_state_path)
                .ok()
                .and_then(|s| serde_json::from_str(&s).ok())
                .unwrap_or_else(|| serde_json::json!({ "streaming": false, "lan_addrs": [] }));

            let (pc_vd_active, pc_vd_spec, pc_vd_id) = {
                let mut vd = vd_mgr.lock().unwrap();
                let active = vd.is_active();
                (active, vd.spec.clone(), vd.display_id)
            };

            let perms_and_displays: serde_json::Value = find_capture_binary()
                .and_then(|bin| Command::new(bin).arg("--check-perms").output().ok())
                .filter(|o| o.status.success())
                .and_then(|o| serde_json::from_slice(&o.stdout).ok())
                .unwrap_or_else(|| {
                    serde_json::json!({
                        "accessibility": false,
                        "screen_recording": false,
                        "mic_bridge": false,
                        "displays": []
                    })
                });

            let include_logs = msg.payload.get("include_logs").and_then(|v| v.as_bool()).unwrap_or(false);
            let logs = if include_logs { read_tail_log(&log_path, 60) } else { String::new() };
            let app_version = env!("CARGO_PKG_VERSION");
            let app_build: u32 = option_env!("VISOR_BUILD_NUMBER")
                .and_then(|s| s.parse::<u32>().ok())
                .unwrap_or(1);

            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({
                    "daemon_running": daemon_running,
                    "paired": !raw_cfg.is_null(),
                    "config": safe_cfg,
                    "stream": stream_state,
                    "pc_virtual_display": {
                        "active": pc_vd_active,
                        "spec": pc_vd_spec,
                        "display_id": pc_vd_id,
                    },
                    "permissions": {
                        "accessibility": perms_and_displays.get("accessibility").and_then(|v| v.as_bool()).unwrap_or(false),
                        "screen_recording": perms_and_displays.get("screen_recording").and_then(|v| v.as_bool()).unwrap_or(false),
                        "mic_bridge": perms_and_displays.get("mic_bridge").and_then(|v| v.as_bool()).unwrap_or(false),
                    },
                    "displays": perms_and_displays.get("displays").cloned().unwrap_or_else(|| serde_json::json!([])),
                    "autostart": is_autostart_enabled(),
                    "finder_quick_action": is_finder_quick_action_installed(),
                    "downloads_dir": home_dir().join("Downloads/Visor").to_string_lossy(),
                    "logs": logs,
                    "app_version": app_version,
                    "app_build": app_build,
                    "app_version_display": format!("v2.0 (core {} · #{})", app_version, app_build),
                }),
                error: None,
            }
        }

        "virtual_display_toggle" => {
            let enable = msg.payload.get("enable").and_then(|v| v.as_bool()).unwrap_or(false);
            let req_spec = msg
                .payload
                .get("spec")
                .and_then(|v| v.as_str())
                .unwrap_or("2560x1440@2");
            let allowed_spec = match req_spec {
                "3840x2160@2" | "2560x1440@2" | "3200x1440@2" | "2160x2700@2" | "1440x2560@2" | "1440x3200@2" => req_spec,
                _ => "2560x1440@2",
            };
            let mut vd = vd_mgr.lock().unwrap();
            if !enable {
                vd.stop();
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "active": false, "spec": vd.spec, "display_id": 0 }),
                    error: None,
                };
            }
            let Some(bin) = find_capture_binary() else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("未找到 visor-capture 组件".into()),
                };
            };
            match vd.start(&bin, allowed_spec) {
                Ok(id) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "active": true, "spec": allowed_spec, "display_id": id }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "open_system_settings" => {
            let pane = msg.payload.get("pane").and_then(|v| v.as_str()).unwrap_or("screen");
            let url = match pane {
                "accessibility" => "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
                "displays" => "x-apple.systempreferences:com.apple.Displays-Settings.extension",
                "sound" => "x-apple.systempreferences:com.apple.Sound-Settings.extension",
                _ => "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
            };
            match Command::new("open").arg(url).spawn() {
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "opened": pane }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("打开系统设置失败: {}", e)),
                },
            }
        }

        "autostart_set" => {
            let enabled = msg.payload.get("enabled").and_then(|v| v.as_bool()).unwrap_or(false);
            match set_autostart_enabled(enabled) {
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "autostart": enabled }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "daemon_restart" => {
            {
                let mut guard = mgr.lock().unwrap();
                guard.stop();
            }
            handle_ipc(
                IpcMessage {
                    id: msg.id,
                    cmd: "daemon_start".into(),
                    payload: serde_json::Value::Null,
                },
                mgr,
                vd_mgr,
                notifier,
            )
        }

        "handoff_to_phone" => {
            match curl_local_daemon_api(&host_state_path, "POST", "/local/handoff-to-phone", None) {
                Ok((200, data)) => IpcReply { id: msg.id, ok: true, data, error: None },
                _ => IpcReply { id: msg.id, ok: false, data: serde_json::Value::Null,
                    error: Some("投送失败，请检查连接及剪贴板".into()) },
            }
        }
        "transfer_send_files" => {
            let mut raw_paths: Vec<String> = msg
                .payload
                .get("paths")
                .and_then(|v| v.as_array())
                .map(|arr| {
                    arr.iter()
                        .filter_map(|v| v.as_str().map(|s| s.trim().to_string()))
                        .filter(|s| !s.is_empty())
                        .collect()
                })
                .unwrap_or_default();
            let pick = msg.payload.get("pick").and_then(|v| v.as_bool()).unwrap_or(false);
            let pick_only = msg.payload.get("pick_only").and_then(|v| v.as_bool()).unwrap_or(false);
            if raw_paths.is_empty() && pick {
                match pick_files_with_macos_dialog() {
                    Ok(chosen) => {
                        let chosen_paths: Vec<PathBuf> = chosen.iter().map(PathBuf::from).collect();
                        if let Err(e) = approved_send_paths().lock().unwrap().approve_paths(&chosen_paths) {
                            return IpcReply {
                                id: msg.id,
                                ok: false,
                                data: serde_json::Value::Null,
                                error: Some(e),
                            };
                        }
                        if pick_only {
                            return IpcReply {
                                id: msg.id,
                                ok: true,
                                data: serde_json::json!({
                                    "cancelled": chosen.is_empty(),
                                    "paths": chosen,
                                }),
                                error: None,
                            };
                        }
                        raw_paths = chosen;
                    }
                    Err(e) => {
                        return IpcReply {
                            id: msg.id,
                            ok: false,
                            data: serde_json::Value::Null,
                            error: Some(e),
                        }
                    }
                }
            }
            if raw_paths.is_empty() {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "cancelled": true, "items": [] }),
                    error: None,
                };
            }
            let approved = match approved_send_paths().lock().unwrap().take_approved_paths(&raw_paths) {
                Ok(p) => p,
                Err(e) => {
                    return IpcReply {
                        id: msg.id,
                        ok: false,
                        data: serde_json::Value::Null,
                        error: Some(e),
                    };
                }
            };

            let mut sent_items: Vec<serde_json::Value> = Vec::new();
            let mut send_errors: Vec<String> = Vec::new();
            for src_path in approved {
                let body = serde_json::json!({ "paths": [src_path.to_string_lossy()] });
                match curl_local_daemon_api(&host_state_path, "POST", "/local/send", Some(&body)) {
                    Ok((status, mut data)) if (200..300).contains(&status) => {
                        if let Some(arr) = data.get_mut("items").and_then(|v| v.as_array_mut()) {
                            if let Some(item) = arr.first_mut() {
                                TransferRegistry::register_single_sent_unlocked(
                                    transfer_registry(),
                                    &src_path,
                                    item,
                                );
                                sent_items.push(item.clone());
                            }
                        }
                        if let Some(errs) = data.get("errors").and_then(|v| v.as_array()) {
                            for e in errs {
                                if let Some(s) = e.as_str() {
                                    send_errors.push(s.to_string());
                                }
                            }
                        }
                    }
                    Ok((status, data)) => {
                        send_errors.push(format!(
                            "{} (HTTP {})",
                            data.get("error").and_then(|v| v.as_str()).unwrap_or("发送文件失败"),
                            status
                        ));
                    }
                    Err(e) => send_errors.push(e),
                }
            }
            if sent_items.is_empty() && !send_errors.is_empty() {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(send_errors[0].clone()),
                };
            }
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({ "items": sent_items, "errors": send_errors }),
                error: None,
            }
        }

        "transfer_list" => {
            let dl_dir = downloads_dir_path();
            if let Ok((status, mut data)) = curl_local_daemon_api(&host_state_path, "GET", "/local/transfers", None) {
                if (200..300).contains(&status) {
                    if let Some(arr) = data.get_mut("items").and_then(|v| v.as_array_mut()) {
                        TransferRegistry::enrich_list_unlocked(transfer_registry(), &dl_dir, arr);
                    }
                    return IpcReply {
                        id: msg.id,
                        ok: true,
                        data,
                        error: None,
                    };
                }
            }
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "items": [] }),
                    error: None,
                };
            };
            let url = format!("{}/api/v1/node/transfers?limit=30", server);
            match curl_json_api("GET", &url, Some(&token), None) {
                Ok((status, mut data)) if (200..300).contains(&status) => {
                    if let Some(arr) = data.get_mut("items").and_then(|v| v.as_array_mut()) {
                        TransferRegistry::enrich_list_unlocked(transfer_registry(), &dl_dir, arr);
                    }
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data,
                        error: None,
                    }
                }
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("读取传输列表失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "transfer_download" => {
            let tid = msg
                .payload
                .get("id")
                .or_else(|| msg.payload.get("transfer_id"))
                .and_then(|v| v.as_str())
                .unwrap_or("")
                .trim();
            if !is_valid_safe_id(tid) {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("无效的传输 ID".into()),
                };
            }
            let dl_dir = downloads_dir_path();
            if let Ok(existing) = TransferRegistry::resolve_verified_path_unlocked(transfer_registry(), tid, &dl_dir) {
                let can_open = !is_blocked_open_path(&existing);
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({
                        "id": tid,
                        "local_ready": true,
                        "can_open": can_open,
                    }),
                    error: None,
                };
            }
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("本机尚未注册节点".into()),
                };
            };
            let mut meta = transfer_registry().lock().unwrap().get_meta(tid);
            if meta.is_none() {
                if let Ok(mut list_data) = fetch_authoritative_transfer_list(&host_state_path, &cfg_path) {
                    if let Some(arr) = list_data.get_mut("items").and_then(|v| v.as_array_mut()) {
                        TransferRegistry::enrich_list_unlocked(transfer_registry(), &dl_dir, arr);
                    }
                    meta = transfer_registry().lock().unwrap().get_meta(tid);
                }
            }
            let Some(auth_meta) = meta else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("未找到对应的权威传输记录，请先刷新列表".into()),
                };
            };
            if !auth_meta.cloud_ready {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("云端文件尚未就绪，请稍后重试".into()),
                };
            }
            match download_transfer_to_dir(
                &server,
                &token,
                tid,
                &auth_meta.filename,
                auth_meta.size_bytes,
                &auth_meta.sha256,
                &dl_dir,
            ) {
                Ok((saved, sz, digest)) => {
                    let can_open = !is_blocked_open_path(&saved);
                    transfer_registry()
                        .lock()
                        .unwrap()
                        .register_downloaded(tid, saved, sz, digest);
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data: serde_json::json!({
                            "id": tid,
                            "local_ready": true,
                            "can_open": can_open,
                        }),
                        error: None,
                    }
                }
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "transfer_delete" => {
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("本机尚未注册节点".into()),
                };
            };
            let tid = msg.payload.get("id").and_then(|v| v.as_str()).unwrap_or("").trim();
            if !is_valid_safe_id(tid) {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("无效的传输 ID".into()),
                };
            }
            let url = format!("{}/api/v1/node/transfers/{}", server, tid);
            match curl_json_api("DELETE", &url, Some(&token), None) {
                Ok((status, data)) if (200..300).contains(&status) => {
                    transfer_registry().lock().unwrap().remove(tid);
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data,
                        error: None,
                    }
                }
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("删除传输记录失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "clipboard_list" => {
            if let Ok((status, data)) = curl_local_daemon_api(&host_state_path, "GET", "/local/clipboard", None) {
                if (200..300).contains(&status) {
                    return IpcReply {
                        id: msg.id,
                        ok: true,
                        data,
                        error: None,
                    };
                }
            }
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "items": [] }),
                    error: None,
                };
            };
            let url = format!("{}/api/v1/node/clipboard?limit=20", server);
            match curl_json_api("GET", &url, Some(&token), None) {
                Ok((status, data)) if (200..300).contains(&status) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data,
                    error: None,
                },
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("读取剪贴板历史失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "clipboard_push_text" => {
            let text = msg.payload.get("text").and_then(|v| v.as_str()).unwrap_or("");
            if text.trim().is_empty() {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("剪贴板文本不能为空".into()),
                };
            }
            let body = serde_json::json!({
                "kind": "text",
                "text": text,
                "source_device": "mac"
            });
            if let Ok((status, data)) = curl_local_daemon_api(&host_state_path, "POST", "/local/clipboard", Some(&body)) {
                if (200..300).contains(&status) {
                    return IpcReply {
                        id: msg.id,
                        ok: true,
                        data,
                        error: None,
                    };
                }
            }
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("本机尚未注册节点".into()),
                };
            };
            let url = format!("{}/api/v1/node/clipboard", server);
            match curl_json_api("POST", &url, Some(&token), Some(&body)) {
                Ok((status, data)) if (200..300).contains(&status) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data,
                    error: None,
                },
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("同步剪贴板失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "clipboard_copy_local" => {
            let text = msg.payload.get("text").and_then(|v| v.as_str()).unwrap_or("");
            match Command::new("/usr/bin/pbcopy")
                .stdin(Stdio::piped())
                .spawn()
                .and_then(|mut child| {
                    if let Some(mut stdin) = child.stdin.take() {
                        use std::io::Write;
                        stdin.write_all(text.as_bytes())?;
                    }
                    child.wait()
                }) {
                Ok(st) if st.success() => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "copied": true }),
                    error: None,
                },
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("写入 Mac 剪贴板失败".into()),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("写入 Mac 剪贴板失败: {}", e)),
                },
            }
        }

        "open_local_file" => {
            let tid = msg
                .payload
                .get("transfer_id")
                .or_else(|| msg.payload.get("id"))
                .and_then(|v| v.as_str())
                .unwrap_or("")
                .trim();
            if !is_valid_safe_id(tid) {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("仅允许按可信传输 ID 打开已下载文件".into()),
                };
            }
            let dl_dir = downloads_dir_path();
            let target = match TransferRegistry::resolve_verified_path_unlocked(transfer_registry(), tid, &dl_dir) {
                Ok(p) => p,
                Err(e) => {
                    return IpcReply {
                        id: msg.id,
                        ok: false,
                        data: serde_json::Value::Null,
                        error: Some(e),
                    };
                }
            };
            if let Err(e) = verify_regular_non_symlink(&target) {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                };
            }
            if is_blocked_open_path(&target) {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("出于安全限制，不允许直接运行此类型文件，请使用「在访达显示」查看".into()),
                };
            }
            match Command::new("/usr/bin/open").arg(&target).spawn() {
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "opened": true }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("打开文件失败: {}", e)),
                },
            }
        }

        "media_preview" => {
            let kind = msg.payload.get("kind").and_then(|v| v.as_str()).unwrap_or("");
            let res = match kind {
                "transfer_image" => {
                    let tid = msg
                        .payload
                        .get("transfer_id")
                        .or_else(|| msg.payload.get("id"))
                        .and_then(|v| v.as_str())
                        .unwrap_or("")
                        .trim();
                    if !is_valid_safe_id(tid) {
                        Err("无效的传输 ID".to_string())
                    } else {
                        let dl_dir = downloads_dir_path();
                        let local_res = TransferRegistry::resolve_verified_path_unlocked(transfer_registry(), tid, &dl_dir);
                        match local_res {
                            Ok(path) => read_local_image_data_url_bounded(&path, MAX_MEDIA_PREVIEW_BYTES),
                            Err(_) => {
                                let meta = transfer_registry().lock().unwrap().get_meta(tid);
                                match meta {
                                    Some(m) if m.cloud_ready && m.size_bytes <= MAX_MEDIA_PREVIEW_BYTES => {
                                        if let Some((server, token, _, _)) = read_node_credentials(&cfg_path) {
                                            let url = format!("{}/api/v1/node/transfers/{}/download", server, tid);
                                            fetch_remote_bytes_bounded(&url, Some(&token), MAX_MEDIA_PREVIEW_BYTES)
                                                .and_then(|bytes| {
                                                    let _ = validate_image_dimensions(&bytes)?;
                                                    let mime = image_mime_from_hint(&m.mime_type, &m.filename);
                                                    Ok(format!("data:{};base64,{}", mime, base64_encode(&bytes)))
                                                })
                                        } else {
                                            Err("本机尚未注册节点".to_string())
                                        }
                                    }
                                    _ => Err("图片尚未下载到本地或超出预览限制".to_string()),
                                }
                            }
                        }
                    }
                }
                "clipboard_image" => {
                    let id = msg.payload.get("id").and_then(|v| v.as_str()).unwrap_or("");
                    let mime = msg.payload.get("mime_type").and_then(|v| v.as_str()).unwrap_or("image/png");
                    fetch_clipboard_image_data_url(&cfg_path, id, mime)
                }
                _ => Err("不支持的预览类型".to_string()),
            };
            match res {
                Ok(data_url) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "data_url": data_url }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "reveal_in_finder" => {
            let tid = msg
                .payload
                .get("transfer_id")
                .or_else(|| msg.payload.get("id"))
                .and_then(|v| v.as_str())
                .unwrap_or("")
                .trim();
            let raw_path = msg.payload.get("path").and_then(|v| v.as_str()).unwrap_or("").trim();
            let dl_dir = downloads_dir_path();

            let res = if !tid.is_empty() {
                match TransferRegistry::resolve_verified_path_unlocked(transfer_registry(), tid, &dl_dir) {
                    Ok(target) => Command::new("/usr/bin/open")
                        .args(["-R", &target.to_string_lossy()])
                        .spawn()
                        .map_err(|e| format!("打开访达失败: {}", e)),
                    Err(e) => Err(e),
                }
            } else if raw_path.is_empty() {
                let _ = fs::create_dir_all(&dl_dir);
                Command::new("/usr/bin/open")
                    .arg(&dl_dir)
                    .spawn()
                    .map_err(|e| format!("打开访达失败: {}", e))
            } else {
                Err("仅支持按可信传输 ID 定位文件".to_string())
            };
            match res {
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "ok": true }),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "install_finder_action" => match install_finder_quick_action() {
            Ok(wf) => IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({ "installed": true, "path": wf.to_string_lossy() }),
                error: None,
            },
            Err(e) => IpcReply {
                id: msg.id,
                ok: false,
                data: serde_json::Value::Null,
                error: Some(e),
            },
        },

        "bind_code_create" => {
            let existing = read_node_credentials(&cfg_path).map(|v| v.0).unwrap_or_default();
            let server_fallback = msg.payload["server_url"].as_str().unwrap_or(&existing);
            let creds = match ensure_host_registered(&cfg_path, server_fallback, mgr, vd_mgr, notifier) {
                Ok(c) => c,
                Err(e) => {
                    return IpcReply {
                        id: msg.id,
                        ok: false,
                        data: serde_json::Value::Null,
                        error: Some(e),
                    }
                }
            };
            let (server, token, _node_id, _name) = creds;
            if server.is_empty() {
                let state = fs::read_to_string(&host_state_path).ok()
                    .and_then(|s| serde_json::from_str::<serde_json::Value>(&s).ok()).unwrap_or_default();
                let tail = msg.payload["tailscale"].as_bool().unwrap_or(false);
                let addr = direct_address(&state["lan_addrs"], tail);
                let svg = addr.and_then(|a| render_qr_svg(&format!("visor://bind?direct={}&l={}", _node_id, a)).ok());
                return IpcReply { id: msg.id, ok: true, error: None,
                    data: serde_json::json!({"direct":true, "qr_svg":svg, "lan_addr":addr}) };
            }
            let url = format!("{}/api/v1/node/bind-codes", server);
            match curl_json_api("POST", &url, Some(&token), None) {
                Ok((status, data)) if (200..300).contains(&status) => {
                    let code = data.get("code").and_then(|v| v.as_str()).unwrap_or("").to_string();
                    let expires_at = data.get("expires_at").and_then(|v| v.as_i64()).unwrap_or(0);
                    let ttl_seconds = data.get("ttl_seconds").and_then(|v| v.as_i64()).unwrap_or(300);
                    let lan_addr = fs::read_to_string(&host_state_path)
                        .ok()
                        .and_then(|s| serde_json::from_str::<serde_json::Value>(&s).ok())
                        .and_then(|v| {
                            v.get("lan_addrs")
                                .and_then(|a| a.as_array())
                                .and_then(|arr| arr.first())
                                .and_then(|x| x.as_str())
                                .map(|s| s.to_string())
                        })
                        .unwrap_or_default();
                    let qr_uri = if lan_addr.is_empty() {
                        format!("visor://bind?c={}&s={}", code, server)
                    } else {
                        format!("visor://bind?c={}&s={}&l={}", code, server, lan_addr)
                    };
                    let qr_svg = render_qr_svg(&qr_uri).unwrap_or_default();
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data: serde_json::json!({
                            "code": code,
                            "expires_at": expires_at,
                            "ttl_seconds": ttl_seconds,
                            "server_url": server,
                            "lan_addr": lan_addr,
                            "qr_uri": qr_uri,
                            "qr_svg": qr_svg,
                        }),
                        error: None,
                    }
                }
                Ok((status, data)) => {
                    let err_msg = data
                        .get("error")
                        .and_then(|v| v.as_str())
                        .unwrap_or("生成匹配码失败，请确认服务端已更新");
                    IpcReply {
                        id: msg.id,
                        ok: false,
                        data: serde_json::Value::Null,
                        error: Some(format!("{} (HTTP {})", err_msg, status)),
                    }
                }
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "bind_clients_list" => {
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "clients": [] }),
                    error: None,
                };
            };
            let url = format!("{}/api/v1/node/clients", server);
            match curl_json_api("GET", &url, Some(&token), None) {
                Ok((status, data)) if (200..300).contains(&status) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data,
                    error: None,
                },
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("读取已授权设备失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "bind_client_revoke" => {
            let Some((server, token, _, _)) = read_node_credentials(&cfg_path) else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("本机尚未注册节点".into()),
                };
            };
            let binding_id = msg.payload.get("id").and_then(|v| v.as_str()).unwrap_or("").trim();
            if binding_id.is_empty() || binding_id.contains('/') || binding_id.contains("..") {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("无效的设备授权 ID".into()),
                };
            }
            let url = format!("{}/api/v1/node/clients/{}", server, binding_id);
            match curl_json_api("DELETE", &url, Some(&token), None) {
                Ok((status, data)) if (200..300).contains(&status) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data,
                    error: None,
                },
                Ok((status, data)) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "{} (HTTP {})",
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("移除设备失败"),
                        status
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        "client_get_settings" => {
            let mut data: serde_json::Value = fs::read_to_string(&client_cfg_path)
                .ok()
                .and_then(|s| serde_json::from_str(&s).ok())
                .unwrap_or_else(|| serde_json::json!({}));
            if data.get("server_url").and_then(|v| v.as_str()).unwrap_or("").is_empty() {
                let fallback_url = fs::read_to_string(&cfg_path)
                    .ok()
                    .and_then(|s| serde_json::from_str::<serde_json::Value>(&s).ok())
                    .and_then(|v| v.get("server_url").and_then(|u| u.as_str()).map(|s| s.to_string()))
                    .unwrap_or_else(|| DEFAULT_SERVER_URL.to_string());
                data["server_url"] = serde_json::Value::String(fallback_url);
            }
            if data.get("notify_blocked").is_none() {
                data["notify_blocked"] = serde_json::Value::Bool(true);
            }
            IpcReply {
                id: msg.id,
                ok: true,
                data,
                error: None,
            }
        }

        "client_save_settings" => {
            let mut existing: serde_json::Value = fs::read_to_string(&client_cfg_path)
                .ok()
                .and_then(|s| serde_json::from_str(&s).ok())
                .unwrap_or_else(|| serde_json::json!({}));
            if let Some(u) = msg.payload.get("server_url").and_then(|v| v.as_str()) {
                existing["server_url"] = serde_json::Value::String(u.trim().trim_end_matches('/').to_string());
            } else if existing.get("server_url").is_none() {
                existing["server_url"] = serde_json::Value::String(DEFAULT_SERVER_URL.to_string());
            }
            if let Some(k) = msg.payload.get("api_key").and_then(|v| v.as_str()) {
                existing["api_key"] = serde_json::Value::String(k.trim().to_string());
            }
            if let Some(nb) = msg.payload.get("notify_blocked").and_then(|v| v.as_bool()) {
                existing["notify_blocked"] = serde_json::Value::Bool(nb);
            } else if existing.get("notify_blocked").is_none() {
                existing["notify_blocked"] = serde_json::Value::Bool(true);
            }
            match fs::write(&client_cfg_path, serde_json::to_string_pretty(&existing).unwrap_or_default()) {
                Ok(_) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: existing,
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("保存客户端配置失败: {}", e)),
                },
            }
        }

        "notify_status" => IpcReply {
            id: msg.id,
            ok: true,
            data: serde_json::json!({
                "channel": notifier.channel_name(),
                "supports_click_focus": notifier.channel_name() == "user_notifications",
            }),
            error: None,
        },

        "notify_blocked_task" => {
            match serde_json::from_value::<BlockedNotificationPayload>(msg.payload) {
                Ok(payload) => {
                    let outcome = notifier.notify_blocked(&payload);
                    IpcReply {
                        id: msg.id,
                        ok: outcome.error.is_none() || outcome.sent,
                        data: serde_json::to_value(&outcome).unwrap_or(serde_json::Value::Null),
                        error: outcome.error,
                    }
                }
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("invalid notification payload: {}", e)),
                },
            }
        }

        "notify_sync_active" => {
            let uids: Vec<String> = msg.payload["uids"]
                .as_array()
                .map(|arr| {
                    arr.iter()
                        .filter_map(|v| v.as_str().map(|s| s.to_string()))
                        .collect()
                })
                .unwrap_or_default();
            let cleared = notifier.sync_active_blocked(&uids);
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({
                    "cleared": cleared,
                    "channel": notifier.channel_name(),
                }),
                error: None,
            }
        }

        "daemon_status" => {
            let running = mgr.lock().unwrap().is_running();
            let config_json: serde_json::Value = fs::read_to_string(&cfg_path)
                .ok()
                .and_then(|s| serde_json::from_str(&s).ok())
                .unwrap_or(serde_json::Value::Null);
            let bin_found = find_daemon_binary().is_some();
            let logs = read_tail_log(&log_path, 35);
            let app_version = env!("CARGO_PKG_VERSION");
            let app_build: u32 = option_env!("VISOR_BUILD_NUMBER")
                .and_then(|s| s.parse::<u32>().ok())
                .unwrap_or(1);
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({
                    "running": running,
                    "paired": !config_json.is_null(),
                    "config": config_json,
                    "daemon_binary_found": bin_found,
                    "logs": logs,
                    "app_version": app_version,
                    "app_build": app_build,
                    "app_version_display": format!("v{} · 第{}版", app_version, app_build),
                }),
                error: None,
            }
        }

        "daemon_start" => {
            let Some(bin) = find_daemon_binary() else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("未找到 visor-daemon 二进制".into()),
                };
            };
            if !cfg_path.exists() {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("尚未配对本机节点，请先输入 6 位配对码完成配对".into()),
                };
            }
            let mut guard = mgr.lock().unwrap();
            if guard.is_running() {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({"running": true}),
                    error: None,
                };
            }
            let log_file = OpenOptions::new()
                .create(true)
                .append(true)
                .open(&log_path);
            let (stdout, stderr) = match log_file {
                Ok(f) => {
                    let f2 = f.try_clone().map(Stdio::from).unwrap_or_else(|_| Stdio::null());
                    (Stdio::from(f), f2)
                }
                Err(_) => (Stdio::null(), Stdio::null()),
            };
            match Command::new(bin)
                .env("LANG", "en_US.UTF-8")
                .env("LC_ALL", "en_US.UTF-8")
                .env("LC_CTYPE", "UTF-8")
                .args(["--config", &cfg_path.to_string_lossy(), "--no-thumb"])
                .stdout(stdout)
                .stderr(stderr)
                .spawn()
            {
                Ok(child) => {
                    guard.child = Some(child);
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data: serde_json::json!({"running": true}),
                        error: None,
                    }
                }
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("启动失败: {}", e)),
                },
            }
        }

        "daemon_stop" => {
            let mut guard = mgr.lock().unwrap();
            guard.stop();
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({"running": false}),
                error: None,
            }
        }

        "daemon_pair" => {
            let Some(bin) = find_daemon_binary() else {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("未找到 visor-daemon 二进制".into()),
                };
            };
            let server = msg.payload["server"].as_str().unwrap_or(DEFAULT_SERVER_URL);
            let code = msg.payload["code"].as_str().unwrap_or("").trim();
            let name = msg.payload["name"].as_str().unwrap_or("我的 Mac").trim();
            let group = msg.payload["group"].as_str().unwrap_or("主控").trim();
            let tags = msg.payload["tags"].as_str().unwrap_or("Visor").trim();
            if code.len() != 6 {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("请输入 6 位数字配对码".into()),
                };
            }
            let mut guard = mgr.lock().unwrap();
            guard.stop();

            let log_file = OpenOptions::new()
                .create(true)
                .append(true)
                .open(&log_path);
            let (stdout, stderr) = match log_file {
                Ok(f) => {
                    let f2 = f.try_clone().map(Stdio::from).unwrap_or_else(|_| Stdio::null());
                    (Stdio::from(f), f2)
                }
                Err(_) => (Stdio::null(), Stdio::null()),
            };

            match Command::new(bin)
                .env("LANG", "en_US.UTF-8")
                .env("LC_ALL", "en_US.UTF-8")
                .env("LC_CTYPE", "UTF-8")
                .args([
                    "--config",
                    &cfg_path.to_string_lossy(),
                    "--server",
                    server,
                    "--pair",
                    code,
                    "--name",
                    name,
                    "--group",
                    group,
                    "--tags",
                    tags,
                ])
                .stdout(stdout)
                .stderr(stderr)
                .spawn()
            {
                Ok(child) => {
                    guard.child = Some(child);
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data: serde_json::json!({"running": true}),
                        error: None,
                    }
                }
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("配对启动失败: {}", e)),
                },
            }
        }

        "read_clipboard" => {
            let script = r#"
ObjC.import('AppKit');
ObjC.import('Foundation');
var pb = $.NSPasteboard.generalPasteboard;
function encodeImgData(data) {
  if (!data) return null;
  var rep = $.NSBitmapImageRep.imageRepWithData(data);
  if (!rep) return null;
  var png = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}));
  if (!png) return null;
  return ObjC.unwrap(png.base64EncodedStringWithOptions(0));
}
var out = { kind: 'empty' };
var pngData = pb.dataForType('public.png');
if (pngData && !pngData.isNil()) {
  var b64 = ObjC.unwrap(pngData.base64EncodedStringWithOptions(0));
  if (b64 && b64.length > 0) {
    out = { kind: 'image', name: 'screenshot_' + Date.now() + '.png', mime_type: 'image/png', data_b64: b64 };
  }
}
if (out.kind === 'empty') {
  var tiffData = pb.dataForType('public.tiff');
  if (tiffData && !tiffData.isNil()) {
    var b64t = encodeImgData(tiffData);
    if (b64t && b64t.length > 0) {
      out = { kind: 'image', name: 'screenshot_' + Date.now() + '.png', mime_type: 'image/png', data_b64: b64t };
    }
  }
}
if (out.kind === 'empty') {
  var fileUrls = pb.propertyListForType('NSFilenamesPboardType');
  if (fileUrls && !fileUrls.isNil()) {
    var arr = ObjC.deepUnwrap(fileUrls);
    if (Array.isArray(arr) && arr.length > 0) {
      var imgPaths = arr.filter(function(p) {
        return /\.(png|jpe?g|webp|gif|bmp|tiff?|heic)$/i.test(String(p));
      }).slice(0, 6);
      if (imgPaths.length > 0) {
        out = { kind: 'file_paths', paths: imgPaths };
      } else {
        out = { kind: 'non_image_files', paths: arr.slice(0, 3) };
      }
    }
  }
}
if (out.kind === 'empty') {
  var str = pb.stringForType('public.utf8-plain-text');
  if (str && !str.isNil()) {
    out = { kind: 'text', text: ObjC.unwrap(str) };
  }
}
JSON.stringify(out);
"#;
            match Command::new("osascript").args(["-l", "JavaScript", "-e", script]).output() {
                Ok(output) if output.status.success() => {
                    let stdout = String::from_utf8_lossy(&output.stdout).trim().to_string();
                    let parsed: serde_json::Value = serde_json::from_str(&stdout)
                        .unwrap_or_else(|_| serde_json::json!({"kind": "empty"}));
                    if parsed["kind"].as_str() == Some("file_paths") {
                        let mut files = Vec::new();
                        if let Some(arr) = parsed["paths"].as_array() {
                            for pv in arr {
                                if let Some(p_str) = pv.as_str() {
                                    let p = Path::new(p_str);
                                    if let Ok(bytes) = fs::read(p) {
                                        if bytes.len() <= 15 * 1024 * 1024 {
                                            let name = p
                                                .file_name()
                                                .map(|s| s.to_string_lossy().to_string())
                                                .unwrap_or_else(|| "image.png".into());
                                            let lower = name.to_lowercase();
                                            let mime = if lower.ends_with(".jpg") || lower.ends_with(".jpeg") {
                                                "image/jpeg"
                                            } else if lower.ends_with(".webp") {
                                                "image/webp"
                                            } else if lower.ends_with(".gif") {
                                                "image/gif"
                                            } else {
                                                "image/png"
                                            };
                                            files.push(serde_json::json!({
                                                "name": name,
                                                "mime_type": mime,
                                                "data_b64": base64_encode(&bytes),
                                            }));
                                        }
                                    }
                                }
                            }
                        }
                        return IpcReply {
                            id: msg.id,
                            ok: true,
                            data: serde_json::json!({"kind": "images", "files": files}),
                            error: None,
                        };
                    }
                    IpcReply {
                        id: msg.id,
                        ok: true,
                        data: parsed,
                        error: None,
                    }
                }
                Ok(output) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!(
                        "读取剪贴板失败: {}",
                        String::from_utf8_lossy(&output.stderr).trim()
                    )),
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(format!("调用剪贴板服务失败: {}", e)),
                },
            }
        }

        "open_privacy" => {
            let kind = msg.payload["kind"].as_str().unwrap_or("screen");
            let url = match kind {
                "accessibility" => {
                    "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
                }
                _ => "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
            };
            let _ = Command::new("open").arg(url).spawn();
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::json!({"opened": url}),
                error: None,
            }
        }

        "collect_memory_pack" => {
            let res = memory_pack::collect_memory_pack(&msg.payload);
            IpcReply {
                id: msg.id,
                ok: true,
                data: serde_json::to_value(&res).unwrap_or(serde_json::Value::Null),
                error: None,
            }
        }

        "open_native_session" => {
            let agent = msg.payload["agent"]
                .as_str()
                .unwrap_or("antigravity")
                .trim()
                .to_lowercase();
            let raw_sid = msg.payload["session_id"].as_str().unwrap_or("").trim();
            let working_dir = msg.payload["working_dir"].as_str().unwrap_or("").trim();
            let mode = msg.payload["mode"].as_str().unwrap_or("app").trim().to_lowercase();

            let clean_sid = raw_sid
                .strip_prefix("codex_")
                .or_else(|| raw_sid.strip_prefix("claude_"))
                .unwrap_or(raw_sid);
            let valid_sid = !clean_sid.is_empty()
                && clean_sid.len() <= 96
                && clean_sid
                    .chars()
                    .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_');
            let valid_dir = !working_dir.is_empty() && Path::new(working_dir).is_dir();

            let open_in_terminal = |shell_cmd: &str| -> Result<(), String> {
                let escaped = shell_cmd.replace('\\', "\\\\").replace('"', "\\\"");
                let script = format!(
                    "tell application \"Terminal\"\n  activate\n  do script \"{}\"\nend tell",
                    escaped
                );
                Command::new("osascript")
                    .args(["-e", &script])
                    .spawn()
                    .map(|_| ())
                    .map_err(|e| format!("打开终端失败: {}", e))
            };

            let sq = |s: &str| -> String { format!("'{}'", s.replace('\'', "'\\''")) };

            let outcome: Result<String, String> = match agent.as_str() {
                "antigravity" | "agy" => {
                    let mut cmd = Command::new("open");
                    cmd.args(["-a", "Antigravity"]);
                    if valid_dir {
                        cmd.arg(working_dir);
                    }
                    cmd.spawn()
                        .map(|_| "已在 Antigravity 中打开".to_string())
                        .map_err(|e| format!("打开 Antigravity 失败: {}", e))
                }
                "codex" | "gemini_codex" => {
                    if (mode == "resume" || mode == "terminal") && valid_sid {
                        let cd_prefix = if valid_dir {
                            format!("cd {} && ", sq(working_dir))
                        } else {
                            String::new()
                        };
                        let sh = format!("{}codex resume {}", cd_prefix, clean_sid);
                        open_in_terminal(&sh).map(|_| "已在终端续接 Codex 会话".to_string())
                    } else if Path::new("/Applications/Codex.app").exists() {
                        let mut cmd = Command::new("open");
                        cmd.args(["-a", "Codex"]);
                        if valid_dir {
                            cmd.arg(working_dir);
                        }
                        cmd.spawn()
                            .map(|_| "已在 Codex 中打开".to_string())
                            .map_err(|e| format!("打开 Codex 失败: {}", e))
                    } else if valid_sid {
                        let cd_prefix = if valid_dir {
                            format!("cd {} && ", sq(working_dir))
                        } else {
                            String::new()
                        };
                        let sh = format!("{}codex resume {}", cd_prefix, clean_sid);
                        open_in_terminal(&sh).map(|_| "已在终端续接 Codex 会话".to_string())
                    } else if valid_dir {
                        Command::new("open")
                            .arg(working_dir)
                            .spawn()
                            .map(|_| "已打开项目目录".to_string())
                            .map_err(|e| format!("打开目录失败: {}", e))
                    } else {
                        Err("未找到 Codex.app 或有效会话 ID".to_string())
                    }
                }
                "claude" | "claude-code" => {
                    if valid_sid {
                        let cd_prefix = if valid_dir {
                            format!("cd {} && ", sq(working_dir))
                        } else {
                            String::new()
                        };
                        let sh = format!("{}claude --resume {}", cd_prefix, clean_sid);
                        open_in_terminal(&sh).map(|_| "已在终端续接 Claude Code 会话".to_string())
                    } else {
                        let mut cmd = Command::new("open");
                        cmd.args(["-a", "Claude"]);
                        cmd.spawn()
                            .map(|_| "已在 Claude 中打开".to_string())
                            .map_err(|e| format!("打开 Claude 失败: {}", e))
                    }
                }
                _ => {
                    if valid_dir {
                        Command::new("open")
                            .arg(working_dir)
                            .spawn()
                            .map(|_| "已打开项目目录".to_string())
                            .map_err(|e| format!("打开目录失败: {}", e))
                    } else {
                        Err("缺少可打开的目标应用或项目路径".to_string())
                    }
                }
            };

            match outcome {
                Ok(message) => IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({"message": message}),
                    error: None,
                },
                Err(e) => IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some(e),
                },
            }
        }

        _ => IpcReply {
            id: msg.id,
            ok: false,
            data: serde_json::Value::Null,
            error: Some(format!("unknown cmd: {}", msg.cmd)),
        },
    }
}

#[cfg(target_os = "macos")]
mod handoff;
#[cfg(target_os = "macos")]
mod tray;

fn main() -> wry::Result<()> {
    let event_loop = EventLoopBuilder::<UserEvent>::with_user_event().build();
    let proxy = event_loop.create_proxy();

    let window_builder = WindowBuilder::new()
        .with_title("Visor · 灵镜")
        .with_inner_size(LogicalSize::new(500.0, 600.0))
        .with_min_inner_size(LogicalSize::new(430.0, 480.0));
    #[cfg(target_os = "macos")]
    let window_builder = window_builder
        .with_titlebar_transparent(true)
        .with_title_hidden(true)
        .with_fullsize_content_view(true);
    let window = window_builder
        .build(&event_loop)
        .expect("failed to create window");

    #[cfg(target_os = "macos")]
    handoff::register();
    #[cfg(target_os = "macos")]
    let mut status = tray::Status::install(proxy.clone()).map_err(|e| eprintln!("Status item: {e}")).ok();
    #[cfg(target_os = "macos")]
    let tray_proxy = proxy.clone();
    let proxy_for_notif = proxy.clone();
    let notifier = Arc::new(Notifier::new(move |target| {
        let _ = proxy_for_notif.send_event(UserEvent::FocusBlockedTarget(target));
    }));

    let daemon_mgr = Arc::new(Mutex::new(DaemonManager::new()));
    let vd_mgr = Arc::new(Mutex::new(VirtualDisplayManager::new()));
    let path = visor_dir().join("node.json");
    if !path.exists() {
        let server = std::env::var("VISOR_DEFAULT_SERVER_URL").unwrap_or_default();
        if ensure_host_registered(&path, &server, &daemon_mgr, &vd_mgr, &notifier).is_err() {
            let _ = ensure_host_registered(&path, DEFAULT_SERVER_URL, &daemon_mgr, &vd_mgr, &notifier);
        }
    }
    if visor_dir().join("node.json").exists() {
        let _ = handle_ipc(
            IpcMessage {
                id: None,
                cmd: "daemon_start".into(),
                payload: serde_json::Value::Null,
            },
            &daemon_mgr,
            &vd_mgr,
            &notifier,
        );
    }
    let mgr_for_ipc = Arc::clone(&daemon_mgr);
    let mgr_for_exit = Arc::clone(&daemon_mgr);
    let vd_for_ipc = Arc::clone(&vd_mgr);
    let vd_for_exit = Arc::clone(&vd_mgr);
    let notifier_for_ipc = Arc::clone(&notifier);
    let proxy_for_drop = proxy.clone();

    // Auto-install Finder right-click Quick Action once if absent (non-blocking)
    if !is_finder_quick_action_installed() {
        let _ = install_finder_quick_action();
    }

    let webview = WebViewBuilder::new()
        .with_html(UI_HTML)
        .with_clipboard(true)
        .with_accept_first_mouse(true)
        .with_drag_drop_handler(move |event| match event {
            DragDropEvent::Enter { paths, .. } => {
                let count = paths.len();
                let js = format!(
                    "window.__visorDragDrop && window.__visorDragDrop('enter', {});",
                    count
                );
                let _ = proxy_for_drop.send_event(UserEvent::EvalJs(js));
                true
            }
            DragDropEvent::Over { .. } => true,
            DragDropEvent::Leave => {
                let _ = proxy_for_drop.send_event(UserEvent::EvalJs(
                    "window.__visorDragDrop && window.__visorDragDrop('leave', 0);".into(),
                ));
                true
            }
            DragDropEvent::Drop { paths, .. } => {
                match approved_send_paths().lock().unwrap().approve_paths(&paths) {
                    Ok(approved) => {
                        let strs: Vec<String> = approved
                            .into_iter()
                            .map(|p| p.to_string_lossy().to_string())
                            .collect();
                        if let Ok(json_paths) = serde_json::to_string(&strs) {
                            let js = format!(
                                "window.__visorDragDrop && window.__visorDragDrop('drop', {});",
                                json_paths
                            );
                            let _ = proxy_for_drop.send_event(UserEvent::EvalJs(js));
                        }
                    }
                    Err(msg) => {
                        if let Ok(json_msg) = serde_json::to_string(&msg) {
                            let js = format!(
                                "window.__visorDragDrop && window.__visorDragDrop('reject', {});",
                                json_msg
                            );
                            let _ = proxy_for_drop.send_event(UserEvent::EvalJs(js));
                        }
                    }
                }
                true
            }
            _ => true,
        })
        .with_ipc_handler(move |req| {
            let body = req.body().to_string();
            let proxy = proxy.clone();
            if let Ok(msg) = serde_json::from_str::<IpcMessage>(&body) {
                match msg.cmd.as_str() {
                    "window_drag" => {
                        let _ = proxy.send_event(UserEvent::DragWindow);
                        if msg.id.is_some() {
                            let reply = IpcReply {
                                id: msg.id,
                                ok: true,
                                data: serde_json::json!({ "dragged": true }),
                                error: None,
                            };
                            if let Ok(json_str) = serde_json::to_string(&reply) {
                                let js = format!(
                                    "window.__visorIpcCallback && window.__visorIpcCallback({});",
                                    json_str
                                );
                                let _ = proxy.send_event(UserEvent::EvalJs(js));
                            }
                        }
                        return;
                    }
                    "set_theme" => {
                        let mode = msg
                            .payload
                            .get("mode")
                            .and_then(|v| v.as_str())
                            .unwrap_or("system")
                            .to_string();
                        let theme_opt = parse_theme_mode(&mode);
                        let _ = proxy.send_event(UserEvent::SetTheme(theme_opt));
                        if msg.id.is_some() {
                            let reply = IpcReply {
                                id: msg.id,
                                ok: true,
                                data: serde_json::json!({ "mode": mode }),
                                error: None,
                            };
                            if let Ok(json_str) = serde_json::to_string(&reply) {
                                let js = format!(
                                    "window.__visorIpcCallback && window.__visorIpcCallback({});",
                                    json_str
                                );
                                let _ = proxy.send_event(UserEvent::EvalJs(js));
                            }
                        }
                        return;
                    }
                    _ => {}
                }
                let mgr = Arc::clone(&mgr_for_ipc);
                let vd = Arc::clone(&vd_for_ipc);
                let notif = Arc::clone(&notifier_for_ipc);
                std::thread::spawn(move || {
                    let reply = handle_ipc(msg, &mgr, &vd, &notif);
                    if let Ok(json_str) = serde_json::to_string(&reply) {
                        let js = format!("window.__visorIpcCallback && window.__visorIpcCallback({});", json_str);
                        let _ = proxy.send_event(UserEvent::EvalJs(js));
                    }
                });
            }
        })
        .build(&window)?;

    let mut last_visible = true;
    let mut sync_window_visibility = move |webview: &wry::WebView, visible| {
        if visible != last_visible {
            last_visible = visible;
            let _ = webview.evaluate_script(&format!(
                "window.__visorSetWindowVisible && window.__visorSetWindowVisible({visible});"
            ));
        }
    };
    event_loop.run(move |event, _, control_flow| {
        *control_flow = ControlFlow::Wait;
        match event {
            #[cfg(target_os = "macos")]
            Event::UserEvent(UserEvent::Tray(id)) => match id.as_str() {
                "show" => {
                    window.set_visible(true);
                    window.set_minimized(false);
                    window.set_focus();
                    notifier::activate_app_foreground();
                    sync_window_visibility(&webview, true);
                }
                "quit" => *control_flow = ControlFlow::Exit,
                "refresh" => if let Some(item) = &mut status { item.sync(true); },
                _ => tray::perform(id, tray_proxy.clone()),
            },
            Event::UserEvent(UserEvent::EvalJs(script)) => {
                let _ = webview.evaluate_script(&script);
            }
            Event::UserEvent(UserEvent::DragWindow) => {
                #[cfg(target_os = "macos")]
                {
                    if is_left_mouse_button_pressed() {
                        let _ = window.drag_window();
                    }
                }
                #[cfg(not(target_os = "macos"))]
                {
                    let _ = window.drag_window();
                }
            }
            Event::UserEvent(UserEvent::SetTheme(theme_opt)) => {
                window.set_theme(theme_opt);
                let resolved = match theme_opt.unwrap_or_else(|| window.theme()) {
                    Theme::Dark => "dark",
                    _ => "light",
                };
                let _ = webview.evaluate_script(&format!(
                    "window.__visorSystemTheme && window.__visorSystemTheme('{}');",
                    resolved
                ));
            }
            Event::UserEvent(UserEvent::FocusBlockedTarget(target)) => {
                window.set_visible(true);
                window.set_minimized(false);
                sync_window_visibility(&webview, true);
                window.set_focus();
                notifier::activate_app_foreground();
                if let Ok(json_str) = serde_json::to_string(&target) {
                    let js = format!(
                        "window.__visorFocusBlockedTarget && window.__visorFocusBlockedTarget({});",
                        json_str
                    );
                    let _ = webview.evaluate_script(&js);
                }
            }
            Event::WindowEvent {
                event: WindowEvent::CloseRequested,
                ..
            } => {
                // Keep visor-daemon alive in background when user clicks red close button (standard macOS UX)
                window.set_visible(false);
                sync_window_visibility(&webview, false);
            }
            Event::WindowEvent {
                event: WindowEvent::ThemeChanged(theme),
                ..
            } => {
                let resolved = match theme {
                    Theme::Dark => "dark",
                    _ => "light",
                };
                let _ = webview.evaluate_script(&format!(
                    "window.__visorSystemTheme && window.__visorSystemTheme('{}');",
                    resolved
                ));
            }
            Event::Reopen { .. } => {
                window.set_visible(true);
                sync_window_visibility(&webview, !window.is_minimized());
                window.set_focus();
            }
            Event::MainEventsCleared => {
                #[cfg(target_os = "macos")]
                if let Some(item) = &mut status { item.sync(false); }
                sync_window_visibility(&webview, window.is_visible() && !window.is_minimized());
            }
            Event::LoopDestroyed => {
                vd_for_exit.lock().unwrap().stop();
                mgr_for_exit.lock().unwrap().stop();
            }
            _ => {}
        }
    });
}
