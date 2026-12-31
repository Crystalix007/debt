#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

./bin/debt --version
./bin/debt scan . --format json > "$tmp/scan.json"
./bin/debt brief . --format json > "$tmp/brief.json"
echo "e2e smoke ok"
