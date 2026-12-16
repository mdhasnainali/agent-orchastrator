#!/bin/sh
# Build the release files into dist/: one orch_<os>_<arch>.tar.gz per target, plus checksums.txt.
# Usage: scripts/build-release.sh v1.2.0
set -eu
version=${1:?usage: scripts/build-release.sh <version tag, like v1.2.0>}
cd "$(dirname "$0")/.."
rm -rf dist
mkdir -p dist/tmp
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${target%/*}
	arch=${target#*/}
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o dist/tmp/orch ./cmd/orch
	tar -czf "dist/orch_${os}_${arch}.tar.gz" -C dist/tmp orch
done
rm -rf dist/tmp
cd dist
if command -v sha256sum >/dev/null; then sha256sum ./*.tar.gz; else shasum -a 256 ./*.tar.gz; fi | sed 's| \./| |' >checksums.txt
cat checksums.txt
