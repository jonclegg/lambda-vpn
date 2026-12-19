"""Interactive first install of Lambda VPN from a source checkout."""
import os
import platform
import pwd
import re
import shutil
import subprocess
import sys
from pathlib import Path

from infra.google.regions import locations as google_locations
from locations import locations as aws_locations


def choose_countries():
    countries = sorted(set(aws_locations.values()) & set(google_locations.values()))
    for number, country in enumerate(countries, 1):
        print(f"{number}. {country}")
    selection = input("Enter country numbers separated by spaces, or all [Sweden] ").strip()
    if not selection:
        return ["Sweden"]
    if selection == "all":
        return countries
    numbers = selection.split()
    choices = {str(index): value for index, value in enumerate(countries, 1)}
    if len(numbers) != len(set(numbers)) or not set(numbers).issubset(choices):
        sys.exit("Choose each listed number at most once.")
    return [choices[number] for number in numbers]


def output(*command):
    return subprocess.check_output(command, text=True).strip()


def verified_identity(tool, *arguments):
    identity = output(tool, *arguments)
    home = pwd.getpwuid(os.getuid()).pw_dir
    environment = {"HOME": home, "PATH": "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"}
    installed = subprocess.check_output(
        [os.path.abspath(shutil.which(tool)), *arguments], env=environment, cwd=home, text=True,
    ).strip()
    if installed != identity:
        sys.exit(f"{tool} uses a different identity outside your shell. Check your login settings before deploying.")
    return identity


def setup():
    config = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    if any(path.exists() for path in (
        config, Path("/etc/lambda-vpn.json"), Path("/etc/stealthbox-vpn.json"),
        Path("/Applications/Lambda VPN.app"), Path("/var/run/lambda-vpn-routes.sock"), Path("/var/run/lambda-vpn.pf"),
    )):
        sys.exit("Existing VPN detected. Follow the update instructions in docs/setup.md.")
    provider = input("Choose aws, google or both ").strip().lower()
    if provider not in {"aws", "google", "both"}:
        sys.exit("Choose aws, google or both.")
    aws = provider in {"aws", "both"}
    google = provider in {"google", "both"}
    tools = ["go", "swift", "swiftc", "iconutil", "codesign"]
    if aws:
        tools.extend(["aws", "terraform", "zip"])
        if any(Path("infra").glob("*.tfvars*")) or any(Path("infra").glob("*.tfstate*")):
            sys.exit("Terraform settings or state already exist. Continue with docs/setup.md.")
    if google:
        tools.extend(["gcloud", "crane", "docker-credential-gcloud", "openssl"])
    missing = [tool for tool in tools if not shutil.which(tool)]
    if missing:
        sys.exit("Install these tools first (see docs/setup.md and docs/google.md) — " + ", ".join(missing))
    countries = choose_countries()
    if aws:
        profile = input("AWS profile to deploy and connect ").strip()
        if not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.@+=,:-]*", profile):
            sys.exit("Enter a valid AWS profile name.")
        os.environ["AWS_PROFILE"] = profile
        account = verified_identity("aws", "--profile", profile, "sts", "get-caller-identity", "--query", "Account", "--output", "text")
        if not re.fullmatch("[0-9]{12}", account):
            sys.exit("Could not verify the AWS account.")
        print(f"AWS account {account} using {profile}. Terraform will create IAM roles and policies, Lambda exits and logs.")
        print("Estimated Stockholm compute is $0.013 per connected hour.")
    if google:
        project = input("New billing-enabled Google Cloud project ID for this VPN ").strip()
        if not re.fullmatch("[a-z][a-z0-9-]{4,28}[a-z0-9]", project):
            sys.exit("Enter a valid project ID.")
        user = verified_identity("gcloud", "auth", "list", "--filter=status:ACTIVE", "--format=value(account)")
        if not re.fullmatch(r"[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+", user):
            sys.exit("Sign in to gcloud with the Google user who will run the VPN.")
        if output("gcloud", "billing", "projects", "describe", project, "--format=value(billingEnabled)") != "True":
            sys.exit("Enable billing on the Google project first.")
        print(f"Google Cloud project {project} using {user}. Setup enables APIs and creates a service account,")
        print("a secret, an image repository and private Cloud Run exits. This user can connect and read the key.")
        print("Estimated compute is $0.091 per connected hour.")
    print("Countries selected for each provider — " + ", ".join(countries))
    print("Regional rates vary. Data transfer, logs, images and secrets may cost extra.")
    print("Setup will install the menu app and a root service. Completed cloud changes remain if setup stops.")
    if input("Type deploy to continue ").strip() != "deploy":
        sys.exit("Canceled before deployment.")
    if aws:
        with Path("infra/terraform.tfvars").open("x") as settings:
            print(f'account_id = "{account}"', file=settings)
            print("locations = {", file=settings)
            for region, country in aws_locations.items():
                if country in countries:
                    print(f'  {region} = "{country}"', file=settings)
            print("}", file=settings)
        subprocess.run(["bash", "deploy.sh", "deploy"], check=True)
        subprocess.run([sys.executable, "configure.py", "--terraform"], check=True)
    if google:
        regions = [region for region, country in google_locations.items() if country in countries]
        for action in ("setup", "deploy", "configure"):
            command = ["bash", "infra/google/deploy.sh", action, project, user]
            if action != "setup":
                command.extend(regions)
            subprocess.run(command, check=True)
    subprocess.run(["bash", "macos/install.sh", str(config)], check=True)
    print("Lambda VPN is installed and off. Open VPN in the menu bar to connect.")


if __name__ == "__main__":
    if len(sys.argv) != 1 or not sys.stdin.isatty():
        sys.exit("Run python3 setup.py in a terminal.")
    if platform.system() != "Darwin" or platform.machine() != "arm64" or os.geteuid() == 0:
        sys.exit("Run as the login user on an Apple Silicon Mac.")
    os.chdir(Path(__file__).resolve().parent)
    try:
        setup()
    except subprocess.CalledProcessError as error:
        sys.exit(f"Setup stopped. {error.cmd[0]} exited with code {error.returncode}. See docs/setup.md and docs/google.md before retrying.")
    except (EOFError, KeyboardInterrupt):
        sys.exit("Stopped. Any resources already created remain in your account.")
