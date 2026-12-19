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


def save(exits):
    path = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    idle = json.loads(path.read_text())["IdleMinutes"] if path.exists() else 15
    config = make_config(exits, idle)
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as output:
        json.dump(config, output, indent=2)
        output.write("\n")
    Path(output.name).replace(path)
    print(f"Saved {len(exits)} locations in {path}")


def main(arguments):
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
