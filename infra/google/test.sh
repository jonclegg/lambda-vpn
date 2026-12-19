#!/bin/bash
# Exercise both deployment phases against a local registry and a stub Google CLI.
set -euo pipefail
cd "$(dirname "$0")/../.."
directory=$(mktemp -d)
crane registry serve --address 127.0.0.1:0 >"$directory/log" 2>&1 &
registry=$!
trap 'kill "$registry"; wait "$registry" 2>/dev/null || :; rm -rf "$directory"' EXIT
for _ in {1..50}; do
    port=$(awk '/serving on port/ {print $NF}' "$directory/log")
    if [[ -n "$port" ]]; then break; fi
    sleep 0.1
done
export TEST_REGISTRY="127.0.0.1:${port:?registry did not start}"
export TEST_DIRECTORY="$directory"
export CRANE
CRANE=$(command -v crane)
cat > "$directory/crane" <<'STUB'
#!/bin/bash
set -eu
arguments=()
for argument in "$@"; do
    arguments+=("${argument//europe-north2-docker.pkg.dev/$TEST_REGISTRY}")
done
exec "$CRANE" "${arguments[@]}"
STUB
cat > "$directory/gcloud" <<'STUB'
#!/bin/bash
set -eu
[[ "$1" == --project=test-project ]]
shift
echo "$*" >> "$TEST_DIRECTORY/commands"
case "$*" in
    'secrets create '*) [[ $(cat) =~ ^[a-f0-9]{64}$ ]] ;;
    'secrets versions access '*) printf '%064d' 1 ;;
    'auth print-identity-token '*) echo test-token ;;
    'projects describe '*) echo 123456789 ;;
esac
STUB
printf '#!/bin/bash\nexit 1\n' > "$directory/docker-credential-gcloud"
cat > "$directory/curl" <<'STUB'
#!/bin/bash
if [[ $* == *"--header @-"* ]]; then
    grep -q "Authorization: Bearer test-token" || exit 1
    printf '%s' "${AUTH_CODE:-400}"
else
    printf '%s' "${TEST_CODE:-403}"
fi
STUB
chmod 700 "$directory"/{crane,gcloud,docker-credential-gcloud,curl}
export PATH="$directory:$PATH" GOPROXY=off DOCKER_CONFIG="$directory"
bash infra/google/deploy.sh setup test-project user@example.com
bash infra/google/deploy.sh grant test-project user@example.com
[[ $(grep -c '^secrets create ' "$directory/commands") == 1 ]]
[[ $(grep -c '^secrets add-iam-policy-binding ' "$directory/commands") == 4 ]]
url=$(bash infra/google/deploy.sh deploy test-project user@example.com)
[[ $(grep -c 'anonymous access denied' <<< "$url") == 9 ]]
[[ $(grep -c '^run deploy ' "$directory/commands") == 9 ]]
[[ $(grep -c '^run services add-iam-policy-binding ' "$directory/commands") == 9 ]]
if HOME="$directory" TEST_CODE=404 bash infra/google/deploy.sh configure test-project user@example.com >/dev/null 2>&1; then
    exit 1
fi
if HOME="$directory" AUTH_CODE=403 bash infra/google/deploy.sh configure test-project user@example.com >/dev/null 2>&1; then
    exit 1
fi
[[ ! -e "$directory/Library" ]]
HOME="$directory" bash infra/google/deploy.sh configure test-project user@example.com
python3 - "$directory/Library/Application Support/Lambda VPN/config.json" <<'PY'
import json, sys
with open(sys.argv[1]) as config:
    exits = json.load(config)["Exits"]
assert len(exits) == 9
assert exits["northamerica-northeast1"]["Country"] == "Canada"
for region, item in exits.items():
    assert item["URL"] == f"https://lambda-vpn-123456789.{region}.run.app"
    assert item["GoogleKey"] == "1".zfill(64)
PY
grep -q 'run deploy .*--set-secrets=VPN_KEY=lambda-vpn-key:1 .*--invoker-iam-check --no-allow-unauthenticated .*--timeout=3600s --min=0' "$directory/commands"
grep -q 'run services add-iam-policy-binding .*--member=user:user@example.com --role=roles/run.invoker' "$directory/commands"
image=$(sed -n 's/.*--image=\([^ ]*\).*/\1/p' "$directory/commands" | sort -u)
crane config "$image" | python3 -c '
import json, sys
image = json.load(sys.stdin)
assert (image["os"], image["architecture"]) == ("linux", "amd64")
assert image["config"]["User"] == "65532:65532"
assert image["config"]["Entrypoint"] == ["/googleexit"]
'
