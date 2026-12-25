#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../android"
exec "${GRADLE_BIN:-gradle}" testDebugUnitTest assembleDebug --no-daemon --console=plain
