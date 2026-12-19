"""Build a Mac config from Terraform outputs or explicit region, country, URL triples."""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def make_config(exits, idle_minutes=15):
    profile = os.environ.get("AWS_PROFILE")
    executable = shutil.which("aws")
    if not profile or not executable:
        raise SystemExit("Set AWS_PROFILE and install AWS CLI v2 on PATH.")
    if not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.@+=,:-]*", profile):
        raise ValueError("Invalid AWS profile name")
    if not isinstance(idle_minutes, int) or not 1 <= idle_minutes <= 1440:
        raise ValueError("IdleMinutes must be between 1 and 1440")
    if not exits:
        raise ValueError("No exits configured")
    for region, exit_info in exits.items():
        if not re.fullmatch(r"[a-z]{2}-[a-z]+-[0-9]+", region) or not exit_info["Country"].strip():
            raise ValueError(f"Invalid location {region}")
        if not re.fullmatch(r"https://[a-z0-9]+\.lambda-url\." + region + r"\.on\.aws/", exit_info["URL"]):
            raise ValueError(f"Invalid function URL for {region}")
    return {"UID": os.getuid(), "AWSProfile": profile, "AWSCLI": os.path.abspath(executable),
            "IdleMinutes": idle_minutes, "Exits": exits}


def save(exits, *, google=False):
    """Refresh one provider without dropping locations from the other."""

    path = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    previous = json.loads(path.read_text()) if path.exists() else {}
    idle = previous.get("IdleMinutes", 15)
    if not isinstance(idle, int) or not 1 <= idle <= 1440:
        raise ValueError("IdleMinutes must be between 1 and 1440")
    saved = previous.get("Exits", {})
    google_exits = {region: value for region, value in saved.items() if value.get("Provider") == "Google Cloud"}
    if google:
        google_exits.update(exits)
        aws = {region: value for region, value in saved.items() if region not in google_exits}
        if aws:
            if previous.get("AWSProfile") and previous.get("AWSCLI"):
                config = {"AWSProfile": previous["AWSProfile"], "AWSCLI": previous["AWSCLI"],
                          "Exits": aws, "IdleMinutes": idle, "UID": os.getuid()}
            else:
                config = make_config(aws, idle)
        else:
            config = {"UID": os.getuid(), "IdleMinutes": idle, "Exits": {}}
    else:
        config = make_config(exits, idle)
    if google_exits:
        executable = shutil.which("gcloud") if google else previous.get("GoogleCLI")
        if not executable:
            raise SystemExit("Install the Google Cloud CLI and sign in with gcloud auth login.")
        config["GoogleCLI"] = os.path.abspath(executable)
        config["Exits"].update(google_exits)
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as output:
        json.dump(config, output, indent=2)
        output.write("\n")
    Path(output.name).replace(path)
    print(f"Saved {len(config['Exits'])} locations in {path}")


def main(arguments):
    if arguments[:1] == ["--google"]:
        if len(arguments) != 4 or sys.stdin.isatty():
            sys.exit("Pipe the exit key to python3 configure.py --google REGION COUNTRY URL")
        _, region, country, url = arguments
        if not re.fullmatch(r"[a-z]+-[a-z]+[0-9]+", region) or not country.strip():
            raise ValueError("Invalid Google location")
        if not re.fullmatch(r"https://[a-z][a-z0-9-]*-[0-9]+\." + region + r"\.run\.app", url):
            raise ValueError("Use the regional Cloud Run URL for this location")
        key = sys.stdin.read(258).strip()
        if not re.fullmatch(r"[a-zA-Z0-9_+=/-]{32,256}", key):
            raise ValueError("Invalid Google exit key")
        save({region: {"Country": country, "URL": url, "Provider": "Google Cloud", "GoogleKey": key}}, google=True)
        return
    if arguments == ["--terraform"]:
        directory = Path(__file__).resolve().parent / "infra"
        result = subprocess.check_output(["terraform", f"-chdir={directory}", "output", "-json", "exits"])
        save(json.loads(result))
        return
    if not arguments or len(arguments) % 3:
        sys.exit("Usage: python3 configure.py --terraform | REGION COUNTRY URL [REGION COUNTRY URL ...]")
    exits = {}
    for index in range(0, len(arguments), 3):
        region, country, url = arguments[index:index + 3]
        if region in exits:
            sys.exit("Duplicate region " + region)
        exits[region] = {"Country": country, "URL": url}
    json.dump(make_config(exits), sys.stdout, indent=2)
    print()


if __name__ == "__main__":
    main(sys.argv[1:])
