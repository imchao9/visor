mod memory_pack;
mod notifier;

use notifier::{BlockedNotificationPayload, NotificationTarget, Notifier};
use qrcode::render::svg;
use qrcode::QrCode;
use serde::{Deserialize, Serialize};
use std::fs::{self, OpenOptions};
use std::io::{self, BufRead, BufReader, Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex};
use tao::dpi::LogicalSize;
use tao::event::{Event, WindowEvent};
use tao::event_loop::{ControlFlow, EventLoopBuilder};
use tao::window::WindowBuilder;
use wry::{DragDropEvent, WebViewBuilder};

const UI_HTML: &str = include_str!("../ui/index.html");

#[derive(Debug, Clone)]
enum UserEvent {
    #[cfg(target_os = "macos")]
    Tray(String),
    EvalJs(String),
    FocusBlockedTarget(NotificationTarget),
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

#[cfg(test)]
mod tests {
    use super::*;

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
            let mut paths: Vec<String> = msg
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
            if paths.is_empty() && pick {
                match pick_files_with_macos_dialog() {
                    Ok(chosen) => paths = chosen,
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
            if paths.is_empty() {
                return IpcReply {
                    id: msg.id,
                    ok: true,
                    data: serde_json::json!({ "cancelled": true, "items": [] }),
                    error: None,
                };
            }
            let body = serde_json::json!({ "paths": paths });
            match curl_local_daemon_api(&host_state_path, "POST", "/local/send", Some(&body)) {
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
                        data.get("error").and_then(|v| v.as_str()).unwrap_or("发送文件失败"),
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

        "transfer_list" => {
            if let Ok((status, data)) = curl_local_daemon_api(&host_state_path, "GET", "/local/transfers", None) {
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
            let url = format!("{}/api/v1/node/transfers?limit=30", server);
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
            if tid.is_empty() || tid.contains('/') || tid.contains("..") {
                return IpcReply {
                    id: msg.id,
                    ok: false,
                    data: serde_json::Value::Null,
                    error: Some("无效的传输 ID".into()),
                };
            }
            let url = format!("{}/api/v1/node/transfers/{}", server, tid);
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

        "reveal_in_finder" => {
            let raw_path = msg.payload.get("path").and_then(|v| v.as_str()).unwrap_or("").trim();
            let target = if raw_path.is_empty() {
                let d = home_dir().join("Downloads/Visor");
                let _ = fs::create_dir_all(&d);
                d
            } else {
                PathBuf::from(raw_path)
            };
            let res = if target.is_file() {
                Command::new("/usr/bin/open").args(["-R", &target.to_string_lossy()]).spawn()
            } else {
                let dir = if target.exists() {
                    target
                } else {
                    let d = home_dir().join("Downloads/Visor");
                    let _ = fs::create_dir_all(&d);
                    d
                };
                Command::new("/usr/bin/open").arg(&dir).spawn()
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
                    error: Some(format!("打开访达失败: {}", e)),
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
            let name = msg.payload["name"].as_str().unwrap_or("主力Mac").trim();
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

    let window = WindowBuilder::new()
        .with_title("Visor · 灵镜")
        .with_inner_size(LogicalSize::new(1040.0, 720.0))
        .with_min_inner_size(LogicalSize::new(900.0, 620.0))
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
                let strs: Vec<String> = paths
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
                true
            }
            _ => true,
        })
        .with_ipc_handler(move |req| {
            let body = req.body().to_string();
            let mgr = Arc::clone(&mgr_for_ipc);
            let vd = Arc::clone(&vd_for_ipc);
            let notif = Arc::clone(&notifier_for_ipc);
            let proxy = proxy.clone();
            std::thread::spawn(move || {
                if let Ok(msg) = serde_json::from_str::<IpcMessage>(&body) {
                    let reply = handle_ipc(msg, &mgr, &vd, &notif);
                    if let Ok(json_str) = serde_json::to_string(&reply) {
                        let js = format!("window.__visorIpcCallback && window.__visorIpcCallback({});", json_str);
                        let _ = proxy.send_event(UserEvent::EvalJs(js));
                    }
                }
            });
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
