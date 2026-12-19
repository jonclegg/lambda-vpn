"""Exercise an installed VPN and always request disconnection on exit."""
import json
import socket
import subprocess
import sys
import time


def control(action, region=""):
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as connection:
        connection.settimeout(5)
        connection.connect("/var/run/lambda-vpn.sock")
        connection.sendall(json.dumps({"action": action, "region": region}).encode() + b"\n")
        return json.loads(connection.makefile().readline())


def wait_for(state, *, starting=False):
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        try:
            result = control("status")
        except (FileNotFoundError, ConnectionRefusedError, PermissionError):
            if not starting:
                raise
            time.sleep(0.25)
            continue
        if result["state"] == state:
            return
        if result["state"] in ("blocked", "error"):
            raise RuntimeError(result["message"])
        time.sleep(0.25)
    raise TimeoutError(state)


def interface(address):
    family = "-inet6" if ":" in address else "-inet"
    route = subprocess.check_output(["/sbin/route", "-n", "get", family, address], text=True)
    return next(line.split()[-1] for line in route.splitlines() if "interface:" in line)


def main(region, country):
    status = control("status")
    if status["state"] != "off" or region not in status["regions"]:
        sys.exit("Start with the VPN off and choose a configured region.")
    original = interface("1.1.1.1")
    try:
        control("connect", region)
        wait_for("on")
        device = interface("1.1.1.1")
        if not device.startswith("utun") or device == original or interface("2606:4700:4700::1111") != device:
            raise RuntimeError("Both address families must use the new utun.")
        curl = ["/usr/bin/curl", "-q", "--noproxy", "*", "-fsS", "--max-time", "10"]
        trace = subprocess.check_output(curl + ["https://www.cloudflare.com/cdn-cgi/trace"], text=True)
        if "loc=" + country not in trace.splitlines():
            raise RuntimeError("Unexpected exit country")
        print("Exit country", country)
        if status.get("providers", {}).get(region) == "Google Cloud":
            subprocess.run(["/sbin/ping", "-n", "-c", "3", "-t", "8", "8.8.8.8"], check=True, timeout=12)
        subprocess.run(curl + ["-o", "/dev/null", "-w", "Example.com %{http_code} %{time_total}s\\n",
                               "https://example.com/"], check=True)
        result = subprocess.run(curl + ["-6", "-o", "/dev/null", "https://[2606:4700:4700::1111]/"])
        if result.returncode not in (7, 28):
            raise RuntimeError("IPv6 blocking could not be confirmed")
    finally:
        control("disconnect")
        wait_for("off")
        if interface("1.1.1.1") != original:
            raise RuntimeError("Original route was not restored")
        print("VPN off, original IPv4 route restored")


if __name__ == "__main__":
    main(*sys.argv[1:])
