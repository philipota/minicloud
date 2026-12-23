# MiniCloud — Plan de complétion « mini-cloud Azure sécurisé et pratique »

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (or superpowers:executing-plans) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Atteindre un mini-cloud auto-hébergé complet, sécurisé et pratique, où tout utilisateur peut déclarer, consommer et exploiter toutes les ressources (identités, bases de données, stockage, Git, messagerie, VPN, web, containers, DNS, PKI, sauvegardes) via API/CLI/portail/OpenTofu, avec une compatibilité réelle MSAL/azure-identity et des chemins d’accès TLS/MSI de bout en bout.

**Architecture:** Conserver le control plane Go API-first, la PKI interne, les pods locaux/k3s et le provider OpenTofu comme socle unique. Ajouter les briques manquantes : découverte de services interne, MariaDB managée TLS, credentials DB courts émis par le control plane, compatibilité MSAL complète, durcissement k3s, gestion déclarative des providers DNS/ACME et couverture de toute la matrice de services par des contrats typés, tests de conformité et exemples exécutables.

**Tech Stack:** Go 1.27, Ent/SQLite + MariaDB/PostgreSQL, Podman/systemd, k3s/kubectl, certmagic/acmez, miekg/dns, OpenTofu SDKv2, SvelteKit (build uniquement), clients de validation Python/Node/Go pour la compatibilité MSAL/MSI.

**Spec:**
- `docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md`
- `docs/superpowers/specs/2026-12-21-mini-cloud-design.md`
- `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`
- `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`

## Global Constraints

- Go pour tout le runtime/control plane/CLI/provider/contrôleurs ; Node uniquement pour le build du portail ; Python/Node éventuellement pour des scripts d’exemple et tests de compatibilité, jamais en runtime de production.
- Aucun secret réel dans Git, les logs, les erreurs, les réponses non autorisées, les manifests ou les sorties non sensibles ; secrets en `0600`, chiffrés au repos ou via secretRefs/KeyVault.
- TLS interne obligatoire sur tous les endpoints privés et toutes les connexions entre composants ; vérification de chaîne et du nom, aucun `tls_insecure_skip_verify`, `ssl_verify_cert=false` ou équivalent ; Let’s Encrypt optionnel pour le public.
- PKI interne : racine/intermédiaire ECDSA P-384 (5 ans/1 an), feuilles ECDSA P-256 90 jours, rotation automatique avec chevauchement et trust bundle distribué.
- Managed Identity sans secret utilisateur longue durée : sidecar local par pod, certificat court, jeton court, variables d’environnement standard `IDENTITY_ENDPOINT`/`IDENTITY_HEADER`/`MSI_ENDPOINT`/`MSI_SECRET`/`AZURE_POD_IDENTITY_AUTHORITY_HOST`, aucun `identity_key` dans le state/API.
- OpenTofu décrit toute l’infrastructure et toute la configuration des services ; aucun `null_resource`, provisioner, script shell arbitraire ou étape manuelle après amorçage.
- Compatibilité API/CLI/portail/provider : ajouts additifs ; les alias/legacy restent résolus ; les champs existants ne sont pas cassés sans période de compatibilité.
- Le dépôt reste agnostique des fournisseurs cloud commerciaux dans les contrats publics/UI/docs ; les intégrations DNS/DDNS sont exposées sous des noms de providers neutres, sauf la compatibilité d’API explicitement demandée (Key Vault aligné sur l’API Azure pour les SDK).
- **Aucune dépendance Vaultwarden / vaultwarden-secrets-api** : le KeyVault, les coffres natifs (`/vault/sets`) et Transit MiniCloud sont la solution interne unique de secrets. Les références actives à Vaultwarden sont retirées des exemples, docs, catalogues, templates et déploiements ; les specs historiques sont marquées superseded.
- Runtime par défaut mono-nœud `local-systemd-podman` ; k3s reste une cible mono-nœud/Deployment, pas une promesse HA multi-nœuds.
- `scripts/ci_local.sh`, `prek`, Gitleaks, Semgrep, Trivy, govulncheck et Graphify doivent rester verts ; chaque lot a ses tests Go et ses mises à jour de docs/exemples.

## Review Focus

Ces points sont les plus susceptibles de casser l’expérience utilisateur ou la sécurité et doivent être couverts par des tests dans les tâches indiquées :

1. **Un pod applicatif ne peut pas joindre une ressource via `127.0.0.1:port`** : chaque ressource joignable doit publier un nom interne résolvable depuis les pods et un endpoint TLS vérifiable (Tâches 3/4).
2. **MSAL ne peut pas utiliser une application OAuth pour `client_credentials`** : les flows utilisateur ET confidentiel/application à secret ou certificat doivent fonctionner sur `/identity/<tenant>/v1|v2.0`, sans casser les service principals (Tâche 1).
3. **`ManagedIdentityCredential` Python/Node/Go doit réellement obtenir un jeton du sidecar** avec les variables injectées, y compris avec `client_id` pour plusieurs identités, sans que le conteneur applicatif ne voie le certificat privé (Tâche 2).
4. **MariaDB managée** doit fonctionner en TLS, être déclarable en OpenTofu et permettre un accès applicatif pratique par MSI sans exposer de mot de passe longue durée dans le state ou les logs (Tâches 5/6).
5. **La rotation d’un certificat natif PostgreSQL/MariaDB** ne doit pas exiger un redémarrage manuel ni laisser un service en clair (Tâche 4).
6. **Un secret révélé via l’API ou utilisé par un pod** ne doit jamais apparaître dans l’audit, les logs, les variables de processus ou les manifests non protégés ; le RBAC `secrets/reveal`/`credentials/issue` est strictement scopé (Tâches 6/8/13).
7. **Un port de sidecar (MSI/TLS) ou une route privée** ne doit jamais être publié sur Internet ou accessible hors du pod/VPN (Tâches 3/4/11).
8. **Les exemples OpenTofu, Python et CLI doivent être exécutables** avec une base MariaDB/PostgreSQL, un conteneur applicatif MSI, et des identités réellement attribuées (Tâche 14).

