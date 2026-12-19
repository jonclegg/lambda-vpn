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
"$build/lambda-vpn" -validate "$config"

domain="gui/$UID"
agent="$HOME/Library/LaunchAgents/com.jonclegg.lambda-vpn.plist"
daemon=/Library/LaunchDaemons/com.jonclegg.lambda-vpn.daemon.plist
app="/Applications/Lambda VPN.app"
if [[ -L "$app" || ( -e "$app" && "$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist")" != com.jonclegg.lambda-vpn ) ]]; then
    echo "Refusing to replace or remove an unrelated app at $app" >&2
    exit 1
fi
if [[ -S /var/run/lambda-vpn-routes.sock || -e /var/run/lambda-vpn.pf ]]; then
    echo "Disconnect Lambda VPN before changing the service." >&2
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
for service in com.stealthbox.vpn com.jonclegg.lambda-vpn.daemon; do
    if launchctl print "system/$service" >/dev/null 2>&1; then
        sudo launchctl bootout "system/$service"
    fi
done
if [[ ! -d /usr/local/libexec ]]; then
    sudo install -d -o root -g wheel -m 755 /usr/local/libexec
fi
rm -f "$HOME/Library/LaunchAgents/com.stealthbox.menu.plist"
sudo rm -f /usr/local/libexec/stealthbox-menu
sudo rm -rf "$app"
sudo ditto "$build/Lambda VPN.app" "$app"
sudo chown -R "$UID":admin "$app"
codesign --verify --strict "$app"
sudo install -o root -g wheel -m 755 "$build/lambda-vpn" /usr/local/libexec/
sudo install -o root -g wheel -m 600 "$config" /etc/lambda-vpn.json
sudo install -o root -g wheel -m 644 macos/com.jonclegg.lambda-vpn.daemon.plist "$daemon"
mkdir -p "$HOME/Library/LaunchAgents"
install -m 644 macos/com.jonclegg.lambda-vpn.plist "$agent"
sudo launchctl bootstrap system "$daemon"
python3 -c 'from macos.check import wait_for; wait_for("off", starting=True)'
sudo rm -f /Library/LaunchDaemons/com.stealthbox.vpn.plist /usr/local/libexec/stealthbox-vpn \
    /etc/stealthbox-vpn.json /var/run/stealthbox-vpn.sock
launchctl bootstrap "$domain" "$agent"
