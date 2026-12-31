# MiniCloud Database Studio (LibreDB)

MiniCloud Database Studio permet à un utilisateur autorisé de consulter dans
LibreDB Studio toutes les bases SQL auxquelles il possède un droit de lecture
MiniCloud, sans configurer de connexion ni recevoir de mot de passe dans le
navigateur.

**MiniCloud déploie et supervise le service** comme les autres services
managés : une ressource `dbstudio/studio` (conteneur LibreDB Studio 2.5.0) et sa
base PostgreSQL de gouvernance `sql/postgresql` déclarées dans
[`examples/homelab/platform/main.tf`](../../examples/homelab/platform/main.tf).
Le provider crée les rôles PostgreSQL, applique le schéma `bridge`, génère la
clé de scellement et le client OIDC `minicloud-dbstudio`, injecte les secrets
dans le conteneur et publie la configuration tenant `dbstudio`. Un déploiement
externe autonome reste possible pour un Studio hors MiniCloud via
[`examples/libredb-studio/`](../../examples/libredb-studio/README.md).

## Fonctionnement

1. MiniCloud déploie le conteneur LibreDB Studio (`dbstudio/studio`) et sa base
   PostgreSQL de gouvernance (`sql/postgresql`), provisionne les rôles et
   schémas, puis publie dans le schéma `bridge` (contrat de gouvernance LibreDB
   v1) les connexions autorisées, les grants par `sub` OIDC, les réglages, les
   révocations de session et les canaris de scellement.
2. LibreDB Studio s'authentifie auprès de MiniCloud Identity via OIDC
   (`clientId: minicloud-dbstudio`) et lit le snapshot de gouvernance.
3. MiniCloud provisionne pour chaque connexion un utilisateur SQL read-only
   dédié (`mc_ro_<hash>`) et scelle son mot de passe en `lsb1` avec la clé
   publique X25519 du Studio. Le navigateur ne reçoit que l'identifiant de
   connexion.
4. LibreDB ouvre la base uniquement côté serveur avec ce credential read-only,
   isole les sessions par utilisateur et renvoie les événements de requête
   expurgés (`query_events_v1`).

Dans le portail, la carte **MiniCloud Database Studio** de `/platform/services`
affiche l'état, l'URL publique, le bouton « Ouvrir DB Studio » et les connexions
autorisées de l'utilisateur (métadonnées uniquement) :

![Panneau MiniCloud Database Studio dans le portail](../screenshots/minicloud-platform-dbstudio.png)

La capture réelle provient d'un déploiement MiniCloud effectif (gouvernance
PostgreSQL `dbstudio-db` + Studio LibreDB 2.5.0 + base `app`) : Studio `ok`,
canari OK, utilisateur local connecté via MiniCloud Identity (rôle `owner`) et
connexion `homelab/data/app/app (postgres)` en lecture seule ; la base de
gouvernance n'est pas exposée dans la liste.

## Autorisations et permissions

| Action RBAC | Portée | Effet |
| --- | --- | --- |
| `shared/dbstudio/use` | tenant | Accès au service plateforme DB Studio |
| `databases/read` | ressource (héritée projet/groupe/tenant) | Lecture des données SQL d'une ressource |

Les rôles `owner`, `contributor` et `operator` reçoivent ces actions par défaut ;
`reader` ne reçoit pas `databases/read` automatiquement. Un rôle personnalisé
peut les accorder séparément. Les services principaux et identités managées ne
sont jamais projetés dans les grants. Seuls `sql/postgresql`, `db/postgresql`,
`sql/mariadb` et `sql/mysql` (protocole MySQL/MariaDB) sont éligibles. TiDB n'est
pas un type de ressource client : il est réservé à la base de travail externe de
MiniCloud (`--database tidb-external`) et n'est jamais exposé dans DB Studio.

Une connexion est créée par base déclarée d'une ressource SQL. Une ressource
postgresql/mariadb multi-bases produit ainsi plusieurs connexions avec un
utilisateur DB read-only par connexion.

## Configuration côté MiniCloud

### Déploiement géré par MiniCloud (mode par défaut)

Le homelab déclare deux ressources dans le groupe `data`/`apps` :

- `minicloud_resource.dbstudio_governance` (`sql/postgresql`, nom
  `dbstudio-db`) : base de gouvernance et de stockage interne LibreDB ; cette
  base est exclue de la projection DB Studio (jamais exposée aux utilisateurs) ;
