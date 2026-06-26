FROM caddy:2.10-alpine

RUN mkdir -p /home/kasm-user /srv \
  && chmod 0777 /home/kasm-user \
  && printf '%s\n' \
    '<!doctype html>' \
    '<title>Fake Kasm</title>' \
    '<h1>Fake Kasm HTTPS workspace</h1>' \
    '<p>This fixture intentionally has no graphical environment.</p>' \
    > /srv/index.html \
  && printf '%s\n' \
    ':6901 {' \
    '  tls internal' \
    '  root * /srv' \
    '  respond /healthz "ok" 200' \
    '  file_server' \
    '}' \
    > /etc/caddy/Caddyfile

EXPOSE 6901

HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD test ! -f /tmp/fake-kasm-unhealthy \
    && wget --no-check-certificate -qO- https://127.0.0.1:6901/healthz | grep -q ok
