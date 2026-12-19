#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."

if [[ $# -lt 3 || ! $1 =~ ^(setup|grant|deploy|configure)$ || ! $2 =~ ^[a-z][a-z0-9-]{4,28}[a-z0-9]$ || ! $3 =~ ^[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+$ ]]; then
    echo 'Usage: bash infra/google/deploy.sh setup|grant|deploy|configure PROJECT_ID USER_EMAIL [REGION ...]' >&2
    exit 2
fi

project=$2
member="user:$3"
region=europe-north2
service=lambda-vpn
account="$service@$project.iam.gserviceaccount.com"
secret=lambda-vpn-key

cloud() {
    gcloud --project="$project" "$@"
}

if [[ $1 == setup ]]; then
    cloud services enable run.googleapis.com artifactregistry.googleapis.com \
        iam.googleapis.com secretmanager.googleapis.com
    cloud artifacts repositories create "$service" --repository-format=docker --location="$region"
    cloud iam service-accounts create "$service" --display-name='Lambda VPN exit'
    openssl rand -hex 32 | tr -d '\n' | cloud secrets create "$secret" \
        --replication-policy=automatic --data-file=-
fi

if [[ $1 == setup || $1 == grant ]]; then
    cloud secrets add-iam-policy-binding "$secret" --member="serviceAccount:$account" \
        --role=roles/secretmanager.secretAccessor
    cloud secrets add-iam-policy-binding "$secret" --member="$member" \
        --role=roles/secretmanager.secretAccessor
    exit
fi

if [[ $1 == configure ]]; then
    exec python3 infra/google/regions.py "$1" "$project" "$member" "" "${@:4}"
fi

directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT
export DOCKER_CONFIG="$directory"
registry="$region-docker.pkg.dev"
printf '{"credHelpers":{"%s":"gcloud"}}\n' "$registry" > "$directory/config.json"
command -v docker-credential-gcloud >/dev/null || { echo 'Install the gcloud credential helper.' >&2; exit 1; }
image=$(bash infra/google/image.sh "$registry/$project/$service/exit")
python3 infra/google/regions.py "$1" "$project" "$member" "$image" "${@:4}"
