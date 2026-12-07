#!/usr/bin/env bash
# Usage: check-coverage.sh <cover.out> <min-percent> <package-dir>...
#
# Reads a Go coverage profile (lines "file:range statements count"), sums
# the statements per package directory, and fails when a listed package is
# below the minimum statement coverage or has no line in the profile.
set -euo pipefail

profile=$1
min=$2
shift 2

module=$(go list -m)
status=0
for pkg in "$@"; do
  read -r total covered < <(awk -v prefix="${module}/${pkg}/" '
    NR > 1 && index($1, prefix) == 1 {
      file = $1; sub(/:.*/, "", file)
      rest = substr(file, length(prefix) + 1)
      if (index(rest, "/") > 0) next          # a sub-package
      total += $2
      if ($3 > 0) covered += $2
    }
    END { printf "%d %d\n", total, covered }' "$profile")
  if [ "$total" -eq 0 ]; then
    echo "FAIL ${pkg}: no statement in ${profile}"
    status=1
    continue
  fi
  pct=$(awk -v c="$covered" -v t="$total" 'BEGIN { printf "%.1f", 100 * c / t }')
  if awk -v p="$pct" -v m="$min" 'BEGIN { exit !(p < m) }'; then
    echo "FAIL ${pkg}: ${pct}% < ${min}%"
    status=1
  else
    echo "ok   ${pkg}: ${pct}%"
  fi
done
exit $status