## Cible produit et inventaire complet des ressources

### Modèle cible

Un utilisateur doit pouvoir :

1. amorcer MiniCloud sur un hôte (local/SSH) et créer tenant, souscription, projet, resource groups ;
2. déclarer ses identités : utilisateurs locaux, groupes, rôles, service principals, applications OIDC, managed identities système/user-assigned, credentials fédérés ;
3. déclarer ses services : bases SQL (PostgreSQL, **MariaDB uniquement**), cache (**Valkey**, **Memcached**), stockage S3, Drive, Git, messagerie (Artemis, NATS, MQTT), VPN, web statique, Container Apps, DNS, Notify, **KeyVault compatible API Azure**, coffres natifs, transit ;
4. consommer chaque service depuis un pod ou une application externe avec TLS vérifié, trust bundle interne, nom interne stable et MSI transparente ;
5. administrer : sauvegardes/restauration, rotation des secrets/certificats, quotas, locks, audit, réglages versionnés, DNS/DDNS/ACME, observabilité et alertes ;
6. tout déclarer via OpenTofu/portail/CLI/API, avec le même RBAC et le même audit.

### Matrice des ressources utilisateur

| Domaine | Ressources/objets | État actuel | Cible à atteindre |
|---|---|---|---|
| Organisation | tenant, subscription, project, resource group, tags, locks, quotas | existe | compléter la matrice de quotas par ressource et exports OpenTofu |
| Identité | users, groups, memberships, roles, role assignments, service principals, OIDC applications, app roles/mappings, MFA | existe | flux MSAL application `client_credentials` secret/cert, parité SDK, tests réels/MSI, docs autorité |
| Managed Identity | MSI système, user-assigned, federated credentials, sidecar par pod | existe | compatibilité azure-identity/MSAL testée, révocation/rotation, service discovery, certificats/claims documentés |
| Secrets | KeyVault, secretRefs, vault sets, transit keys, rotation | existe (API interne) | **API Key Vault alignée Azure** (secrets/keys/certificates, SDK azure-keyvault compatible), credentials DB courts, leases, rotation propagée, UI/CLI/OpenTofu ; **Vaultwarden supprimé** |
| Données SQL | `sql/postgresql`, `sql/mariadb` | `sql/postgresql` existe ; **MariaDB à créer** ; **`sql/mysql` retiré du catalogue public** | reload automatique TLS, backups testés, credentials courts MSI ; aucune image/ressource MySQL exposée |
| Cache | `cache/valkey`, `cache/memcached` | image Valkey derrière l’ancien nom `db/redis` ; Memcached absent | **retirer Redis du catalogue public** ; `cache/valkey` = mot de passe/ACL/TLS/health/backup ; `cache/memcached` = TLS sidecar privé, health/stats, aucun port public ; legacy `db/redis` caché/migration |
| Stockage | `storage/s3`, `storage/drive` | existe/TLS via sidecar | quotas, backup/restore, endpoints internes/TLS, credentials via secretRefs, tests de conformité |
| Git | `dev/git` (Forgejo) | existe/TLS via sidecar | admin/OIDC/webhooks? backup/restore, HTTPS interne, Git clone via TLS, tests |
| Messagerie | `messaging/broker` (Artemis), `eventbroker` (NATS), `mqtt` legacy | existe/TLS via sidecar | TLS natif/terminé, auth comptes/clients, files/topics, backup, health, exemples |
| Réseau | `network/dns-zone`, records, ingress, DDNS, `network/vpn` | existe | service discovery inter-pods, DNS interne, ACME multi-providers, VPN peers/backup/TLS |
| Web/Compute | `web/static`, `compute/container-app` | existe | probes HTTPS, service discovery, MSI/SDK example, rolling/restart, quotas, backups |
| Sécurité/PKI | CA interne, trust bundle, ACME, certificats | existe | rotation/reload complets, statut/expiration, ACME staging, config API/UI, sauvegarde CA |
| KeyVault/Vault/Transit | `security/keyvault`, `/vault/sets`, `/transit/keys` | existe | API data-plane Azure Key Vault (secrets/keys/certificates), SDK Python/Node/Go, UI/CLI/OpenTofu complets, rotation/leases, policies, remplacement définitif de Vaultwarden |
| Notifications | `notify/notify`, channels/messages | existe | UI/CLI/OpenTofu, delivery failure/health metrics, intégration alertes |
| Sauvegardes | `minicloud_resource_backup`, restore, host backup repo/snapshots | existe | couverture par service, planification/politique, tests de restauration réels |
| Exploitation | audit, opérations, réglages, hôte, runtime local/k3s | existe | observabilité, santé TLS/DB/DNS, portail/CLI complets, docs ops |

### Services et contrats à compléter en priorité

- **P0** : MariaDB managée, découverte de services/endpoints internes, credentials DB courts MSI, MSAL `client_credentials` application, reload TLS natif, compatibilité azure-identity testée.
- **P1** : Valkey TLS/ACL/backup et Memcached TLS/health, intégration complète KeyVault/vault/transit pour toutes les ressources, service discovery k3s Services, ACME/DNS provider configurable par API/UI, santé/observabilité.
- **P2** : durcissement k3s (Services/NetworkPolicy/PVC), portail/CLI exhaustifs, exemples multi-langages, matrices de compatibilité et docs d’exploitation.

---

## Phase 0 — Socle, contrats et harnais de conformité

### Task 0: Matrice de conformité et harnais de tests croisés

**Files:**
- Create: `docs/reference/resource-conformance-matrix.md`
- Create: `internal/integration/conformance_test.go`
- Modify: `scripts/ci_local.sh`

**Interfaces:**
- Produces: fonction `runResourceConformance(t, catalog.Type)` dans les tests d’intégration et table Markdown générée/maintenue listant chaque type provider/kind avec TLS, MSI, secrets, backup, actions, OpenTofu, portail, tests.
- Consumes: `internal/providers.RegisterAll`, `internal/catalog`, `internal/server` test environment.

