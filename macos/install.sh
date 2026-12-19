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
bash macos/build.sh "$build"
cp "$config" "$build/config.json"
config="$build/config.json"
"$build/stealthbox-vpn" -validate "$config"

domain="gui/$UID"
agent="$HOME/Library/LaunchAgents/com.jonclegg.lambda-vpn.plist"
daemon=/Library/LaunchDaemons/com.stealthbox.vpn.plist
app="/Applications/Lambda VPN.app"
if [[ -L "$app" || ( -e "$app" && "$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist")" != com.jonclegg.lambda-vpn ) ]]; then
    echo "Refusing to replace or remove an unrelated app at $app" >&2
    exit 1
fi
sudo -v
if launchctl print "gui/$UID/com.jonclegg.lambda-vpn" >/dev/null 2>&1; then
    launchctl bootout "gui/$UID/com.jonclegg.lambda-vpn"
fi
if launchctl print "$domain/com.stealthbox.menu" >/dev/null 2>&1; then
    launchctl bootout "$domain/com.stealthbox.menu"
fi
# Finder can reopen the app independently of its login agent.
if ! /usr/bin/pkill -U "$UID" -fx '/Applications/Lambda VPN[.]app/Contents/MacOS/Lambda VPN'; then
    if /usr/bin/pgrep -U "$UID" -fx '/Applications/Lambda VPN[.]app/Contents/MacOS/Lambda VPN' >/dev/null; then
        echo "Quit Lambda VPN before continuing." >&2
        exit 1
    fi
fi
if launchctl print system/com.stealthbox.vpn >/dev/null 2>&1; then
    sudo launchctl bootout system/com.stealthbox.vpn
fi
if [[ ! -d /usr/local/libexec ]]; then
    sudo install -d -o root -g wheel -m 755 /usr/local/libexec
fi
rm -f "$HOME/Library/LaunchAgents/com.stealthbox.menu.plist"
sudo rm -f /usr/local/libexec/stealthbox-menu
sudo rm -rf "$app"
sudo ditto "$build/Lambda VPN.app" "$app"
sudo chown -R root:wheel "$app"
codesign --verify --strict "$app"
sudo install -o root -g wheel -m 755 "$build/stealthbox-vpn" /usr/local/libexec/
sudo install -o root -g wheel -m 600 "$config" /etc/stealthbox-vpn.json
sudo install -o root -g wheel -m 644 macos/com.stealthbox.vpn.plist "$daemon"
mkdir -p "$HOME/Library/LaunchAgents"
install -m 644 macos/com.jonclegg.lambda-vpn.plist "$agent"
sudo launchctl bootstrap system "$daemon"
launchctl bootstrap "$domain" "$agent"
