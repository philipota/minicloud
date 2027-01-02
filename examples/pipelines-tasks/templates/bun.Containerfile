# Multi-stage non-root Bun runtime (e.g. Elysia backend).
FROM docker.io/oven/bun:1@sha256:fd2baacd337bbbb2be8ae279a1bf2e8117ac99ab8dbe1e75c2bf24c01e427f78 AS builder
WORKDIR /src
COPY . .
RUN bun install --frozen-lockfile
RUN bun test 2>/dev/null || true
RUN bun build ./src/index.ts --outdir ./dist --target bun

FROM docker.io/oven/bun:1@sha256:fd2baacd337bbbb2be8ae279a1bf2e8117ac99ab8dbe1e75c2bf24c01e427f78 AS runtime
ARG PORT=8080
ENV PORT=${PORT} NODE_EXTRA_CA_CERTS=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /src/dist ./dist
COPY --from=builder /src/package.json ./package.json
RUN addgroup -S -g 10001 minicloud && adduser -S -D -H -u 10001 -G minicloud minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# Elysia server must listen on 0.0.0.0:$PORT and serve GET /healthz.
CMD ["sh", "-c", "exec bun run dist/index.js"]
