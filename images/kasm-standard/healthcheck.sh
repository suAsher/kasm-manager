#!/usr/bin/env bash
set -Eeuo pipefail

SUPERVISORCTL="${SUPERVISORCTL:-supervisorctl}"
SUPERVISOR_SERVER="${SUPERVISOR_SERVER:-unix:///tmp/supervisor.sock}"
HTTPS_URL="${HTTPS_URL:-https://127.0.0.1:6901/}"
VNC_PROCESS_PATTERN="${VNC_PROCESS_PATTERN:-Xvnc|Xtigervnc|x11vnc|kasmvncserver}"
WEBSOCKET_PROCESS_PATTERN="${WEBSOCKET_PROCESS_PATTERN:-websockify|kasmvncserver}"

supervisor_status() {
  if [[ -n "${SUPERVISORCTL_FIXTURE:-}" ]]; then
    cat "${SUPERVISORCTL_FIXTURE}"
    return
  fi
  "${SUPERVISORCTL}" -s "${SUPERVISOR_SERVER}" status
}

process_list() {
  if [[ -n "${PROCESS_LIST_FIXTURE:-}" ]]; then
    cat "${PROCESS_LIST_FIXTURE}"
    return
  fi
  if [[ -n "${SUPERVISORCTL_FIXTURE:-}" ]]; then
    cat "${SUPERVISORCTL_FIXTURE}"
    return
  fi
  pgrep -fa "${VNC_PROCESS_PATTERN}|${WEBSOCKET_PROCESS_PATTERN}" || true
}

require_supervisor_running() {
  local status="$1"
  awk '
    NF > 0 {
      seen = 1
      if ($2 != "RUNNING") {
        exit 2
      }
    }
    END {
      if (!seen) {
        exit 3
      }
    }
  ' <<<"${status}"
}

require_process() {
  local process_output="$1"
  local pattern="$2"
  if ! grep -Eiq "${pattern}" <<<"${process_output}"; then
    echo "required process not found: ${pattern}" >&2
    return 1
  fi
}

require_https() {
  case "${HTTPS_CHECK_FIXTURE:-}" in
    ok)
      return 0
      ;;
    fail)
      return 1
      ;;
  esac
  curl -kfsS "${HTTPS_URL}" >/dev/null
}

status="$(supervisor_status)"
require_supervisor_running "${status}"

processes="$(process_list)"
require_process "${processes}" "${VNC_PROCESS_PATTERN}"
require_process "${processes}" "${WEBSOCKET_PROCESS_PATTERN}"

require_https
