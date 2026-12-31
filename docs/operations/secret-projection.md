# KeyVault canonique, projection de secrets et rotation

> Schémas Mermaid du dépôt KeyVault unifié, de la projection `secret-sync`, de
> la rotation et de l'audit : [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md).

Ce document décrit le cycle de vie des secrets MiniCloud après la consolidation
autour d'un **KeyVault unique** : source de vérité chiffrée, **projection de
fichiers par sidecar** (`secret-sync`) sans Podman secret pour les fichiers, et
conservation explicite des Podman secrets `type=env` pour les seuls composants
**env-only**. Il sert de référence d'exploitation pour la migration, la
rotation, le redémarrage, la sauvegarde et les exceptions env-only.

## 1. KeyVault canonique

- **Source de vérité unique** : le data plane HTTP
  (`/api/v1/keyvault/{vault}/secrets|keys|certificates`) et les actions du
  provider `security/keyvault` (`put-secret`, `rotate-secret`, `delete-secret`)
  écrivent et lisent **le même magasin** chiffré, adossé au stockage central
  (`secrets.Service`/base) enrichi du modèle KeyVault (vaults, secrets
  versionnés, clés et certificats persistés avec métadonnées/versions).
- **Un seul concept, trois origines** : les coffres plateforme (héritage
  `/vault/sets`), les ressources `security/keyvault` (`kind=resource`) et les
  coffres internes `secret://` (`kind=internal`, namespace par tenant) sont
  tous des KeyVaults du dépôt canonique `keyvault_vaults` /
  `keyvault_vault_versions`. La façade `/api/v1/tenants/{tenant}/vault/sets...`
  reste un alias de compatibilité : un set est un vault plateforme et ses
  entrées des secrets versionnés ; les noms legacy d'entrées plateforme
  (`api_key`, `db.password`, etc.) restent acceptés sur les coffres plateforme,
  tandis que les coffres ressource/interne gardent la grammaire Azure stricte.
- **Inventaire et écran uniques** : `GET /api/v1/tenants/{tenant}/keyvault/vaults`
  (alias `/vault/vaults`), le détail `/vaults/{uid}` et l'historique
  `/vaults/{uid}/versions` exposent uniquement des métadonnées et des
  permissions calculées par coffre (`vault/read|write|reveal`, portée
  tenant/ressource). Le portail **Coffres & clés** (`/vault`) liste tous les
  coffres visibles et propose les onglets Secrets, Clés, Certificats,
  Historique et Accès ; `ResourceDetailScreen` embarque la même expérience pour
  une ressource `security/keyvault`.
- **Secrets versionnés** : chaque secret porte une version et un ETag ; la
  référence `secret://<vaultUID>/<name>` (ou nom de coffre/namespace selon la
  résolution canonique) désigne la version courante. Un binding de projection
  peut épingler une version précise.
- **Chiffrement central** : enveloppe versionnée avec AAD liée à
  `tenant|vault/ref|version` et `key_id` par enregistrement ; la rotation de la
  clé maître ré-encapsule progressivement sans fenêtre de maintenance requise.
- **RBAC scoped** : l'autorisation se fait par vault/secret/binding, pas
  seulement au niveau tenant. Une identité de projection ne lit que les
  références autorisées. Toutes les lectures/écritures/rotations sont auditées
  sans valeur ; les listes, l'historique, les rapports de migration et les
  erreurs ne chargent jamais de secret en clair.
- **Multi-instances** : les mises à jour sont transactionnelles en base ; il n'y
  a plus de réécriture complète d'un snapshot par processus.

## 2. Migration depuis l'ancien snapshot et les vault sets

- La migration est **idempotente** et exécutée au démarrage du service
  KeyVault/serveur : `MigrateVaultSetsToKeyVault` importe les vault sets
  historiques (déchiffrés avec la clé maître) comme coffres plateforme et
  secrets versionnés, avec leur historique de versions ; `MigrateSecretRefsToKeyVault`
  importe les lignes centrales `secret://` vers les coffres internes/ressource.
