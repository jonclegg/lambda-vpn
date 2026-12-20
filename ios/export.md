# Export a phone profile

Use the Mac account that ran [setup](../docs/setup.md). The exporter reads
`~/Library/Application Support/Lambda VPN/config.json` and uses the signed-in
command-line tools on your PATH. It does not need administrator access.

From the repository root, choose one command. Replace the example role ARN
with your own. To include both providers, add `--google` to the AWS command.

```sh
python3 ios/export.py --aws-role arn:aws:iam::123456789012:role/mobile-vpn ~/lambda-vpn.json
python3 ios/export.py --google ~/lambda-vpn.json
```

Transfer the file privately to your iPhone, for example with AirDrop. Import
it into Lambda VPN from Files. Delete the file from both devices and clear
Recently Deleted. Anyone with the file can use its credentials. Avoid shared
folders, synced drives, source control and chat. The exporter creates a new
owner-only file and refuses to overwrite an existing file.

Disconnect and repeat the export and import before the selected credentials
expire. The tunnel stops at the selected expiry. A new
connection requires a fresh profile.

## AWS

The Mac AWS profile must have permission to assume the specified role, and
the role must trust the profile's principal. Use a dedicated role in the
account hosting your exits with the Terraform `client_policy_arn` policy
attached. The existing Mac installation alone may lack that role or trust
relationship. The exporter does not change IAM.

The exporter asks STS for a one-hour session restricted to invoking
`lambda-vpn-exit` through authenticated function URLs in the configured
regions. It never exports the Mac profile's own credentials. Custom function
names require a matching change to the session policy.

## Google Cloud

Use the account authorized by [Google setup](../docs/google.md). The exporter
includes the current gcloud identity token and each exit's **long-lived
shared key**. The identity token may also work with other services that
trust that account and audience. Use a dedicated account. If the file is
exposed, rotate the exit key even after the token expires.
