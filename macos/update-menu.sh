#!/bin/bash
# Update just the signed menu app. Leave the daemon, config and network alone.
set -euo pipefail
cd "$(dirname "$0")/.."
app="/Applications/Lambda VPN.app"
label=com.jonclegg.lambda-vpn
agent="$HOME/Library/LaunchAgents/$label.plist"
domain="gui/$UID"
if [[ $EUID == 0 || ! -f "$agent" || -L "$app" || ! -w /Applications ||
      $(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist") != "$label" ]]; then
    echo "Run as the logged-in owner of an existing Lambda VPN installation." >&2
    exit 1
fi
if ! launchctl print system/com.jonclegg.lambda-vpn.daemon >/dev/null 2>&1; then
    echo "Run the full installer to update the VPN service before updating the menu." >&2
    exit 1
fi
build=$(mktemp -d)
cleanup() {
    if [[ -d "$build/previous.app" ]]; then
        echo "Previous app retained in $build" >&2
    else
        rm -rf "$build"
    fi
}
trap cleanup EXIT
bash macos/build.sh "$build"
# The original system installer put a root-owned app in Applications.
if [[ ! -w "$app" ]]; then
    sudo chown -R "$UID" "$app"
fi
if launchctl print "$domain/$label" >/dev/null 2>&1; then
    launchctl bootout "$domain/$label"
fi
if pgrep -U "$UID" -fx '/Applications/Lambda VPN[.]app/Contents/MacOS/Lambda VPN' >/dev/null; then
    pkill -U "$UID" -fx '/Applications/Lambda VPN[.]app/Contents/MacOS/Lambda VPN'
fi
if ! mv "$app" "$build/previous.app"; then
    launchctl bootstrap "$domain" "$agent"
    exit 1
fi
if ! mv "$build/Lambda VPN.app" "$app" || ! launchctl bootstrap "$domain" "$agent"; then
    if [[ -d "$app" ]]; then mv "$app" "$build/failed.app"; fi
    mv "$build/previous.app" "$app"
    launchctl bootstrap "$domain" "$agent"
    exit 1
fi
rm -rf "$build/previous.app"
