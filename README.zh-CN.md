<div align="center">
  <img src="assets/visor-icon-rounded.png" alt="Visor" width="116" />
  <h1>Visor (灵镜)</h1>
  <p><em>One-Thumb Pocket Cockpit for Your AI Desktop</em></p>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-315981" alt="Apache-2.0" /></a>
  <img src="https://img.shields.io/badge/Windows-10%2F11%20x64-2267ad" alt="Windows 10/11 x64" />
  <img src="https://img.shields.io/badge/macOS-14%2B-26282e" alt="macOS 14+" />
  <img src="https://img.shields.io/badge/Android-8%2B-307a66" alt="Android 8+" />
  <img src="https://img.shields.io/badge/HEVC-4K%20%C2%B7%20120Hz-e85d2a" alt="4K and 120Hz modes" />
  <p><a href="README.md">English</a> · <a href="README.zh-CN.md">简体中文</a> · <a href="assets/visor-icon-1024.png">1024 PNG</a></p>
</div>

**AI 时代的单手掌上 Mac 驾驶舱。**

出门后，Mac 上的编程助手停在一个确认框前。打开灵镜，看清它准备改什么，用语音或文字补一句要求。需要自己操作时，拇指点一下就能接手。

## 网络模式与服务器依赖

**Visor 不提供公共云中继。** 手机走蜂窝网络或两端跨网且没有可直达的私网路由时，需要自备一台公网 Linux 服务器。可从附近节点的 1 核 1 GB VPS 起步，按串流码率和文件量预留带宽与流量。详见[中继部署、端口、证书与鉴权](docs/SELF_HOSTED_RELAY.md)。

| 网络模式 | 服务器依赖 | 可用能力 |
| --- | --- | --- |
| 同一 Wi-Fi、可信局域网直连 | 无需服务器 | 发现或扫码、本机确认配对、看屏和键鼠控制、Skydive 文字上屏、手机向电脑直传文件 |
| 蜂窝网络、跨网中继 | 自建公网 HTTPS/WSS 中继 | 远程配对和信令中转、远控、Skydive 文字、双向文件传输与剪贴板同步 |

即使在同一 Wi-Fi，电脑向手机发送文件时的通知登记和剪贴板历史同步也需要中继。已有 Tailscale 等私网路由的设备可在支持时直连。

## Windows 10/11 x64 上手