- En cas de **conflit** (valeur existante différente, collision de nom/UID,
  vault set indéchiffrable, collision de coffre ressource), la migration
  **n'écrase jamais silencieusement** : elle enregistre un conflit expurgé
  (tenant, portée, identifiant `set:<uid>`/`entry`/`resource:<uid>`, jamais de
  valeur), continue le traitement des autres entrées et n'abandonne pas le
  démarrage. Les conflits persistés sont consultables via
  `GET /api/v1/tenants/{tenant}/vault/migration/conflicts` (`vault/read`) et
  audités au démarrage (`keyvault.migration.conflict`, identifiants seulement).
- Un vault set déjà migré puis modifié via la façade unifiée n'est pas
  rétrogradé par une ré-exécution ; les écritures de la façade mettent à jour
  le coffre unifié et la copie legacy pour rollback, et les suppressions
  retirent les deux. Les anciennes tables/snapshots restent conservés jusqu'à
  validation explicite ; l'usage de `keyvault.key` est retiré après migration
  vérifiée.
- Les lignes centrales `secret://` (secrets, versions et matériaux de clés)
  sont écrites dans des enveloppes Tink `mc-enc:v2:secrets:` et les lignes
  legacy AES-GCM restent lisibles. La migration progressive par lots, reprise,
  dry-run et rollback est décrite dans
  [crypto-migration.md](crypto-migration.md) ;
  `minicloudctl security migrate-crypto` ne journalise que des compteurs
  agrégés et ne modifie jamais une ligne illisible ou un conflit.

## 3. Contrat de projection des secrets fichiers

- **Chemin projeté** : un secret fichier projeté vit **toujours** sous
  `/run/minicloud/secrets/<chemin relatif>` (constante
  `runtime.SecretProjectionMount`). Le volume est monté **en lecture seule** dans
  le conteneur applicatif.
- **Normalisation des anciennes entrées** : l'entrée legacy
  `secrets: [{name, path, mode, env}]` d'une spec provider est acceptée. Son
  `path` **absolu** est normalisé sous cette racine : le binding projeté porte
  `Path = strings.TrimPrefix(s.Path, "/")`. Exemple : `path: "/etc/foo.conf"`
  devient `/run/minicloud/secrets/etc/foo.conf`. Les applications doivent lire
  le chemin projeté (`/run/minicloud/secrets/...`), jamais l'ancien chemin
  absolu, qui n'existe plus dans le conteneur.
- **Écriture atomique** : le sidecar `secret-sync` écrit un fichier temporaire
  dans le même répertoire, `chmod`/`chown`, `fsync`, `rename`, puis `fsync` du
  répertoire. Il ne suit jamais un lien symbolique hors de la racine de
  projection et ne laisse jamais un fichier partiellement écrit ni un lot
  multi-fichiers incohérent (répertoire versionné + bascule atomique de
  `current` pour les lots cohérents).
- **Valeur jamais exposée** : aucune valeur de secret n'apparaît dans
  `Resource.Spec`, `resource.json`, les args systemd, les logs, les métadonnées
  d'audit ni les sauvegardes. Le sidecar ne journalise que la référence, la
  version et un préfixe de digest tronqué.
- **Compatibilité** : l'API, la CLI, le provider OpenTofu et les URLs publiques
  ne changent pas. Les specs qui déclarent encore un `path` absolu continuent de
  fonctionner ; la valeur est simplement lue sous `/run/minicloud/secrets/...`.

## 4. Bootstrap d'identité du sidecar

- Le sidecar `secret-sync` s'authentifie auprès du control plane/KeyVault par
  **assertion de certificat courte durée** (feuille ECDSA émise par la PKI
  interne, comme les identités MSI). Seuls le certificat, la clé et le bundle CA
  sont montés dans le conteneur `secret-sync` (répertoire dédié `0600`/`0700`,
  lecture seule) ; le conteneur applicatif ne reçoit jamais ce matériel.
- Les racines de bootstrap (`secrets.key` / clé maître, clé de signature
  OIDC/MSI, clés PKI, token de setup) ne vivent **jamais uniquement** dans le
  KeyVault qu'elles permettent de déchiffrer.
