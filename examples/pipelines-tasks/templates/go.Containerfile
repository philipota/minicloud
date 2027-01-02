# Multi-stage static non-root runtime for Go.
FROM docker.io/library/golang:1.24-alpine@sha256:757779acac4af1b349a20f357c7296097b4a0b89da4ad0e370b339060077282a AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download 2>/dev/null || true
COPY . .
ARG PORT=8080
ENV CGO_ENABLED=0 GOOS=linux
RUN go build -trimpath -ldflags="-s -w" -o /out/app ./...

FROM gcr.io/distroless/static-debian12@sha256:6d635b323e6ab633016668144d38e368e2894bd824500369151573225078ee03 AS runtime
ARG PORT=8080
ENV PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
COPY --from=builder /out/app /app
USER 65532:65532
EXPOSE ${PORT}
ENTRYPOINT ["/app"]
