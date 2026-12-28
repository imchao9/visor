#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
temp=$(mktemp -d "${TMPDIR:-/tmp}/visor-media.XXXXXXXX")
trap 'mkdir -p "$HOME/.Trash"; mv "$temp" "$HOME/.Trash/"' EXIT
xcrun swiftc -parse-as-library -D MEDIA_TESTS mac-client/capture/visor-capture.swift mac-client/capture/MacKeyboard.swift mac-client/capture/MediaTests.swift -o "$temp/MediaTests"
"$temp/MediaTests"
