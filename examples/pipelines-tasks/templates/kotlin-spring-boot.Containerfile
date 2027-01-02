# Multi-stage non-root JVM runtime for Kotlin Spring Boot (executable bootJar).
FROM docker.io/library/gradle:8.14-jdk21@sha256:dfb5e7e2a5061417dd7abc52ec04dc15837cecae227a84259bb0cd2f911d95e7 AS builder
WORKDIR /src
COPY . .
RUN gradle --no-daemon -q bootJar -x test
RUN mkdir -p /out && jar_file="$(find build/libs -maxdepth 1 -name '*.jar' ! -name '*-plain.jar' | head -n1)" && test -n "$jar_file" && cp "$jar_file" /out/app.jar

FROM docker.io/library/eclipse-temurin:21-jre@sha256:aefbdc418c9bc16e06e91394d74dfd3bb2084a59b9e6c0f4e2a87beff5d5cc0e AS runtime
ARG PORT=8080
ENV PORT=${PORT} SERVER_PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /out/app.jar /app/app.jar
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
ENTRYPOINT ["sh", "-c", "exec java -jar /app/app.jar --server.port=${PORT:-8080}"]
