<p align="center">
  <img src="docs/icon.png" width="100" height="100" alt="">
</p>

<h1 align="center">Lambda VPN</h1>

<p align="center">Browse from another country on Mac, iPhone or iPad using your own AWS or Google Cloud account.</p>

<p align="center">
  <a href="docs/setup.md">Set up AWS</a> ·
  <a href="docs/google.md">Set up Google Cloud</a> ·
  <a href="#iphone-and-ipad">iPhone and iPad</a> ·
  <a href="docs/tests.md">See test results</a> ·
  <a href="RELEASE.md">Release notes</a>
</p>

## Set up on Mac

<img align="right" src="docs/menu.png" width="300" alt="Lambda VPN menu with AWS selected, Sweden checked and the VPN off">

### First install

On an Apple Silicon Mac, install the [tools for your provider](docs/setup.md#one-command-first-install)
and sign in to your cloud account. From the repository root, run

```sh
python3 setup.py
```

Choose AWS, Google Cloud or both. Review the account, countries and costs
before approving deployment. Already installed? [Update the Mac app and
service](docs/setup.md#existing-installations) without redeploying your exits.

### Connect on Mac

1. Click **VPN** in the Mac menu bar.
2. If both providers are available, pick one. Choose a country and turn on the switch.
3. Wait for **Connected** and the country name. Click **Check exit** to see
   where Cloudflare places your connection.

**Switch off when you’re done.** The VPN stays connected and can incur
charges even when idle. Disconnect before changing locations. The app
remembers your last choice.

<br clear="right">

## iPhone and iPad

<img align="right" src="docs/iphone.png" width="210" alt="Lambda VPN in iPhone Simulator with Sweden selected on the regional map">

The iOS 17+ app uses the exits you set up on your Mac. It’s a development
build you sign and install with Xcode. You need a physical device to connect.

1. [Build the app](ios/README.md) on your Mac. The build includes the
   countries and providers you configured. After adding locations, rebuild
   the app and repeat the access transfer below.
2. [Send VPN access](ios/export.md) once from your Mac to the paired device.
   Use dedicated keys limited to your exits. The app saves them in Keychain.
3. Choose a provider, then tap a nearby marker or tap the country name
   for the full list. Tap **Connect** and approve the iOS VPN configuration.
4. The marker turns green when iOS reports a connection. Tap **Disconnect**
   before changing locations or when you’re done.

The map works offline and shows approximate cloud regions. The indicator
reports tunnel status. It doesn't verify where websites locate your IP.

**There’s no kill switch on iOS.** If the tunnel stops, normal routing
can resume. The Mac firewall and crash protections below apply only to macOS.

<br clear="right">

## Which provider should I use?

Start with **AWS** for lower hourly costs. Choose **Google Cloud** if you
need ping or your network blocks direct UDP connections.

| | AWS Lambda | Google Cloud Run |
| --- | --- | --- |
| Device to exit | Encrypted QUIC over UDP | Encrypted WebSocket over HTTPS |
| Traffic through the exit | IPv4 TCP and UDP | IPv4 TCP, UDP and ping |
| Estimated compute per connected hour | $0.013 in Stockholm | $0.091 at example rates |
| Estimated outbound data | $0.09 per GB | $0.12 per GiB to North America or Europe |
| Replacement starts | After 13 minutes | After 55 minutes |
| Setup | [AWS guide](docs/setup.md) | [Google Cloud guide](docs/google.md) |

## Check the connection on Mac

While disconnected, click **Test latency**. **Use fastest** selects the
quickest response for the current provider. Check the country before
switching on. The test times DNS and TCP setup to the service address
without starting a VPN session. It cannot predict download speed or the
full trip through the exit.

When connected, the menu bar shows **VPN** and the country flag for known
locations. Custom regions show a checked shield. **Check exit** verifies
one HTTPS request. Other sites may identify the same address differently.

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

An hour in Stockholm on AWS with 1 GB of outbound traffic costs about
**10¢** before free allowances and small request charges. Downloads leave
the cloud on their way to your device. Uploads leave it on their way to the
website. Both count.

Prices vary by region. The [Google Cloud estimate](docs/google.md#costs-and-limits)
uses a different billing unit for data. One GiB is about 1.07 GB. After
disconnecting, Lambda runs end and Cloud Run can scale to zero. Stored
logs, images and secrets may still cost money.

## How it works

Suppose you choose AWS and Japan. Your device starts a Lambda function in Tokyo and opens an
encrypted connection directly to it. The function connects to websites on
your behalf. Switching off ends the session and restores normal routing.

```text
Your device  ── encrypted tunnel ──▶  Lambda in Tokyo  ──▶  Website
```

AWS limits each run to 15 minutes. After 13 minutes, the app starts a replacement.
Once it connects, new traffic uses it. Existing connections get up to 65 more
seconds on the old one. Your public IP can change, and long downloads or live
connections may need to reconnect.

Google Cloud uses an encrypted WebSocket over HTTPS to reach Cloud Run.
The app starts a replacement session after 55 minutes. Existing connections
get the same 65 seconds to finish. Neither provider moves an open connection
to a new exit.

## Traffic protection on Mac

In [Stockholm tests on both providers](docs/tests.md#direct-wi-fi-bypass-checks-on-december-19-2026),
we forced new TCP connections and DNS queries onto Wi-Fi. Both worked before
connecting, failed while the VPN was on and worked again after disconnect.
HTTPS through the VPN succeeded on both providers. An IPv6-only request
failed on each, as expected.

- **Traffic coverage.** The VPN carries public IPv4 TCP and UDP traffic.
  It blocks IPv6 on the tunnel. macOS packet filter rules block ordinary
  apps from sending TCP and UDP directly over other interfaces, including
  local network connections.
- **Exceptions.** Loopback and privileged IPv4 sockets remain available for
  setup and renewal. Existing firewall states, custom rules and protocols
  other than TCP, UDP and ping fall outside this protection.
- **Crash protection.** A separate process holds the tunnel routes and DNS
  if the packet service crashes. The restarted service stays blocked until
  you disconnect. This protection depends on the route process staying alive
  and ends when the Mac restarts.

## Troubleshooting on Mac

| Symptom | What to do |
| --- | --- |
| **Traffic blocked** | Switch off to restore normal routing. Wait for **VPN off** before reconnecting. |
| A printer or another local device disappears | Disconnect to reach devices on your local network. |
| AWS won’t connect on this network | If you have both providers, switch off and try Google Cloud over HTTPS. |
| `ping` times out on AWS | Lambda denies ICMP sockets. Use **Check exit** for HTTPS, run `dig @8.8.8.8 example.com +short` for DNS, or use Google Cloud for IPv4 ping. |
| A site shows the wrong country | Check the selected flag and run **Check exit**. Sites can disagree on an address’s location or block cloud addresses. |
| The menu icon is missing | Reopen **Lambda VPN** from Applications. Check the switch to see whether the VPN is running. |

For more checks, see [Verify the installation](docs/setup.md#verify-the-installation)
and [Packet filter and leak test](docs/setup.md#packet-filter-and-leak-test).
The repository includes [Terraform infrastructure](infra/main.tf) for AWS
and [Cloud Run deployment scripts](infra/google/deploy.sh) for Google Cloud.
