#!/bin/sh
# Remakes internal/appbundle/blueslip.icns from tools/icon/main.go (macOS: sips, iconutil).
set -eu
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go run tools/icon/main.go "$tmp/icon.png"
set=$tmp/blueslip.iconset
mkdir "$set"
for s in 16 32 128 256 512; do
  sips -z $s $s "$tmp/icon.png" --out "$set/icon_${s}x${s}.png" >/dev/null
  d=$((s * 2))
  sips -z $d $d "$tmp/icon.png" --out "$set/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$set" -o internal/appbundle/blueslip.icns
echo "wrote internal/appbundle/blueslip.icns"
