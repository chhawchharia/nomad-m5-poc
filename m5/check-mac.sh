#!/bin/sh
# Offline check only. Does not start an agent or read the installed agent config.
set -eu
cd "$(dirname "$0")"
shasum -a 256 -c SHA256SUMS
./nomad version
./cpucheck
