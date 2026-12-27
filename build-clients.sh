#!/bin/sh
# Run before building the server. Never commit generated executables.
set -eu
cd "$(dirname "$0")"
export CGO_ENABLED=0
folder=internal/librespeed/bundle
mkdir -p "$folder"
for platform in windows/amd64 windows/arm64 linux/amd64 linux/arm64; do
 os=${platform%/*}
 arch=${platform#*/}
 dest=$folder/goecs-speedtest-$os-$arch
 if [ "$os" = windows ]; then dest=$dest.exe; fi
 GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$dest" ./cmd/goecs-speedtest
done
