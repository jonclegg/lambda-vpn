# Provision a paired iPhone or iPad

Use a separate identity for each device. These keys remain usable until
revoked. Never use an administrator key or your Mac sign-in credentials.
The app does not require periodic transfers.

## Permissions

For AWS, create an IAM user without console access. Grant the two actions
and conditions in the [client policy](../infra/main.tf) for the exact
function ARNs behind the configured URLs. Verify each function URL matches
the Mac configuration. Save the JSON output of IAM CreateAccessKey in a
private temporary directory with owner-only permissions.

For Google Cloud, create a dedicated service account with no project roles.
Grant roles/run.invoker separately on each configured Cloud Run service.
Create a JSON key in the same private directory. The app exchanges this
key for a fresh identity token addressed to the chosen service whenever
it opens or rotates a connection. The transfer also includes the shared
exit key from the Mac configuration.

## Transfer

Install the signed development build. Disconnect the VPN. Run from the
repository root with the paired device identifier from
`xcrun devicectl list devices`. Substitute the private key file paths.
Omit a provider flag to provision only the other provider.

```sh
python3 ios/export.py --device DEVICE --aws-key AWS_FILE --google-key GOOGLE_FILE
```

The command uses the app's private temporary directory. If you changed
the bundle identifier, update it in export.py too. Bring Lambda VPN to
the foreground. It removes the transfer file, checks the endpoints against
the built-in list and replaces the previous Keychain entry. A new empty
file named vpn-ready-N in the app's temporary directory confirms that it
read back the saved data for N exits. Check the timestamp on repeat transfers.
Remove the private source files from the Mac after verification.

## Revocation

If the device is lost, disable its IAM access key and Google service
account key, remove its invocation permissions and rotate the shared Google
exit key. Existing sessions may remain active until closed. To rotate keys,
provision replacements, verify the transfer, then revoke the old keys.
