# Multi-stage non-root Next.js standalone runtime.
FROM docker.io/library/node:22-alpine@sha256:b68355f52e69a1401b0dfa53f8655f4fe906cf92729e6a5a4b25966de109c975 AS builder
WORKDIR /src
COPY package*.json ./
RUN npm ci || npm install
COPY . .
RUN npm run build

FROM docker.io/library/node:22-alpine@sha256:b68355f52e69a1401b0dfa53f8655f4fe906cf92729e6a5a4b25966de109c975 AS runtime
ARG PORT=8080
ENV PORT=${PORT} NODE_ENV=production NODE_EXTRA_CA_CERTS=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /src/.next/standalone ./
COPY --from=builder /src/.next/static ./.next/static
COPY --from=builder /src/public ./public
RUN addgroup -S -g 10001 minicloud && adduser -S -D -H -u 10001 -G minicloud minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
CMD ["sh", "-c", "exec node server.js"]
