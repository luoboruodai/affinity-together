#!/bin/bash
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
app="${1:?Provide the built Affinity Together.app}"
dest="${2:?Provide the output directory}"
plist="$app/Contents/Info.plist"
version=$(/usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' "$plist")
test "$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$plist")" = studio.together.affinity-companion
test "$(/usr/libexec/PlistBuddy -c 'Print TogetherWaitProfile' "$plist")" = entry
test -x "$app/Contents/Helpers/node"
codesign --verify --strict --deep "$app"
mkdir -p "$dest"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/root" "$stage/components"
ditto --noextattr --norsrc "$app" "$stage/root/Affinity Together.app"
pkgbuild --analyze --root "$stage/root" "$stage/bundles.plist"
# The public 0.1.0 replaces a higher-numbered preview with the same bundle ID.
plutil -replace 0.BundleIsVersionChecked -bool false "$stage/bundles.plist"
plutil -replace 0.BundleIsRelocatable -bool false "$stage/bundles.plist"
plutil -replace 0.BundleOverwriteAction -string upgrade "$stage/bundles.plist"
pkgbuild --root "$stage/root" --component-plist "$stage/bundles.plist" --install-location /Applications \
  --identifier studio.together.affinity-companion.pkg --version "$version" "$stage/components/app.pkg"
cat > "$stage/distribution.xml" <<XML
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
  <title>Affinity Together $version</title>
  <domains enable_anywhere="false" enable_currentUserHome="true" enable_localSystem="false"/>
  <options customize="never" require-scripts="false" hostArchitectures="arm64"/>
  <allowed-os-versions><os-version min="14.0"/></allowed-os-versions>
  <choices-outline><line choice="app"/></choices-outline>
  <choice id="app" visible="false"><pkg-ref id="studio.together.affinity-companion.pkg"/></choice>
  <pkg-ref id="studio.together.affinity-companion.pkg" version="$version" auth="none">app.pkg</pkg-ref>
</installer-gui-script>
XML
productbuild --distribution "$stage/distribution.xml" --package-path "$stage/components" "$stage/release.pkg"
pkgutil --expand-full "$stage/release.pkg" "$stage/verify"
checked="$stage/verify/app.pkg/Payload/Affinity Together.app"
codesign --verify --deep --strict "$checked"
cmp "$checked/Contents/MacOS/Together" "$app/Contents/MacOS/Together"
cmp "$checked/Contents/Helpers/node" "$app/Contents/Helpers/node"
mv "$stage/release.pkg" "$dest/Affinity-Together-macOS-arm64.pkg"
