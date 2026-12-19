"""Read the nine installed Lambda Function URLs using the personal AWS profile."""
import concurrent.futures
import json
import os
import subprocess
from pathlib import Path

locations = {
    "ap-southeast-2": "Australia",
    "ca-central-1": "Canada",
    "eu-west-3": "France",
    "eu-central-1": "Germany",
    "ap-northeast-1": "Japan",
    "ap-southeast-1": "Singapore",
    "eu-north-1": "Sweden",
    "eu-west-2": "United Kingdom",
    "us-east-1": "United States",
}


def lookup(region):
    response = subprocess.check_output([
        "aws", "--profile", "jclegg", "--region", region, "lambda",
        "get-function-url-config", "--function-name", "stealthbox-mac-vpn", "--output", "json",
    ])
    details = json.loads(response)
    if details["AuthType"] != "AWS_IAM" or details["InvokeMode"] != "RESPONSE_STREAM":
        raise ValueError(f"Check authentication and streaming in {region}")
    return region, {"Country": locations[region], "URL": details["FunctionUrl"]}


def main():
    path = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(locations)) as workers:
        exits = dict(workers.map(lookup, locations))
    config = {"UID": os.getuid(), "IdleMinutes": 15, "Exits": exits}
    path.parent.mkdir(parents=True, exist_ok=True)
    if path.exists():
        config["IdleMinutes"] = json.loads(path.read_text())["IdleMinutes"]
    temporary = path.with_suffix(".new")
    with temporary.open("x") as output:
        os.fchmod(output.fileno(), 0o600)
        json.dump(config, output, indent=2)
        output.write("\n")
    temporary.replace(path)
    print(f"Saved {len(exits)} locations in {path}")


if __name__ == "__main__":
    main()
