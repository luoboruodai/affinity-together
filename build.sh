#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
output="${TOGETHER_BUILD_DIR:-build}"
profile="${TOGETHER_WAIT_PROFILE:-entry}"
bundle="$output/Affinity Together.app"
flags=()
if [ "$profile" = full ]; then
  bundle="$output/Affinity Together Full.app"
elif [ "$profile" != entry ]; then
  echo "Unknown wait profile" >&2
  exit 2
fi
if [ "${TOGETHER_TUNING:-0}" = 1 ]; then
  bundle="$output/Affinity Together Dev.app"
  flags+=(-DTOGETHER_TUNING)
fi
macos="$bundle/Contents/MacOS"
resources="$bundle/Contents/Resources"
mkdir -p "$macos" "$resources" "$bundle/Contents/Helpers"
swiftc -file-prefix-map "$PWD=." -debug-prefix-map "$PWD=." ${flags[@]+"${flags[@]}"} -O -swift-version 5 -target "$(uname -m)-apple-macos14.0" native/*.swift -o "$macos/Together.new"
mv -f "$macos/Together.new" "$macos/Together"
cp native/Info.plist "$bundle/Contents/Info.plist"
plutil -insert TogetherWaitProfile -string "$profile" "$bundle/Contents/Info.plist"
if [ "$profile" = full ]; then
  plutil -replace CFBundleIdentifier -string studio.together.affinity-companion.full "$bundle/Contents/Info.plist"
fi
if [ "${TOGETHER_TUNING:-0}" = 1 ]; then
  plutil -replace CFBundleIdentifier -string studio.together.affinity-companion.dev "$bundle/Contents/Info.plist"
  plutil -replace CFBundleDisplayName -string 'Affinity Together Dev' "$bundle/Contents/Info.plist"
fi
mkdir -p "$resources/core" "$resources/host"
cp package.json "$resources/package.json"
cp "examples/会合.svg" "$resources/会合.svg"
mkdir -p "$resources/budoux"
cp native/budoux/{zh-hans.json,zh-hant.json,LICENSE,NOTICE} "$resources/budoux/"
cp core/*.mjs "$resources/core/"
cp core/*.json "$resources/core/"
cp native/uispace-LICENSE.txt "$resources/uispace-LICENSE.txt"
if [ -d native/kubai-icons ]; then cp -R native/kubai-icons "$resources/kubai-icons"; fi
if [ -f native/AppIcon.icns ]; then
  cp native/AppIcon.icns "$resources/AppIcon.icns"
  plutil -replace CFBundleIconFile -string AppIcon "$bundle/Contents/Info.plist"
fi
cp -R host/. "$resources/host/"
if [ -n "${TOGETHER_NODE_DIST:-}" ]; then
  test -x "$TOGETHER_NODE_DIST/bin/node"
  cp "$TOGETHER_NODE_DIST/bin/node" "$bundle/Contents/Helpers/node.new"
  mv -f "$bundle/Contents/Helpers/node.new" "$bundle/Contents/Helpers/node"
  cp "$TOGETHER_NODE_DIST/LICENSE" "$resources/Node-LICENSE.txt"
fi
codesign --force --sign - "$bundle"
codesign --verify --deep --strict "$bundle"
echo "$bundle"
