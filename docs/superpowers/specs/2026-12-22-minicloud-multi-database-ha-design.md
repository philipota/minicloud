# MiniCloud — bases du control plane multi-moteurs et continuité mono-nœud

Date : 2026-12-22 (périmètre HA précisé : mono-nœud)

## Objectif

Rendre le control plane MiniCloud compatible avec six modes choisis à
l'installation, sans SQL brut dans le code applicatif (Ent uniquement) :

1. `sqlite` — SQLite WAL local partagé par plusieurs processus MiniCloud sur
   le même hôte.
2. `mariadb-external` — serveur/cluster MariaDB existant.
3. `postgresql-external` — serveur/cluster PostgreSQL existant.
4. `tidb-external` — cluster TiDB existant (protocole MySQL, dialecte Ent
   MySQL).
5. `mariadb` — MariaDB managé localement par MiniCloud.
6. `postgresql` — PostgreSQL managé localement par MiniCloud.

## Décisions

- **MiniCloud est un control plane mono-nœud.** Les workloads sont exécutés
  localement via systemd et Podman et leurs volumes restent sur l'hôte. Une vraie HA
  multi-nœuds nécessiterait un orchestrateur distribué (k3s/Kubernetes ou
  équivalent), du placement de workloads et un stockage partagé : hors scope.
- La « HA » MiniCloud désigne la **continuité et résilience mono-nœud** :
  redémarrage systemd, healthchecks, ordre de démarrage, snapshots, sauvegardes,
  rollbacks, isolation des opérations et non-rejeu des actions.
- Les modes `mariadb` et `postgresql` sont entièrement gérés par MiniCloud en
  local via le backend d'exécution sélectionné (`local-systemd-podman` :
  unité systemd classique + Podman secrets ; futur backend `k3s` : workload
  Kubernetes) : volume sous le répertoire d'état, port loopback dédié,
  identifiants générés, healthcheck et cycle de vie
  install/update/rollback/status. La base de travail locale fait partie du
  périmètre de la plateforme d'exécution.
- Les modes externes sont supportés pour connecter MiniCloud à une base
  exploitée séparément (durabilité, performance, infrastructure existante),
  sans promesse de déploiement multi-instances `cloudd` ; ils restent hors
  gestion MiniCloud (simple DSN, aucun conteneur géré).
- Les états partagés sont persistés via Ent (sessions web, flux OIDC/PKCE,
  flux intégrés, codes d'autorisation IdP, défis MFA, limiteurs, verrous/leases
  de leader, jetons setup à usage unique, idempotence des opérations). Ils
  permettent le multi-processus local SQLite, fiabilisent les opérations et
  restent compatibles avec une future évolution multi-nœuds.
- Les baux/leases utilisent l'horloge du serveur de base via une entité Ent
  dédiée (`CURRENT_TIMESTAMP`) afin d'éviter les dérives d'horloge.
- La clé de signature IdP est chiffrée dans la base avec `secrets.key` ; en
  mode local mono-hôte la clé maîtresse reste dans le state-dir (`0600`).
- Tous les conteneurs sont lancés de la même façon via **Podman** (`podman run`
  en avant-plan dans une unité systemd classique générée par MiniCloud, sans
  Quadlet), y compris les bases managées et les workloads ; les secrets passent
  par les **Podman secrets** natifs (`--secret`, jamais dans l'unité, les
  arguments, les logs ou le fichier `env`).
- La plateforme d'exécution est sélectionnée à l'installation
  (`--runtime-backend` / `runtimeBackend`) : `local-systemd-podman`
  (implémentée) ou `k3s` (prévue pour le futur, non implémentée). Les
  contrats `internal/runtime` et l'injection dans `database` permettent
  d'ajouter `k3s` sans refonte des providers ni du modèle de ressources.
- Les fichiers générés par les conteneurs (volumes, secrets montés, bases
  managées, sauvegardes/restaurations) appartiennent au compte Unix configurable
  `app` (`--app-user`/`--app-group`). Les processus conteneur sont exécutés
  avec cet UID/GID par défaut, aligné avec le POC Podman rootless
  (`--userns=keep-id`), afin d'éviter les fichiers possédés par root ou des UID
  subordonnés.
- Les sauvegardes/restaurations des bases externes ou managées utilisent un
  export logique portable via Ent ; SQLite conserve son snapshot en ligne.
  Les bases managées sont reprovisionnées avant import ; les sauvegardes
  natives du serveur externe restent recommandées pour la durabilité.
- TiDB externe utilise le driver MySQL et le dialecte MySQL d'Ent ; les
  schémas évitent les clés étrangères, triggers et procédures stockées, avec
  des index compatibles MySQL/MariaDB/TiDB.

## Limites assumées

- Une base managée locale ou SQLite ne survit pas à la panne de l'hôte.
- La continuité après sinistre passe par `system backup`/`restore`,
  `backup-repo` et les sauvegardes natives éventuelles de la base externe.
- Les workloads, DNS/ingress/ACME et volumes locaux ne sont pas répliqués
  automatiquement entre machines.
