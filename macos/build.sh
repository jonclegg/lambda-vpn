#!/bin/bash
set -euo pipefail
if [[ $# != 1 || -z $1 ]]; then
    echo 'Usage: bash macos/build.sh output-directory' >&2
    exit 1
fi
mkdir -p "$1"
output=$(realpath "$1")
if [[ -e "$output/Lambda VPN.app" || -e "$output/stealthbox-vpn" ]]; then
    echo 'Use a clean output directory. Build products already exist.' >&2
    exit 1
fi
cd "$(dirname "$0")/.."
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
bundle="$temporary/Lambda VPN.app"
mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources" "$temporary/AppIcon.iconset"
plutil -lint macos/*.plist
cp macos/Info.plist "$bundle/Contents/"
swift macos/Icon.swift "$temporary/AppIcon.iconset"
iconutil -c icns "$temporary/AppIcon.iconset" -o "$bundle/Contents/Resources/AppIcon.icns"
swiftc -swift-version 6 -O macos/Menu.swift macos/main.swift -o "$bundle/Contents/MacOS/Lambda VPN"
codesign --force --sign - --identifier com.jonclegg.lambda-vpn "$bundle"
codesign --verify --strict "$bundle"
go build -o "$output/stealthbox-vpn" ./cmd/daemon
mv "$bundle" "$output/"
