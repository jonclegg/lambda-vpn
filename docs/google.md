# Set up Google Cloud exits

Use [Cloud Run](https://cloud.google.com/run/docs/locations)
when your network blocks direct UDP or you want to use Google Cloud. The Mac
connects over an encrypted WebSocket. Google terminates TLS and checks the
signed-in Google account. The exit checks a second key before accepting traffic.
The URL is reachable over the internet. Anonymous invocation is disabled.

## One-command first install

For a new installation, prepare a billing-enabled project, install the tools
below and sign in. From the repository root, run `python3 setup.py` and choose
`google` or `both`. The [first-install guide](setup.md#one-command-first-install)
explains the prompts. The command runs the Google setup, deployment, access
checks, configuration and Mac installation. Skip the manual deployment steps
below if it succeeds.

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
For one-command setup, stop after checking `docker-credential-gcloud` and run
`python3 setup.py` instead of the final command.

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

If Stockholm is already deployed, skip setup. Reuse your existing project,
account, repository and secret. The deployment updates Stockholm and creates
the other eight exits. All nine use the same image digest and key.

| Country | City or area | Region |
| --- | --- | --- |
| Australia | Sydney | `australia-southeast1` |
| Canada | Montréal | `northamerica-northeast1` |
| France | Paris | `europe-west9` |
| Germany | Frankfurt | `europe-west3` |
| Japan | Tokyo | `asia-northeast1` |
| Singapore | Singapore | `asia-southeast1` |
| Sweden | Stockholm | `europe-north2` |
| United Kingdom | London | `europe-west2` |
| United States | Northern Virginia | `us-east4` |

```bash
bash infra/google/deploy.sh deploy "$project" "$vpn_user"
```

To deploy fewer locations, append the region names to both the deploy and
configure commands. For example, add `europe-north2 europe-west2` to choose
Sweden and the United Kingdom. Omitted exits stay in place.

If Google refuses to initialize a region because of a quota, configure the
successful regions by name. You can also split the locations across billing-enabled
projects. Run setup once per project, then deploy and configure only that
project’s regions with the same Google user. Each project has its own key
and image repository. Configure all projects before installing the app once.
Configuring the same region again replaces its previous entry.

The [image script](../infra/google/image.sh) builds `./cmd/googleexit` for
Linux AMD64. It uses crane to push one image running as user 65532 to the
Stockholm repository, without Docker. The regional services use secret
version 1. Each grants the named user permission to invoke it. Changing
the email does not revoke earlier grants.

Both commands check for HTTP 403 when an anonymous client requests each
[regional URL](https://cloud.google.com/run/docs/triggering/https-request).
A 404 could mean a service is missing or an anonymous request reached the
application. Check the service and project permissions before proceeding.
Deployment runs in parallel. If one region fails, successful deployments
remain in place. Retry the affected regions, then configure the full set.

## Configure the Mac

Run these commands as the Mac login user with the Xcode command line tools
installed. Use the same project ID and user as above. The active account needs
permission to read the project number. The daemon uses
the active gcloud account on each connection. Keep that user signed in.
If your AWS config predates the AWSProfile field, set AWS_PROFILE to your
existing VPN profile and make sure the AWS CLI is on PATH before adding Google.
Disconnect before installing. A menu-only update cannot add a new transport.

```bash
gcloud auth login "$vpn_user"
gcloud auth list
bash infra/google/deploy.sh configure "$project" "$vpn_user" &&
  bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

The script checks all selected URLs before saving. It verifies that the named
user and key reach the VPN handler by sending a request without a WebSocket
upgrade. The handler must reject that incomplete request with HTTP 400.
The script reads the shared key
directly from Secret Manager without printing it. Protect
the user config and its installed copy at `/etc/lambda-vpn.json`. Both
contain the key. Existing AWS locations stay in the config. Select the
Google Cloud exit you want, connect and use **Check exit** to verify the
reported location. A successful connection does not guarantee that every
website identifies the IP address as belonging to the selected country.

## Check the tunnel without changing routes

With the VPN off and your user config in place, run
`go run ./cmd/check --google europe-north2`. It uses the same credentials
and transport as the app, runs a short handover and checks HTTPS after 15 seconds without traffic.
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
Check the regional rates for your billing account. Deploying a new image
can incur transfer charges when other regions fetch it from Stockholm.
These are estimates.

When disconnected, the service can scale to zero. [Stored images](https://cloud.google.com/artifact-registry/pricing),
[secret versions and reads](https://cloud.google.com/secret-manager/pricing)
and logs can still cost money beyond free allowances.

## Remove an exit

Disconnect first. Remove the region from `Exits` in the user config and
rerun the installer if you keep other locations. Otherwise follow the
[Mac removal instructions](setup.md). Delete the local key with the config
if you no longer use it.

As the deployment account, verify the project ID and replace the example
region below. Repeat for each region you want to remove.

```bash
gcloud run services delete lambda-vpn --region=europe-north2 --project="$project"
```

Only after removing **all** regions, delete the shared resources. This
removes every image in the dedicated repository, including older builds.
Enabled APIs remain enabled.

```bash
gcloud secrets delete lambda-vpn-key --project="$project"
gcloud artifacts repositories delete lambda-vpn --location=europe-north2 --project="$project"
gcloud iam service-accounts delete "lambda-vpn@$project.iam.gserviceaccount.com" --project="$project"
```

## Offline test

With Go dependencies already cached and crane on PATH, run
`bash infra/google/test.sh`. It substitutes local commands for gcloud and curl,
pushes the real image to an in-memory registry on localhost and verifies
the image settings, nine deployments and config generation. It does not test Google IAM,
billing, the live URL or Mac routing.
