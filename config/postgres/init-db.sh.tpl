#!/bin/sh
# Initialisation PostgreSQL : rôles et bases dédiés. Les mots de passe sont lus
# depuis /run/secrets (Podman secrets), jamais écrits dans le dépôt.
set -eu

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE authelia LOGIN PASSWORD '$(cat /run/secrets/postgres_authelia_password)';
CREATE DATABASE authelia OWNER authelia;
CREATE ROLE forgejo LOGIN PASSWORD '$(cat /run/secrets/postgres_forgejo_password)';
CREATE DATABASE forgejo OWNER forgejo;
CREATE ROLE vaultwarden LOGIN PASSWORD '$(cat /run/secrets/postgres_vaultwarden_password)';
CREATE DATABASE vaultwarden OWNER vaultwarden;
CREATE ROLE syncin LOGIN PASSWORD '$(cat /run/secrets/postgres_syncin_password)';
CREATE DATABASE syncin OWNER syncin;
CREATE ROLE gotify LOGIN PASSWORD '$(cat /run/secrets/postgres_gotify_password)';
CREATE DATABASE gotify OWNER gotify;
CREATE ROLE lavinmq LOGIN PASSWORD '$(cat /run/secrets/postgres_lavinmq_password)';
CREATE DATABASE lavinmq OWNER lavinmq;
CREATE ROLE vwsecrets LOGIN PASSWORD '$(cat /run/secrets/postgres_vaultwarden_secrets_api_password)';
CREATE DATABASE vwsecrets OWNER vwsecrets;
SQL
