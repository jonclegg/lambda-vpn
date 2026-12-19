# Set up Lambda VPN in your AWS account

[Back to Lambda VPN](../README.md) · [Set up Google Cloud](google.md) · [Test results](tests.md)

You need an Apple Silicon Mac, Xcode command line tools, Go 1.27.5, Python 3,
AWS CLI v2 and Terraform 1.9 or later. Use the repository root and run the
commands as your normal Mac user. You will need administrator access to install
the background service. The AWS setup is independent of the Dell proxy.

Adding Google Cloud requires the [Google setup and full installer](google.md).
For menu-only changes, see [Update the menu](#update-the-menu).
For the original nine exits, use [Existing installations](#existing-installations).

## One-command first install

From a fresh checkout on a Mac without Lambda VPN, run this as your login user.

```bash
python3 setup.py
```

Choose `aws`, `google` or `both`, then choose countries by number. Press Return
for Sweden or type `all` for all nine countries. Both providers use the same
selection. You only need the tools for the providers you select.

- AWS needs the tools listed above and a signed-in profile that can both deploy
  and invoke the functions. The script verifies the account with AWS. Use the
  manual steps below if you need a separate client role.
- Google Cloud needs a new billing-enabled project and the
  [Google tools](google.md#prepare-the-project), including crane on PATH.
  The active Google user must be able to check billing and deploy services.
  Setup gives that user VPN access. Sign in before starting.

Check the identities, locations and costs before typing `deploy`. AWS also
shows a Terraform plan for review and asks for approval. The script provisions
the exits, saves the Mac config and runs the installer once. Approve the
administrator prompt to install the service. The VPN starts off.

Keep the AWS settings and state in this checkout. Canceling or encountering
an error after deployment starts can leave billable cloud resources in place.
Resume with the manual steps below or the [Google guide](google.md) from the
last successful step. For example, if only installation failed, rerun the
[installer](#existing-installations) with the saved config. Do not repeat
initial Google setup or discard Terraform state to retry.

## 1. Choose your account and regions

Use a named AWS profile with permission to provision Lambda functions and
function URLs, CloudWatch log groups, IAM roles and policies, and to pass the
execution role to Lambda. Replace `my-deployer` with your profile name.

```bash
export AWS_PROFILE=my-deployer
aws sts get-caller-identity --query Account --output text
cp -n infra/terraform.tfvars.example infra/terraform.tfvars
```

Edit `infra/terraform.tfvars`. Set `account_id` to the intended 12-digit AWS
account ID. Terraform rejects credentials from a different account. Start with
Sweden or uncomment any of the other eight regions. Each entry maps an AWS
region to its name in the menu. Choose regions available in your account that
support streaming Lambda Function URLs.

For a separate client profile, set `client_role_name` to the name of an
existing IAM role in this account that the client profile can already assume.
Terraform attaches a policy that allows invoking just these VPN exits through
their authenticated URLs. Without that setting, Terraform creates the policy
and prints its ARN but does not attach it. The client profile must already
have both [Function URL invocation permissions](https://docs.aws.amazon.com/lambda/latest/dg/urls-auth.html)
or you must assign that policy to its identity.

## 2. Preview and deploy

```bash
bash deploy.sh plan
bash deploy.sh deploy
```

Review the plan before approving deployment. The script cross-compiles the Go
exit for Linux Arm64, packages it and runs [Terraform](../infra/main.tf).
The first command previews changes. The second asks for confirmation before
applying them.

Each region gets a 256 MB `lambda-vpn-exit` function, an IAM-authenticated
streaming URL and an error log group with seven-day retention. A shared execution
role can write to those log groups. There is no scheduled invocation, relay or
always-on server. [Usage costs](../README.md#what-does-it-cost) vary by region.

**Keep the local Terraform state.** Back up `infra/terraform.tfstate` securely.
Use the same checkout and state for updates and removal. State, local settings
and function packages are ignored by Git. Do not start over from empty state
to manage a previous deployment.

## 3. Configure and install the Mac app

Select the profile the Mac should use at connection time. Use the same account
as the deployment. The profile must work from AWS CLI v2 as your login user.
The app loads credentials again during handover.

```bash
export AWS_PROFILE=my-vpn-client
python3 configure.py --terraform &&
  bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

The config records your CLI path, profile name, user ID, idle timeout and the
deployed URLs. It contains no AWS keys. The installer validates it, copies it
to `/etc/lambda-vpn.json`, installs a root launchd service and opens the
locally signed menu app with the VPN off.

To change the default 15-minute timeout, edit `IdleMinutes` in the user config
above (1–1440) and rerun the installer. To change regions, edit the Terraform
settings, repeat step 2 using the deployment profile and repeat step 3 using
the client profile. Removing a region from the map schedules its resources for
deletion on the next apply.

## Existing installations

If you already have a working AWS or Google Cloud configuration, disconnect
and run the full installer once to rename the Mac service. The menu and
service use a new socket and must be updated together. This keeps the same
locations, login settings and selected region. No cloud changes are needed.

```bash
bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

The original `stealthbox-mac-vpn` functions and their shared role are outside
Terraform. They can keep running unchanged. Only regenerate the original nine exits if your old AWS config lacks
`AWSProfile` or `AWSCLI`.

```bash
export AWS_PROFILE=jclegg
python3 locations.py &&
  bash macos/install.sh "$HOME/Library/Application Support/Lambda VPN/config.json"
```

For manually managed exits, `python3 configure.py REGION COUNTRY URL` prints
a config to standard output. Supply one such triple per location. This needs
the client profile in `AWS_PROFILE` and the CLI on your PATH.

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

To remove the Terraform deployment, select the deployment profile and run
`bash deploy.sh destroy` from the checkout holding its state. Review the proposed
deletions before confirming. This removes the managed exits, URLs, logs, role
and client policy. Detach any policy assignments you made outside Terraform
first. The original Stealthbox functions are unaffected.

## Technical details

The Swift menu talks to the Go service over a user-only Unix socket. The Mac
and Lambda discover their public UDP addresses with STUN and exchange addresses
and short-lived certificates over an IAM-signed streaming Function URL. They
authenticate each other with TLS 1.3 over QUIC.

The service routes IPv4 and IPv6 into a virtual interface called utun. gVisor
turns packets into flows. On AWS, each flow gets a QUIC stream to Lambda. On Google Cloud, each flow
gets a yamux stream over a single authenticated WebSocket to Cloud Run.
The selected exit opens the destination socket. UDP messages use reliable delivery, so packet
loss can delay later messages.

The service asks macOS to send DNS requests through the tunnel to 1.1.1.1.
Setup DNS, STUN and the Lambda HTTPS connection use the physical interface.
Normal disconnect removes the temporary resolver and session routes. A separate
process holds the virtual interface if the packet service crashes. The
restarted service reports **Blocked**. Switch off to restore the original
routes, then reconnect. This protection depends on the route process staying
alive.
See [traffic limits](../README.md#what-to-know-before-relying-on-it).

## Packet filter and leak test

The route process installs outbound block rules under
`com.apple/000.lambda-vpn` in the stock macOS packet filter (PF). It checks
for the wildcard anchor before connecting. It acquires a PF reference and
records its token in `/var/run/lambda-vpn.pf`. Disconnect removes only the
VPN’s rules and releases its reference. It leaves existing states and other
applications’ rules alone. Do not replace the system ruleset while connected.

With the VPN off, run `python3 macos/check-leaks.py eu-north-1` as your
login user. Use `europe-north2` for Google Stockholm. This starts a billable
session. The test binds new TCP and UDP sockets to the original network
interface and checks that HTTPS port 443 and a DNS query to 1.1.1.1 work
before and after the session and fail while connected. It requires direct
access to both ports before the test. If macOS reports traffic blocked,
disconnect from the menu to retry cleanup.
