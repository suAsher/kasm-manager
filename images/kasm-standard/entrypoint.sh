#!/usr/bin/env bash
set -Eeuo pipefail

SUPERVISOR_CONFIG="${SUPERVISOR_CONFIG:-/etc/supervisor/conf.d/kasm-standard.conf}"

if [[ ! -x /dockerstartup/vnc_startup.sh ]]; then
  echo "upstream Kasm startup script is missing or not executable: /dockerstartup/vnc_startup.sh" >&2
  exit 127
fi

exec /usr/bin/supervisord -c "${SUPERVISOR_CONFIG}"