- Premier démarrage : un premier sync **bloquant** (`secret-sync --once` en
  `ExecStartPre` ou conteneur d'init) écrit les fichiers et le marqueur
  `.ready` avant le lancement de l'application ; l'unité échoue si ce premier
  sync échoue. Le watcher long-running démarre ensuite avant/après l'application.

## 5. Politiques de redémarrage (`reloadMode`)

Chaque binding déclare un `reloadMode` qui pilote le redémarrage à la rotation :

- `file-reload` (défaut pour les secrets fichiers) : l'application relit le
  fichier à chaque usage, avec un cache borné, ou recharge sur SIGHUP/API. Le
  sidecar projette la nouvelle version et **aucun redémarrage** n'est requis
  (`restartRequired: false`).
- `container-restart` : secret lu uniquement au démarrage (cache perpétuel sans
  reload) ou secret **env-only**. Pour un fichier, le sidecar projette la
  nouvelle version puis le runtime redémarre l'unité après confirmation de la
  projection. Pour un secret env-only, il reste un **Podman secret `type=env`**
  et le restart conteneur/pod est planifié. Le redémarrage est unique par
  rotation (dédupliqué par version), avec conservation de la version précédente
  pour rollback.

`runtime.RestartRequired(bindings, envOnly)` résume la règle : `file-reload`
  seul ne redémarre jamais ; un binding `container-restart` ou un secret
  env-only redémarre.

## 6. Exceptions env-only (Podman secret `type=env`)

- Les **secrets env-only** (composants incapables de MSI/projection et qui ne
  lisent leurs secrets que via des variables d'environnement) conservent les
  **Podman secrets `type=env`** et un restart conteneur/pod à la rotation, comme
  aujourd'hui.
- **Aucune image dérivée ni wrapper env** n'est utilisé : les variables
  d'environnement d'un processus vivant ne peuvent pas être modifiées de
  l'extérieur, et un superviseur qui relance le processus enfant n'apporte pas
  le hot reload simple recherché. L'inventaire précis des composants env-only
  (conteneur principal, plateformes et sidecar provider) est finalisé et
  consigné dans `docs/operations/secret-env-exceptions.md` ; il est vérifié par
  `go test ./internal/providers` (`TestSecretEnvPolicyDocsMatch`) contre
  l'allowlist du code (`secretEnvAllowlist`, `platformSecretEnvAllowlist`,
  `sidecarSecretEnvAllowlist`).
- Pendant la transition, le chemin `SecretEnv`/Podman env reste actif ; seuls les
  Podman secrets **fichiers** sont supprimés.

## 7. Sauvegarde et rotation

- **Sauvegarde** : les fichiers projetés (copies en clair dans le volume) ne sont
  **pas** inclus dans les sauvegardes de volumes ; ils sont régénérés par le
  sidecar depuis KeyVault. Les sauvegardes (`system backup`, `backup-repo`)
  portent la base KeyVault chiffrée, jamais une valeur en clair.
- **Rotation maître** : ajout d'une nouvelle version de clé, verrou pour un seul
  rotateur, ré-écriture progressive avec la nouvelle clé, conservation des
  anciennes clés jusqu'à achèvement. Le keyring est distribué via le fichier de
  bootstrap partagé ou un secret d'orchestration versionné.
- **Rotation d'un secret** : le provider coordonne la rotation côté serveur (par
  exemple mot de passe DB) avant de publier la nouvelle version ; le sidecar
  projette la nouvelle valeur (poll/ETag, jitter/backoff). En cas d'échec
  KeyVault, le sidecar conserve le dernier bon état et signale un health dégradé
  sans supprimer les fichiers ; la version précédente reste disponible pour
  rollback.
- **Binding non épinglé** (`Version == ""`) suit la version courante à chaque
  sync ; un binding épinglé est mis à jour uniquement par le provider lors d'un
  apply/rotate explicite.

## Vérifications

```bash
go test ./internal/secretsync ./internal/runtime ./internal/providers ./internal/server -run 'Secret|Rotation|Projection|Binding'
go test ./internal/integration -run 'TestDatabaseCredential|TestBootstrap'
./scripts/ci_local.sh
```

Voir aussi : `docs/architecture.md`, `docs/architecture-msi.md`,
`docs/operations/database-credentials.md`,
`docs/operations/secret-env-exceptions.md`,
`docs/compatibility/cloud-sdk-matrix.md` et
`docs/compatibility/msal-cloud-identity.md`.
