#!/usr/bin/env bash
# Prepare OTA files locally. Copy to the relay only after reviewing the APK.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${VISOR_RELAY_URL:?Set the public HTTPS origin of the relay}"
python3 - "${1:-dist/Visor-android-arm64.apk}" <<'PY'
import hashlib, json, os, pathlib, shutil, sys, urllib.parse
origin = os.environ['VISOR_RELAY_URL'].rstrip('/')
url = urllib.parse.urlsplit(origin)
if url.scheme != 'https' or not url.hostname or url.username or url.password or url.query or url.fragment:
    raise SystemExit("A public HTTPS relay URL is required")
apk = pathlib.Path(sys.argv[1])
out = pathlib.Path('dist/releases')
out.mkdir(parents=True, exist_ok=True)
version = json.loads(pathlib.Path('VERSION.json').read_text())['android']
name = 'Visor-android-{}.apk'.format(version['build'])
shutil.copyfile(apk, out/name)
meta = dict(version_name=version['version'], version_code=version['build'],
            download_url=origin+'/releases/'+name, size_bytes=apk.stat().st_size,
            sha256=hashlib.sha256(apk.read_bytes()).hexdigest(), notes=os.getenv("VISOR_RELEASE_NOTES", ""))
(out/'android-latest.json').write_text(json.dumps(meta, indent=2)+'\n')
PY
