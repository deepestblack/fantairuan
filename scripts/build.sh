#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

out_dir="${OUT_DIR:-dist}"
mkdir -p "$out_dir"

GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 \
	go build -buildmode=c-shared -trimpath -buildvcs=false \
	-o "$out_dir/plugin.wasm" .

python3 - "$out_dir/plugin.wasm" "$out_dir/manifest.json" <<'PY'
import hashlib
import json
import pathlib
import sys

wasm_path = pathlib.Path(sys.argv[1])
manifest_out = pathlib.Path(sys.argv[2])
manifest = json.loads(pathlib.Path("manifest.json").read_text(encoding="utf-8"))
data = wasm_path.read_bytes()
for entry in manifest.get("files", []):
    if entry.get("path") == "plugin.wasm":
        entry["sha256"] = hashlib.sha256(data).hexdigest()
        entry["size"] = len(data)
manifest_out.write_text(
    json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
)
PY

version="$(python3 -c 'import json; print(json.load(open("manifest.json", encoding="utf-8"))["version"])')"
(
	cd "$out_dir"
	rm -f "fantairuan-${version}.zip"
	zip -q -X "fantairuan-${version}.zip" manifest.json plugin.wasm
)

echo "构建完成：$out_dir/fantairuan-${version}.zip"
