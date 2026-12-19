#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
: "${AWS_PROFILE:?Set AWS_PROFILE to your deployment profile}"
case "${1:-}" in
    plan|deploy|destroy) ;;
    *) echo 'Usage: bash deploy.sh plan|deploy|destroy' >&2; exit 2 ;;
esac
if [[ ! -f infra/terraform.tfvars ]]; then
    echo 'Copy infra/terraform.tfvars.example to infra/terraform.tfvars and set account_id and locations.' >&2
    exit 1
fi
export AWS_SDK_LOAD_CONFIG=1
directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -tags lambda.norpc -ldflags="-s -w" -o "$directory/bootstrap" ./cmd/exit
# Keep the archive hash stable when the binary hasn't changed.
(cd "$directory" && TZ=UTC touch -t 200001010000 bootstrap && TZ=UTC zip -q -X exit.zip bootstrap)
mv "$directory/exit.zip" infra/exit.zip
export TF_VAR_package_file=exit.zip
terraform -chdir=infra init -input=false -lockfile=readonly
case "$1" in
    plan) terraform -chdir=infra plan -input=false ;;
    deploy) terraform -chdir=infra apply ;;
    destroy) terraform -chdir=infra destroy ;;
esac
