"""Generate a daemon config from REGION COUNTRY URL triples."""
import json
import os
import sys

arguments = sys.argv[1:]
if not arguments or len(arguments) % 3:
    sys.exit("Usage: python3 configure.py REGION COUNTRY URL [REGION COUNTRY URL ...]")
exits = {}
for index in range(0, len(arguments), 3):
    region, country, url = arguments[index:index + 3]
    if region in exits:
        sys.exit("Duplicate region " + region)
    exits[region] = {"Country": country, "URL": url}
json.dump({"UID": os.getuid(), "IdleMinutes": 15, "Exits": exits}, sys.stdout, indent=2)
print()