1. 从 [Releases](https://github.com/imchao9/visor/releases) 下载 **Visor-windows-x64.zip**，完整解压，用普通用户运行 **Visor.exe**。首次遇到 SmartScreen 提醒请先核对发布来源。Windows 防火墙仅允许守护进程访问可信专用网络。
2. 右键托盘图标打开「配对与设置」。同一 Wi-Fi 下用 Android 灵镜扫码，在电脑上核对手机名称和 IP 后允许。先聚焦目标输入框，再用 Skydive 发文字。文件默认收至 `%USERPROFILE%\Downloads\Visor`。
3. 跨网时打开「配置自建中继」，填写 HTTPS 根地址，按需勾选剪贴板同步，保存后生成新二维码，5 分钟内扫码。用「发送文件到手机」选择文件。地址清空后保存并重新配对即可恢复直连。托盘「退出」会关闭宿主端。

Windows 使用 DXGI 采集主屏，GDI 兜底，Media Foundation 编码 H.264。N 版系统需安装媒体功能包。UAC 安全桌面、锁屏和更高权限窗口可能阻止抓屏或输入，需在电脑上处理。下文 HEVC、虚拟屏和语音集成适用于 Mac。

源码构建需安装 Go、Visual Studio C++ 工具和 Windows SDK。在 x64 PowerShell 7 中执行 `./scripts/build-windows.ps1`，产物为 `dist/Visor-windows-x64.zip`，CI 会校验压缩包清单。

## 核心能力

- **竖屏看桌面，单手控光标。** ScreenCaptureKit 和 VideoToolbox 提供 H.264 / HEVC 低延迟串流。下半屏是黑曜石触控板，支持惯性滚动，放大后视野跟随光标。
- **语音和文字直达桌面 AI。** 轻点说话，长按静音输入 Unicode 指令。灵镜通过 macOS 辅助功能和 HID 的 UTF-16 文本事件，把指令送到 MiniSkydive 或 OpenAI Skydive。
- **3.5 dp 侧边传送门。** 拖到手机侧边就能发往 Mac。左滑展开三槽暂存架，可拖入微信等支持拖放的应用。开启中继同步后，两端可自动同步剪贴板和截屏，网页可在 Mac 自动打开，按 ⌥⌘S 还能传回手机。
- **默认直连，跨网可自建中继。** 同一 Wi-Fi 或 Tailscale 网络下无需账号和服务器。配对采用 P-256 ECDH，UDP 串流采用 AES-GCM 加密。使用 5G 时，在 `deploy/` 运行 `docker compose up -d` 启动中继，再配置 HTTPS。

语音需要配置识别服务。4K 是分辨率选项，120 Hz 是刷新率目标，实际效果取决于设备和网络。

## Mac 30 秒上手

装好两端并完成系统授权后，配对无需注册账号，也无需部署服务器。

1. 在 Apple 芯片 Mac 上把 Visor.app 放入「应用程序」，按提示授予屏幕录制和辅助功能权限，保持 Mac 唤醒。
2. 手机和 Mac 连同一 Wi-Fi。打开 Android 端，选择附近的 Mac，在电脑上核对设备后点允许。搜不到设备时，电脑点「连接手机 · 扫码」，手机点「扫一扫连接」。
3. 两端已经加入同一个 Tailscale 网络时，电脑勾选「Tailscale 直连」再扫码。广播只在局域网内生效，网络需放行 UDP 配对端口 18923 和画面串流端口。

直连二维码提供设备地址，授权在 Mac 上完成。请在可信网络上使用，只允许自己发起的请求。屏幕和剪贴板可能包含私密内容，按需开启同步。

## 各自适合什么场景

| 项目 | 主要用途 |
| --- | --- |
| 灵镜 | 在 Android 看 Mac 实时画面，给桌面 AI 发指令，也能直接操作和传资料 |
| [RustDesk](https://github.com/rustdesk/rustdesk) | 通用远程桌面，支持自建连接服务 |
| [scrcpy](https://github.com/Genymobile/scrcpy) | 在电脑上显示并控制 Android 设备 |
| [LocalSend](https://github.com/localsend/localsend) | 在局域网设备间传文件 |
| [KDE Connect](https://kdeconnect.kde.org/) | 连接手机与桌面，同步通知、传文件、远程输入 |
| [Ferry](https://cloudwalkerlabs.github.io/ferryapp/) | 通过 KDE Connect 在局域网内共享文件和文本剪贴板 |

## 可选的 5G 自建中继

进入 `deploy/`，执行 `docker compose up -d`。默认监听本机 8090 端口，数据卷保存 SQLite、附件和自动生成的管理凭据。需要自定义时，先将 `.env.example` 复制为 `.env`，妥善保管。

跨网使用前，配置支持 WebSocket 的 HTTPS 反向代理和访问控制。节点注册和版本下载是公开接口。Mac 打开「连接手机 · 扫码 → 中继设置」，填入自己的 HTTPS 地址，配对码留空。手机扫描新二维码获得设备授权，即可跨网看屏和同步剪贴板。两端都清空中继地址可切回直连。

自建更新服务时，递增 Android 构建号，使用固定签名。设置 `VISOR_RELAY_URL` 后执行 `scripts/publish-release.sh APK路径`，检查 `dist/releases/` 下的清单和安装包，再放入容器持久卷的 `/data/releases/`。脚本只在本地准备文件。

## 架构与源码构建

```text
Android（Compose）── Wi-Fi / Tailscale UDP ── Mac 守护进程（Go）── Swift 采集
         └──────── HTTPS / WSS 中继 ──────────────┘                  │
                    Go + SQLite                   Rust 控制台 ────────┘
```

准备 Go 1.25.6、Rust stable、Xcode、JDK 21、Android SDK 36 和 Gradle 8.14.3，在仓库根目录执行。

```sh
GOTOOLCHAIN=local go test -race ./...
(cd mac-client && cargo test --locked && cargo check --locked)
scripts/build-mac-app.sh
scripts/build-android.sh
# 也可以指定已配置 Android 环境的远端编译机
VISOR_REMOTE_HOST=builder scripts/build-android-remote.sh
```

Mac 首次启动或 Android 构建时可用 `VISOR_DEFAULT_SERVER_URL` 设置默认中继。远端构建可通过 `VISOR_SSH_OPTS` 传入 SSH 参数。Mac 产物位于 `dist/Visor.app`，Android 本地构建产物位于 `android/app/build/outputs/apk/`。正式分发前请按[发布检查清单](RELEASE_CHECKLIST.md)配置固定签名，测试签名不代表已通过 Apple 公证。

[Apache License 2.0](LICENSE)
