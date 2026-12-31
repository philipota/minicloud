# Exceptions env-only des secrets (inventaire)

Ce document est l'inventaire de référence des **secrets env-only** : les secrets
que MiniCloud livre encore par variable d'environnement (Podman secret
`type=env`) parce que le composant cible ne peut pas les lire depuis un fichier
projeté (`secret-sync` / `/run/minicloud/secrets/...`) ni via MSI/KeyVault, ou
qu'il ne les relit qu'au démarrage (cache perpétuel sans reload). Chaque entrée
est vérifiée dans le code, pas seulement dans la documentation de l'image.

- **Raison** : `strictement env-only` pour toutes les entrées (aucune valeur n'est
  jamais écrite dans ce document, les logs, l'audit ou les erreurs).
- **`restartRequired`** : `true` pour toutes les entrées. Une rotation de ces
  secrets conserve le Podman secret `type=env` et planifie un unique
  redémarrage conteneur/pod après confirmation.
- **Candidat projection fichier** : statut de migration vers `file-reload`
  (évalué/traité dans le lot de réduction finale, tâche suivante). Les entrées
  marquées « à évaluer » font l'objet d'une vérification du comportement réel
  (lecture au démarrage vs reload natif) avant tout changement.

L'implémentation de l'allowlist vit dans `internal/providers/secretenv_policy.go`
(`secretEnvAllowlist`, `platformSecretEnvAllowlist`, `sidecarSecretEnvAllowlist`)
et le garde-fou CI est le test Go `internal/providers/secretenv_policy_test.go` :
toute nouvelle injection de secret par variable d'environnement hors allowlist
(conteneur principal, plateforme ou sidecar) fait échouer
`go test ./internal/providers`. Le test `TestSecretEnvPolicyDocsMatch` vérifie en
outre que cet inventaire reflète exactement l'allowlist du code (dans les deux
sens) : toute entrée ajoutée d'un seul côté fait échouer la suite.

**Périmètre exact du garde-fou** : `ValidateSecretEnvPolicy` surveille les
secrets env-only **générés par le provider** dans le conteneur principal
(`secretEnvNames` + ajouts de `prepare()`), et `ValidateSidecarSecretEnvPolicy`
surveille ceux injectés dans un **sidecar** provider (`sidecarSecretEnvAllowlist`,
§3). Les noms déclarés par l'utilisateur via `spec.secrets[].env` (y compris les
noms fixes `office/eurooffice` `JWT_SECRET` et les secrets OIDC/éditeur de
`storage/drive`, inventoriés ci-dessous pour exhaustivité) n'entrent jamais dans
`generatedEnv` et ne sont **pas** surveillés par ce garde-fou ; ils restent un
choix explicite de l'appelant (comme `compute/container-app`).

**Statut de migration (réduction finale)** : les composants capables de lire un
fichier projeté via la variable `<NAME>_FILE` de l'image ont été migrés hors env
vers un `SecretBinding` (projection `secret-sync`, chemin
`/run/minicloud/secrets/<name>`) :

- `sql/postgresql` → `POSTGRES_PASSWORD_FILE`, `reloadMode: container-restart` ;
- `sql/mariadb` (alias `sql/mysql`) → `MARIADB_ROOT_PASSWORD_FILE`,
  `reloadMode: container-restart` ;
- `storage/object` → `MINIO_ROOT_PASSWORD_FILE`, `reloadMode: container-restart`
  (ces images ne relisent le mot de passe `<NAME>_FILE` qu'au démarrage, sans
  rechargement natif).

Les alias legacy `db/postgresql` et `storage/s3` restent `type=env` (entrées
conservées ci-dessous) ; ils sont remplacés par `sql/postgresql` et
`storage/object`.

## 1. Providers (`simpleProvider`)

Allowlist `secretEnvAllowlist()` clée par `provider/type/ENV`. La source indique
comment le nom d'environnement est injecté.

