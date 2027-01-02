# Multi-stage non-root runtime for Rust (axum/actix).
FROM docker.io/library/rust:1.86-slim@sha256:a044f7ab9a762f95be2ee7eb2c49e4d4a4ec60011210de9f7da01d552cae3a55 AS builder
WORKDIR /src
COPY . .
RUN cargo build --release --locked

FROM gcr.io/distroless/cc-debian12@sha256:6dc8478fd8e790ae427aeff51e588573dec83b13adb7e5d10505a717927009b5 AS runtime
ARG PORT=8080
ENV PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
COPY --from=builder /src/target/release/ /app/
USER 65532:65532
EXPOSE ${PORT}
# Replace /app/<binary> with the release binary name.
ENTRYPOINT ["/app/app"]
