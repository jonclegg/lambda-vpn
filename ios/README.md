# Lambda VPN for iPhone and iPad

Requires iOS 17 or later. Build on an Apple Silicon Mac with Xcode, XcodeGen
and the Go version in [go.mod](../go.mod). First configure your exits with
[Mac setup](../docs/setup.md). Each build embeds the configured countries,
regions, providers and service URLs. Rebuild after changing locations.
Run from the repository root.

```sh
cd ios
xcodegen
xcodebuild -scheme LambdaVPN -destination 'generic/platform=iOS' -allowProvisioningUpdates build
```

The generated project uses the maintainer's team. For your own account,
change DEVELOPMENT_TEAM and the com.jonclegg.LambdaVPN prefix in project.yml
and VPN.entitlements before generation. Both targets need Network Extensions
(packet tunnel) and the same Keychain access group. Use a physical device
for connections. Simulator supports profile tests only.

The app opens with the locations already listed. [Send access](export.md)
from the Mac to the paired device, then choose a provider and country. Tap Connect and approve the system VPN configuration. Check the
public IP and DNS on the device before relying on the tunnel. Disconnect
before changing locations or refreshing access. The app remembers the
location and keeps credentials in the device Keychain.

The extension requests both default routes, uses 1.1.1.1 for DNS and
forwards IPv4 through the existing Go stack. The exits do not provide IPv6.
There is no kill switch. On connection failure the VPN can stop
and normal network routing resumes. The same [cloud rates](../README.md)
apply as on Mac, including idle time while connected.

## Verification

Run `python3 -m unittest ios.test_export` and `go test ./...` from the root.
From this directory run `xcodebuild -scheme LambdaVPN -destination 'platform=iOS Simulator,name=iPhone 17' test`.
For device testing, compare public IP before, during and after each provider,
check DNS and IPv6 routing, switch between Wi-Fi and cellular and verify
disconnect and reconnection. Live connections use billable cloud resources.

## Check VPN status

Returning to the app reads the current iOS VPN connection. The app reloads
VPN preferences when the configuration changes. On Face ID devices, look
at the top of Control Center for additional indicators. See
[Apple's iPhone status icon guide](https://support.apple.com/guide/iphone/learn-the-meaning-of-iphone-status-icons-iphef7bb57dc/ios).

For a device regression check, return from another app repeatedly while
connected. Disconnect should stay available without a Preparing message.
Then disconnect in system settings and return. The app should show Connect.

## Regional map

Tap a nearby marker or the country name to change locations while disconnected.
The map shows representative cloud region centers. It does not use device
location or contact a mapping service. Custom regions without a known center
show the region identifier and remain selectable in the list.

The bundled coastline coordinates come from the public domain
[Natural Earth 1:110m land dataset](https://www.naturalearthdata.com/downloads/110m-physical-vectors/110m-land/).