| Provider/type | Env | Source | Raison | restartRequired | Candidat projection fichier |
|---|---|---|---|---|---|
| `db/postgresql` | `POSTGRES_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | non (legacy, conservé env-only ; `sql/postgresql` migré en fichier) |
| `db/redis` (legacy) | `VALKEY_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `messaging/mqtt` (legacy) | `ARTEMIS_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `storage/s3` (legacy) | `MINIO_ROOT_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | non (legacy, conservé env-only ; `storage/object` migré en fichier) |
| `cache/valkey` | `VALKEY_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `messaging/eventbroker` | `ARTEMIS_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `messaging/broker` (alias `artemis`) | `ARTEMIS_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `storage/drive` | `SYNCIN_AUTH_TOKEN_ACCESS_SECRET` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `storage/drive` | `SYNCIN_AUTH_TOKEN_REFRESH_SECRET` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer |
| `dev/git` (Forgejo) | `FORGEJO__security__SECRET_KEY` | généré (`secretEnvNames`) | strictement env-only | true | à évaluer (Forgejo lit `app.ini`, pas de reload) |
| `network/vpn` (wg-easy) | `INIT_PASSWORD` | généré (`secretEnvNames`) | strictement env-only | true | non (contrat env de l'image, lu au démarrage) |
| `storage/drive` | `SYNCIN_MYSQL_URL` | `prepare` | strictement env-only | true | à évaluer (DSN incluant le mot de passe) |
| `storage/drive` | `MINICLOUD_INTERNAL_ADMIN_PASSWORD` | `prepare` | strictement env-only | true | à évaluer |
| `dbstudio/studio` | `OIDC_CLIENT_SECRET` | `prepare` | strictement env-only | true | à évaluer |
| `dbstudio/studio` | `GOVERNANCE_POSTGRES_URL` | `prepare` | strictement env-only | true | à évaluer (DSN) |
| `dbstudio/studio` | `STORAGE_POSTGRES_URL` | `prepare` | strictement env-only | true | à évaluer (DSN) |
| `dbstudio/studio` | `STORAGE_ENCRYPTION_KEY` | `prepare` | strictement env-only | true | à évaluer |
| `dbstudio/studio` | `JWT_SECRET` | `prepare` | strictement env-only | true | à évaluer |
| `office/eurooffice` | `JWT_SECRET` | vault (`spec.secrets[].env`, nom imposé ; inventorié, non surveillé par le garde-fou) | strictement env-only | true | à évaluer |
| `storage/drive` | `SYNCIN_AUTH_OIDC_CLIENTSECRET` | vault (`spec.secrets[].env`, nom fixe ; inventorié, non surveillé par le garde-fou) | strictement env-only | true | à évaluer |
| `storage/drive` | `SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET` | vault (`spec.secrets[].env`, nom fixe ; inventorié, non surveillé par le garde-fou) | strictement env-only | true | à évaluer |

## 2. Plateformes embarquées (Chat / Meet / VPN)

Allowlist `platformSecretEnvAllowlist()` clée par `component/ENV`, appliquée par
`ValidatePlatformSecretEnv` dans le `Ensure` de chaque gestionnaire de plateforme
(conteneur principal + sidecars). Les noms partagés entre sidecars (Jitsi) sont
inventoriés une seule fois.

| Composant | Sidecar | Env | Raison | restartRequired | Candidat projection fichier |
|---|---|---|---|---|---|
| `chat` | app | `CHAT_BACKEND_TOKEN` | strictement env-only | true | non (backend Go, lu au démarrage) |
| `chat` | app | `CHAT_ADMIN_PASSWORD` | strictement env-only | true | non (Snikket admin, lu au démarrage) |
| `chat` | app | `CHAT_SSO_TOKEN` | strictement env-only | true | non (garde SSO loopback) |
| `chat` | snikket | `MINICLOUD_SSO_TOKEN` | strictement env-only | true | à évaluer |
| `chat` | portal | `SNIKKET_WEB_SECRET_KEY` | strictement env-only | true | à évaluer |
| `meet` | app | `MEET_BACKEND_TOKEN` | strictement env-only | true | non (backend Go, lu au démarrage) |
| `meet` | app | `MEET_INTERNAL_TOKEN` | strictement env-only | true | non |
| `meet` | prosody | `JWT_APP_SECRET` | strictement env-only | true | à évaluer |
| `meet` | prosody + jicofo | `JICOFO_AUTH_PASSWORD` | strictement env-only | true | à évaluer |
| `meet` | prosody + jvb | `JVB_AUTH_PASSWORD` | strictement env-only | true | à évaluer |
| `meet` | prosody | `MINICLOUD_MEET_INTERNAL_TOKEN` | strictement env-only | true | à évaluer |
| `meet` | prosody | `XMPP_CONFIGURATION` | strictement env-only | true | à évaluer (en-tête d'autorisation embarqué) |
| `vpn` | app | `VPN_BACKEND_TOKEN` | strictement env-only | true | non (backend Go, lu au démarrage) |

## 3. Secret env-only de sidecar (provider)

Injecté dans le `SecretEnv` d'un **sidecar**, pas du conteneur principal. Il est
couvert par `ValidateSidecarSecretEnvPolicy` (allowlist
`sidecarSecretEnvAllowlist`, clée par `provider/type/sidecar/ENV`) — une surface
distincte de `ValidateSecretEnvPolicy` (qui ne porte que sur le conteneur
principal). Toute nouvelle variable de secret injectée dans un sidecar provider
hors allowlist fait échouer `go test ./internal/providers`.

| Provider/type | Sidecar | Env | Raison | restartRequired | Candidat projection fichier |
|---|---|---|---|---|---|
| `storage/drive` | `db` (MariaDB embarqué) | `MARIADB_ROOT_PASSWORD` | strictement env-only | true | à évaluer (`MARIADB_ROOT_PASSWORD` de l'entrypoint) |

## 4. Garde-fou et vérification

- `go test ./internal/providers -run 'SecretEnvPolicy|Allowlist|DocsMatch' -v`
  valide le rejet d'un nom inconnu (conteneur principal, plateforme et sidecar),
  l'acceptation des noms allowlistés, l'application de l'allowlist plateforme,
  l'absence de valeur dans les messages d'erreur, le `restartRequired: true`
  uniforme et la correspondance exacte (dans les deux sens) entre cet inventaire
  et l'allowlist du code.
- Le garde-fou surveille les secrets env-only **générés par le provider** dans le
  conteneur principal (`secretEnvNames` + `prepare()`) et dans les **sidecars**
  (`ValidateSidecarSecretEnvPolicy`, §3). Les noms `spec.secrets[].env`
  déclarés par l'utilisateur — y compris les noms fixes `JWT_SECRET`
  (`office/eurooffice`) et `SYNCIN_AUTH_OIDC_CLIENTSECRET` /
  `SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET` (`storage/drive`) — sont
  inventoriés mais **non surveillés** par ce garde-fou (choix explicite de
  l'appelant, comme `compute/container-app`).
- Aucune valeur de secret n'est écrite dans ce document ni dans aucun artefact.
