# Multi-stage non-root JVM runtime for Kotlin Ktor (Gradle application plugin).
FROM docker.io/library/gradle:8.14-jdk21@sha256:dfb5e7e2a5061417dd7abc52ec04dc15837cecae227a84259bb0cd2f911d95e7 AS builder
WORKDIR /src
COPY . .
RUN gradle --no-daemon -q installDist -x test && mkdir -p /out && cp -a build/install/*/. /out/

FROM docker.io/library/eclipse-temurin:21-jre@sha256:aefbdc418c9bc16e06e91394d74dfd3bb2084a59b9e6c0f4e2a87beff5d5cc0e AS runtime
ARG PORT=8080
ENV PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /out/ /app/
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# Ktor app must listen on 0.0.0.0:$PORT and expose GET /healthz.
ENTRYPOINT ["sh", "-c", "bin=\"$(find /app/bin -maxdepth 1 -type f ! -name '*.bat' | head -n1)\"; exec \"$bin\""]
