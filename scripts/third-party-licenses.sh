#!/usr/bin/env bash
# Writes the licence texts of all third-party Go modules linked into cmd/tamx.
# Usage: scripts/third-party-licenses.sh [output-file]   (default: THIRD_PARTY_LICENSES)
set -euo pipefail
export LC_ALL=C # stable sort order and glob matching
shopt -s nocaseglob nullglob

cd "$(dirname "$0")/.."
out="${1:-THIRD_PARTY_LICENSES}"
tmp="$(mktemp)"
trap 'rm -f "$tmp" "$out.part"' EXIT

# Non-standard-library, non-main modules in the build graph: path, version, directory.
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/tamx \
  | sort -u > "$tmp"

{
  echo "Third-party software included in tamx"
  echo "======================================"
  echo
  while read -r path version dir; do
    found=0
    for f in "$dir"/licen[cs]e* "$dir"/copying* "$dir"/notice* "$dir"/patents*; do
      [ -f "$f" ] || continue
      case "$(basename "$f" | tr '[:upper:]' '[:lower:]')" in
        patents*) ;;
        *) found=1 ;;
      esac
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
