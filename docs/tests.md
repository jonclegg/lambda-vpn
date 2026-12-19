# Test results

[Back to Lambda VPN](../README.md) · [Run the checks](setup.md#verify-the-installation)

## Nine AWS locations on home Wi-Fi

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

## Full-length handover in Stockholm

On December 19, 2026, we ran both providers side by side from the Mac
without changing system routes. Both reported Sweden. We opened an HTTPS
connection just before each handover and confirmed the same connection
still worked immediately afterward. We then opened a fresh connection
after the original session’s maximum lifetime.

| Provider | Replacement ready from start | Final request from connection | Timed example.com requests |
| --- | ---: | ---: | ---: |
| AWS Lambda | 13 min 4.6 s | 15 min 1.9 s | 20/20 passed |
| Google Cloud Run | 55 min 3.5 s | 60 min 1.9 s | 60/60 passed |

Requests roughly a minute apart worked throughout the waiting period.
Neither run reproduced the earlier AWS stall. An existing connection has
up to 65 seconds to finish on the old exit. It cannot move to a new exit
and may still break after that grace period.

## Short handover tests

All eight direct regional tests kept an existing HTTPS connection open when
the new Lambda took over. Each test disconnected after 12 idle seconds.
Those tests used the former inactivity timer. The current check sends another
HTTPS request after 15 idle seconds. Normal use replaces the Lambda every
13 minutes even without traffic.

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

We have not tested a phone hotspot.

## Menu and exit check on December 19, 2026

On a live Stockholm connection, the menu code showed VPN 🇸🇪 and the HTTPS
check reported Sweden. Both ICMP probes to 8.8.8.8 timed out, while a UDP
DNS query to that same address returned two addresses for example.com.
The HTTPS request to example.com returned HTTP 200 in 0.88 seconds.
Disconnecting restored the original Wi-Fi route.

## Why ping times out on AWS

A temporary Stockholm Lambda using the same Arm64 runtime tested both Linux
ICMP echo datagram sockets and raw ICMP sockets. The runtime denied both
socket types before any echo request could leave for 8.8.8.8 or 1.1.1.1.
A TCP connection to 8.8.8.8 on port 53 succeeded. The temporary function was
removed. The VPN does not synthesize replies or route ping outside the tunnel.

## Google Cloud Run in Stockholm

On December 19, 2026, we opened two sessions per provider from the Mac.
Each session fetched five HTTPS responses, waited 15 seconds and fetched five
more over the same tunnel. The providers ran side by side. Cloudflare reported
Sweden on every successful location check.

| Check | Cloud Run | Lambda |
| --- | --- | --- |
| HTTPS before the pause | 10/10 | 10/10 |
| HTTPS after the pause | 10/10 | 5/10 |
| Median successful example.com HTML fetch | 366 ms (12 samples) | 915 ms (9 samples) |
| 1 MB downloads | 1.54–4.75 s (4 completed) | 1.78–1.94 s (3 completed) |
| Final UDP DNS query to 8.8.8.8 | 2/2 | 2/2 |

Five requests timed out in the first Lambda session after the pause. Its
final DNS check succeeded. The second session passed. We don't know why the
first stalled. Two sessions cannot establish long-term reliability.

The Mac verified TLS on every fetch. Cloud Run resolved names at the exit.
The Lambda client sent a separate DNS query through the tunnel for each
fetch. That extra round trip affects the timings. These results compare the
two implementations, not provider speeds in isolation.

The Cloud Run container received a real ICMP echo reply from 8.8.8.8 in
both sessions. That prototype did not forward Mac ping. We tested a private WebSocket
connection with fixed destinations, without changing system routes, testing
handover or adding a Google option to the app. Anonymous access returned 403.

### Repeat the trial

Build `./cmd/cloudtrial` for Linux amd64 with CGO disabled. Package the
binary as the entrypoint of a scratch image running as UID 65532. Deploy
temporarily in europe-north2 with Cloud Run authentication required, a
dedicated service account without project roles, second-generation execution,
1 vCPU, 512 MiB, zero minimum instances, one maximum and a 180-second timeout.
The container uses PORT to select server mode. Keep the service private.
The process relies on Cloud Run for authentication.

With PORT unset, use a signed-in gcloud account with permission to invoke the
service. Supply only your own trusted service URL. For AWS use the Stockholm
Function URL and an AWS profile with invoke access.

```sh
go run ./cmd/cloudtrial "$CLOUD_RUN_URL"
AWS_PROFILE=my-profile go run ./cmd/cloudtrial "$LAMBDA_URL"
```

Delete the test service, image repository and dedicated account afterward.
We removed all three and restored the project's enabled APIs. The two short
trials should cost less than a cent combined, excluding any unrelated usage.
This is an estimate, not an invoice. An open [WebSocket](https://cloud.google.com/run/docs/triggering/websockets)
keeps the instance active. At the [example request rates](https://cloud.google.com/run/pricing)
of $0.000024 per vCPU-second and $0.0000025 per GiB-second, that is about
$0.091 per connected hour before transfer and allowances. Check regional
rates before deploying. The existing Stockholm Lambda estimate is $0.013
per connected hour before transfer.

### Google Cloud provider in the Mac app

The provider uses the shared TCP and UDP forwarding code. The fixed-destination
trial above used a separate prototype. On December 19, 2026, local tests
verified WebSocket authentication checks, TLS client setup, TCP and UDP
forwarding, cancellation and rejection of the metadata address. The daemon
validated a temporary copy of nine AWS locations with Google Stockholm added.
The Mac menu passed three runs of 20 opens, including provider switching,
flag checks and resizing. The offline deployment test pushed the Linux
image to a local registry.

Two live runs of `go run ./cmd/check --google europe-north2` connected in
1.69 and 1.44 seconds. Both reported Sweden. All 12 timed example.com
HTML requests succeeded with a median of 894 ms. The production client sends
DNS through the tunnel, so the prototype's 366 ms figure does not describe
the app. Anonymous access to the service returned HTTP 403.

Both runs started a replacement after 25 seconds. The existing HTTPS
connection survived each handover and both new requests succeeded. With a
12-second test idle timer, the sessions ended 42.7 and 41.4 seconds after
startup. These tests kept Mac routes unchanged. They exercise the renewal
code without waiting the full 55 minutes.

The installed daemon initially timed out during sign-in under load. After
changing launchd scheduling, the system DNS check still stalled when the
outer connection used IPv6. The Mac only reserves physical routes for IPv4.
With the Cloud Run socket restricted to that path, the system-wide test
passed. Cloudflare reported Sweden, example.com returned HTTP 200 in 1.12 s,
the IPv6 check failed to connect as intended, and disconnect restored the
original IPv4 route. The daemon reported nine AWS exits and one Google exit.

## Nine Google Cloud locations on home Wi-Fi

On December 19, 2026, both rounds of direct tunnel checks passed in all
nine regions. Each exit fetched three HTTPS pages, reported the expected
country through Cloudflare and returned a real echo reply from 8.8.8.8.
Each service rejected anonymous access with HTTP 403. Google refused to
initialize more regions in the first project, so we used five regions in
one project and four in another.

These are the second round’s timings. All nine checks started in parallel.
The HTML column measures one example.com request including DNS and TLS
after connecting. These checks left the Mac’s system routes alone.

| Country | Cloud Run region | Connect | HTML |
| --- | --- | ---: | ---: |
| Australia | australia-southeast1 | 2.23 s | 1.24 s |
| Canada | northamerica-northeast1 | 2.06 s | 0.53 s |
| France | europe-west9 | 2.16 s | 0.82 s |
| Germany | europe-west3 | 2.14 s | 0.89 s |
| Japan | asia-northeast1 | 2.16 s | 0.94 s |
| Singapore | asia-southeast1 | 2.25 s | 1.39 s |
| Sweden | europe-north2 | 2.24 s | 0.95 s |
| United Kingdom | europe-west2 | 2.22 s | 0.90 s |
| United States | us-east4 | 2.06 s | 0.37 s |

To repeat one check, run
`VPN_CHECK_COUNTRY=SE go run ./cmd/check --google europe-north2`.
Change both the two-letter country code and region for other locations.

## Installed Mac checks on December 19, 2026

The installed service reported nine AWS exits and nine Google Cloud exits.
All three system-wide checks returned the expected country, blocked the
IPv6-only request and restored Wi-Fi after disconnecting.

| Exit | example.com HTML | Mac ping to 8.8.8.8 |
| --- | ---: | --- |
| AWS Stockholm | 0.98 s | Unsupported |
| Google Stockholm | 0.73 s | 3/3 replies, average 180 ms |
| Google London | 0.71 s | 3/3 replies, average 347 ms |

We killed the packet daemon during a Google Stockholm connection. The
route checks observed both IPv4 and IPv6 on the same virtual interface
until the restarted daemon reported blocked. Disconnect restored Wi-Fi and
removed the route socket. This test covers a packet daemon crash while the
separate route process stays alive.

The menu passed 36 placement checks, provider switching and flag checks.
Opening through the first display call took 13.3 ms on the first try and
2.3 ms at the median. The About window took focus twice, including after
closing and reopening it.

## Reliability and crash checks

The local tests simulate a closed AWS tunnel and a connection setup timeout.
Both trigger replacement. A rejected destination does not. Only setup is
retried, before the Mac sends application data. Open TCP connections cannot
be replayed. This covers a failure mode consistent with the earlier stalls
without establishing what caused them.

The Google echo tests cover the ICMP socket on loopback, framing, matching
payloads, checksums and timeouts. The Mac accepts ordinary IPv4 echo requests
without fragmentation or IP options, up to 1,252 bytes of data. The reply TTL
is local to the tunnel. AWS does not forward echo requests.

To test the real handover timers, use a configured URL and signed-in account.
These commands incur cloud charges. They leave the Mac routes alone.

```sh
VPN_FULL_TEST=1 go run ./cmd/check "$LAMBDA_URL"
VPN_FULL_TEST=1 go run ./cmd/check --google europe-north2
```

The check sends occasional HTTPS requests, then holds a connection across
the normal replacement and verifies a fresh request after the original
15-minute or 60-minute lifetime.

The local route-owner test uses a temporary socket and pipe. To test a
real daemon crash, start with the VPN off and run
`bash macos/check-crash.sh europe-north2` locally. This intentionally interrupts
connectivity. It checks both routes during restart and disconnects afterward.
If the test is interrupted, use the menu switch to disconnect.

## Direct Wi-Fi bypass checks on December 19, 2026

We installed the updated service on the Mac and tested Stockholm on both
providers. The [leak check](../macos/check-leaks.py) bound fresh sockets to
the Wi-Fi interface. Before each connection and after each disconnect, both
a TCP connection to 1.1.1.1 on port 443 and a UDP DNS query to 1.1.1.1
succeeded. While connected, both probes failed on both providers.

Separate system-wide checks reported Sweden and blocked the IPv6-only
request on both providers. The example.com HTML request took 0.90 seconds
on Google Cloud and 1.11 seconds on AWS. Google returned all three Mac
pings. Disconnect restored Wi-Fi and left the VPN filter anchor empty.
The system packet filter was already enabled and had the same number of
enable references before and after the tests.

These checks cover new connections from a normal user on this Mac. They
do not establish protection for privileged traffic or existing firewall
states. The latency test reached all 18 configured hosts without starting
a session. We tested the first-install workflow with simulated cloud commands
and validated the Terraform configuration without deploying new resources.
