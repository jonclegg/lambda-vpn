#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
repository=${1:?Provide the image repository without a tag}
directory=$(mktemp -d)
trap 'rm -rf "$directory"' EXIT

GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags="-s -w" -o "$directory/googleexit" ./cmd/googleexit
chmod 0555 "$directory/googleexit"
TZ=UTC touch -t 200001010000 "$directory/googleexit"
digest=$(shasum -a 256 "$directory/googleexit" | cut -d' ' -f1)
COPYFILE_DISABLE=1 tar -cf "$directory/layer.tar" -C "$directory" googleexit
crane append -f "$directory/layer.tar" -t "$repository:base-$digest" >&2
crane mutate "$repository:base-$digest" --set-platform linux/amd64 \
    --entrypoint /googleexit --user 65532:65532 -t "$repository:$digest" >&2
manifest=$(crane digest "$repository:$digest")
echo "$repository@$manifest"
