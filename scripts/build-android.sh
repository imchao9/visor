#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../android"
"${GRADLE_BIN:-gradle}" testDebugUnitTest --no-daemon --stacktrace --console=plain
exec "${GRADLE_BIN:-gradle}" assembleDebug --no-daemon --stacktrace --console=plain
