# Test results

[Back to Lambda VPN](../README.md) · [Run the checks](setup.md#verify-the-installation)

## Nine locations on home Wi-Fi

On December 19, 2026 (UTC), all nine locations reported the expected country
through Cloudflare. The Sweden check used the installed Mac VPN. The other
eight tests sent requests directly through the encrypted tunnel without
changing the Mac’s routes.

Each time below is one fetch of the HTML at example.com, including DNS and TLS.
It excludes VPN startup, images, JavaScript and browser rendering. These samples
show that the requests worked. They cannot predict which region will be fastest.

| Country | AWS region | First request |
| --- | --- | ---: |
| Australia | ap-southeast-2 | 1.13 s |
| Canada | ca-central-1 | 0.80 s |
| France | eu-west-3 | 0.78 s |
| Germany | eu-central-1 | 0.91 s |
| Japan | ap-northeast-1 | 0.94 s |
| Singapore | ap-southeast-1 | 1.24 s |
| Sweden | eu-north-1 | 1.61 s |
| United Kingdom | eu-west-2 | 0.80 s |
| United States | us-east-1 | 0.47 s |

## Handover and idle shutdown

All eight direct regional tests kept an existing HTTPS connection open when
the new Lambda took over. Each test disconnected after 12 idle seconds.
We shortened both timers for testing. Normal use starts the next Lambda after
13 minutes and disconnects after 15 idle minutes by default.

In a separate Stockholm test, the tunnel connected in 1.61 seconds. All nine
HTTPS requests succeeded. Seven example.com fetches took 0.88–1.01 seconds.
With rotation set to 25 seconds, the replacement was ready 29.2 seconds after
launch. The session ended at 42.6 seconds.

In a second Stockholm run, the replacement was ready at 30.32 seconds. An open
HTTPS connection served another request, and a new connection fetched
example.com in 0.85 seconds. The session ended at 43.72 seconds.

## Mac routing

Two earlier system-wide trials in Sweden also passed. In both, a unique macOS
DNS query went through the tunnel, Cloudflare reported Sweden, and example.com
returned HTTP 200. Those downloads took 1.11 and 7.77 seconds.

Both IPv4 and IPv6 used the new virtual interface. The IPv6-only HTTPS probe
failed as expected. Disconnecting restored Wi-Fi in both tests. After the second
test, the temporary DNS resolver and routes were gone.

**Still untested** are phone hotspots and a connection held through the full
15-minute Lambda limit.

## Menu and exit check on December 19, 2026

On a live Stockholm connection, the menu code showed VPN 🇸🇪 and the HTTPS
check reported Sweden. Both ICMP probes to 8.8.8.8 timed out, while a UDP
DNS query to that same address returned two addresses for example.com.
The HTTPS request to example.com returned HTTP 200 in 0.88 seconds.
Disconnecting restored the original Wi-Fi route.

## Why ping times out

A temporary Stockholm Lambda using the same Arm64 runtime tested both Linux
ICMP echo datagram sockets and raw ICMP sockets. The runtime denied both
socket types before any echo request could leave for 8.8.8.8 or 1.1.1.1.
A TCP connection to 8.8.8.8 on port 53 succeeded. The temporary function was
removed. The VPN does not synthesize replies or route ping outside the tunnel.
