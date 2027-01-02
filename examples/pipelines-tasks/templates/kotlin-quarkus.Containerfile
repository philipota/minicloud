# Multi-stage non-root JVM runtime for Kotlin Quarkus fast-jar.
FROM docker.io/library/gradle:8.14-jdk21@sha256:dfb5e7e2a5061417dd7abc52ec04dc15837cecae227a84259bb0cd2f911d95e7 AS builder
WORKDIR /src
COPY . .
RUN gradle --no-daemon -q quarkusBuild -x test

FROM docker.io/library/eclipse-temurin:21-jre@sha256:aefbdc418c9bc16e06e91394d74dfd3bb2084a59b9e6c0f4e2a87beff5d5cc0e AS runtime
ARG PORT=8080
ENV PORT=${PORT} QUARKUS_HTTP_PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /src/build/quarkus-app/ /app/
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
ENTRYPOINT ["sh", "-c", "exec java -Dquarkus.http.port=${PORT:-8080} -jar /app/quarkus-run.jar"]
