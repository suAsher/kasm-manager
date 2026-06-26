FROM harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2

USER root

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        procps \
        supervisor \
        tini \
        util-linux \
    && rm -rf /var/lib/apt/lists/*

COPY supervisord.conf /etc/supervisor/conf.d/kasm-standard.conf
COPY entrypoint.sh healthcheck.sh session-runner.sh /opt/kasm/bin/

RUN chmod 0755 /opt/kasm/bin/entrypoint.sh \
    /opt/kasm/bin/healthcheck.sh \
    /opt/kasm/bin/session-runner.sh

EXPOSE 6901

HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 \
  CMD ["/opt/kasm/bin/healthcheck.sh"]

ENTRYPOINT ["/usr/bin/tini","--","/opt/kasm/bin/entrypoint.sh"]