- `minicloud_resource.dbstudio` (`dbstudio/studio`, image
  `ghcr.io/libredb/libredb-studio:2.5.0@sha256:50ced4daf2d0f424b4a528a7f9033778fe28129ac4ff79dfe92a1f587fbd2984`, `host = db.<tenant>.<domaine>`,
  `governanceDatabase = dbstudio-db`) avec un enregistrement DNS
  `db.<tenant>` et la route d'ingress publique.

À l'application, le provider `dbstudio` :
- crée les rôles `libredb_platform`, `libredb_studio`, `libredb_storage` avec
  mots de passe aléatoires stockés en `secretRefs` ;
- applique `governance.sql` (schéma `bridge`) et crée le schéma de stockage
  `libredb_storage_<tenant>` ;
- génère et persiste la clé X25519 `lsb1` (keyring privé monté en `0400` dans
  le conteneur) et la clé publique/kid dans la configuration tenant ;
- crée le client OIDC `minicloud-dbstudio`, ses rôles `user`/`admin` et le
  mapping du groupe `admins` ;
- démarre LibreDB Studio avec les secrets injectés via KeyVault/projection MiniCloud et
  publie les sorties `studioUrl`, `sealerKid`, `sealerPublicKey`,
  `governanceDatabase` et `database`.

Le contrôleur MiniCloud découvre ensuite le DSN de gouvernance via le
`secretRef` privé `governanceDsn` de la ressource `dbstudio/studio` et publie
les connexions/grants. La base PostgreSQL de gouvernance est automatiquement
exclue de la projection des bases utilisateur (elle n'apparaît jamais dans les
connexions Studio). En runtime `local-systemd-podman`, Studio partage le réseau
hôte et écoute uniquement sur `127.0.0.1:3000` via l'ingress/minicloud. Les
variables serveur ne sont nécessaires que pour un Studio externe ou une
surcharge locale :

| Variable | Rôle |
| --- | --- |
| `MINICLOUD_DBSTUDIO_GOVERNANCE_DSN` ou `MINICLOUD_DBSTUDIO_GOVERNANCE_DSN_FILE` | Surcharge explicite du DSN PostgreSQL du rôle `libredb_platform`. Si absente, MiniCloud découvre automatiquement le DSN de la ressource `dbstudio/studio` déployée. |
| `MINICLOUD_DBSTUDIO_SCHEMA` | Schéma de gouvernance par défaut (`bridge`). |

La configuration par tenant est écrite automatiquement par le provider. Elle
reste modifiable pour un déploiement externe via l'API
`/api/v1/tenants/{tenantUid}/dbstudio/config` ou la CLI
`minicloudctl platform dbstudio config set` (permission `settings/manage`) :
`enabled`, `studioUrl`, `governanceSchema`, `instanceId`, `sealerKid`,
`sealerPublicKey` (clé publique X25519 brute 32 octets en base64url sans
padding). Aucun secret n'est accepté dans cette configuration.

Commandes utiles :

```bash
# Configurer l'URL Studio et la clé publique de scellement
minicloudctl platform dbstudio config set \
  --enabled --studio-url https://db.<tenant>.<domaine> \
  --governance-schema bridge --instance-id studio-<tenant> \
  --sealer-kid <kid> --sealer-public-key <base64url-32-bytes>

# Générer/réinitialiser le secret client OIDC (affiché une seule fois)
minicloudctl platform dbstudio client-secret

# Vérifier l'état, les connexions visibles et forcer une projection
minicloudctl platform dbstudio status
minicloudctl platform dbstudio connections
minicloudctl platform dbstudio resync
```

Le contrôleur MiniCloud publie la projection à chaque passe
(`reconcileIntervalSeconds`, 30 s par défaut). La désactivation/suppression d'un
utilisateur retire ses grants et publie une révocation de session Studio.

