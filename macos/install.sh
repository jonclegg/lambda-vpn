#!/bin/bash
set -euo pipefail
if [[ $EUID == 0 || $# != 1 || ! -f $1 ]]; then
    echo 'Run as the logged-in user with bash macos/install.sh /absolute/path/to/config.json' >&2
    exit 1
fi
config=$(realpath "$1")
cd "$(dirname "$0")/.."
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
go build -o "$build/stealthbox-vpn" ./cmd/daemon
cp "$config" "$build/config.json"
config="$build/config.json"
"$build/stealthbox-vpn" -validate "$config"
swiftc -swift-version 6 -O macos/Menu.swift -o "$build/stealthbox-menu"
plutil -lint macos/*.plist

domain="gui/$UID"
agent="$HOME/Library/LaunchAgents/com.stealthbox.menu.plist"
daemon=/Library/LaunchDaemons/com.stealthbox.vpn.plist
sudo -v
if launchctl print "$domain/com.stealthbox.menu" >/dev/null 2>&1; then
    launchctl bootout "$domain/com.stealthbox.menu"
fi
if launchctl print system/com.stealthbox.vpn >/dev/null 2>&1; then
    sudo launchctl bootout system/com.stealthbox.vpn
fi
if [[ ! -d /usr/local/libexec ]]; then
    sudo install -d -o root -g wheel -m 755 /usr/local/libexec
fi
sudo install -o root -g wheel -m 755 "$build"/stealthbox-* /usr/local/libexec/
sudo install -o root -g wheel -m 600 "$config" /etc/stealthbox-vpn.json
sudo install -o root -g wheel -m 644 macos/com.stealthbox.vpn.plist "$daemon"
mkdir -p "$HOME/Library/LaunchAgents"
install -m 644 macos/com.stealthbox.menu.plist "$agent"
sudo launchctl bootstrap system "$daemon"
launchctl bootstrap "$domain" "$agent"
