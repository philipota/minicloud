#!/bin/sh
# Initialisation PostgreSQL : rôles et bases dédiés. Les mots de passe viennent
# de l'environnement (EnvironmentFile Postgres, fichier local 0600 hors Git).
set -eu

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE authelia LOGIN PASSWORD '$POSTGRES_AUTHELIA_PASSWORD';
CREATE DATABASE authelia OWNER authelia;
CREATE ROLE forgejo LOGIN PASSWORD '$POSTGRES_FORGEJO_PASSWORD';
CREATE DATABASE forgejo OWNER forgejo;
CREATE ROLE vaultwarden LOGIN PASSWORD '$POSTGRES_VAULTWARDEN_PASSWORD';
CREATE DATABASE vaultwarden OWNER vaultwarden;
CREATE ROLE syncin LOGIN PASSWORD '$POSTGRES_SYNCIN_PASSWORD';
CREATE DATABASE syncin OWNER syncin;
CREATE ROLE gotify LOGIN PASSWORD '$POSTGRES_GOTIFY_PASSWORD';
CREATE DATABASE gotify OWNER gotify;
CREATE ROLE vwsecrets LOGIN PASSWORD '$POSTGRES_VWSECRETS_PASSWORD';
CREATE DATABASE vwsecrets OWNER vwsecrets;
SQL
