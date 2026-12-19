<p align="center">
  <img src="docs/icon.png" width="100" height="100" alt="">
</p>

<h1 align="center">Lambda VPN</h1>

<p align="center">Browse from another country using your own AWS account. Pick a location in the Mac menu bar and connect when you need it.</p>

<p align="center">
  <a href="docs/setup.md">Install on a Mac</a> ·
  <a href="docs/tests.md">See test results</a> ·
  <a href="RELEASE.md">Release notes</a>
</p>

## Connect

1. Click the **VPN** shield in the menu bar.
2. Choose a country and turn on the switch.
3. Wait for **Connected** and the country name. Sites you visit through the VPN now see an AWS address in that region.

Turn the switch off to disconnect or change countries. The app remembers your
last choice. If you quit the menu, reopen **Lambda VPN** from Applications.

**The VPN turns off after 15 minutes without traffic.** Background apps can keep
it connected. If you want it off now, use the switch.

## Check the connection

For the nine built-in locations, the menu bar shows **VPN** and the active flag.
Custom regions show a checked shield beside **VPN**.
Click **Check exit** to see which country Cloudflare reports for a fresh HTTPS
request. An unexpected country can indicate a routing problem or a difference
in how a site maps AWS addresses to countries. The check covers that request only.

The tunnel carries TCP and UDP. The `ping` command uses a different protocol
called ICMP, so it times out even when websites and DNS work. To test Google’s
DNS server from Terminal, use `dig @8.8.8.8 example.com +short`.

## Where can I connect?

| Americas | Europe | Asia Pacific |
| --- | --- | --- |
| 🇨🇦 Canada | 🇫🇷 France | 🇦🇺 Australia |
| 🇺🇸 United States | 🇩🇪 Germany | 🇯🇵 Japan |
| | 🇸🇪 Sweden | 🇸🇬 Singapore |
| | 🇬🇧 United Kingdom | |

All nine locations [passed a country check](docs/tests.md). Some sites block
AWS addresses or assign them a different location.

## What does it cost?

**An hour connected to Sweden with 1 GB of outbound traffic costs about 10¢**
at the estimated rates below, before free allowances and small request charges.

| Usage | Estimated cost in Stockholm |
| --- | ---: |
| VPN off | $0 in Lambda compute |
| VPN on | $0.013 per hour |
| Data leaving AWS | $0.09 per GB |

Downloads leave AWS on their way to your Mac. Uploads leave AWS on their way
to the site. Both count. Prices vary by region, and stored error logs can cost
money even when the VPN is off.

## How it works

Suppose you pick Japan. Your Mac starts an AWS Lambda function in Tokyo and opens an
encrypted connection directly to it. The function connects to websites on
your behalf. Switching off ends the session and restores normal routing.

```text
Your Mac  ── encrypted tunnel ──▶  Lambda in Tokyo  ──▶  Website
```

AWS limits each run to 15 minutes. After 13 minutes, the Mac starts a replacement.
Once it connects, new traffic uses it. Existing connections get up to 65 more
seconds on the old one. Your public IP can change, and long downloads or live
connections may need to reconnect.

## What to know before relying on it

- **Traffic coverage.** The VPN carries public IPv4 TCP and UDP traffic. It
  blocks IPv6 on the tunnel. Local routes, other VPNs, some DNS queries and
  apps tied to a specific network interface can bypass it.
- **Connection loss.** If the menu says **Traffic blocked**, switch off to
  restore normal routing. If the background service crashes, macOS can resume
  direct connections. There is no system-wide kill switch.
- **Network requirements.** The Mac and Lambda need a direct UDP path. Networks
  that block it can prevent the VPN from connecting.

For installation, adding regions or changing the idle timer, see the
[setup guide](docs/setup.md). The repository includes [Terraform infrastructure](infra/main.tf)
for deploying one or more locations in your own AWS account.
