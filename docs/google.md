# Set up a Google Cloud exit in Sweden

Use [Cloud Run in Stockholm](https://cloud.google.com/run/docs/locations)
when your network blocks direct UDP or you want to use Google Cloud. The Mac
connects over an encrypted WebSocket. Google terminates TLS and checks the
signed-in Google account. The exit checks a second key before accepting traffic.
The URL is reachable over the internet. Anonymous invocation is disabled.

## Prepare the project

Use a dedicated Google Cloud project with billing enabled. Check that nobody
has granted `allUsers` or `allAuthenticatedUsers` access through inherited
policies. Use a deployment account that can enable APIs, create and use a
service account, manage Cloud Run and Artifact Registry, and manage the secret
and service IAM policies. Use the email of the Google user who will run the
VPN on the Mac for `vpn_user`.

Use an Apple Silicon Mac with Go 1.27.5, Python 3, OpenSSL and the
[Google Cloud CLI](https://cloud.google.com/sdk/docs/install) on PATH. Run
the following commands from the repository root. Replace both example values.

```bash
project=my-dedicated-project
vpn_user=you@example.com
gcloud auth login
gcloud auth list
go install github.com/google/go-containerregistry/cmd/crane@v0.22.1
export PATH="$(go env GOPATH)/bin:$PATH"
command -v docker-credential-gcloud
bash infra/google/deploy.sh setup "$project" "$vpn_user"
```

Run setup once. It enables the required APIs, creates the `lambda-vpn`
repository and runtime service account, and sends 32 random bytes encoded
as hex directly to Secret Manager. The runtime account and the named user
can read this one secret. The runtime account gets no project-wide role.
If setup creates the secret but the access grant fails because the service
account is still propagating, wait a minute, then run
`bash infra/google/deploy.sh grant "$project" "$vpn_user"`. This retries
only the two grants and keeps the existing key.

## Deploy and check access

```bash
bash infra/google/deploy.sh deploy "$project" "$vpn_user"
```

The [image script](../infra/google/image.sh) builds `./cmd/googleexit` for
Linux AMD64. It uses crane to push a single-binary image running as user
65532, without Docker. The service uses the image digest and secret version 1.
The deployment grants the named user permission to invoke the service.
If new IAM grants are still propagating, wait a few minutes and repeat the
deploy command. Repeat deploy for code updates with the same user. Adding
a different user does not remove earlier grants.

Copy the [regional URL](https://cloud.google.com/run/docs/triggering/https-request)
from the last line into the command below. An anonymous request to the root
should return 403. The application has no handler at the root, so a 404
can mean the request reached it without the IAM check. Stop and review
service and project permissions if you do not get 403.

```bash
url=https://lambda-vpn-123456789.europe-north2.run.app
curl -sS -o /dev/null -w '%{http_code}\n' "$url/"
```

## Configure the Mac

Run these commands as the Mac login user with the Xcode command line tools
installed. Use the same project ID, URL and user as above. The daemon uses
the active gcloud account on each connection. Keep that user signed in.
If your AWS config predates the AWSProfile field, set AWS_PROFILE to your
existing VPN profile and make sure the AWS CLI is on PATH before adding Google.
Disconnect before installing. A menu-only update cannot add a new transport.

```bash
gcloud auth login "$vpn_user"
gcloud auth list
set -o pipefail
gcloud secrets versions access 1 --secret=lambda-vpn-key --project="$project" |
  python3 configure.py --google europe-north2 Sweden "$url" &&
  bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

The pipe keeps the key out of the command line and terminal output. Protect
the user config and its installed copy at `/etc/stealthbox-vpn.json`. Both
contain the key. Existing AWS locations stay in the config. Select the
Google Cloud exit for Sweden, connect and use **Check exit** to verify the
reported location. A successful connection does not guarantee that every
website identifies the IP address as Swedish.

## Check the tunnel without changing routes

With the VPN off and your user config in place, run
`go run ./cmd/check --google europe-north2`. It uses the same credentials
and transport as the app, runs a short handover and checks idle disconnect.
It uses billable cloud resources. For a system-wide check after installation,
run `python3 macos/check.py europe-north2 SE` with the VPN off. This changes
the routes briefly, requests disconnection and checks that the default route
is back.

## Costs and limits

An open [WebSocket](https://cloud.google.com/run/docs/triggering/websockets)
keeps an instance active even between page loads. Cloud Run allows 60 minutes
per request. The Mac starts a replacement at 55 minutes and gives existing
flows up to 65 seconds to finish after the replacement connects. The exit
ends each session after 59 minutes. Long-running connections can break. Minimum instances is zero. The service
allows up to two instances so a replacement can start alongside an existing
session while limiting personal usage. This setting is not a spending limit.

For one active instance with 1 CPU and 512 MiB, example [Cloud Run
rates](https://cloud.google.com/run/pricing) of $0.000024 per CPU-second
and $0.0000025 per GiB-second give about **$0.091 per hour** before free
allowances, startup, requests and overlapping instances. [Internet data
transfer](https://cloud.google.com/vpc/network-pricing) to North America
or Europe can add about **$0.12 per GiB** sent to the Mac or websites.
Check the Stockholm rates for your billing account. These are estimates.

When disconnected, the service can scale to zero. [Stored images](https://cloud.google.com/artifact-registry/pricing),
[secret versions and reads](https://cloud.google.com/secret-manager/pricing)
and logs can still cost money beyond free allowances.

## Remove the exit

Disconnect first. Remove `europe-north2` from `Exits` in the user config and
rerun the installer if you keep other locations. Otherwise follow the
[Mac removal instructions](setup.md). Delete the local key with the config
if you no longer use it. As the deployment account, verify the project ID
before deleting these resources. This removes every image in the dedicated
repository, including older builds. Enabled APIs remain enabled.

```bash
gcloud run services delete lambda-vpn --region=europe-north2 --project="$project"
gcloud secrets delete lambda-vpn-key --project="$project"
gcloud artifacts repositories delete lambda-vpn --location=europe-north2 --project="$project"
gcloud iam service-accounts delete "lambda-vpn@$project.iam.gserviceaccount.com" --project="$project"
```

## Offline test

With Go dependencies already cached and crane on PATH, run
`bash infra/google/test.sh`. It substitutes a local command for gcloud,
pushes the real image to an in-memory registry on localhost and verifies
the image settings and deployment arguments. It does not test Google IAM,
billing, the live URL or Mac routing.
