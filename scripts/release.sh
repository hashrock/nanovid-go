#!/bin/sh
#
# 配る .app と dmg を作る：Developer ID で署名し、Apple に公証してもらう。
#
#   scripts/release.sh                 公証まで
#   scripts/release.sh --skip-notarize 署名だけ
#
# 署名の証明書は NANOVID_SIGN_IDENTITY（無ければキーチェーンの最初の Developer ID Application）。
# 公証の資格情報は Swift 版と同じ `nanovid` のプロファイル（一度だけ
# `xcrun notarytool store-credentials nanovid` で入れる）。
#
# mygo.json に macos.notarize を置くと、署名しないふだんのビルドが止まるので、
# ここで足してビルドし、終わったら戻す。
set -e
cd "$(dirname "$0")/.."

IDENTITY="${NANOVID_SIGN_IDENTITY:-$(security find-identity -v -p codesigning | sed -n 's/.*"\(Developer ID Application: [^"]*\)".*/\1/p' | head -1)}"
if [ -z "$IDENTITY" ]; then
    echo "Developer ID Application の証明書が見つかりません" >&2
    exit 1
fi

if [ "$1" = "--skip-notarize" ]; then
    exec go tool mygo build -sign "$IDENTITY" -skip-notarize
fi

cp mygo.json mygo.json.orig
trap 'mv mygo.json.orig mygo.json' EXIT
python3 - <<'PY'
import json
p = json.load(open("mygo.json"))
p.setdefault("macos", {})["notarize"] = {"keychainProfile": "nanovid"}
json.dump(p, open("mygo.json", "w"), ensure_ascii=False, indent=2)
PY
go tool mygo build -sign "$IDENTITY"
spctl -a -t exec "dist/darwin-arm64/Nanovid Go.app" && echo "Gatekeeper: 通る（公証済み）"