- [ ] **Step 1:** écrire un test qui parcourt tous les `ResourceType` visibles du catalogue et échoue si un type n’a pas de ligne de matrice ou de test de conformité associé.
- [ ] **Step 2:** implémenter la table de matérialisation et vérifier l’échec attendu avant remplissage.
- [ ] **Step 3:** ajouter des scénarios de fumée par famille (SQL, stockage, Git/Drive, messaging, VPN, web, container, DNS, KeyVault, Notify, backup, identité).
- [ ] **Step 4:** exécuter `go test ./internal/integration -run Conformance` et `./scripts/ci_local.sh`.
- [ ] **Step 5:** commit `test: add resource conformance matrix and harness`.

---

## Phase 1 — Identité : MSAL, MSI et parité SDK

### Task 1: `client_credentials` MSAL pour applications OAuth + certificats

**Files:**
- Modify: `internal/store/ent/schema/oauthclient.go` (lien `principal_uid` ou décision documentée ci-dessous), `internal/domain/model.go`, `internal/store/oauth.go`, `internal/server/oauth_client_handlers.go`, `internal/server/identity_provider_handlers.go`
- Create: `internal/server/oauth_app_credentials_test.go`
- Modify: `provider-opentofu/resources_identity.go`, `provider-opentofu/resource_identity.go` si de nouveaux champs sont exposés

**Interfaces:**
- Décision d’implémentation : chaque `OAuthClient` confidentiel possède un `ServicePrincipal` lié (`Principal` kind `service_principal`, `subject="app:<clientID>"`), créé à la création de l’application et supprimé avec elle. `authenticateOAuthClient` accepte `client_secret` **ou** `private_key_jwt` par certificat ; `client_credentials` résout d’abord un service principal explicite puis un `OAuthClient` lié et émet un jeton scopé court pour son principal.
- Produces: `POST /identity/{tenant}/v1/token` et `/v2.0/token` fonctionnels pour `ConfidentialClientApplication` (secret et certificat) avec scopes `api://minicloud/.default` et scopes API connus ; `GET /applications/{clientId}` expose le `servicePrincipalId` lié (non secret).

- [ ] **Step 1:** tests rouges : création d’une application confidentielle avec secret puis `client_credentials`, création d’une application avec `clientCertificate` puis `client_credentials` avec assertion `ES256`/`RS256`, audience `/v1` et `/v2.0`, refus d’un certificat non lié, rotation/révocation.
- [ ] **Step 2:** ajouter le champ/lien de principal et les migrations Ent générées ; mettre à jour création/suppression/rotation d’application.
- [ ] **Step 3:** généraliser `authenticateOAuthClient` pour secret, `client_assertion`, `private_key_jwt`, et l’utiliser dans `authorization_code`, `refresh_token` et `client_credentials`.
- [ ] **Step 4:** vérifier qu’un jeton `client_credentials` d’application est accepté par l’API et le RBAC du principal lié, et qu’une application supprimée voit son jeton rejeté.
- [ ] **Step 5:** ajouter un test de découverte `.well-known/openid-configuration` mentionnant `client_credentials` et `private_key_jwt`.
- [ ] **Step 6:** `go test ./internal/server ./internal/store` puis commit `feat(identity): support MSAL client_credentials for OAuth applications`.

### Task 2: Compatibilité réelle `azure-identity` / MSI et documentation MSAL

**Files:**
- Create: `examples/python/msi_mariadb/app.py`, `examples/python/msi_mariadb/requirements.txt`, `examples/python/msi_mariadb/README.md`
- Create: `examples/node/msi-client/` (client minimal Node utilisant l’endpoint local et JWKS)
- Create: `docs/compatibility/msal-azure-identity.md`
- Modify: `internal/msi/agent.go`, `internal/msi/msi_test.go`, `internal/server/msi.go`

**Interfaces:**
- Sidecar : accepter `api-version`, `Metadata: true` ou `X-IDENTITY-HEADER`, `resource` ou `scope`, `client_id`/`object_id`/`msi_res_id`, GET/POST compatibles avec les chemins IMDS/App Service. `GET /api/v1/tenants/{tenant}/userAssignedIdentities` et `PUT .../identity` restent la source de vérité des identités liées.
- Produces: tableau de compatibilité documenté (ce qui utilise `azure-identity` vs MSAL, autorités `/v1` et `/v2.0`, limites connues) et exemples exécutables dans un pod.

- [ ] **Step 1:** test Go simulant les requêtes réelles de `azure-identity` Python/Node (headers, query, réponses JSON, `client_id` multiple, erreur identité absente) et test du cache/rotation de certificat.
- [ ] **Step 2:** compléter l’agent sidecar et vérifier qu’aucun secret/certificat n’est monté dans le conteneur applicatif (test runtime local et k3s).
- [ ] **Step 3:** écrire les exemples Python/Node et un `README` avec variables réelles d’un pod MiniCloud ; ajouter le test statique CI vérifiant l’existence des fichiers et l’absence de secret en dur.
- [ ] **Step 4:** documenter précisément : MSAL pour utilisateur/service principal, `azure-identity` pour MSI ; ne pas promettre que MSAL Python gère MSI.
- [ ] **Step 5:** commit `docs(identity): add MSAL/azure-identity compatibility matrix and examples`.

---

## Phase 2 — Réseau, service discovery et TLS privé de bout en bout

### Task 3: Service discovery interne et endpoints privés

**Files:**
- Create: `internal/serviceendpoint/endpoint.go`, `internal/serviceendpoint/endpoint_test.go`
- Modify: `internal/providers/common.go`, `internal/providers/containerapp.go`, `internal/resources/service.go`, `internal/store/resources.go`, `internal/dnsserver/server.go`, `internal/ingress/sync.go`, `internal/server/architecture_handlers.go`
- Modify runtime local : `internal/runtime/local/driver.go`, `internal/runtime/local/unit.go`, `internal/runtime/local/unit_test.go`
- Modify k3s : `internal/runtime/k3s/driver.go`, `internal/runtime/k3s/driver_test.go`

