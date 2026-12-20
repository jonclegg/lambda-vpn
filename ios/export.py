"""Provision an installed development build from dedicated VPN credentials."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile


def export(config, aws, google):
    if aws and (not aws["AccessKeyId"].startswith("AKIA") or "SessionToken" in aws):
        raise ValueError("Use a dedicated IAM user key for the device")
    exits = {}
    for region, entry in config["Exits"].items():
        provider = entry.get("Provider", "AWS")
        location = {"country": entry["Country"], "provider": provider, "url": entry["URL"]}
        if provider == "AWS" and aws:
            location.update(accessKeyId=aws["AccessKeyId"], secretAccessKey=aws["SecretAccessKey"])
        elif provider == "Google Cloud" and google:
            location.update(googleKey=entry["GoogleKey"], serviceAccount=google["client_email"],
                            privateKey=google["private_key"])
        else:
            continue
        exits[region] = location
    if not exits:
        raise ValueError("No locations match the supplied VPN credentials")
    return {"exits": exits}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--aws-key", type=Path, help="Dedicated IAM create-access-key JSON")
    parser.add_argument("--google-key", type=Path, help="Dedicated service account JSON")
    parser.add_argument("--device", required=True, help="Paired iPhone or iPad identifier")
    arguments = parser.parse_args()
    path = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    config = json.loads(path.read_text())
    aws = json.loads(arguments.aws_key.read_text())["AccessKey"] if arguments.aws_key else None
    google = json.loads(arguments.google_key.read_text()) if arguments.google_key else None
    profile = export(config, aws, google)
    with tempfile.TemporaryDirectory() as directory:
        transfer = Path(directory) / "access.json"
        transfer.touch(mode=0o600, exist_ok=False)
        transfer.write_text(json.dumps(profile))
        subprocess.run(["xcrun", "devicectl", "device", "copy", "to", "--device", arguments.device,
                        "--domain-type", "appDataContainer", "--domain-identifier", "com.jonclegg.LambdaVPN",
                        "--source", str(transfer), "--destination", "tmp/access.json"], check=True)
    print("Open Lambda VPN on the device to finish saving access in Keychain.")


if __name__ == "__main__":
    main()
