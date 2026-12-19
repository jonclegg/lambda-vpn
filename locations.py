"""Read the nine installed Lambda Function URLs using the personal AWS profile."""
import concurrent.futures
import json
import os
import subprocess
from configure import save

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
        "aws", "--profile", os.environ["AWS_PROFILE"], "--region", region, "lambda",
        "get-function-url-config", "--function-name", "stealthbox-mac-vpn", "--output", "json",
    ])
    details = json.loads(response)
    if details["AuthType"] != "AWS_IAM" or details["InvokeMode"] != "RESPONSE_STREAM":
        raise ValueError(f"Check authentication and streaming in {region}")
    return region, {"Country": locations[region], "URL": details["FunctionUrl"]}


def main():
    if not os.environ.get("AWS_PROFILE"):
        raise SystemExit("Set AWS_PROFILE to the owner of the existing exits.")
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(locations)) as workers:
        exits = dict(workers.map(lookup, locations))
    save(exits)


if __name__ == "__main__":
    main()
