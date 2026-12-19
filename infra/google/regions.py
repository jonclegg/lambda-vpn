"""Deploy or configure the same private Cloud Run service in several regions."""
import concurrent.futures
import os
import re
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from configure import save


locations = {
    "europe-north2": "Sweden",
    "europe-west2": "United Kingdom",
    "europe-west9": "France",
    "europe-west3": "Germany",
    "northamerica-northeast1": "Canada",
    "us-east4": "United States",
    "asia-northeast1": "Japan",
    "asia-southeast1": "Singapore",
    "australia-southeast1": "Australia",
}


def main(action, project, member, image, *regions):
    selected = regions or list(locations)
    if len(set(selected)) != len(selected) or set(selected) - locations.keys():
        sys.exit("Specify each supported region at most once.")
    cloud = ["gcloud", "--project=" + project]
    number = subprocess.check_output(
        cloud + ["projects", "describe", project, "--format=value(projectNumber)"], text=True
    ).strip()
    if not re.fullmatch("[0-9]+", number):
        sys.exit("Invalid Google project number.")

    if action == "configure":
        key = subprocess.check_output(
            cloud + ["secrets", "versions", "access", "1", "--secret=lambda-vpn-key",
                     "--account=" + member[5:]],
            env=dict(os.environ, CLOUDSDK_CORE_DISABLE_FILE_LOGGING="true"), text=True
        ).strip()
        if not re.fullmatch("[a-f0-9]{64}", key):
            sys.exit("Unexpected Google exit key format.")
        token = subprocess.check_output(
            cloud + ["auth", "print-identity-token", "--account=" + member[5:], "--quiet"],
            env=dict(os.environ, CLOUDSDK_CORE_DISABLE_FILE_LOGGING="true"), text=True
        ).strip()
        if not token or "\n" in token or "\r" in token:
            sys.exit("Invalid Google identity token.")

    def process(region):
        url = f"https://lambda-vpn-{number}.{region}.run.app"
        if action == "deploy":
            subprocess.run(cloud + [
                "run", "deploy", "lambda-vpn", "--region=" + region, "--image=" + image,
                f"--service-account=lambda-vpn@{project}.iam.gserviceaccount.com",
                "--set-secrets=VPN_KEY=lambda-vpn-key:1", "--execution-environment=gen2",
                "--invoker-iam-check", "--no-allow-unauthenticated", "--no-use-http2",
                "--timeout=3600s", "--min=0", "--max=2", "--cpu-throttling", "--cpu=1",
                "--memory=512Mi", "--quiet",
            ], check=True)
            subprocess.run(cloud + [
                "run", "services", "add-iam-policy-binding", "lambda-vpn", "--region=" + region,
                "--member=" + member, "--role=roles/run.invoker", "--quiet",
            ], check=True, stdout=subprocess.DEVNULL)
        status = subprocess.check_output([
            "curl", "-q", "--silent", "--show-error", "--max-time", "20",
            "--output", os.devnull, "--write-out", "%{http_code}", url + "/",
        ], text=True)
        if status != "403":
            raise RuntimeError(f"{region} anonymous access returned {status}, expected 403")
        if action == "configure":
            # The authenticated handler rejects a non-WebSocket request with 400.
            headers = f"Authorization: Bearer {token}\nOrigin: {url}\nX-VPN-Key: {key}\n"
            result = subprocess.check_output([
                "curl", "-q", "--silent", "--show-error", "--max-time", "20",
                "--header", "@-", "--output", os.devnull, "--write-out", "%{http_code}", url + "/vpn",
            ], input=headers, text=True)
            if result != "400":
                raise RuntimeError(f"{region} authenticated handshake check returned {result}, expected 400")
        print(region, url, "anonymous access denied", flush=True)
        return region, url

    with concurrent.futures.ThreadPoolExecutor(max_workers=len(selected)) as pool:
        urls = dict(pool.map(process, selected))
    if action == "configure":
        save({region: {"Country": locations[region], "URL": url, "Provider": "Google Cloud",
                       "GoogleKey": key} for region, url in urls.items()}, google=True)


if __name__ == "__main__":
    main(*sys.argv[1:])
