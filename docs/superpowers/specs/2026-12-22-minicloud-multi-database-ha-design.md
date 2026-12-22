# MiniCloud — bases du control plane multi-moteurs et HA

Date : 2026-12-22

## Objectif

Rendre le control plane MiniCloud compatible avec six modes choisis à
l'installation, sans SQL brut dans le code applicatif (Ent uniquement) :

1. `sqlite` — SQLite WAL local partagé par plusieurs processus MiniCloud sur
   le même hôte (pas de stockage réseau).
2. `mariadb-external` — serveur/cluster MariaDB existant.
3. `postgresql-external` — serveur/cluster PostgreSQL existant.
4. `tidb-external` — cluster TiDB existant (protocole MySQL, dialecte Ent
   MySQL, sans particularités SQLite/PostgreSQL).
5. `mariadb` — MariaDB managé localement par MiniCloud.
6. `postgresql` — PostgreSQL managé localement par MiniCloud.

## Décisions

- Les modes locaux (`sqlite`, `mariadb`, `postgresql`) sont mono-hôte.
  MiniCloud gère entièrement les modes `mariadb` et `postgresql` : service
  OCI/systemd dédié, volume sous le répertoire d'état, port loopback dédié,
  identifiants générés, healthcheck, sauvegarde/restauration et cycle de vie
  install/update/rollback/status.
- La vraie HA multi-hôtes est portée par les modes externes : plusieurs
  instances `cloudd` partagent la base externe HA ; PostgreSQL externe est la
  référence, MariaDB externe (Galera/MaxScale ou équivalent) et TiDB externe
  sont supportés.
- Tous les états nécessaires au multi-nœuds sont persistés via Ent :
  sessions web, flux OIDC/PKCE, flux de connexion intégrée, codes
  d'autorisation IdP, défis MFA, limiteurs de tentatives, verrous/leases de
  leader et jetons de setup à usage unique.
- Le contrôleur et le traitement des opérations utilisent un bail de leader
  en base (lease renouvelé, reprise après expiration). Les opérations sont
  réclamées atomiquement avant exécution.
- Les clés de signature IdP sont partagées via la base (chiffrées avec la clé
  maîtresse). En multi-hôtes, `secrets.key` doit être injecté de façon
  identique sur chaque nœud (fichier secret monté ou gestionnaire de secrets).
- Les sauvegardes/restauration des bases externes ou managées utilisent un
  export logique portable via Ent (et s'appuient sur les sauvegardes/PITR
  natifs du cluster externe pour la HA). SQLite conserve son snapshot en ligne.
- TiDB externe utilise le driver MySQL et le dialecte MySQL d'Ent ; les
  schémas évitent les clés étrangères, triggers et procédures stockées, avec
  des index compatibles MySQL/MariaDB/TiDB.

## Limites assumées

- Une base managée locale ne survit pas à la panne de l'hôte.
- La HA du control plane ne déplace pas automatiquement les workloads locaux
  ni les certificats/états ACME propres à un nœud ; DNS/ingress/ACME restent
  configurables par nœud.
