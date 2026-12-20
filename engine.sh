#!/bin/sh
set -eu
case "${1:-$(uname -m)}" in
amd64|x86_64) arch=amd64; hash=add77c4b3a5b3998e8c3b5fc97f9b645052280ce6e2d65b1970e34f4f2bd1c7b ;;
arm64|aarch64) arch=arm64; hash=59d89f0b0ceff99731d7e39a16730db2f639a7e5d08f7415bd75f7fdecc1915d ;;
*) exit 1;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 "https://github.com/oneclickvirt/ecs/releases/download/v0.2.44/goecs_linux_$arch.zip" -o "$tmp/goecs.zip"
echo "$hash  $tmp/goecs.zip" | sha256sum -c -
unzip -q "$tmp/goecs.zip" -d "$tmp"
install -m755 "$tmp/goecs" ./goecs
