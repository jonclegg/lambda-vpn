#!/bin/bash
# Run locally. Killing the VPN service intentionally interrupts internet access.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# != 1 || ! -x /usr/local/libexec/lambda-vpn ]]; then
    echo 'Usage: bash macos/check-crash.sh REGION' >&2
    exit 1
fi
sudo -v
python3 - "$1" <<'PY'
import subprocess
import sys
import time
from macos.check import control, interface, wait_for

region = sys.argv[1]
initial = control("status")
if initial["state"] != "off" or region not in initial["regions"]:
    sys.exit("Start with the VPN off and choose a configured exit.")
original = interface("1.1.1.1")
try:
    control("connect", region)
    wait_for("on")
    device = interface("1.1.1.1")
    if not device.startswith("utun") or device == original:
        raise RuntimeError("The VPN has no route")
    subprocess.run(["sudo", "-n", "launchctl", "kill", "SIGKILL",
                    "system/com.jonclegg.lambda-vpn.daemon"], check=True)
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        if interface("1.1.1.1") != device or interface("2606:4700:4700::1111") != device:
            raise RuntimeError("VPN route lost after crash")
        try:
            if control("status")["state"] == "blocked":
                break
        except (ConnectionError, FileNotFoundError, PermissionError):
            pass
        time.sleep(0.2)
    else:
        raise TimeoutError("waiting for blocked state")
    print("Both routes stayed on the tunnel. Restarted daemon reported blocked.")
finally:
    deadline = time.monotonic() + 45
    while True:
        try:
            control("disconnect")
            break
        except (ConnectionError, FileNotFoundError, PermissionError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(0.25)
    wait_for("off")
    if interface("1.1.1.1") != original:
        raise RuntimeError("Original route not restored")
    print("Disconnected and restored the original route.")
PY
