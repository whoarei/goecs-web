#!/bin/sh
# Update this pin and both architecture checksums together. speedtest-backend
# includes the matching JS client and worker. No forked assets are installed.
set -eu
version=1.1.6
regions=6a53f6acfca7c3a5bdaa953cd1745fc7dc6b920f
v4=6521281ff8f6a9c03559cf8b140fc7d7e884e1d56fb439cc3e32dc533c8aea4e
v6=ff19d609aed160428dc1070af2a9bcd1ddefbb2e74704086f6da701e4ef586f4
case "${1:-$(uname -m)}" in
amd64|x86_64)
 arch=amd64
 archive=50b778d6ae582b1af9e8f8c4c8ce5f14878e645582691dbf54f659f093ac8cc5
 binary=b6f484aef51f9da526fa72877eb0bab773c0917a38f61b2a5699f75e5dd50d9c ;;
arm64|aarch64)
 arch=arm64
 archive=10c9119eb164838b6738a8d6c75e69c7cc8f7c1fafa9d1a2127dd066971ab4e8
 binary=41649fb1404462a5b976791fec606a36d59d1f6d75168b878fdc7c8b22e597a0 ;;
*) echo 'Unsupported architecture' >&2; exit 1 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
verify() { echo "$1  $2" | sha256sum -c - >/dev/null 2>&1; }
fetch() {
 curl -fsSL --proto '=https' --retry 3 --connect-timeout 20 --max-time 300 "$1" -o "$tmp/$2"
 verify "$3" "$tmp/$2" || { echo "$2 checksum mismatch" >&2; exit 1; }
}

if ! verify "$binary" speedtest-backend; then
 fetch "https://github.com/librespeed/speedtest-go/releases/download/v$version/speedtest-go_${version}_linux_$arch.tar.gz" backend.tar.gz "$archive"
 tar -xzf "$tmp/backend.tar.gz" -C "$tmp" speedtest-backend
 verify "$binary" "$tmp/speedtest-backend"
 install -m755 "$tmp/speedtest-backend" ./speedtest-backend
fi
for family in 4 6; do
 file=ip2region_v$family.xdb
 hash=$v4
 if [ "$family" = 6 ]; then hash=$v6; fi
 if ! verify "$hash" "$file"; then
  fetch "https://raw.githubusercontent.com/lionsoul2014/ip2region/$regions/data/$file" "$file" "$hash"
  install -m644 "$tmp/$file" "./$file"
 fi
done
echo "LibreSpeed v$version and ip2region verified ($arch)"