**Interfaces:**
- Produces: pour chaque ressource exposant un port, sorties additives `internalHost` (`<name>.<project>.<tenant>.<internalDomain>`), `internalPort`, `internalUrl` (`https://...` pour HTTP, protocole/TLS pour les autres) et entrée `service-registry`/DNS interne ; les sorties historiques `host`/`port` restent compatibles pour les clients hôte.
- Runtime local : chaque pod reçoit la résolution du hostname interne vers le gateway hôte (ou DNS MiniCloud) et ne publie toujours que les ports ingress nécessaires ; aucun port de sidecar n’est publié.
- k3s : générer des `Service` Kubernetes (ClusterIP) + `hostAliases`/DNS d’ingress pour chaque endpoint ; les pods consomment `internalHost`/`internalPort` sans `127.0.0.1` inter-pod.

- [ ] **Step 1:** tests rouges pour `internalHost` DNS résolu depuis un pod (local et manifest k3s), stable après restart, et certificat SAN vérifié pour ce hostname.
- [ ] **Step 2:** implémenter `serviceendpoint` et exposer les nouvelles sorties dans les providers/réponse API ; garder `host`/`port` compatibles.
- [ ] **Step 3:** ajouter les routes DNS internes/ingress privé TLS et mettre à jour le DNS autoritaire pour résoudre les hôtes internes ; tester via `dnsserver` et `ingress` avec CA interne.
- [ ] **Step 4:** adapter le runtime local (DNS/host alias du pod) et le manifest k3s (Service + DNS/hostAlias) ; test unitaire des unités/manifests.
- [ ] **Step 5:** vérifier qu’un Container App Python dans un pod peut joindre une ressource SQL via `internalHost`/`internalPort` avec TLS et MSI.
- [ ] **Step 6:** commit `feat(network): add internal service discovery and private endpoints`.

### Task 4: TLS native et rechargement automatique des certificats de moteurs

**Files:**
- Modify: `internal/providers/common.go`, `internal/providers/sql.go`, `internal/providers/storage.go`, `internal/providers/git.go`, `internal/providers/containerapp.go`
- Modify: `internal/runtime/local/unit.go`, `internal/runtime/k3s/driver.go`, `internal/database/managed.go`
- Create: `internal/certreload/reloader.go`, `internal/certreload/reloader_test.go`

**Interfaces:**
- Produces: `certreload.Reloader` (ou hooks runtime) qui observe les feuilles de CA internes montées et exécute un reload typé : PostgreSQL `SELECT pg_reload_conf()` via connexion admin TLS, MariaDB `RELOAD`/`FLUSH SSL`, ou redémarrage contrôlé si le moteur ne peut pas recharger. Les certificats sont montés depuis `pki/leaves/tls-<uid>` par host mount/read-only, pas copiés une seule fois dans un fichier de config immuable.
- Toutes les ressources non natives passent par le sidecar TLS générique ; les moteurs natifs (PostgreSQL/MariaDB) ont TLS natif et reload testé.

- [ ] **Step 1:** test rouge : rotation forcée d’une feuille TLS pendant qu’un serveur factice tourne ; vérifier que le fichier monté change et que le hook de reload est appelé une seule fois pour la ressource concernée.
- [ ] **Step 2:** implémenter le montage des feuilles et le `Reloader` avec backoff/logs sans secret ; brancher `postgresProviderTLS`, `mariadbProviderTLS` et `database.BuildManagedSpec`.
- [ ] **Step 3:** ajouter les tests de non-régression TLS : certificat CA externe refusé, hostname/SAN incorrect refusé, clair refusé (`hostssl`/`require-secure-transport`).
- [ ] **Step 4:** `go test ./internal/certreload ./internal/providers ./internal/database` et commit `feat(tls): reload native database certificates automatically`.

---

## Phase 3 — Données, MariaDB et credentials courts via MSI

### Task 5: Provider `sql/mariadb` managé et TLS (sans MySQL)

**Files:**
- Create: `internal/providers/mariadb.go`, `internal/providers/mariadb_test.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/service_metadata.go`, `internal/providers/common.go`, `internal/providers/catalog_test.go`, `internal/providers/sql.go`, `internal/providers/sql_test.go`, `internal/database/managed.go`
- Modify: `docs/usage.md`, `docs/architecture.md`, `docs/administration.md`, `portal/src/lib/screens/*`, `examples/homelab/platform/main.tf`, `examples/homelab/platform/variables.tf`
- Modify: `docs/usage.md`, `docs/architecture.md`, `examples/homelab/platform/main.tf`, `examples/homelab/platform/variables.tf`

**Interfaces:**
- Ajouter `sql/mariadb` (image `docker.io/library/mariadb:11.4`, plan small/medium/large), contrat `databases`, `users`, `vault`, `secrets`, `exposure`, `host`, `tls`, `storageGb`, `version`, `image` ; actions `backup`, `restore`, `rotate-secret`, `restart` ; provider admin `mariadbAdmin` via protocole MariaDB TLS vérifié.
- **Retirer MySQL du catalogue utilisateur** : supprimer `sql/mysql` des types visibles, images par défaut, docs, exemples, portail et tests. Un ancien type `sql/mysql` éventuellement conservé comme alias caché de compatibilité doit résoudre vers une erreur explicite de migration ou vers `sql/mariadb`, jamais vers une image MySQL. Le driver SQL interne (protocole MariaDB) reste autorisé mais n’est jamais présenté comme un service MySQL.
- Décision : le control-plane MariaDB (`BuildManagedSpec` mode `mariadb`) reçoit aussi TLS natif et un DSN TLS vérifié, avec `require-secure-transport=ON`.

