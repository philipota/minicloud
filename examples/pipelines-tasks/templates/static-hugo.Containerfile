# Multi-stage non-root Caddy runtime for Hugo static sites.
FROM ghcr.io/gohugoio/hugo:v0.174.0@sha256:1fc4ed8bcea9bded61894cfa1438c7b726bdcf03fa9202596b2e677a28d7df75 AS builder
WORKDIR /project
COPY . .
RUN hugo --minify --panicOnWarning --noBuildLock --cacheDir /tmp/hugo-cache --source /project --destination /tmp/public

FROM docker.io/library/caddy:2.9-alpine@sha256:cf1bd22f2415bc99b785ece1df2c49d32985ac4ac42d84df335be17350593693 AS runtime
ARG PORT=8080
ARG SPA=true
ENV PORT=${PORT} SPA=${SPA} XDG_CONFIG_HOME=/config XDG_DATA_HOME=/data SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
COPY --from=builder /tmp/public /srv
COPY Caddyfile /etc/caddy/Caddyfile
RUN addgroup -S -g 10001 minicloud && adduser -S -D -H -u 10001 -G minicloud minicloud && mkdir -p /config /data && chown -R 10001:10001 /srv /config /data /etc/caddy
USER 10001:10001
EXPOSE ${PORT}
ENTRYPOINT ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
