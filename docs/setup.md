# Set up Lambda VPN

[Back to Lambda VPN](../README.md) · [Test results](tests.md)

If Lambda VPN is already in Applications, open it and use the shield in the
menu bar. To update the interface alone, skip to [Update the menu](#update-the-menu).

## Requirements

Run the commands below from the repository root as the logged-in Mac user.

- Apple Silicon Mac with Xcode command line tools, Go 1.27.5 and Python 3.
- AWS CLI v2 at `/opt/homebrew/bin/aws` with the `jclegg` profile. The daemon
  loads credentials as the logged-in user when connecting and at each handover.
  The VPN config stores function URLs and preferences, never AWS keys.
- Permission to read function URLs and invoke the exits. Invocation requires
  `lambda:InvokeFunctionUrl` and `lambda:InvokeFunction`.
- Administrator access for the initial installation. The installer puts the
  locally signed app in Applications, starts it at login, and installs a root
  background service using launchd.

The account profile, function names and role are specific to this installation.
The Mac service and AWS resources retain their original Stealthbox names.
The Dell proxy is separate.

## Install with the nine existing exits

Use this path when the functions in [locations.py](../locations.py) already
exist. The script reads their URLs, checks authentication and streaming, then
replaces the local country list while preserving the idle timer.

```bash
python3 locations.py &&
  bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

Installation starts the VPN in the off state. The installer copies the settings
to `/etc/stealthbox-vpn.json`. To change the idle timer, edit `IdleMinutes` in
the user config above, then rerun the installer. Valid values are 1–1440 minutes.

## Deploy a new exit

Skip this section for regions already deployed. [deploy.sh](../deploy.sh) creates
a function called `stealthbox-mac-vpn` in a region. It cannot update one that
already exists. Deployment requires the existing `stealthbox-tunnel-exit` role
and permissions to pass that role and manage Lambda functions, concurrency and URLs.

To test a network before installing, run the following command. It creates a
temporary Stockholm exit, exercises the tunnel and removes the test function.
It incurs AWS charges and leaves the Mac’s routes alone. Cleanup also needs
`logs:DescribeLogGroups` and `logs:DeleteLogGroup`. Without those permissions,
the test can pass and still leave a log group behind.

```bash
AWS_REGION=eu-north-1 bash deploy.sh test
```

For a new installation in a region without an exit, this example creates one
in Sweden and writes a separate single-country config. Installing it replaces
the daemon’s active country list.

```bash
config="$HOME/Library/Application Support/Lambda VPN/sweden.json"
mkdir -p "$(dirname "$config")" &&
  url=$(AWS_REGION=eu-north-1 bash deploy.sh deploy) &&
  python3 configure.py eu-north-1 Sweden "$url" > "$config" &&
  bash macos/install.sh "$config"
```

For a custom list, pass one group of three arguments to [configure.py](../configure.py)
for each country you want to keep. Each group contains the region, country name
and function URL. Quote country names with spaces. The script defaults to 15 idle minutes.

## Verify the installation

Start with the VPN off. This check briefly changes system routing, verifies Sweden
and an HTTPS request, checks that IPv6 is blocked, then disconnects and checks
the original IPv4 route. The IPv6 probe is expected to fail. For another exit,
use its [AWS region](tests.md) and two-letter country code.

```bash
python3 macos/check.py eu-north-1 SE
```

## Update the menu

```bash
bash macos/update-menu.sh
```

This restarts only the menu app. The original installer created a root-owned
bundle, so the first update can require administrator access. Later menu updates
need no sudo if the logged-in owner can write to Applications.

To check menu placement and time 20 opens with the nine-location daemon running,
run the following local test. It reads status without connecting.

```bash
build=$(mktemp -d)
swiftc -O -swift-version 6 -parse-as-library macos/Menu.swift macos/MenuTests.swift -o "$build/menu-tests" &&
  "$build/menu-tests"
```

## Remove the app or an exit

Disconnect first. Run `bash macos/uninstall.sh` to remove the app, login agent,
daemon and installed settings. Your user config and AWS functions remain.

To retire a region, remove it from the active config and reinstall before deleting
the function. This example deletes the Stockholm exit. Check its CloudWatch log
group separately for retained errors.

```bash
aws --profile jclegg --region eu-north-1 lambda delete-function --function-name stealthbox-mac-vpn
```

## Technical details

The Swift menu talks to the Go service over a user-only Unix socket. The Mac
and Lambda discover their public UDP addresses with STUN and exchange addresses
and short-lived certificates over an IAM-signed streaming Function URL. They
authenticate each other with TLS 1.3 over QUIC.

The service routes IPv4 and IPv6 into a virtual interface called utun. gVisor
turns packets into flows. Each supported flow gets a QUIC stream, and Lambda
opens the destination socket. UDP messages use reliable delivery, so packet
loss can delay later messages.

The service asks macOS to send DNS requests through the tunnel to 1.1.1.1.
Setup DNS, STUN and the Lambda HTTPS connection use the physical interface.
Normal disconnect removes the temporary resolver and session routes. An abrupt
service exit can leave interface-specific routes until the network resets.
See [traffic limits](../README.md#what-to-know-before-relying-on-it).
