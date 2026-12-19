<p align="center">
  <img src="docs/icon.png" width="100" height="100" alt="">
</p>

<h1 align="center">Lambda VPN</h1>

<p align="center">Browse from another country using your own AWS or Google Cloud account. Pick a location in the Mac menu bar and connect when you need it.</p>

<p align="center">
  <a href="docs/setup.md">Set up AWS</a> ·
  <a href="docs/google.md">Set up Google Cloud</a> ·
  <a href="docs/tests.md">See test results</a> ·
  <a href="RELEASE.md">Release notes</a>
</p>

## First install

With the [prerequisites](docs/setup.md#one-command-first-install) installed and
your cloud account signed in, run `python3 setup.py` from this repository.
Choose AWS, Google Cloud or both, then review the countries and estimated
costs before deploying. For an existing installation, [update the Mac app
and service](docs/setup.md#existing-installations) without redeploying exits.

## Connect

1. Click the **VPN** shield in the menu bar.
2. If you set up both providers, choose **AWS** or **Google Cloud**.
3. Choose a country and turn on the switch.
4. Wait for **Connected** and the country name. Sites see the exit’s public IP address.

While disconnected, choose **Test latency** to compare locations for the
selected provider. **Use fastest** selects the lowest time. Check the country
before switching on. The test times DNS and a TCP connection to the service
address. It sends no VPN request and measures neither download speed nor the
full trip through the exit.

Turn the switch off to disconnect or change providers or countries. The app remembers your
last choice. If you quit the menu, reopen **Lambda VPN** from Applications.

**The VPN turns off after 15 minutes without traffic.** Background apps can keep
it connected. If you want it off now, use the switch.

## Check the connection

For recognized locations, the menu bar shows **VPN** and the active flag.
Custom regions show a checked shield beside **VPN**.
Click **Check exit** to see which country Cloudflare reports for a fresh HTTPS
request. An unexpected country can indicate a routing problem or a difference
in how a site maps cloud addresses to countries. The check covers that request only.

Both providers carry TCP and UDP. Google Cloud also forwards IPv4 `ping`
through the exit. The Mac answers only after the exit receives a matching
echo reply. AWS Lambda denies ICMP sockets. To test Google’s
DNS server from Terminal, use `dig @8.8.8.8 example.com +short`.

## Where can I connect?

| Americas | Europe | Asia Pacific |
| --- | --- | --- |
| 🇨🇦 Canada | 🇫🇷 France | 🇦🇺 Australia |
| 🇺🇸 United States | 🇩🇪 Germany | 🇯🇵 Japan |
| | 🇸🇪 Sweden | 🇸🇬 Singapore |
| | 🇬🇧 United Kingdom | |

All nine countries [passed HTTPS and country checks](docs/tests.md) on both
providers. Ping also worked in all nine Google Cloud locations. The menu lists only the locations you
configure for each provider. Some sites block cloud addresses or assign them
a different location.

In [full-length Stockholm tests](docs/tests.md#full-length-handover-in-stockholm),
an open HTTPS connection survived each handover. Fresh requests worked past
15 minutes on AWS and 60 minutes on Google Cloud. Long downloads can still
break when the previous exit closes.

## What does it cost?

**On AWS, an hour connected to Sweden with 1 GB of outbound traffic costs about 10¢**
at the estimated rates below, before free allowances and small request charges.

| Usage | Estimated cost in Stockholm |
| --- | ---: |
| VPN off | $0 in Lambda compute |
| VPN on | $0.013 per hour |
| Data leaving AWS | $0.09 per GB |

Downloads leave AWS on their way to your Mac. Uploads leave AWS on their way
to the site. Both count. Prices vary by region, and stored error logs can cost
money even when the VPN is off.

On Google Cloud, an open tunnel keeps Cloud Run active. Budget about 9¢ per
hour at the [example rates](https://cloud.google.com/run/pricing), plus data.
The service scales to zero when disconnected. Stored images and secrets can
still cost money. See [Google setup and costs](docs/google.md).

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

Google Cloud uses an encrypted WebSocket over HTTPS to reach Cloud Run.
The Mac starts a replacement session after 55 minutes. Existing connections
get the same 65 seconds to finish. Neither provider moves an open connection
to a new exit.

## What to know before relying on it

- **Traffic coverage.** The VPN carries public IPv4 TCP and UDP traffic. It
  blocks IPv6 on the tunnel. While connected, macOS packet filter rules block
  direct TCP and UDP from ordinary apps, including DNS sent over Wi-Fi,
  local network connections and traffic bound to other VPNs. Disconnect to
  reach local devices.
- **Exceptions.** Loopback and privileged IPv4 sockets remain available.
  The service needs these sockets for setup DNS, exit connections and
  renewal. Existing firewall states, custom rules and protocols other than
  TCP, UDP and ping fall outside this protection.
- **Connection loss.** If the menu says **Traffic blocked**, switch off to
  restore normal routing. A separate process holds the tunnel routes and DNS
  if the packet service crashes. The restarted service stays blocked until you
  disconnect. This protection ends if both processes die or the Mac restarts.
  It does not cover traffic that bypasses the tunnel.
- **Network requirements.** The Mac and Lambda need a direct UDP path. Networks
  that block it may still allow Google Cloud over HTTPS.

For installation, adding regions or changing the idle timer, see the
[setup guide](docs/setup.md). The repository includes [Terraform infrastructure](infra/main.tf)
for deploying one or more locations in your own AWS account.
