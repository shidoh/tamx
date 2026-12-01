#!/bin/sh
# Prints the CHANGELOG.md section of one version (without its heading).
# Usage: scripts/release-notes.sh v0.1.0 [CHANGELOG.md]
# Fails if the section is missing or empty, so a release cannot go out without notes.
set -eu
version="${1#v}"
file="${2:-CHANGELOG.md}"
notes=$(awk -v v="$version" '
  /^## \[/ { if (found) exit; if (index($0, "## [" v "]") == 1) { found = 1; next } }
  found && /^\[[^]]+\]: / { exit }
  found { print }
' "$file")
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
  echo "release-notes: no section for $version in $file" >&2
  exit 1
fi
printf '%s\n' "$notes"
