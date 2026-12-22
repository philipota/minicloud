# MiniCloud — base de données du control plane : SQLite vs MariaDB/PostgreSQL

Date : 2026-12-22

## Question

MiniCloud peut-il utiliser MariaDB ou PostgreSQL (en conteneur) à la place de
SQLite pour le control plane ? La réponse doit être guidée par l'architecture
réelle, pas par une préférence générique.

## Options évaluées

1. **SQLite local WAL, Go pur (`modernc.org/sqlite`)** — situation actuelle.
2. **MariaDB en conteneur** — serveur SQL externe, dialecte MySQL/MariaDB.
3. **PostgreSQL en conteneur** — serveur SQL externe, dialecte PostgreSQL.

## Contraintes constatées dans MiniCloud

- Le control plane est un déploiement **mono-hôte / mono-actif** : `cloudd`
  embarque l'API, le portail, l'ingress/DNS et le contrôleur ; l'état local
  (`state.db`, `secrets.key`, ressources, bootstrap) vit dans `--state-dir`.
- Les sessions web, défis MFA, codes OIDC, limiteurs anti-bruteforce et
  l'idempotence de réconciliation sont en mémoire ou liés au processus. Un
  serveur SQL externe ne donnerait pas de haute disponibilité sans externaliser
  ces états et ajouter un verrou de leader pour le contrôleur.
- Le stockage est **SQLite-first** dans les faits :
  - migrations `0001` à `0011` avec syntaxe SQLite (`ON CONFLICT ... DO UPDATE`,
    `ALTER TABLE`, types SQLite, index) ;
  - placeholders `?` dans des centaines de requêtes ;
  - `PRAGMA foreign_keys`, `journal_mode = WAL`, `busy_timeout` ;
  - snapshots cohérents par `PRAGMA wal_checkpoint(TRUNCATE)` +
    `VACUUM INTO` utilisés par `backup`, `backup-repo`, les snapshots
    pré-update et le rollback ;
  - les archives `system backup|restore` et les tests lifecycle supposent
    `state.db` dans le répertoire d'état.
- Les migrations n'utilisaient pas de transaction : une erreur au milieu d'une
  migration pouvait laisser un schéma partiel. C'est corrigé.
- MariaDB ne supporte pas `ON CONFLICT ... DO UPDATE` (syntaxe
  `ON DUPLICATE KEY UPDATE`) ; PostgreSQL exige `$1`/`$2` (ou rebinding) et des
  types/DDL spécifiques. Un support réel imposerait donc une couche dialectale
  et des migrations par moteur.
- Un conteneur MariaDB/PostgreSQL ajoute un runtime, un secret de connexion, un
  réseau/TLS, un cycle de vie et une sauvegarde distincte de l'état MiniCloud,
  alors que `modernc.org/sqlite` reste **100 % Go, sans CGO**, et que
  l'installation MiniCloud n'a pas besoin d'un second service pour démarrer.
- La charge typique du control plane (tenants, ressources, opérations, audit,
  réglages) est modérée et indexée ; SQLite WAL avec une seule connexion
  écrite sérialisée suffit largement pour l'usage mono-hôte actuel.

## Décision

**Conserver SQLite comme base par défaut et recommandée du control plane.**
MariaDB et PostgreSQL ne sont pas déployés en conteneur pour le control plane
tant que les déclencheurs ci-dessous ne sont pas présents. Ils restent
disponibles comme **services workload** (`db/postgresql`, `db/mysql`) pour les
applications utilisateur, ce qui est un besoin distinct.

### Durcissements SQLite retenus

- PRAGMAs appliqués **à chaque nouvelle connexion** via le DSN
  (`foreign_keys(1)`, `busy_timeout(5000)`, `journal_mode(WAL)`) et non plus
  seulement à la première connexion du pool ; pool limité à une connexion
  (`SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`).
- Migrations exécutées **dans une transaction** avec insertion dans
  `schema_migrations` dans la même transaction (échec = rollback complet).
- Test de non-régression sur la réapplication des PRAGMAs après fermeture des
  connexions idle et sur la ré-entrance de `Migrate`.

## Déclencheurs d'une migration future vers PostgreSQL/MariaDB

La migration deviendrait pertinente si au moins un de ces besoins devient
réel :

- plusieurs instances `cloudd` actives (HA/active-active) avec un contrôleur
  unique élu ;
- volume d'écriture/concurrence hors de portée d'un écrivain SQLite mono-hôte ;
- obligation d'exploitation d'une base externe (PITR, réplicas de lecture,
  politique de sauvegarde centralisée) ;
- besoin de requêtes analytiques lourdes concurrentes de l'API.

### Prérequis d'une telle migration

1. Couche d'abstraction ou interface de stockage avec dialectes SQL, rebinding
   des paramètres, types dates/blob/JSON et helpers de conflit.
2. Migrations séparées SQLite/PostgreSQL/MariaDB ou moteur de migration
   multi-dialecte ; tests de parité sur les trois moteurs.
3. Externalisation des sessions, défis MFA, codes OIDC, limiteurs et verrous
   d'idempotence/contrôleur (sinon le multi-nœuds reste incorrect).
4. Sauvegarde/restauration adaptée (dump logique ou snapshot cohérent du
   serveur SQL) et intégration à `system backup|restore`, `backup-repo` et au
   rollback de mise à jour.
5. Configuration DSN, secret de connexion, TLS, healthcheck et cycle de vie du
   conteneur dans l'installateur/provider, avec matrice de tests et migration
   d'état SQLite existante.

Tant que ces prérequis ne sont pas réunis, ajouter un conteneur SQL au control
plane augmenterait la complexité opérationnelle sans bénéfice réel pour
MiniCloud.
