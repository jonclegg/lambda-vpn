"""Export temporary mobile access from the current user's Lambda VPN config."""
import argparse
import base64
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile


def expiration(date):
    if date.tzinfo is None or date <= datetime.now(timezone.utc):
        raise ValueError("Expired or invalid sign-in. Sign in again before exporting.")
    return date.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def aws_access(profile, role, regions):
    match = re.fullmatch(r"arn:aws:iam::([0-9]{12}):role/[A-Za-z0-9_+=,.@/-]+", role)
    if not match:
        raise ValueError("Expected an AWS role ARN")
    resources = [f"arn:aws:lambda:{region}:{match[1]}:function:lambda-vpn-exit"
                 for region in regions]
    policy = {"Version": "2012-10-17", "Statement": [
        {"Effect": "Allow", "Resource": resources, "Action": "lambda:InvokeFunctionUrl",
         "Condition": {"StringEquals": {"lambda:FunctionUrlAuthType": "AWS_IAM"}}},
        {"Effect": "Allow", "Resource": resources, "Action": "lambda:InvokeFunction",
         "Condition": {"Bool": {"lambda:InvokedViaFunctionUrl": "true"}}}
    ]}
    session_policy = json.dumps(policy, separators=(",", ":"))
    if len(session_policy) > 2048:
        raise ValueError("Too many AWS regions for a single STS session policy. Reduce the region list.")
    result = subprocess.check_output([
        "aws", "--profile", profile, "--region", regions[0], "--no-cli-pager",
        "sts", "assume-role", "--role-arn", role, "--role-session-name", "lambda-vpn-ios",
        "--duration-seconds", "3600", "--policy", session_policy,
        "--output", "json"])
    credentials = json.loads(result)["Credentials"]
    date = datetime.fromisoformat(credentials["Expiration"].replace("Z", "+00:00"))
    return {"accessKeyId": credentials["AccessKeyId"],
            "secretAccessKey": credentials["SecretAccessKey"],
            "sessionToken": credentials["SessionToken"], "expires": expiration(date)}


def google_access():
    token = subprocess.check_output(
        ["gcloud", "auth", "print-identity-token", "--quiet"], text=True).strip()
    # Read only the expiration for display. Cloud Run authenticates the token.
    _, payload, _ = token.split(".")
    claims = json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))
    return {"identityToken": token,
            "expires": expiration(datetime.fromtimestamp(claims["exp"], timezone.utc))}


def export(config, role, google):
    exits = {}
    for provider, requested in [("AWS", role), ("Google Cloud", google)]:
        if not requested:
            continue
        selected = {region: entry for region, entry in config["Exits"].items()
                    if entry.get("Provider", "AWS") == provider}
        if not selected:
            raise ValueError(f"No {provider} exits in the Mac configuration")
        if provider == "AWS":
            if any(not re.fullmatch("[a-z]{2}-[a-z]+-[0-9]+", region) for region in selected):
                raise ValueError("Invalid AWS region")
            access = aws_access(config["AWSProfile"], role, list(selected))
        else:
            access = google_access()
        for region, entry in selected.items():
            exits[region] = {"country": entry["Country"], "provider": provider,
                             "url": entry["URL"], **access}
            if provider == "Google Cloud":
                exits[region]["googleKey"] = entry["GoogleKey"]
    if not exits:
        raise ValueError("Specify --aws-role, --google or both")
    return {"exits": exits}


def save(path, profile):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(descriptor, "w") as output:
            json.dump(profile, output)
    except (OSError, TypeError, ValueError):
        path.unlink()
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--aws-role", help="Role ARN for the AWS exits")
    parser.add_argument("--google", action="store_true", help="Include Google Cloud exits")
    parser.add_argument("--device", required=True, help="Paired iPhone or iPad identifier")
    arguments = parser.parse_args()
    path = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    config = json.loads(path.read_text())
    profile = export(config, arguments.aws_role, arguments.google)
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / "access.json"
        save(path, profile)
        subprocess.run(["xcrun", "devicectl", "device", "copy", "to", "--device", arguments.device,
                        "--domain-type", "appDataContainer", "--domain-identifier", "com.jonclegg.LambdaVPN",
                        "--source", str(path), "--destination", "tmp/access.json"], check=True)
    print("Open Lambda VPN on the device to finish saving access in Keychain.")


if __name__ == "__main__":
    main()
