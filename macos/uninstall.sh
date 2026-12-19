#!/bin/bash
set -euo pipefail
if [[ $EUID == 0 ]]; then
    echo 'Run as the logged-in user with bash macos/uninstall.sh' >&2
    exit 1
fi
sudo -v
if launchctl print "gui/$UID/com.stealthbox.menu" >/dev/null 2>&1; then
    launchctl bootout "gui/$UID/com.stealthbox.menu"
fi
if launchctl print system/com.stealthbox.vpn >/dev/null 2>&1; then
    sudo launchctl bootout system/com.stealthbox.vpn
fi
rm -f "$HOME/Library/LaunchAgents/com.stealthbox.menu.plist"
sudo rm -f /Library/LaunchDaemons/com.stealthbox.vpn.plist /usr/local/libexec/stealthbox-vpn \
    /usr/local/libexec/stealthbox-menu /etc/stealthbox-vpn.json /var/run/stealthbox-vpn.sock
