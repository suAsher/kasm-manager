#!/usr/bin/env bash
set -euo pipefail

profile="${1:-coverage.out}"
threshold="${GO_COVERAGE_THRESHOLD:-80.0}"

if [[ ! -f "${profile}" ]]; then
  echo "coverage profile not found: ${profile}" >&2
  exit 1
fi

if grep -q 'zz_generated' "${profile}"; then
  echo "coverage profile includes generated files; exclude zz_generated.* at profile-generation time" >&2
  exit 1
fi

coverage="$(go tool cover -func="${profile}" | awk '/^total:/ { gsub("%", "", $3); print $3 }')"
if [[ -z "${coverage}" ]]; then
  echo "could not read total coverage from ${profile}" >&2
  exit 1
fi

awk -v coverage="${coverage}" -v threshold="${threshold}" 'BEGIN {
  if ((coverage + 0) < (threshold + 0)) {
    printf "go coverage %.1f%% is below required %.1f%%\n", coverage, threshold > "/dev/stderr"
    exit 1
  }
  printf "go coverage %.1f%% meets required %.1f%%\n", coverage, threshold
}'
