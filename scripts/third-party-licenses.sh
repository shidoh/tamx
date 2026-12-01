#!/usr/bin/env bash
# Writes the licence texts of all third-party Go modules linked into cmd/tamx.
# Usage: scripts/third-party-licenses.sh [output-file]   (default: THIRD_PARTY_LICENSES)
set -euo pipefail

cd "$(dirname "$0")/.."
out="${1:-THIRD_PARTY_LICENSES}"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

# Non-standard-library, non-main modules in the build graph: path, version, directory.
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/tamx \
  | sort -u > "$tmp"

{
  echo "Third-party software included in tamx"
  echo "======================================"
  echo
  while read -r path version dir; do
    found=0
    for f in "$dir"/LICEN[CS]E* "$dir"/COPYING* "$dir"/NOTICE*; do
      [ -f "$f" ] || continue
      found=1
      echo "--------------------------------------------------------------------------------"
      echo "$path $version ($(basename "$f"))"
      echo "--------------------------------------------------------------------------------"
      cat "$f"
      echo
    done
    if [ "$found" -eq 0 ]; then
      echo "error: no licence file found for $path $version" >&2
      exit 1
    fi
  done < "$tmp"
} > "$out.part"
mv "$out.part" "$out"
echo "wrote $out ($(grep -c '^-----' "$out" | awk '{print $1/2}') licence files)" >&2
