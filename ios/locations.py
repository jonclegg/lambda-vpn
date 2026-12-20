"""Build the public location list. Never copy the full Mac configuration."""
import json
from pathlib import Path
import sys


def locations(config):
    exits = config["Exits"]
    if not exits:
        raise ValueError("Configure at least one Mac VPN exit before building")
    return {region: {"country": entry["Country"], "provider": entry.get("Provider", "AWS"),
                     "url": entry["URL"]} for region, entry in exits.items()}


if __name__ == "__main__":
    source = Path.home() / "Library/Application Support/Lambda VPN/config.json"
    Path(sys.argv[1]).write_text(json.dumps(locations(json.loads(source.read_text())), sort_keys=True))
