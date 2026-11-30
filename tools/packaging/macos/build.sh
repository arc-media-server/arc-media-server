#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../.."
root="$(pwd)"
scratch="$(mktemp -d)"
mount_point="$scratch/mounted"
mounted=false
cleanup() {
    if "$mounted"; then
        hdiutil detach "$mount_point" || return
    fi
    rm -rf "$scratch"
}
trap cleanup EXIT

stage="$scratch/stage"
app="$stage/Arc Media Server.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$root/bin" "$mount_point"
revision="$(git rev-parse HEAD)"
version="${ARC_VERSION:-0.1.0-dev}"
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-X main.revision=$revision -X main.version=$version" \
        -o "$scratch/ams-$arch" ./cmd/ams
done
lipo -create "$scratch/ams-amd64" "$scratch/ams-arm64" -output "$app/Contents/MacOS/ams"
lipo "$app/Contents/MacOS/ams" -verify_arch x86_64 arm64
clang -arch x86_64 -arch arm64 -mmacosx-version-min=12.0 -fobjc-arc -framework AppKit \
    tools/packaging/macos/launch.m -o "$app/Contents/MacOS/launch"
lipo "$app/Contents/MacOS/launch" -verify_arch x86_64 arm64
iconset="$scratch/Arc.iconset"
mkdir "$iconset"
for size in 16 32 128 256 512; do
    sips -z "$size" "$size" web/public/icon-512.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
    sips -z "$((2 * size))" "$((2 * size))" web/public/icon-512.png \
        --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$app/Contents/Resources/Arc.icns"
cp tools/packaging/macos/ArcMenu.png "$app/Contents/Resources/"
cp tools/packaging/macos/Info.plist "$app/Contents/"
plutil -replace CFBundleShortVersionString -string "${version%-dev}" "$app/Contents/Info.plist"
cp LICENSE "$app/Contents/Resources/"
plutil -lint "$app/Contents/Info.plist"
# Ad hoc signatures keep the universal binary runnable locally. Public distribution needs
# Developer ID signing and notarisation with Apple credentials.
codesign --sign - --force "$app/Contents/MacOS/ams"
codesign --sign - --force "$app"
codesign --verify --deep --strict "$app"

ln -s /Applications "$stage/Applications"
image="$root/bin/arc-media-server-macos-universal.dmg"
# Leave room for filesystem metadata and the staged copy of the universal executable.
payload_kib="$(du -sk "$stage" | cut -f 1)"
image_size="$((payload_kib + 64 * 1024))k"
hdiutil create -ov -size "$image_size" -fs HFS+ -volname 'Arc Media Server' \
    -srcfolder "$stage" -format UDZO "$image"
hdiutil attach -readonly -nobrowse -mountpoint "$mount_point" "$image"
mounted=true
installed="$scratch/Arc Media Server.app"
ditto "$mount_point/Arc Media Server.app" "$installed"
hdiutil detach "$mount_point"
mounted=false
codesign --verify --deep --strict "$installed"
node tools/packaging/smoke.mjs "$installed/Contents/MacOS/ams"
