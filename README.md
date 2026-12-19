# Lambda VPN

Lambda VPN is a macOS menu-bar app. It sends internet traffic through an on-demand
AWS Lambda in the country you select. The app starts at login with the VPN off.

Click the shield marked **VPN**, select a country, then turn on the switch. The
menu bar shows the country's flag when connected. Turn the switch off before
changing countries. The app remembers your selection. Open Lambda VPN from
Applications to bring back the menu if you quit.

## Locations and live tests

On 2026-12-19 all eight new exits reported the expected country through Cloudflare.
Each passed a tunneled DNS and HTTPS test, kept an existing HTTPS connection open
through an accelerated handover and disconnected after 12 seconds without traffic.
The times below measure fetching the first example.com HTML response including
DNS and TLS, without browser rendering. The new exits were tested directly through
the tunnel. Sweden used the installed daemon with system routing enabled.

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


## How it works

The Swift menu controls a Go launchd daemon over a user-only Unix socket.
The daemon exchanges UDP addresses and short-lived certificates over an IAM-signed
Function URL. The Mac and Lambda authenticate each other with TLS 1.3 over QUIC.
gVisor handles the Mac's IP packets. Each public IPv4 TCP or UDP flow gets a separate
QUIC stream. The exit opens the destination socket. UDP messages keep their boundaries
but use reliable delivery, so loss can delay later messages.

### Routing and limits

While connected, utun takes both halves of the default IPv4 and IPv6 address spaces.
The exit rejects IPv6, private destinations and protocols other than TCP and UDP.
The daemon asks macOS to use 1.1.1.1 through the VPN. Tunnel setup uses the physical
interface for STUN, control DNS and Lambda HTTPS. Local network routes, more specific
routes such as Tailscale, scoped DNS and apps bound to another interface can bypass
these defaults. A daemon crash removes utun. This is not a system-wide kill switch.
Do not rely on it to hide every connection.

If the QUIC session fails,
the daemon keeps utun in place and shows Traffic blocked until you disconnect. After 15 minutes
without forwarded payload the VPN switches off automatically. Background traffic can
keep it on. QUIC keepalives do not reset the timer.

Every 13 minutes a second invocation starts. Once it connects, new flows use it.
Existing flows get 65 seconds on the previous exit before it closes. Longer downloads
and WebSockets may need to reconnect. The public IP can change.

### Setup

Use Apple Silicon macOS, Xcode command line tools, Go 1.27.5, Python 3 and Homebrew
AWS CLI v2 at /opt/homebrew/bin/aws. The daemon runs the CLI as the configured user
to load the jclegg profile at each connection and handover. No keys are saved in the
VPN config. The profile needs lambda:InvokeFunctionUrl and lambda:InvokeFunction.
Deployment reuses the existing stealthbox-tunnel-exit execution role and creates a
separate stealthbox-mac-vpn function with IAM authentication in each chosen region.

From the repository root, test without installing or changing routes with
`bash deploy.sh test`. It creates and deletes a temporary exit. For a lasting install,
run once per region with a new function name available in that region.

    export AWS_REGION=eu-north-1
    url=$(bash deploy.sh deploy)
    config="$HOME/Library/Application Support/Lambda VPN/config.json"
    mkdir -p "$(dirname "$config")"
    python3 configure.py eu-north-1 Sweden "$url" > "$config"
    bash macos/install.sh "$config"
    python3 macos/check.py eu-north-1 SE

To install with all nine existing exits, read their IAM-protected URLs and validate
their streaming settings. This replaces the local list, preserving IdleMinutes.

    python3 locations.py
    bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"

The app is locally signed and installed in Applications. The launchd daemon, socket,
IAM role and deployed function names retain the original Stealthbox identifiers
to use the existing infrastructure. The Dell proxy runs independently.

For more countries repeat deployment with a different AWS_REGION. Pass additional
region, country and URL triples to configure.py. Set IdleMinutes in the generated
file to 1–1440. Rerun the installer to replace the config. The installer starts
the daemon and menu with the VPN off. Remove both with `bash macos/uninstall.sh`.
To remove an exit use `aws --profile jclegg --region eu-north-1 lambda delete-function
--function-name stealthbox-mac-vpn` for that region. Check its CloudWatch log group
for retained errors. There is no schedule, provisioned concurrency or idle compute.

### Mac measurements on home Wi-Fi (2026-12-19 UTC)

A temporary Stockholm exit connected in 1.61 s. Nine of nine HTTPS requests
succeeded using tunneled DNS, including a new connection after an accelerated
handover. Seven example.com HTML downloads took 0.88–1.01 s each including DNS
and TLS. These are HTTP timings without browser rendering. The second invocation
was ready 29.2 s from launch with rotation set to 25 s. The test ended at 42.6 s
after 12 s idle. The test called the tunnel directly without changing Mac routes.

At 256 MB Arm the Stockholm estimate is $0.012 per active hour or about $0.013
including overlap, plus requests and about $0.09 per GB out after allowances.
Both uploads and downloads send data out of AWS. No invocation runs while off
after shutdown. Stored error logs can incur storage charges. Rates are estimates,
not billing measurements. Transfer rates vary by region. The phone hotspot and full 15-minute boundary remain untested.

A second test confirmed Sweden through Cloudflare. An existing HTTPS connection
served another request after the new exit took over at 30.32 s. A new example.com
connection also succeeded in 0.85 s. The test switched off at 43.72 s.

### Installed Mac tests on home Wi-Fi

Both system-wide trials passed after adding interface-scoped routes to keep
the Lambda connection on Wi-Fi. In each trial a unique native DNS query entered
the tunnel, Cloudflare reported Sweden, and example.com returned HTTP 200.
The HTML downloads took 1.11 s and 7.77 s. Two samples cannot establish typical
performance. Both address families routed to the new utun. The IPv6-only HTTPS
probe failed as intended because this exit supports IPv4 only.

The system check takes a region and two-letter country code. It switches on
the VPN briefly and disconnects in a finally block. Both runs restored Wi-Fi.
After the second disconnect the temporary resolver and split routes were gone.
If the daemon is killed abruptly, scoped physical routes can remain until the
network resets. Normal disconnect removes only the routes this session added.

## Updating just the menu

Run `bash macos/update-menu.sh` from this checkout. This restarts the login app
and leaves the VPN daemon and routes alone. The original installer created a
root-owned app, so its first menu update needs administrator access. The new
bundle belongs to the logged-in user. Future menu updates can run without sudo
if that account can write to Applications.

To check placement and time twenty opens on a Mac with the nine-location daemon
running, use the following commands. The test reads status without connecting.

    swiftc -O -swift-version 6 -parse-as-library macos/Menu.swift macos/MenuTests.swift -o /tmp/lambda-menu-tests
    /tmp/lambda-menu-tests
