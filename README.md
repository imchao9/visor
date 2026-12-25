<div align="center">
  <img src="assets/visor-icon-rounded.png" alt="Visor" width="116" />
  <h1>Visor (灵镜)</h1>
  <p><em>One-Thumb Pocket Cockpit for Your AI Mac</em></p>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-315981" alt="Apache-2.0" /></a>
  <img src="https://img.shields.io/badge/macOS-14%2B-26282e" alt="macOS 14+" />
  <img src="https://img.shields.io/badge/Android-8%2B-307a66" alt="Android 8+" />
  <img src="https://img.shields.io/badge/HEVC-4K%20%C2%B7%20120Hz-e85d2a" alt="4K and 120Hz modes" />
  <p><a href="README.md">English</a> · <a href="README.zh-CN.md">简体中文</a> · <a href="assets/visor-icon-1024.png">1024 PNG</a></p>
</div>

Your coding agent has stopped at a dialog. Open the live Mac desktop on Android, read the warning, send a correction by voice or text, then tap the control yourself. Visor brings the agent, its screen and your input into one view.

## Core capabilities

- **Portrait desktop, one-thumb control.** ScreenCaptureKit and VideoToolbox stream low-latency H.264 or HEVC. Use the lower half as an obsidian trackpad with inertial scrolling. Zoom in and the view follows your cursor.
- **Talk or type to desktop AI.** Tap for voice or hold to type a Unicode instruction silently. macOS Accessibility and UTF-16 HID events deliver it to MiniSkydive or OpenAI Skydive.
- **3.5 dp Edge Portal.** Drag content to the phone’s edge to send it to Mac. Swipe left for a three-slot shelf and drag into compatible apps such as WeChat. With relay sync enabled, share clipboard items and screenshots both ways, open links on Mac, or press ⌥⌘S to send back to Android.
- **Direct by default.** No account or server needed on Wi-Fi or Tailscale. Pairing uses P-256 ECDH and UDP streaming uses AES-GCM. For cellular access, run `docker compose up -d` in `deploy/` and configure HTTPS.

Voice needs a configured speech provider. The 4K preset and 120 Hz target depend on hardware and network conditions.

## 30-second quick start

After installing the app and granting permissions, pairing needs no account or relay.

1. Move Visor.app to Applications on an Apple silicon Mac. Grant Screen Recording and Accessibility to the host when prompted. Keep the Mac awake.
2. On the same Wi-Fi, open Visor on Android and select the Mac. Approve only the expected device in the Mac prompt. If broadcasts are blocked, choose **连接手机 · 扫码** on Mac and **扫一扫连接** on Android.
3. For Tailscale Direct, connect both devices to the same tailnet and check **Tailscale 直连** before scanning. Broadcasts stay on the LAN. Allow UDP discovery and pairing on 18923 and the displayed stream port.

Use a trusted network. A direct QR identifies an endpoint. The Mac confirms access. Screen access and clipboard sharing can expose private content. Turn off sharing when you do not need it.

## Where it fits

| Project | Primary workflow |
| --- | --- |
| Visor | Android controls a live Mac, with desktop AI input and a phone-side share target |
| [RustDesk](https://github.com/rustdesk/rustdesk) | General remote desktop and self-hosted connectivity |
| [scrcpy](https://github.com/Genymobile/scrcpy) | A computer displays and controls an Android device |
| [LocalSend](https://github.com/localsend/localsend) | Send files to nearby devices over the local network |
| [KDE Connect](https://kdeconnect.kde.org/) | Link phone and desktop for notifications, files and remote input |
| [Ferry](https://cloudwalkerlabs.github.io/ferryapp/) | Desktop KDE Connect client for local file and text clipboard sharing |

## Optional self-hosted 5G relay

From `deploy/`, run `docker compose up -d`. The relay listens on loopback port 8090. The volume stores SQLite, artifacts and a generated admin credential. To override defaults, copy `.env.example` to `.env` before starting. Keep it private.

Expose the service through an HTTPS reverse proxy with WebSocket upgrades and access controls. Registration and release downloads are public routes. In the Mac pairing window open **中继设置**, enter your HTTPS origin and leave the code blank. Scan the new code on Android to receive device-specific access. Clear the URL on both ends for direct mode. Mobile data streaming and cross-network clipboard sync require a reachable relay and pairing.

For OTA, set `VISOR_RELAY_URL` and run `scripts/publish-release.sh` with a consistently signed APK path. Review `dist/releases/` and place its contents in the container's persistent `/data/releases/`. Increase the Android build number for updates. The script does not upload files.

## Architecture and build

```text
Android (Compose) ── Wi-Fi / Tailscale UDP ── Mac daemon (Go) ── Swift capture
         └──────── HTTPS / WSS relay ───────────────┘                │
                    Go + SQLite                Rust console ─────────┘
```

Use Go 1.25.6, Rust stable, Xcode, JDK 21, Android SDK 36 and Gradle 8.14.3. Run from the repository root.

```sh
GOTOOLCHAIN=local go test -race ./...
(cd mac-client && cargo test --locked && cargo check --locked)
scripts/build-mac-app.sh
scripts/build-android.sh
# Alternative with a provisioned SSH host
VISOR_REMOTE_HOST=builder scripts/build-android-remote.sh
```

Set `VISOR_DEFAULT_SERVER_URL` for first launch on Mac or at Android build time. SSH options use `VISOR_SSH_OPTS`. The Mac build writes `dist/Visor.app`. Gradle writes under `android/app/build/outputs/apk/`. For distribution, configure stable signing credentials as described in the [release checklist](RELEASE_CHECKLIST.md). Local or CI test signatures do not imply notarization.

[Apache License 2.0](LICENSE)
