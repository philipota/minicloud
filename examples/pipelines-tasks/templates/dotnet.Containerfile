# Multi-stage non-root ASP.NET Core runtime.
FROM mcr.microsoft.com/dotnet/sdk:9.0@sha256:a7fb5b71681767dd094e6ddddb37a17bceaf08db27e6033a9945ef071afc5a76 AS builder
WORKDIR /src
COPY . .
RUN dotnet publish -c Release -o /out --self-contained false

FROM mcr.microsoft.com/dotnet/aspnet:9.0@sha256:a60942190e73c283ebb767e76f847ec2a442a6d31795f9d335aa939557555249 AS runtime
ARG PORT=8080
ENV PORT=${PORT} ASPNETCORE_URLS=http://0.0.0.0:${PORT} SSL_CERT_FILE=/etc/minicloud/ca/trust-bundle.pem
WORKDIR /app
COPY --from=builder /out ./
RUN groupadd --system --gid 10001 minicloud && useradd --system --uid 10001 --gid minicloud --home-dir /app minicloud && chown -R 10001:10001 /app
USER 10001:10001
EXPOSE ${PORT}
# ASP.NET Core app must expose GET /healthz.
ENTRYPOINT ["sh", "-c", "exec dotnet /app/app.dll"]
