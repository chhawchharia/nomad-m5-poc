#!/bin/sh
# Build the two executables and a self-contained offline diagnostic archive.
set -eu
cd "$(dirname "$0")/.."
test "$(uname -sm)" = "Darwin arm64" || { echo "Use an Apple Silicon Mac" >&2; exit 1; }
export CGO_ENABLED=1 GOARCH=arm64 GOOS=darwin
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.26.12}"
# Do not inherit the builder's macOS version as the minimum host version.
export MACOSX_DEPLOYMENT_TARGET=15.0
export CGO_CFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_LDFLAGS="$CGO_CFLAGS"
out=bin/m5
mkdir -p "$out"
rev=$(git rev-parse HEAD)
if ! git diff --quiet HEAD; then rev="$rev-dirty"; fi
pkg=github.com/hashicorp/nomad/version
go build -mod=readonly -trimpath -tags=ui,codegen_generated,release,netcgo -ldflags="-X $pkg.VersionMetadata=m5poc.4 -X $pkg.GitCommit=$rev" -o "$out/nomad" .
go build -mod=readonly -trimpath -o "$out/cpucheck" ./m5/cpucheck
cp m5/check-mac.sh "$out/"
cp LICENSE "$out/LICENSE-Nomad"
cp -f "$(go list -mod=readonly -m -f '{{.Dir}}' github.com/shoenig/go-m1cpu)/LICENSE" "$out/LICENSE-go-m1cpu"
cd "$out"
for tool in nomad cpucheck; do
    codesign --verify "$tool"
    test "$(otool -l "$tool" | awk '$1=="minos" {print $2; exit}')" = "$MACOSX_DEPLOYMENT_TARGET"
done
shasum -a 256 nomad cpucheck > SHA256SUMS
./check-mac.sh
COPYFILE_DISABLE=1 tar czf ../nomad-1.6.2-m5poc.4-darwin-arm64.tar.gz nomad cpucheck check-mac.sh SHA256SUMS LICENSE-Nomad LICENSE-go-m1cpu
