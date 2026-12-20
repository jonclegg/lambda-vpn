# Send VPN access to a paired device

Use the Mac account that ran [setup](../docs/setup.md). The exporter reads
`~/Library/Application Support/Lambda VPN/config.json` and uses the signed-in
command-line tools on your PATH. It does not need administrator access.

From the repository root, choose one command. Replace the example role ARN
with your own and DEVICE with the identifier from `xcrun devicectl list devices`.
Install the development build first. To include both providers, add `--google` to the AWS command.

```sh
python3 ios/export.py --aws-role arn:aws:iam::123456789012:role/mobile-vpn --device DEVICE
python3 ios/export.py --google --device DEVICE
```

The command sends credentials to the development app’s private temporary
directory over the paired connection and removes the temporary Mac copy.
Bring Lambda VPN to the foreground. It removes the transfer file, checks
each endpoint against the built-in list, then stores access in Keychain.
There is no Files picker. The transfer replaces all existing access, so
include both providers together if you use both. If you changed the bundle
identifier, update it in export.py too.

Disconnect and repeat before access expires. At expiration the tunnel
stops and normal network routing resumes.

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
