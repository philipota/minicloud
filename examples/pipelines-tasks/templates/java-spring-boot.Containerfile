# Multi-stage non-root JRE runtime for Spring Boot.
FROM docker.io/library/maven:3.9-eclipse-temurin-21@sha256:80034909d9a9f0b89d3d2c583f07f3b7650309bc4e6b886ad5b860b9e1bfa439 AS builder
WORKDIR /src
COPY pom.xml ./
RUN mvn -B -q dependency:go-offline || true
COPY . .
RUN mvn -B -q -DskipTests package

FROM docker.io/library/eclipse-temurin:21-jre@sha256:aefbdc418c9bc16e06e91394d74dfd3bb2084a59b9e6c0f4e2a87beff5d5cc0e AS runtime
ARG PORT=8080
ENV PORT=${PORT} SERVER_PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /src/target/*.jar /app/app.jar
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# Normalize Spring Boot to $PORT and /healthz (see README).
ENTRYPOINT ["sh", "-c", "exec java -jar /app/app.jar --server.port=${PORT:-8080}"]
