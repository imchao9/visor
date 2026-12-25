#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
host="${VISOR_REMOTE_HOST:?Set VISOR_REMOTE_HOST}"
dir="${VISOR_REMOTE_DIR:-builds/visor-$(date +%s)-$$}"
[[ "$dir" =~ ^[a-zA-Z0-9_./-]+$ && "$dir" != *..* && "$host" != -* ]] || exit 2
args=(-o BatchMode=yes -o ConnectTimeout=10)
while IFS= read -r option; do args+=("$option"); done < <(python3 -c 'import os, shlex; print(*shlex.split(os.getenv("VISOR_SSH_OPTS","")), sep="\n")' | sed '/^$/d')
ssh "${args[@]}" "$host" "mkdir -p '$dir/android'"
shell=ssh
for arg in "${args[@]}"; do shell+=" '$arg'"; done
rsync -az -e "$shell" --exclude .gradle --exclude build --exclude local.properties --exclude '*.jks*' --exclude '*.keystore*' --exclude .kotlin --exclude .idea android/ "$host:$dir/android/"
jdk="${VISOR_REMOTE_JAVA_HOME:-}"
[[ "$jdk" =~ ^[a-zA-Z0-9_./-]*$ ]] || exit 2
ssh "${args[@]}" "$host" "bash -s -- '$dir' '$jdk'" <<'REMOTE'
set -eu
cd "$1/android"
if [[ -d "$HOME/Library/Android/sdk" ]]; then export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"; fi
if [[ -n "$2" ]]; then export JAVA_HOME="$2"; elif [[ -x /usr/libexec/java_home ]]; then export JAVA_HOME="$(/usr/libexec/java_home -v 21)"; fi
gradle_bin=$(find "$HOME/.gradle/wrapper/dists" -path '*/gradle-8.14.3/bin/gradle' -type f 2>/dev/null | head -n 1)
"${gradle_bin:-gradle}" testDebugUnitTest assembleDebug --no-daemon --console=plain
REMOTE
mkdir -p dist
scp "${args[@]}" "$host:$dir/android/app/build/outputs/apk/debug/app-debug.apk" "${OUT_APK:-dist/visor-debug.apk}"
