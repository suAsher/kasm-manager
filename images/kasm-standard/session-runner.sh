#!/usr/bin/env bash
set -Eeuo pipefail

UPSTREAM_SESSION="${UPSTREAM_SESSION:-/dockerstartup/vnc_startup.sh}"
child_pid=""

forward_signal() {
  local signal="$1"
  if [[ -n "${child_pid}" ]] && kill -0 "${child_pid}" 2>/dev/null; then
    kill "-${signal}" "-${child_pid}" 2>/dev/null || kill "-${signal}" "${child_pid}" 2>/dev/null || true
    wait "${child_pid}" 2>/dev/null || true
  fi
  exit 0
}

trap 'forward_signal TERM' TERM
trap 'forward_signal INT' INT

if command -v setsid >/dev/null 2>&1; then
  setsid "${UPSTREAM_SESSION}" &
else
  "${UPSTREAM_SESSION}" &
fi
child_pid="$!"

wait "${child_pid}"
