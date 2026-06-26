# Standard Kasm image contract

The standard Kasm image wraps the pinned upstream Chromium image with a small
process-supervision layer. It is intended for `healthMode: Standard`
workspaces.

## Base image

The overlay is based on:

`harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2`

## Process model

- `tini` is PID 1.
- `supervisord` is started by `/opt/kasm/bin/entrypoint.sh`.
- Supervisor runs one managed program: `kasm-session`.
- `kasm-session` executes the upstream `/dockerstartup/vnc_startup.sh`
  through `/opt/kasm/bin/session-runner.sh`.
- `session-runner.sh` starts the upstream process in its own process group
  when `setsid` is available, traps `TERM` and `INT`, forwards them to the
  upstream process group, and waits for shutdown.

This keeps VNC/noVNC from becoming the container init process and allows
Supervisor to restart unexpected child-session failures inside the container.

## Supervisor policy

The standard configuration uses:

- `autorestart=unexpected`
- `startretries=5`
- `startsecs=10`
- `stopasgroup=true`
- `killasgroup=true`
- stdout and stderr logs routed to container stdout/stderr

## Health contract

`/opt/kasm/bin/healthcheck.sh` fails unless all of the following are true:

1. `supervisorctl status` returns at least one program and every reported
   program is `RUNNING`.
2. The process list contains a VNC process matching
   `Xvnc|Xtigervnc|x11vnc|kasmvncserver`.
3. The process list contains a WebSocket/noVNC process matching
   `websockify|kasmvncserver`.
4. `curl -kfsS https://127.0.0.1:6901/` succeeds.

The script supports test fixtures:

- `SUPERVISORCTL_FIXTURE=/path/to/status.txt`
- `PROCESS_LIST_FIXTURE=/path/to/processes.txt`
- `HTTPS_CHECK_FIXTURE=ok|fail`

These are test hooks only. Production containers use `supervisorctl`, `pgrep`,
and local HTTPS directly.

## Kubernetes probe usage

Recommended defaults:

- `startupProbe`: run `/opt/kasm/bin/healthcheck.sh` with a generous initial
  window for desktop startup.
- `readinessProbe`: run the same script so traffic is routed only when the
  Kasm web UI is available.
- `livenessProbe`: run the same script so persistent internal failure causes
  kubelet to restart the container.

Custom images that do not use this contract should stay on
`healthMode: Compatible`, where the platform can only validate port or HTTPS
availability.
