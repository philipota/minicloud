# Multi-stage non-root Caddy runtime for static sites and SPAs.
FROM docker.io/library/node:22-alpine@sha256:b68355f52e69a1401b0dfa53f8655f4fe906cf92729e6a5a4b25966de109c975 AS builder
WORKDIR /src
COPY package*.json ./
RUN npm ci || npm install
COPY . .
RUN npm run build --if-present

FROM docker.io/library/caddy:2.9-alpine@sha256:cf1bd22f2415bc99b785ece1df2c49d32985ac4ac42d84df335be17350593693 AS runtime
ARG PORT=8080
ARG SPA=true
ENV PORT=${PORT} SPA=${SPA} XDG_CONFIG_HOME=/config XDG_DATA_HOME=/data SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
COPY --from=builder /src/dist /srv
COPY Caddyfile /etc/caddy/Caddyfile
RUN addgroup -S -g 10001 minicloud && adduser -S -D -H -u 10001 -G minicloud minicloud && mkdir -p /config /data && chown -R 10001:10001 /srv /config /data /etc/caddy
USER 10001:10001
EXPOSE ${PORT}
ENTRYPOINT ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
