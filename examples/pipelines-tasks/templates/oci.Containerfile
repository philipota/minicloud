# Generic OCI build fallback: replace this Containerfile with a controlled
# multi-stage, non-root image contract ($PORT and GET /healthz).
FROM docker.io/library/alpine:3.22@sha256:9db2934886712d877c932e07249c75a59e6ca27adfbccc05261987a17bef2d63 AS runtime
ARG PORT=8080
ENV PORT=${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
RUN addgroup -S -g 10001 minicloud && adduser -S -D -H -u 10001 -G minicloud minicloud
USER 10001:10001
EXPOSE ${PORT}
CMD ["sh", "-c", "echo 'replace templates/oci.Containerfile' >&2; exit 1"]
