# Multi-stage non-root JVM runtime for Kotlin (Ktor/Spring Boot/Quarkus).
FROM docker.io/library/gradle:8.14-jdk21@sha256:dfb5e7e2a5061417dd7abc52ec04dc15837cecae227a84259bb0cd2f911d95e7 AS builder
WORKDIR /src
COPY . .
RUN gradle --no-daemon -q build -x test

FROM docker.io/library/eclipse-temurin:21-jre@sha256:aefbdc418c9bc16e06e91394d74dfd3bb2084a59b9e6c0f4e2a87beff5d5cc0e AS runtime
ARG PORT=8080
ENV PORT=${PORT} SERVER_PORT=${PORT} QUARKUS_HTTP_PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /src/build/libs/*.jar /app/app.jar
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# Ktor/Spring Boot/Quarkus apps must read $PORT and expose GET /healthz.
ENTRYPOINT ["sh", "-c", "exec java -jar /app/app.jar"]
