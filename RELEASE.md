# 2026-12-19 · [PR #1](https://github.com/jonclegg/lambda-vpn/pull/1)

Lambda VPN now lives in its own repository. The Mac app starts at login and has
a menu-bar switch and a saved location. Australia, Canada, France, Germany, Japan,
Singapore, the United Kingdom and the United States join Sweden.

Run `python3 locations.py` and reinstall with the generated config to use all
nine deployed exits. The installer replaces the original menu helper. Idle exits
have no scheduled compute. Stockholm costs about $0.013 per connected hour plus
$0.09 per GB out after allowances. Prices vary by region.

# 2026-12-19 · [PR #2](https://github.com/jonclegg/lambda-vpn/pull/2)

The menu opens on mouse-down without animation and stays below the Mac's camera
and menu bar. The locations scroll on shorter displays. Run `bash macos/update-menu.sh`
to update just the app. The first update of a root-owned bundle needs administrator
access. Subsequent updates use the logged-in user's permissions. No AWS cost change.

# 2026-12-19 · [PR #3](https://github.com/jonclegg/lambda-vpn/pull/3)

The README now explains how to connect, what traffic the VPN carries and what
an hour of use costs. Setup instructions and measured results have separate
guides. No installation or AWS changes are required. No additional cost.

# 2026-12-19 · [PR #4](https://github.com/jonclegg/lambda-vpn/pull/4)

The menu bar now keeps VPN beside the active flag. The panel names the connected
country and offers Check exit. Each click makes one HTTPS request to Cloudflare
using the current connection. Standard data rates apply. Run
`bash macos/update-menu.sh` to update the app without restarting the daemon.

# 2026-12-19 · [PR #5](https://github.com/jonclegg/lambda-vpn/pull/5)

Terraform can provision the VPN in a separate AWS account without the original
proxy role. Choose regions and profiles in the [setup guide](docs/setup.md).
Regenerate old configs before installing the new daemon. Existing installations
can stay as they are. No idle compute is scheduled. Active Stockholm sessions
cost about $0.013/hour plus transfer, requests and any log storage.

# 2026-12-19 · [PR #6](https://github.com/jonclegg/lambda-vpn/pull/6)

Added a [Stockholm Cloud Run experiment](docs/tests.md#google-cloud-run-in-stockholm).
The Mac app still uses AWS. No installation or operator action is required.
The temporary trial should cost under $0.01. No Google service remains running.

# 2026-12-19 · [PR #7](https://github.com/jonclegg/lambda-vpn/pull/7)

The Mac menu can switch between AWS and Google Cloud while disconnected.
AWS-only users need no changes. To add Stockholm on Google Cloud, follow the
[Google setup guide](docs/google.md) and reinstall the app and daemon.
Allow about $0.09 per connected hour at example rates plus data transfer.
Cloud Run scales to zero. Secrets and image storage can still incur charges.

# 2026-12-19 · [PR #8](https://github.com/jonclegg/lambda-vpn/pull/8)

The Mac service and DNS registration now use the Lambda VPN name. Disconnect
and run the [full installer](docs/setup.md#existing-installations) once with
the current configuration. It replaces the old service and socket. The menu
keeps your selected location. No cloud deployment or additional cost.

About Lambda VPN now dismisses the menu and brings the About window forward.
If you already installed the renamed service, run `bash macos/update-menu.sh`
for this fix alone.

# 2026-12-19 · [PR #9](https://github.com/jonclegg/lambda-vpn/pull/9)

Google exits support IPv4 ping and all nine countries. The Mac can replace
a stalled AWS tunnel and keep routes blocked after a packet daemon crash.
Disconnect and reinstall the Mac service. Deploy the new Google image and
configure the desired regions using [the setup guide](docs/google.md).
No AWS redeployment is required. Compute rates are unchanged. Replacement
sessions can briefly overlap. The two full checks together should cost
under $0.20 before allowances at the example rates, plus data transfer.

# 2026-12-19 · [PR #10](https://github.com/jonclegg/lambda-vpn/pull/10)

Test latency while disconnected and select the quickest responding location
for your provider. The test does not start an exit. New packet filter rules
block ordinary apps from sending TCP, UDP and ping outside the tunnel,
including to local devices. Privileged IPv4 sockets remain exempt.

Existing users should disconnect and run the full Mac installer once. No
cloud update is needed. For a fresh installation run `python3 setup.py`
and review the proposed deployment. Estimated connected compute in Stockholm
is $0.013 per hour on AWS or $0.091 on Google Cloud, plus data and storage.

# 2026-12-19 · [PR #11](https://github.com/jonclegg/lambda-vpn/pull/11)

Lambda VPN stays connected without traffic on AWS and Google Cloud. Disconnect
and reinstall the Mac service. Existing configs work unchanged. No cloud update
is needed. Connected time keeps accruing at the usual rates while idle.

# 2026-12-19 · [PR #12](https://github.com/jonclegg/lambda-vpn/pull/12)

The README now shows the Mac menu, compares AWS and Google Cloud, summarizes
the direct Wi-Fi tests and explains how to troubleshoot connection problems.
No installation, cloud changes or additional costs.

# 2026-12-19 · [PR #13](https://github.com/jonclegg/lambda-vpn/pull/13)

The README keeps heading dividers clear of the Mac menu screenshot.
No installation, cloud changes or added cost.

# 2026-12-20 · [PR #14](https://github.com/jonclegg/lambda-vpn/pull/14)

The new iOS 17+ app connects iPhone and iPad to existing AWS and Google
Cloud exits. [Build and sign the app](ios/README.md), which includes
the Mac's locations. Provision dedicated VPN-only keys once from the Mac
to the paired device. No file selection or hourly transfer is needed. There is no new service to run. Existing compute and data
rates apply while connected. Local builds and offline tests cost $0.

Returning to Lambda VPN now checks the existing connection without putting
the button back into setup mode. Install the updated app to get this change.
No credential transfer, cloud changes or additional charges are required.

The new iOS screen shows an offline regional map. Tap a nearby marker
or the country name to select a location. The marker turns green when
iOS reports a connection. Reduce Motion disables map transitions. Install
the app update to use this screen. Cloud usage and rates are unchanged.

The iOS Connect button now stays at full contrast during setup. Cancel
remains available until the tunnel connects. Reconnecting to the same
enabled exit reuses its saved settings. Install the update to get the
change. No cloud changes or additional charges are required.

# 2026-12-20 · [PR #15](https://github.com/jonclegg/lambda-vpn/pull/15)

The README shows the iPhone map, explains how to install and provision
the iOS app, and distinguishes Mac firewall protection from iOS behavior.
No app update, cloud changes or added cost.