La réconciliation conserve un état **non secret** des connexions provisionnées
(identifiant de connexion, ressource, base, nom d'utilisateur read-only) dans
les réglages du tenant. Lorsqu'une base ou une connexion disparaît, l'utilisateur
SQL dédié est révoqué ; une révocation impossible est conservée dans l'état et
réessayée à la passe suivante sans bloquer la publication courante. Lorsque le
service est désactivé, la projection publiée devient vide (plus aucune
connexion ni aucun grant) et les sessions Studio sont révoquées. Les mots de
passe read-only ne sont jamais persistés dans cet état.

`GET /api/v1/tenants/{tenantUid}/dbstudio/status` est accessible avec
`settings/read` (détails d'administration complets) ou `shared/dbstudio/use`
(état synthétique sans diagnostic interne) afin que le portail puisse afficher
le bouton d'ouverture et les connexions autorisées. `oidcClientId` est toujours
normalisé vers le client géré `minicloud-dbstudio` ; toute autre valeur fournie
par un appelant est ignorée. Le secret client OIDC doit être généré/roté via
`client-secret` avant la première connexion de Studio : un client confidentiel
sans secret enregistré refuse l'authentification.

## Déploiement externe autonome (optionnel)

> Le homelab standard utilise le déploiement géré ci-dessus. Cette section
> décrit le mode autonome pour un Studio hors MiniCloud ou pour le développement.

Prérequis : PostgreSQL 15+ pour la gouvernance et le stockage interne Studio,
image LibreDB épinglée (`ghcr.io/libredb/libredb-studio:<version>@sha256:<digest>`), accès
réseau interne aux bases MiniCloud et TLS vérifié avec la CA interne.

Appliquer le schéma de gouvernance (`examples/libredb-studio/governance.sql`,
généré pour le schéma `bridge`) avec le rôle administrateur, puis créer les
rôles de connexion `libredb_platform` et `libredb_studio` avec leurs mots de
passe. Le schéma crée les objets, vues `security_barrier`, triggers
`NOTIFY libredb_bridge`, fonction `trim_query_events` et grants prévus par le
contrat v1.

Variables Studio essentielles (voir
[`examples/libredb-studio/studio.env.example`](../../examples/libredb-studio/studio.env.example)) :

```env
NEXT_PUBLIC_AUTH_PROVIDER=oidc
OIDC_ISSUER=https://cloud.<domaine>/identity/<tenant>/v1
OIDC_CLIENT_ID=minicloud-dbstudio
OIDC_CLIENT_SECRET=<secret fourni par minicloudctl platform dbstudio client-secret>
OIDC_PUBLIC_URL=https://db.<tenant>.<domaine>
OIDC_ROLE_CLAIM=roles
OIDC_ADMIN_ROLES=admin
OIDC_USER_ROLES=user
OIDC_PROMPT=omit
OIDC_AUTO_REDIRECT=true
AUTH_COOKIE_SECURE=true

GOVERNANCE_SOURCE=postgres
GOVERNANCE_POSTGRES_URL=postgresql://libredb_studio:<password>@<pg>:5432/<db>?sslmode=verify-full
GOVERNANCE_POSTGRES_SCHEMA=bridge
GOVERNANCE_INSTANCE_ID=studio-<tenant>
GOVERNANCE_PRIVATE_KEYS_FILE=/run/secrets/libredb_keyring.json
GOVERNANCE_ALLOWED_ENGINES=postgres,mysql

STORAGE_PROVIDER=postgres
STORAGE_POSTGRES_URL=postgresql://libredb_storage:<password>@<pg>:5432/<db>?sslmode=verify-full
STORAGE_POSTGRES_SCHEMA=libredb_storage_<tenant>
STORAGE_ENCRYPTION_KEY=<secret aléatoire distinct de JWT_SECRET>
JWT_SECRET=<secret aléatoire ≥ 32 caractères>

ALLOW_CUSTOM_CONNECTIONS=false
LIBREDB_AGENT_ENABLED=false
LIBREDB_MCP_ENABLED=false
LIBREDB_EMBEDDED_SAMPLE=false
NODE_EXTRA_CA_CERTS=/etc/minicloud/ca/trust-bundle.pem
```

Ne pas définir `ADMIN_PASSWORD`, `USER_PASSWORD`, `LAUNCH_TOKEN_SECRET`, de
seed/sample, ni de variables `LLM_*` : le mode gouvernance LibreDB refuse ces
configurations au démarrage.

Le keyring privé doit être un fichier JSON
`{"version":1,"keys":["<private-x25519-base64url>"]}`, monté en lecture seule
avec le mode `0400` et le uid de l'utilisateur du conteneur (1001). La clé
publique et le `kid` correspondants sont enregistrés dans la configuration
MiniCloud (`sealerKid`, `sealerPublicKey`). Ne jamais placer la clé privée dans
une variable d'environnement ni dans Git.

## Rotation de clé et sauvegardes

1. Générer une nouvelle paire X25519 et ajouter la nouvelle clé privée au
   keyring Studio (en conservant l'ancienne), redémarrer Studio.
2. Vérifier dans `GET /api/v1/tenants/{tenantUid}/dbstudio/status` que le heartbeat
   liste les deux `kid` et que `canary` est `ok`.
3. Mettre à jour `sealerKid`/`sealerPublicKey` dans la configuration MiniCloud.
4. Lancer `minicloudctl platform dbstudio resync` : les nouvelles connexions sont
   scellées avec la nouvelle clé et les utilisateurs SQL read-only sont
   reprovisionnés/rotés ; les sessions Studio concernées sont fermées au
   rechargement.
5. Retirer l'ancienne clé du keyring et redémarrer Studio lorsque toutes les
   enveloppes ont été renouvelées.

Sauvegarder le PostgreSQL de gouvernance et conserver l'escrow des anciennes
clés privées aussi longtemps que des backups contenant leurs enveloppes sont
conservés.

Notes pour le compose local : le PostgreSQL de l'exemple n'expose pas TLS.
Utiliser `sslmode=disable` dans les deux URLs PostgreSQL uniquement sur ce réseau
Docker isolé et non publié ; en production, utiliser `sslmode=verify-full` avec la
CA interne et `NODE_EXTRA_CA_CERTS`.

## Audit, limites et dépannage

- Les événements de requête sont exposés par
  `GET /api/v1/tenants/{tenantUid}/dbstudio/activity` (permission `audit/read`) et
  sur le portail ; la capture par défaut est `redacted` et
  `queryLog.onSinkFailure=refuse` refuse les requêtes si l'audit ne peut pas être
  enregistré.
- `status` indique `not_configured` sans DSN, `degraded` si le heartbeat Studio
  est absent/ancien ou si un canari échoue, `unavailable` si la gouvernance ne
  répond pas.
- En mode géré, le provider crée les rôles, applique la migration
  `governance.sql`, crée le schéma de stockage et génère clé/OIDC/secrets à la
  première application de la ressource `dbstudio/studio`. Pour un Studio
  externe autonome, la migration doit être appliquée manuellement avant la
  première publication.
- Un Studio et un schéma de gouvernance par tenant ; PostgreSQL 15+ requis
  pour le composant externe ; en mode géré, le homelab utilise PostgreSQL 17.
- TiDB n'est pas pris en charge comme base client dans DB Studio : il est
  uniquement utilisable comme base de travail externe du control plane MiniCloud
  (`--database tidb-external`). Aucun type de ressource `sql/tidb`, aucune
  connexion ni aucun grant Studio ne sont créés pour TiDB.
- La lecture seule est imposée par les grants MiniCloud + l'utilisateur SQL
  dédié (`SELECT`/`SHOW VIEW`, PostgreSQL `default_transaction_read_only`). En
  cas de compromission d'un mot de passe read-only, lancer un `resync` après
  rotation de la clé ou supprimer la connexion pour retirer l'accès.
- La révocation d'un utilisateur SQL read-only nécessite que la ressource SQL
  soit encore connue de MiniCloud pour ouvrir une connexion d'administration.
  Pour une base MiniCloud managée, la suppression de la ressource détruit
  l'instance et l'utilisateur avec elle. Pour une base externe retirée de
  MiniCloud sans être détruite, révoquer manuellement le compte
  `mc_ro_<hash>` sur la base avant de supprimer la ressource. De même, si un
  utilisateur read-only a été supprimé hors bande alors que la connexion reste
  inchangée, mettre à jour la définition ou la clé de scellement (ce qui force
  un reprovisionnement) ou recréer la connexion.
- Le portail affiche les connexions autorisées de l'utilisateur (métadonnées
  seulement : nom, base, moteur, groupe, lecture seule) et le lien d'ouverture.
  Les hôtes/ports internes détaillés restent disponibles via l'API
  `connections` mais aucun mot de passe, enveloppe ou secret n'est renvoyé.
- La version LibreDB et les fichiers du contrat v1 sont épinglés dans
  `internal/dbstudio/contract/` ; mettre à jour la version, rejouer les tests de
  conformité et vérifier la compatibilité du contrat avant tout changement
  d'image.
