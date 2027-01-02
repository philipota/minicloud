# Multi-stage non-root runtime for Python (FastAPI/Flask/Django).
FROM docker.io/library/python:3.12-slim@sha256:c0f2c86bffc717a7b42cb53ff6022ff5f51f25f355ef496fca4b06b316e78fcd AS builder
WORKDIR /build
COPY requirements.txt* ./
RUN if [ -f requirements.txt ]; then pip install --no-cache-dir --prefix=/install -r requirements.txt; fi

FROM docker.io/library/python:3.12-slim@sha256:c0f2c86bffc717a7b42cb53ff6022ff5f51f25f355ef496fca4b06b316e78fcd AS runtime
ARG PORT=8080
ARG APP_MODULE=app:app
ENV PORT=${PORT} APP_MODULE=${APP_MODULE} PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /install /usr/local
COPY . .
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# The application must listen on 0.0.0.0:$PORT and serve GET /healthz.
CMD ["sh", "-c", "exec uvicorn ${APP_MODULE:-app:app} --host 0.0.0.0 --port ${PORT:-8080}"]
