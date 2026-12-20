#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
case "$PLATFORM_NAME" in
  iphoneos) target=arm64-apple-ios17.0 ;;
  iphonesimulator) target=arm64-apple-ios17.0-simulator ;;
  *) exit 1 ;;
esac
export GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC="$(xcrun --sdk "$PLATFORM_NAME" -f clang)"
export CGO_CFLAGS="-target $target -isysroot $(xcrun --sdk "$PLATFORM_NAME" --show-sdk-path)"
export CGO_LDFLAGS="$CGO_CFLAGS"
go build -buildmode=c-archive -o "$BUILT_PRODUCTS_DIR/libTunnel.a" ./ios/Core
