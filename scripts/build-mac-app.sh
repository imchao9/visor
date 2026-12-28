#!/usr/bin/env bash
set -euo pipefail

# Build ultra-lightweight Rust macOS Desktop App (dist/Visor.app) with embedded visor-daemon.
# Fixed CFBundleIdentifier (com.visor.desktop) solves macOS TCC Screen Recording re-prompting.

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
APP_DIR="${ROOT_DIR}/dist/Visor.app"
VERSION_FILE="${ROOT_DIR}/VERSION.json"
BUMP_BUILD=0
for arg in "$@"; do
  case "$arg" in
    --bump) BUMP_BUILD=1 ;;
  esac
done

APP_VERSION="$(awk -F'"' '/^version[[:space:]]*=/{print $2; exit}' "${ROOT_DIR}/mac-client/Cargo.toml")"
if [ -f "$VERSION_FILE" ]; then
  if [ "$BUMP_BUILD" -eq 1 ]; then
    APP_BUILD="$(python3 - "$VERSION_FILE" "$APP_VERSION" <<'PY'
import json, sys
path, ver = sys.argv[1], sys.argv[2]
with open(path, "r", encoding="utf-8") as f:
    data = json.load(f)
mac = data.setdefault("mac", {})
mac["version"] = ver
mac["build"] = int(mac.get("build", 0)) + 1
with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, ensure_ascii=False, indent=2)
    f.write("\n")
print(mac["build"])
PY
)"
  elif [ -n "${VISOR_BUILD_NUMBER:-}" ]; then
    APP_BUILD="${VISOR_BUILD_NUMBER}"
  else
    APP_BUILD="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(int(d.get("mac",{}).get("build",1)))' "$VERSION_FILE")"
  fi
else
  APP_BUILD="${VISOR_BUILD_NUMBER:-5}"
fi
export VISOR_BUILD_NUMBER="${APP_BUILD}"

echo "==> Building Visor macOS Client v${APP_VERSION} (build #${APP_BUILD})"
echo "==> Building Go visor-daemon (arm64)..."
(cd "$ROOT_DIR" && GOTOOLCHAIN=local go build \
  -ldflags "-X github.com/imchao9/visor/daemon/internal/client.BuildVersion=${APP_VERSION} -X github.com/imchao9/visor/daemon/internal/client.BuildNumber=${APP_BUILD}" \
  -o ./bin/visor-daemon ./daemon/cmd/daemon)

echo "==> Building native Swift H.264/HEVC ScreenCaptureKit + VideoToolbox capturer..."
xcrun swiftc -target arm64-apple-macosx14.0 -O -parse-as-library "${ROOT_DIR}/mac-client/capture/visor-capture.swift" "${ROOT_DIR}/mac-client/capture/MacKeyboard.swift" \
  -framework AppKit -framework ApplicationServices -framework CoreGraphics -framework ScreenCaptureKit -framework VideoToolbox -framework CoreMedia -framework CoreVideo -framework Foundation -framework AudioToolbox -framework AVFoundation -framework CoreAudio \
  -o "${ROOT_DIR}/bin/visor-capture"

echo "==> Building Rust macOS client (release, size-optimized)..."
(cd "${ROOT_DIR}/mac-client" && cargo build --release)

echo "==> Packaging ${APP_DIR}..."
if [[ -e "$APP_DIR" ]]; then mv "$APP_DIR" "$HOME/.Trash/Visor-$(date +%s)-$$.app"; fi
mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources"

cp "${ROOT_DIR}/mac-client/target/release/visor-mac" "${APP_DIR}/Contents/MacOS/visor-mac"
cp "${ROOT_DIR}/bin/visor-daemon" "${APP_DIR}/Contents/MacOS/visor-daemon"
cp "${ROOT_DIR}/bin/visor-capture" "${APP_DIR}/Contents/MacOS/visor-capture"
chmod +x "${APP_DIR}/Contents/MacOS/visor-mac" "${APP_DIR}/Contents/MacOS/visor-daemon" "${APP_DIR}/Contents/MacOS/visor-capture"
if [ -f "${ROOT_DIR}/mac-client/assets/AppIcon.icns" ]; then
  cp "${ROOT_DIR}/mac-client/assets/AppIcon.icns" "${APP_DIR}/Contents/Resources/AppIcon.icns"
fi

cat <<EOF > "${APP_DIR}/Contents/Info.plist"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleExecutable</key>
  <string>visor-mac</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>com.visor.desktop</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Visor</string>
  <key>CFBundleDisplayName</key>
  <string>Visor</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${APP_VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${APP_BUILD}</string>
  <key>LSMinimumSystemVersion</key>
  <string>14.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSAppleEventsUsageDescription</key>
  <string>主动甩到手机时读取访达选择或浏览器当前标签页。</string>
  <key>NSScreenCaptureUsageDescription</key>
  <string>灵镜 Visor 需要屏幕录制权限以在远端设备查看并操控你的桌面。</string>
</dict>
</plist>
EOF

# Sign the bundle with a stable Code Signing certificate so macOS TCC tracks
# `identifier "com.visor.desktop" and certificate leaf = H"..."` instead of a
# per-build cdhash, preventing Screen Recording permission loss across rebuilds.
SIGN_IDENTITY="${VISOR_SIGN_IDENTITY:-}"
if [ -z "$SIGN_IDENTITY" ]; then
  if security find-identity -p codesigning 2>/dev/null | grep -q '"Visor Local Dev"'; then
    SIGN_IDENTITY="Visor Local Dev"
  else
    SIGN_IDENTITY="$(security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/Apple Development|Developer ID Application/{print $2; exit}')"
  fi
fi

if [ -n "$SIGN_IDENTITY" ]; then
  echo "==> Signing with certificate: ${SIGN_IDENTITY}"
  codesign --force --sign "$SIGN_IDENTITY" --identifier com.visor.desktop.capture "${APP_DIR}/Contents/MacOS/visor-capture"
  codesign --force --sign "$SIGN_IDENTITY" --identifier com.visor.desktop.daemon "${APP_DIR}/Contents/MacOS/visor-daemon"
  codesign --force --sign "$SIGN_IDENTITY" --identifier com.visor.desktop "$APP_DIR"
else
  echo "==> No code signing certificate found; falling back to ad-hoc signing"
  codesign --force --deep --sign - --identifier com.visor.desktop "$APP_DIR"
fi

echo "==> Done! Bundle sizes:"
ls -lh "${APP_DIR}/Contents/MacOS/"
du -sh "$APP_DIR"
