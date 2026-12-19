"""Check physical-interface bypass before, during and after a VPN connection."""
import concurrent.futures
import errno
import os
import socket
import sys
from pathlib import Path

from check import control, interface, wait_for


def probe(device, kind):
    # IP_BOUND_IF from the Darwin SDK's netinet/in.h.
    with socket.socket(socket.AF_INET, kind) as connection:
        connection.setsockopt(socket.IPPROTO_IP, 25, socket.if_nametoindex(device))
        connection.settimeout(3)
        try:
            if kind == socket.SOCK_STREAM:
                connection.connect(("1.1.1.1", 443))
            else:
                connection.connect(("1.1.1.1", 53))
                identifier = os.urandom(2)
                connection.send(identifier + bytes.fromhex("01000001000000000000") +
                                b"\x07example\x03com\x00\x00\x01\x00\x01")
                reply = connection.recv(4096)
                if reply[:2] != identifier or len(reply) < 12 or not reply[2] & 128:
                    raise RuntimeError("Invalid DNS reply")
        except socket.timeout:
            return False
        except OSError as error:
            if error.errno not in (errno.EACCES, errno.EPERM):
                raise
            return False
        return True


def verify(device, reachable):
    with concurrent.futures.ThreadPoolExecutor() as pool:
        results = list(pool.map(lambda kind: probe(device, kind), [socket.SOCK_STREAM, socket.SOCK_DGRAM]))
    if results != [reachable, reachable]:
        raise RuntimeError(f"Unexpected physical access on {device}. TCP and DNS reached {results}")
    print(device, "direct TCP and DNS reachable" if reachable else "direct TCP and DNS blocked")


def main(region):
    status = control("status")
    if os.geteuid() == 0 or status["state"] != "off" or region not in status["regions"]:
        sys.exit("Run as the login user with the VPN off and a configured region.")
    original = interface("1.1.1.1")
    verify(original, True)
    try:
        control("connect", region)
        wait_for("on")
        verify(original, False)
        if control("status")["state"] != "on":
            raise RuntimeError("VPN stopped during the check")
    finally:
        control("disconnect")
        wait_for("off")
        if interface("1.1.1.1") != original or Path("/var/run/lambda-vpn.pf").exists():
            raise RuntimeError("Check the original route and packet filter after disconnect")
        verify(original, True)


if __name__ == "__main__":
    main(*sys.argv[1:])
