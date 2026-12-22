> **Mise à jour 2026-12-22 :** cette décision mono-SQLite est remplacée par
> le design multi-bases `2026-12-22-minicloud-multi-database-ha-design.md` :
> MiniCloud supporte à l'installation `sqlite`, `mariadb`, `postgresql`,
> `mariadb-external`, `postgresql-external` et `tidb-external`. Le control
> plane reste **mono-nœud** ; la HA multi-hôtes (workloads, volumes, ordonnanceur
> distribué) est hors scope tant qu'un orchestrateur type k3s/Kubernetes n'est
> pas retenu.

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
- La couche de persistance applicative utilise l'ORM typé **Ent**
  (`cloud/internal/store/ent`, schémas Go, requêtes/prédicats générés,
  migration `Schema.Create`). Aucun SQL brut n'est écrit dans le code
  applicatif ; les migrations SQL manuelles `0001`–`0011` ont été supprimées
  (projet jamais publié, compatibilité non requise).
- `modernc.org/sqlite` reste le driver **100 % Go, sans CGO** ; les PRAGMAs
  (`foreign_keys`, `journal_mode=WAL`, `busy_timeout`) sont passés par le DSN à
  chaque connexion et la sauvegarde en ligne utilise l'API `NewBackup` du
  driver (pas de `VACUUM INTO`/SQL manuel).
- Les archives `system backup|restore`, snapshots pré-update, `backup-repo` et
  rollbacks supposent `state.db` dans le répertoire d'état.
- MariaDB/PostgreSQL restent possibles via les dialectes Ent, mais exigeraient
  encore une passe de parité des schémas/index, l'externalisation des
  sessions/défis/limiteurs/verrous du contrôleur et une chaîne de sauvegarde
  serveur distincte.
- Un conteneur MariaDB/PostgreSQL ajoute un runtime, un secret de connexion, un
  réseau/TLS, un cycle de vie et une sauvegarde distincte de l'état MiniCloud,
  alors que l'installation MiniCloud n'a pas besoin d'un second service pour
  démarrer.
- La charge typique du control plane (tenants, ressources, opérations, audit,
  réglages) est modérée et indexée ; SQLite WAL avec une seule connexion
  écrite sérialisée suffit largement pour l'usage mono-hôte actuel.

## Décision

**Conserver SQLite comme base par défaut et recommandée du control plane.**
MariaDB et PostgreSQL ne sont pas déployés en conteneur pour le control plane
tant que les déclencheurs ci-dessous ne sont pas présents. Ils restent
disponibles comme **services workload** (`db/postgresql`, `db/mysql`) pour les
applications utilisateur, ce qui est un besoin distinct.

### Durcissements SQLite/Ent retenus

- PRAGMAs appliqués **à chaque nouvelle connexion** via le DSN
  (`_foreign_keys=on`, `_busy_timeout=5000`, `_journal_mode=WAL`) ; pool limité
  à une connexion (`SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`).
- Schémas Ent typés pour les 27 entités ; contraintes d'unicité/index déclarées
  dans les schémas, migration idempotente par `client.Schema.Create`.
- Messages d'erreur Ent (`IsNotFound`, `IsConstraintError`) mappés sur
  `ErrNotFound`/`ErrConflict` ; transactions Ent pour les opérations
  multi-tables (vault, transit, identité, OAuth, suppression de projet/groupe).
- Snapshots cohérents via l'API de backup en ligne SQLite (`NewBackup`) sans
  SQL manuel.
- Tests de non-régression sur les migrations répétées et la copie de snapshot.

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

1. Parité des schémas Ent/indices et des types JSON/bytes entre SQLite,
   PostgreSQL et MariaDB (Ent gère déjà les dialectes et les placeholders).
2. Tests de parité sur les trois moteurs et migration des données existantes
   éventuelles.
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
