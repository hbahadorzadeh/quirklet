#!/bin/sh
# Build a target archive from source; no private data/model downloads.
set -eu
cd "$(dirname "$0")/.."
version=${1:-v0.9.4}
os=${2:-$(go env GOOS)}
arch=${3:-$(go env GOARCH)}
case "$os/$arch" in darwin/arm64|darwin/amd64|linux/arm64|linux/amd64) ;; *) echo "Unsupported platform" >&2; exit 2;; esac
case "$version" in ""|*[!a-zA-Z0-9._-]*) echo "Invalid version" >&2; exit 2;; esac
name="quirklet-${version}-${os}-${arch}"
mkdir -p dist
dist="$(pwd)/dist"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
stage="$tmp/$name"
mkdir -p "$stage/models"
CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$stage/quirklet" ./cmd/quirklet
cp scripts/install.sh scripts/uninstall.sh scripts/setup-path.sh scripts/setup-completion.sh "$stage/"
cp release/models/manifest.json release/models/writer-primary.json release/models/writer-alternate.json "$stage/models/"
cp docs/INSTALL.md "$stage/README.md"
tar -czf "$dist/$name.tar.gz" -C "$tmp" "$name"
echo "$dist/$name.tar.gz"