- [ ] **Step 1:** tests rouges : catalogue contient `sql/mariadb` et **ne contient plus `sql/mysql` visible**, création d’une ressource MariaDB avec `databases/users`, réconciliation idempotente via admin mock TLS, secretRefs utilisateur générés, TLS args/CA/key montés, refus d’une connexion admin sans CA vérifiée ; test de migration/erreur claire pour un ancien `sql/mysql`.
- [ ] **Step 2:** implémenter `mariadbProvider` partageant la logique SQL et les hooks TLS ; ajouter `mariadbProviderTLS` (cert/key/CA + args `--ssl-ca --ssl-cert --ssl-key --require-secure-transport=ON`).
- [ ] **Step 3:** implémenter `mariadbAdmin` avec DSN TLS `verify-full` et tests de rotation de password.
- [ ] **Step 4:** ajouter les exemples OpenTofu `sql/mariadb`, les variables d’image/version et la documentation de connexion TLS/MSI ; nettoyer toutes les mentions MySQL du portail, du CLI, des docs et des exemples.
- [ ] **Step 5:** lancer `go test ./internal/providers ./internal/database`, vérifier `grep -R "sql/mysql\|MySQL"` ne laisse que des notes de compatibilité/migration explicites, mettre à jour Graphify, commit `feat(sql): add MariaDB managed service and remove MySQL from public catalog`.

### Task 6: Credentials de base de données courts et sans secret durable côté client

**Files:**
- Create: `internal/store/ent/schema/credentiallease.go`, `internal/domain/credential.go`, `internal/store/credential_leases.go`, `internal/credentials/broker.go`, `internal/credentials/broker_test.go`
- Create: `internal/server/database_credentials_handlers.go`, `internal/server/database_credentials_test.go`
- Modify: `internal/controller/controller.go`, `internal/resources/service.go`, `internal/providers/sql.go`, `internal/providers/sql_test.go`, `provider-opentofu/` (data source/action ou ressource de lecture)

**Interfaces:**
- `type CredentialLease { UID, TenantUID, ResourceUID, Username, ExpiresAt, SecretRef, Status }` (secretRef pointe vers le stockage chiffré ; la valeur n’est jamais journalisée ni retournée hors réponse HTTPS/RBAC).
- Endpoint :
  - `POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue` avec `{user, ttlSeconds}` ; exige `secrets/reveal` ou permission dédiée `credentials/issue` sur la ressource ; exige une identité MSI ou un bearer autorisé.
  - `DELETE /api/v1/.../credentials/{leaseUID}` / contrôleur périodique pour rotation/révocation à expiration.
- `sqlProvider` expose `IssueCredential(ctx, resource, user, ttl)` qui génère un mot de passe aléatoire, l’applique au backend (`ALTER USER`/`CREATE OR REPLACE USER` via connexion admin TLS), l’enregistre chiffré dans un lease, et programme la rotation à l’expiration.

- [ ] **Step 1:** tests rouges : émission de lease via un jeton MSI + RBAC ressource, lecture unique du secret, expiration/rotation par contrôleur, invalidité après suppression de l’identité, audit sans valeur secrète, refus d’un reader non autorisé.
- [ ] **Step 2:** implémenter schéma Ent + store + génération des migrations.
- [ ] **Step 3:** implémenter le broker et l’action provider SQL MariaDB/PostgreSQL avec connexion admin TLS ; ne jamais écrire le mot de passe dans `Resource.Spec`, `Outputs` ou logs.
- [ ] **Step 4:** ajouter la boucle contrôleur de ménage et les hooks de rotation ; tester la concurrence/leases.
- [ ] **Step 5:** mettre à jour les exemples Python (`credentials:issue` plutôt que reveal longue durée) et la doc sécurité/RBAC.
- [ ] **Step 6:** commit `feat(data): add short-lived database credential leases`.

### Task 7: Complétude des services restants (Valkey, Memcached, S3, Drive, Git, messaging, VPN, web, container-app)

**Files:**
- Create: `internal/providers/valkey.go`, `internal/providers/memcached.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/common.go`, `internal/providers/service_metadata.go`, `internal/providers/storage.go`, `internal/providers/drive.go`, `internal/providers/git.go`, `internal/providers/messaging.go`, `internal/providers/vpn.go`, `internal/providers/web.go`, `internal/providers/containerapp.go`
- Create/Modify tests de conformité par service sous `internal/providers/*_test.go`
- Modify: `examples/homelab/platform/main.tf` et docs de chaque service

**Interfaces:**
- Chaque type du catalogue doit avoir : schéma `additionalProperties:false`, TLS vérifié, injecter les variables MSI/trust bundle sans écraser `spec.env`, healthcheck/Observe, actions `backup/restore/rotate-secret/restart` selon pertinence, secretsKeyVault/générés en `secretRefs`, outputs `internalHost`/`internalPort`/`internalUrl`, limite quota/plan.
- `cache/valkey` : remplacer le nom public `db/redis`/« MiniCloud Redis » ; image `docker.io/valkey/valkey:8`, mot de passe/ACL généré, TLS natif ou sidecar TLS générique, healthcheck `PING`, snapshot/backup si activé ; `db/redis` reste uniquement un alias caché de migration (jamais affiché dans catalogue/UI/docs).
- `cache/memcached` : image Memcached épinglée, aucune exposition publique, TLS obligatoire via sidecar interne (le protocole Memcached n’a pas de TLS natif standard), healthcheck `stats`, limites mémoire/CPU, pas de sauvegarde durable par défaut (cache éphémère) mais action `restart`/`flush` contrôlée ; secrets/SASL uniquement si l’image ciblée le supporte.
- `storage/s3` : MinIO avec TLS/CA, credentials générés, bucket versioning/retention, admin TLS vérifié.
- `storage/drive`, `dev/git`, `messaging/*`, `network/vpn`, `web/static`, `compute/container-app` : endpoints internes TLS, admin/backups, variables MSI visibles, tests de non-régression.

- [ ] **Step 1:** tests de conformité génériques et tests spécifiques TLS/MSI/admin/backup pour chaque service ; échec attendu sur les services incomplets.
- [ ] **Step 2:** compléter les providers et leurs schémas/actions ; ajouter `cache/valkey` (sans branding Redis public), `cache/memcached` et TLS/health/limites documentés ; ajouter tests de migration/absence de Redis dans le catalogue public.
- [ ] **Step 3:** ajouter les tests d’exemple OpenTofu/CLI pour chaque famille et vérifier les actions.
- [ ] **Step 4:** commit `feat(catalog): complete service contracts, TLS, health and backups`.

---

## Phase 4 — PKI, ACME, DNS/DDNS et configuration déclarative

### Task 8: API Key Vault alignée Azure et extinction de Vaultwarden

**Files:**
- Create: `internal/server/keyvault_azure_handlers.go`, `internal/server/keyvault_azure_test.go`, `internal/keyvault/azureapi.go`, `internal/keyvault/azureapi_test.go`
- Modify: `internal/server/server.go`, `internal/domain/model.go`, `internal/store/records.go`/schemas Ent nécessaires (métadonnées de secrets: `contentType`, `tags`, `enabled`, `nbf`, `exp`, versions), `internal/vault/vault.go`, `internal/transit/transit.go`, `internal/pki/pki.go`
- Modify: `docs/architecture.md`, `docs/usage.md`, `docs/administration.md`, `docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md` (marquer Vaultwarden superseded), `examples/homelab/platform/main.tf`, `portal/src/lib/screens/VaultScreen.svelte`

**Interfaces:**
- **Data plane Azure Key Vault compatible** exposé sur l’URL du vault (`https://<vault-name>.<project>.<tenant>.<internalDomain>` ou base configurable) et routé par l’ingress interne TLS :
  - Secrets : `PUT/GET /secrets/{name}?api-version=7.4`, `GET/PATCH/DELETE /secrets/{name}/{version}`, `GET /secrets`, `GET /secrets/{name}/versions`, réponses `SecretBundle`/`SecretItem` (`value`, `id`, `contentType`, `attributes.enabled`, `created`, `updated`, `nbf`, `exp`, `tags`, `recoveryLevel`), erreurs Azure (`SecretNotFound`, `Forbidden`, etc.), pagination `nextLink`.
  - Keys : `GET/PUT /keys/{name}`, `GET/PATCH/DELETE /keys/{name}/{version}`, `GET /keys`, `POST /keys/{name}/{version}/encrypt|decrypt|sign|verify|wrapkey|unwrapkey` adossés à Transit/PKI avec au minimum RSA/EC/oct selon disponibilité et matrice de compatibilité explicite.
  - Certificates : `GET/PUT/PATCH/DELETE /certificates/{name}` et `/certificates/{name}/{version}`, émission/import/export public uniquement, adossés à la PKI interne (pas de clé privée exportée).
  - Authentification : Bearer JWT MSI/service principal vérifié par le control plane, mapping RBAC explicite (`keyvault/secrets/read|write|delete`, `keyvault/keys/read|write|use`, `keyvault/certificates/read|write`) ; aucune révélation de secret dans Audit/Logs ; versionnement/rotation compatibles avec les SDK `azure-keyvault-secrets`, `azure-keyvault-keys`, `azure-keyvault-certificates` (Python/Node/Go) via `ManagedIdentityCredential`.
- **Suppression Vaultwarden** : retirer toute dépendance, ressource, secret, template, variable, doc ou exemple actif lié à Vaultwarden/vaultwarden-secrets-api ; les guides indiquent KeyVault/Vault/Transit comme solution interne unique ; les anciennes specs sont marquées historiques/superseded.

- [ ] **Step 1:** tests rouges wire-level Azure Key Vault secrets (PUT/GET/list/versions/PATCH/DELETE, api-version, formes JSON, erreurs, pagination, RBAC, audit sans valeur), tests keys/certificates et test d’exemples SDK Python/Node/Go si disponibles ; tests vérifiant qu’aucune référence Vaultwarden ne reste dans les fichiers actifs/exemples/templates.
- [ ] **Step 2:** implémenter le modèle de métadonnées/versions de secrets et les handlers Azure compatibles derrière l’ingress TLS ; brancher secrets, keys et certificates sur Vault/Transit/PKI existants.
- [ ] **Step 3:** définir et documenter le mapping RBAC/Azure permissions ; interdire toute fuite de valeur dans les logs/audit/erreurs et tester les cas 401/403/404/409.
- [ ] **Step 4:** ajouter les SDK/tests de compatibilité et exemples `SecretClient(vault_url=..., credential=ManagedIdentityCredential())` ; mettre à jour OpenTofu/CLI/portail pour créer/lire les secrets via le même modèle.
- [ ] **Step 5:** purger Vaultwarden et vaultwarden-secrets-api des exemples/docs/catalogues/templates actifs ; mettre à jour les specs et exécuter `grep -R "Vaultwarden\|vaultwarden"` pour ne garder que les notes historiques explicites.
- [ ] **Step 6:** lancer les tests, `scripts/ci_local.sh`, Graphify, commit `feat(keyvault): expose Azure-compatible Key Vault API and retire Vaultwarden`.

### Task 9: Gestion API/UI des providers DNS/ACME et de la PKI

**Files:**
- Modify: `internal/settings/service.go`, `internal/server/dns_providers.go`, `internal/ddns/provider.go`, `cmd/cloudd/main.go`, `internal/ingress/ingress.go`
- Create: `internal/server/dns_provider_handlers.go`, `internal/server/dns_provider_handlers_test.go`, `provider-opentofu/resource_dns_provider_config.go` (ou setting)
- Modify: `portal/src/lib/screens/PlatformSettingsScreen.svelte` / écran Réseau

**Interfaces:**
- Section de réglage versionnée `dns` (ou ressource `network/dns-provider`) : providers `name/provider/zone/hostname/endpoint/ttl/options/secretFiles/secretEnv/updateIp/dns01`, secrets en champs write-only/chiffrés ; `GET /api/v1/dns/providers` reste le catalogue ; `GET/PUT /api/v1/settings/dns` recharge les providers à chaud sans redémarrage.
- Ajouter le statut ACME/certificats : `GET /api/v1/pki/status` (CA, dates, feuilles, prochain renouvellement, erreurs des derniers challenges) sans exposer de clé privée.

- [ ] **Step 1:** tests rouges de réglage versionné + hot reload des routes DNS/ACME, secrets jamais relus, validation des schémas provider, conflit 409.
- [ ] **Step 2:** implémenter le stockage settings/chiffré et brancher `cloudd`/ingress sur le rechargement.
- [ ] **Step 3:** ajouter les endpoints `/api/v1/dns/providers`, `/api/v1/pki/status`, CLI `minicloud dns providers ...` et écrans portail.
- [ ] **Step 4:** test d’échec provider (DNS-01 challenge) : statut visible, pas de secret dans l’erreur, route non supprimée.
- [ ] **Step 5:** commit `feat(dns): manage DNS/ACME providers through versioned settings`.

### Task 10: Couverture DNS/ACME/DDNS et durcissement production

**Files:**
- Modify: `internal/ddns/provider.go`, `internal/ddns/providers_api.go`, `internal/ddns/providers_rfc2136.go`, `internal/ingress/dns01_ovh.go`, `internal/ddns/ddns_test.go`
- Create: `internal/ddns/providers_extra_test.go`, `docs/operations/certificates-dns.md`

**Interfaces:**
- Ajouter au minimum les providers courants attendus par les utilisateurs : PowerDNS API, Gandi LiveDNS, Scaleway/OVH variantes si retenues, plus les presets DynDNS2 ; conserver OVH/Cloudflare/Hetzner/deSEC/DigitalOcean/RFC2136/DuckDNS/Dynv6/Dynu/No-IP/FreeDNS.
- Garantir `DNS01Router`, propagation configurable, retries/backoff, ACME staging CA configurable (`settings/tls.letsencryptStaging`), rotation CA, sauvegarde/restauration de `pki/` et trust bundle.

- [ ] **Step 1:** tests httptest/mock pour chaque nouveau provider + tests d’erreurs (auth, quota, propagation) sans chemin secret dans les messages.
- [ ] **Step 2:** implémenter les providers manquants et les options de configuration TLS/ACME staging.
- [ ] **Step 3:** tests de reprise après échec challenge et nettoyage TXT ; tests de rotation CA avec validations anciennes/nouvelles.
- [ ] **Step 4:** documenter le runbook (comptes ACME, zones, DNS-01 wildcard, DDNS, migration CA).
- [ ] **Step 5:** commit `feat(dns): expand provider coverage and harden ACME/DDNS operations`.

---

## Phase 5 — Runtime, praticité, exploitation et sécurité

### Task 11: k3s production-ready et parité locale

**Files:**
- Modify: `internal/runtime/k3s/driver.go`, `internal/runtime/k3s/driver_test.go`
- Create: `internal/runtime/k3s/manifest.go`, `internal/runtime/k3s/network_test.go`
- Modify: `internal/runtime/local/driver.go`, `internal/runtime/local/unit.go`, `internal/runtime/local/driver_test.go`

**Interfaces:**
- k3s : Deployment + Service (ClusterIP) par port, ConfigMaps/Secrets natifs (pas de secrets dans argv), PVC/volume logique, `hostPath` limité aux certificats/trust/binaires locaux, NetworkPolicy par défaut sauf ingress/egress autorisés, `Exec` et logs, labels/annotations MiniCloud, gestion propre des suppressions.
- local : pods sains après restart, alias DNS/service interne, publication uniquement des ports déclarés, `pod rm` propre, rotation sans redémarrage du sidecar.

- [ ] **Step 1:** tests manifest k3s vérifiant Services, Secret, NetworkPolicy, volumes, absence de secret dans les logs/argv et parité de noms entre runtime local/k3s.
- [ ] **Step 2:** implémenter Service/NetworkPolicy/PVC et le service discovery k3s ; adapter le driver local aux mêmes contrats.
- [ ] **Step 3:** test de cycle de vie : Ensure/Observe/Exec/Logs/Delete + recréation après suppression ; test des Pods avec sidecars MSI/TLS joints.
- [ ] **Step 4:** commit `feat(runtime): harden k3s and local pod parity`.

### Task 12: Observabilité, santé, sauvegardes et durcissement sécurité

**Files:**
- Create: `internal/observability/health.go`, `internal/observability/health_test.go`
- Modify: `internal/server/server.go` (endpoints `/api/v1/health`/`/metrics` selon décision), `internal/server/architecture_handlers.go`, `internal/controller/controller.go`, `internal/notify/*`, `internal/audit/*`, `internal/server/platform_services.go`
- Modify: `internal/backup/*`, `internal/lifecycle/*`, `scripts/ci_local.sh`, `.github/workflows/security.yml`

**Interfaces:**
- Health : statut global par composant (PKI/certs expirant, DB/DSN/TLS, DNS providers, runtime/systemd/k3s, sauvegardes, OAuth/JWKS), sans secret ; événements audit/notify sur échec renouvellement/sauvegarde/DB.
- Backups : vérifier backup/restore réel par service (au moins SQL, S3, Drive, Git, Vault), test de restauration dans CI hors PODMAN optionnel ; documenter RPO/RTO.
- Sécurité : SBOM/Trivy, rotation clés maître/signature/JWKS avec overlap, rate-limits, audit des actions sensibles, vérification des permissions de fichiers.

- [ ] **Step 1:** tests de santé (cert expiré, DB down, DNS provider down, backup en retard) et absence de fuites de secrets dans `/health`/logs/audit.
- [ ] **Step 2:** implémenter les endpoints/contrôleurs et les notifications Gotify/Notify.
- [ ] **Step 3:** ajouter les tests de backup/restore par service et les drills documentés.
- [ ] **Step 4:** mettre à jour le workflow sécurité et le scan CI.
- [ ] **Step 5:** commit `feat(ops): add health, observability, backup drills and security hardening`.

---

## Phase 6 — OpenTofu, CLI, portail, documentation et exemples

### Task 13: Complétude OpenTofu/CLI/portail pour toutes les ressources

**Files:**
- Modify: `provider-opentofu/main.go`, `provider-opentofu/*.go`
- Modify: `internal/cli/*.go`, `internal/server/*.go` (endpoints manquants)
- Modify: `portal/src/lib/screens/*`, `portal/src/lib/portalRoutes.ts`, `portal/src/lib/components/*`
- Create: `provider-opentofu/resource_dns_provider_config.go`, `provider-opentofu/resource_database_credential.go` (ou data source/action selon design), `portal/src/lib/screens/IdentityManagedIdentitiesScreen.svelte` extensions

**Interfaces:**
- Chaque objet manipulable par API (providers DNS, credentials DB, UAI, credentials fédérés, sauvegardes, réglages TLS/ingress/backup, certificats/statut) possède une représentation OpenTofu (ressource/data source/attribut sensible) **ou** est couvert par une ressource `minicloud_setting` documentée ; aucun objet d’infrastructure ne reste CLI-only.
- CLI : `minicloud dns providers`, `minicloud identity user-assigned`, `minicloud identity federated-credential`, `minicloud db credentials`, `minicloud pki status`, `minicloud system health`.
- Portail : écrans identité/MSI/UAI/fédération, réseau/DNS providers, certificats/PKI, santé, credentials DB ; formulaires générés depuis les schémas, erreurs sans secrets.

- [ ] **Step 1:** tests provider/CLI/API pour chaque nouvel objet (Create/Read/Update/Delete/Import, 404 drift, sensibilité, conflits, RBAC).
- [ ] **Step 2:** implémenter les ressources/provider et endpoints manquants ; mettre à jour l’OpenAPI.
- [ ] **Step 3:** ajouter les écrans portail et tests statiques/build ; ne régénérer les captures que si l’UI change visuellement.
- [ ] **Step 4:** étendre `examples/homelab/platform/main.tf` : **MariaDB uniquement** (aucun exemple MySQL), MSI système + UAI, fédération, credentials DB courts, DNS providers, TLS interne, sauvegardes, réglages ; ajouter `examples/homelab/bootstrap` variables correspondantes.
- [ ] **Step 5:** commit `feat(iac): complete OpenTofu/CLI/portal coverage for all resources`.

### Task 14: Documentation de compatibilité, exemples et critères d’acceptation

**Files:**
- Create: `docs/compatibility/msal-azure-identity.md`, `docs/operations/mariadb-msi.md`, `docs/operations/dns-certificates.md`
- Modify: `README.md`, `docs/architecture.md`, `docs/usage.md`, `docs/administration.md`, `docs/examples/homelab.md`, `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`
- Modify: `examples/python/msi_mariadb/app.py`, `examples/node/...`, `examples/homelab/...`

**Interfaces:**
- Documentation honnête : matrice « promesse / implémenté / testé / limite » pour MSAL, MSI, azure-identity, MariaDB, service discovery, k3s, PKI/ACME, DNS providers, sauvegardes.
- Exemple Python final utilisant `azure-identity.ManagedIdentityCredential` → `credentials:issue` (ou fallback secretRefs/KeyVault documenté) → MariaDB TLS vérifié, avec hôte interne/service discovery et variables de pod.

- [ ] **Step 1:** vérifier tous les exemples avec tests statiques et scénarios Go/httptest ; ajouter un smoke test Python/Node si l’environnement CI le permet, sinon documenter la commande de validation locale.
- [ ] **Step 2:** mettre à jour toutes les mentions obsolètes (`127.0.0.1` inter-pods, `sql/mariadb` absent, MSAL partiel, k3s future, `identity_key`, etc.).
- [ ] **Step 3:** ajouter la checklist d’acceptation finale et le tableau des limites restantes assumées (mono-nœud, pas HA, seuils de compatibilité MSAL).
- [ ] **Step 4:** lancer `./scripts/ci_local.sh`, `go vet`, scans sécurité, `graphify update .`, puis commit `docs: document mini-cloud target reality and examples`.

---

## Ordre d’exécution recommandé et dépendances

1. **Lot A (bloquant l’ambition « pratique »)** : Tâche 0 → Tâche 1 (MSAL application) → Tâche 2 (MSI SDK) → Tâche 3 (service discovery) → Tâche 5 (MariaDB) → Tâche 6 (credentials courts).
2. **Lot B (sécurité et exploitation)** : Tâche 4 (reload TLS natif) → Tâche 8 (API Key Vault Azure + suppression Vaultwarden) → Tâche 9 (DNS/ACME settings) → Tâche 10 (providers/ACME hardening) → Tâche 12 (santé/backups/sécurité).
3. **Lot C (couverture produit)** : Tâche 7 (services restants) → Tâche 11 (k3s/local parity) → Tâche 13 (OpenTofu/CLI/portail) → Tâche 14 (docs/exemples/acceptation).

Chaque tâche est livrable indépendamment avec son test et son commit ; les lots peuvent être exécutés par des sous-agents parallèles uniquement après la livraison des interfaces partagées des tâches 3, 4 et 6 (service discovery, TLS mount/reload, credential leases).

## Critères d’acceptation globaux

- Un utilisateur peut créer via OpenTofu un tenant/projet/RG, une MariaDB managée, un Container App Python avec MSI, un secret/credential DB, un DNS/ACME interne/public et un backup, puis l’application Python se connecte en TLS vérifié à MariaDB via un hostname interne, sans mot de passe longue durée ni secret monté dans l’application.
- `ManagedIdentityCredential` (Python/azure-identity) et les clients MSAL pour l’autorité MiniCloud (`/identity/<tenant>/v1` et `/v2.0`) fonctionnent sur les flux documentés ; les limites non supportées sont explicites et testées comme refusées.
- Chaque type du catalogue est dans la matrice de conformité et passe les tests TLS, RBAC, secrets, backup/action, OpenTofu et portal/CLI ; le catalogue public expose **Valkey et Memcached**, jamais Redis/MySQL.
- Azure Key Vault SDK (`azure-keyvault-secrets/keys/certificates` avec `ManagedIdentityCredential`) peut consommer le vault MiniCloud sur son URL interne TLS ; Vaultwarden/vaultwarden-secrets-api ne sont plus requis ni référencés dans les déploiements et exemples actifs.
- PKI/ACME/DNS/DDNS : providers configurables par API/UI, rotation CA/feuilles, reload sans redémarrage manuel, trust bundle vérifié, aucun mode TLS dégradé.
- Runtime local et k3s : endpoints privés internes fonctionnels, ports de sidecar non exposés, manifests testés, suppression/recréation idempotente.
- `scripts/ci_local.sh`, sécurité, Graphify et documentation sont verts ; aucune promesse infondée dans README/docs.
