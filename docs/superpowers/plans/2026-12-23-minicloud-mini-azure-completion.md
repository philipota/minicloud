# MiniCloud — Plan de complétion « mini-cloud Azure sécurisé et pratique »

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (or superpowers:executing-plans) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Atteindre un mini-cloud auto-hébergé complet, sécurisé et pratique, où tout utilisateur peut déclarer, consommer et exploiter toutes les ressources (identités, bases de données, stockage objet unifié, Git, messagerie Artemis unifiée, VPN, web, containers, DNS, PKI, sauvegardes) via API/CLI/portail/Terraform (OpenTofu), avec une compatibilité réelle avec les SDK/API Azure, MSAL/azure-identity et des chemins TLS/MSI de bout en bout.

**Architecture:** Conserver le control plane Go API-first, la PKI interne, les pods locaux/k3s et le provider OpenTofu comme socle unique, en réutilisant des composants open source maintenus (MinIO, ActiveMQ Artemis, MariaDB, PostgreSQL, Valkey, Memcached, Forgejo, Sync-in, Snikket/Prosody, Jitsi Meet, wg-easy, nginx, certmagic/acmez, miekg/dns) et sans dupliquer les moteurs. Ajouter les briques manquantes : découverte de services interne, MariaDB managée TLS, credentials DB courts émis par le control plane, compatibilité MSAL/Azure SDK généralisée avec MSI/SPN partout, stockage objet unique MinIO exposant S3 et Azure Blob REST, messagerie unique Artemis exposant AMQP/JMS/MQTT et la compatibilité Service Bus/Event Hubs, durcissement k3s, gestion déclarative DNS/ACME, services partagés MiniCloud Chat (backend interne Snikket/Prosody), MiniCloud Meet (backend interne Jitsi Meet), MiniCloud Drive (Sync-in) et MiniCloud VPN self-service avec comptes utilisateurs automatiques, réunions et permissions spécifiques contrôlées, et administration systématique de chaque capacité dans API, CLI, portail et Terraform/OpenTofu.

**Tech Stack:** Go 1.27, Ent/SQLite + MariaDB/PostgreSQL, MinIO/S3, ActiveMQ Artemis, Valkey, Memcached, Sync-in, Snikket/Prosody (backend interne MiniCloud Chat), Jitsi Meet (backend interne MiniCloud Meet), Podman/systemd, k3s/kubectl, certmagic/acmez, miekg/dns, OpenTofu SDKv2, SvelteKit (build uniquement), clients de validation Python/Node/Go pour la compatibilité MSAL/azure-identity/SDK Azure.

**Spec:**
- `docs/superpowers/specs/2026-12-23-minicloud-azure-compatible-platform-design.md` (spécification consolidée de référence)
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
- **Compatibilité Azure généralisée** : chaque composant exposé à un utilisateur ou à un SDK doit avoir une surface Azure-compatible ou une surface standard équivalente explicitement documentée (ARM-like management API, Key Vault data plane, Storage Blob exposé au-dessus du stockage objet MinIO/S3, Service Bus/Event Hubs exposés au-dessus d’Artemis, protocoles SQL/messaging/cache, OIDC/MSAL, IMDS/MSI), avec des noms d’endpoints stables, `api-version`, erreurs JSON Azure, `x-ms-request-id`, pagination `nextLink`, ETag/If-Match et LRO (`Location`, `Retry-After`, `Azure-AsyncOperation`) quand applicables. Les APIs MiniCloud historiques restent compatibles ; les surfaces Azure sont additives ou routées par nom d’hôte/préfixe.
- **Administration dans les quatre surfaces** : chaque nouvelle fonctionnalité (ressource, action, réglage, statut, provider DNS, protocole de stockage/messagerie, credentials courts, identité, PKI, backup, observabilité) doit être administrable dans l’API, le CLI, le portail et Terraform/OpenTofu, avec le même RBAC et le même audit. La matrice `docs/reference/admin-surface-matrix.md` et la CI échouent si une capacité n’a pas ses quatre surfaces ou si une surface est non testée. Les formulaires/commandes/provider réutilisent les schémas et l’API existants ; aucune logique métier dupliquée.
- **Réutilisation open source** : préférer un composant ou une bibliothèque open source maintenu au code interne lorsqu’il couvre le besoin ; le code MiniCloud est limité au control plane, aux contrats, aux adaptateurs de compatibilité et à l’orchestration de sécurité. Un seul backend par capacité, versions épinglées, licences/maintenance documentées, aucun moteur de stockage, de messagerie, de base de données ou de protocole wire réimplémenté sans justification.
- **Stockage objet unifié** : MinIO est l’unique backend de stockage objet. Le type public `storage/object` (alias compatible `storage/s3`) expose l’API S3 et l’API Azure Blob REST sur les mêmes buckets/objets/quotas/versioning/backups ; aucun second service Blob ni synchronisation entre backends n’est créé.
- **Messagerie unifiée Artemis** : ActiveMQ Artemis est l’unique backend et expose AMQP 1.0, JMS et MQTT 5, ainsi que la compatibilité Azure Service Bus/Event Hubs (AMQP 1.0 + CBS/JWT) au-dessus du même service ; `messaging/eventbroker` (NATS) et `messaging/mqtt` (Mosquitto) sont retirés du catalogue public et ne sont plus déployés (alias caché de migration ou erreur explicite uniquement).
- **MSI ou Service Principal partout** : tout endpoint management/data plane accepte un jeton court émis par MiniCloud Identity, que le principal soit une managed identity (système ou user-assigned), un service principal ou une application liée à un service principal, via le même middleware d’authentification, les mêmes scopes/audiences par service et le même RBAC scopé. Les pods peuvent recevoir plusieurs MSI et/ou des credentials SPN sans exposer les secrets au conteneur applicatif (sidecar/échange de jeton).
- Le dépôt reste agnostique des fournisseurs cloud commerciaux dans les contrats publics/UI/docs ; les intégrations DNS/DDNS sont exposées sous des noms de providers neutres, sauf la compatibilité d’API explicitement demandée (Key Vault/ARM/storage/messaging alignés sur les SDK Azure).
- **Aucune dépendance Vaultwarden / vaultwarden-secrets-api** : le KeyVault, les coffres natifs (`/vault/sets`) et Transit MiniCloud sont la solution interne unique de secrets. Les références actives à Vaultwarden sont retirées des exemples, docs, catalogues, templates et déploiements ; les specs historiques sont marquées superseded.
- **Services partagés et comptes automatiques** : MiniCloud Chat (`shared/chat`, backend interne Snikket/Prosody), MiniCloud Meet (`shared/meet`, backend interne Jitsi Meet), MiniCloud Drive (`shared/drive`, backend Sync-in) et MiniCloud VPN (`shared/vpn`, accès personnel self-service) sont des services plateforme partagés ; chaque action est contrôlée par une permission RBAC dédiée (`shared/chat/use`, `shared/meet/create`, `shared/drive/use`, `shared/vpn/connect`) et un utilisateur autorisé gère ses propres accès VPN sans rôle admin ; chaque utilisateur actif reçoit automatiquement ses comptes/espaces sans action administrateur, synchronisés avec la création/modification/désactivation/suppression et les groupes. Provisioning idempotent, backfill à l’activation, réconciliation périodique, isolation par tenant, identité déterministe, aucun secret dans API/logs/audit ; configuration/statut/réconciliation administrables dans API, CLI, portail et Terraform/OpenTofu, sans second moteur XMPP, visio ou Drive. MiniCloud Meet n'autorise la création de réunion que pour les utilisateurs actifs authentifiés ; les invités rejoignent via lien selon la politique de salle (lobby/mot de passe/quota), et les limites homelab (un JVB, pas de HA/enregistrement par défaut) sont explicites.
- Runtime par défaut mono-nœud `local-systemd-podman` ; k3s reste une cible mono-nœud/Deployment, pas une promesse HA multi-nœuds.
- `scripts/ci_local.sh`, `prek`, Gitleaks, Semgrep, Trivy, govulncheck et Graphify doivent rester verts ; chaque lot a ses tests Go et ses mises à jour de docs/exemples.

## Review Focus

Ces points sont les plus susceptibles de casser l’expérience utilisateur ou la sécurité et doivent être couverts par des tests dans les tâches indiquées :

1. **Un pod applicatif ne peut pas joindre une ressource via `127.0.0.1:port`** : chaque ressource joignable doit publier un nom interne résolvable depuis les pods et un endpoint TLS vérifiable (Tâches 3/4).
2. **MSAL ne peut pas utiliser une application OAuth pour `client_credentials`** : les flows utilisateur ET confidentiel/application à secret ou certificat doivent fonctionner sur `/identity/<tenant>/v1|v2.0`, sans casser les service principals (Tâche 1).
3. **`ManagedIdentityCredential` Python/Node/Go doit réellement obtenir un jeton du sidecar** avec les variables injectées, y compris avec `client_id` pour plusieurs identités, sans que le conteneur applicatif ne voie le certificat privé (Tâche 2).
4. **MariaDB managée** doit fonctionner en TLS, être déclarable en OpenTofu et permettre un accès applicatif pratique par MSI sans exposer de mot de passe longue durée dans le state ou les logs (Tâches 5/6).
5. **La rotation d’un certificat natif PostgreSQL/MariaDB** ne doit pas exiger un redémarrage manuel ni laisser un service en clair (Tâche 4).
6. **Un secret révélé via l’API ou utilisé par un pod** ne doit jamais apparaître dans l’audit, les logs, les variables de processus ou les manifests non protégés ; le RBAC `secrets/reveal`/`credentials/issue` est strictement scopé (Tâches 6/8/15).
7. **Un port de sidecar (MSI/TLS) ou une route privée** ne doit jamais être publié sur Internet ou accessible hors du pod/VPN (Tâches 3/4/14).
8. **Les exemples OpenTofu, Python et CLI doivent être exécutables** avec une base MariaDB/PostgreSQL, un conteneur applicatif MSI, et des identités réellement attribuées (Tâches 9/10/11/18).
9. **Un même service doit accepter indifféremment un jeton MSI ou SPN** avec le même résultat RBAC, le même audit et le même refus quand l’identité est supprimée/désactivée ; les scopes/audiences Azure demandés par les SDK (`https://vault.azure.net/.default`, `https://storage.azure.com/.default`, `https://ossrdbms-aad.database.windows.net/.default`, etc.) sont acceptés et mappés au service concerné (Tâches 9/10/11).
10. **Aucune nouvelle fonctionnalité ne doit être CLI-only, API-only, portail-only ou Terraform-only** : la matrice d’administration et les tests de parité API/CLI/portail/Terraform couvrent chaque capacité, y compris les réglages, statuts, actions et endpoints de protocole (Tâches 0/17).
11. **Un backend ne doit pas être dupliqué** : un seul MinIO expose S3 et Azure Blob REST sur les mêmes données ; un seul Artemis expose AMQP/JMS/MQTT et la compatibilité Service Bus/Event Hubs ; aucun déploiement caché de NATS/Mosquitto/MySQL/Redis/Vaultwarden, de second stockage Blob, de second moteur Drive ou XMPP (Tâches 7/10/11/16/17).
12. **Chaque utilisateur actif doit avoir automatiquement un compte MiniCloud Chat et un compte/espace MiniCloud Drive (Sync-in)** sans étape manuelle : backfill à l’activation, synchronisation nom/email/groupes, blocage immédiat à la désactivation/suppression, isolation inter-tenant, reprise après échec, aucun secret exposé ; la configuration et l’état des comptes sont accessibles dans les quatre surfaces (Tâche 16).
13. **MiniCloud Meet** : la création de réunion est refusée aux invités anonymes, utilisateurs désactivés et identités sans droit ; un utilisateur actif crée une salle, obtient un lien partageable, et les invités rejoignent selon lobby/mot de passe/modération ; quotas/concurrence respectés et aucun secret dans l'audit (Tâche 16).

## Cible produit et inventaire complet des ressources

### Modèle cible

Un utilisateur doit pouvoir :

1. amorcer MiniCloud sur un hôte (local/SSH) et créer tenant, souscription, projet, resource groups ;
2. déclarer ses identités : utilisateurs locaux, groupes, rôles, service principals, applications OIDC, managed identities système/user-assigned, credentials fédérés ;
3. déclarer ses services : bases SQL (PostgreSQL, **MariaDB uniquement**), cache (**Valkey**, **Memcached**), **stockage objet unifié MinIO/S3 + Azure Blob REST** (`storage/object`, alias `storage/s3`), Drive (**MiniCloud Drive / Sync-in**), Git, **messagerie unifiée ActiveMQ Artemis** (AMQP 1.0, JMS, MQTT 5 + compatibilité Service Bus/Event Hubs), **MiniCloud Chat** (chat XMPP partagé, backend interne Snikket/Prosody), **MiniCloud Meet** (visio partagée, backend interne Jitsi Meet), VPN, web statique, Container Apps, DNS, Notify, **KeyVault compatible API Azure**, coffres natifs, transit ;
4. consommer chaque service depuis un pod ou une application externe avec TLS vérifié, trust bundle interne, nom interne stable et MSI transparente ;
5. administrer : sauvegardes/restauration, rotation des secrets/certificats, quotas, locks, audit, réglages versionnés, DNS/DDNS/ACME, observabilité et alertes ;
6. tout déclarer via OpenTofu/portail/CLI/API, avec le même RBAC et le même audit ;
7. disposer naturellement, pour chaque utilisateur actif, d’un compte MiniCloud Chat, d’un compte MiniCloud Meet (création de réunion pour utilisateur actif, lien invité), d’un compte/espace personnel MiniCloud Drive (Sync-in) et d’un accès MiniCloud VPN self-service selon ses permissions, créés et réconciliés automatiquement depuis l’annuaire MiniCloud ;
8. créer et partager une réunion MiniCloud Meet depuis un compte actif, avec lien invité et politique de salle, sans permettre la création anonyme.

### Matrice des ressources utilisateur

| Domaine | Ressources/objets | État actuel | Cible à atteindre |
|---|---|---|---|
| Organisation | tenant, subscription, project, resource group, tags, locks, quotas | existe | compléter la matrice de quotas par ressource et exports OpenTofu |
| Identité | users, groups, memberships, roles, role assignments, service principals, OIDC applications, app roles/mappings, MFA | existe | flux MSAL application `client_credentials` secret/cert, parité SDK, tests réels/MSI, docs autorité |
| Managed Identity | MSI système, user-assigned, federated credentials, sidecar par pod | existe | compatibilité azure-identity/MSAL testée, révocation/rotation, service discovery, certificats/claims documentés |
| Secrets | KeyVault, secretRefs, vault sets, transit keys, rotation | existe (API interne) | **API Key Vault alignée Azure** (secrets/keys/certificates, SDK azure-keyvault compatible), credentials DB courts, leases, rotation propagée, UI/CLI/OpenTofu ; **Vaultwarden supprimé** |
| Données SQL | `sql/postgresql`, `sql/mariadb` | `sql/postgresql` existe ; **MariaDB à créer** ; **`sql/mysql` retiré du catalogue public** | reload automatique TLS, backups testés, credentials courts MSI ; aucune image/ressource MySQL exposée |
| Cache | `cache/valkey`, `cache/memcached` | image Valkey derrière l’ancien nom `db/redis` ; Memcached absent | **retirer Redis du catalogue public** ; `cache/valkey` = mot de passe/ACL/TLS/health/backup ; `cache/memcached` = TLS sidecar privé, health/stats, aucun port public ; legacy `db/redis` caché/migration |
| Stockage objet | `storage/object` (alias `storage/s3`) | MinIO existant pour S3 | **un seul backend MinIO** : S3 + Azure Blob REST sur les mêmes buckets/objets/quotas/versioning/backups ; endpoints internes/TLS, credentials via secretRefs/MSI/SPN, aucun second service Blob |
| Fichiers / Drive | `shared/drive` (MiniCloud Drive, comptes personnels auto) + `storage/drive` (drives dédiés) | Sync-in existant/TLS via sidecar | **même moteur Sync-in** : compte/espace personnel automatique par utilisateur, SSO OIDC, HTTP/WebDAV, quotas/groupes, backup/restore ; pas de second moteur Drive |
| Chat / XMPP | `shared/chat` — MiniCloud Chat | absent | **MiniCloud Chat** (backend interne Snikket/Prosody) : compte XMPP automatique par utilisateur actif, TLS, SSO ou accès court via portail/KeyVault, groupes/MUC, backup/restore ; nom public générique, pas de second moteur XMPP |
| Visioconférence | `shared/meet` — MiniCloud Meet | absent | **MiniCloud Meet** (backend interne Jitsi Meet) : création réservée aux utilisateurs actifs authentifiés disposant de `shared/meet/create`, lien invité partageable, lobby/mot de passe/modération, quotas homelab (1 JVB, pas de HA/enregistrement par défaut), audit des réunions ; Jitsi seul moteur visio |
| VPN | `shared/vpn` — MiniCloud VPN | resource `network/vpn` dédiée existante | **MiniCloud VPN** partagé : accès personnel self-service pour utilisateurs avec `shared/vpn/connect`, création/liste/révocation de ses propres peers sans admin, clés livrées via TLS/KeyVault, portail/CLI/API/Terraform, vérification des autres peers interdite |
| Git | `dev/git` (Forgejo) | existe/TLS via sidecar | admin/OIDC/webhooks? backup/restore, HTTPS interne, Git clone via TLS, tests |
| Messagerie | `messaging/broker` (ActiveMQ Artemis) unique | existe/TLS via sidecar ; NATS/Mosquitto legacy encore présents | **Artemis seul backend** : AMQP 1.0, JMS, MQTT 5, compatibilité Azure Service Bus/Event Hubs (AMQP 1.0 + CBS/JWT), files/topics/subscriptions, auth MSI/SPN et comptes/clients, backup, health ; **NATS/Mosquitto retirés** du catalogue public et des déploiements |
| Réseau | `network/dns-zone`, records, ingress, DDNS, `network/vpn` | existe | service discovery inter-pods, DNS interne, ACME multi-providers, VPN peers/backup/TLS |
| Web/Compute | `web/static`, `compute/container-app` | existe | probes HTTPS, service discovery, MSI/SDK example, rolling/restart, quotas, backups |
| Sécurité/PKI | CA interne, trust bundle, ACME, certificats | existe | rotation/reload complets, statut/expiration, ACME staging, config API/UI, sauvegarde CA |
| KeyVault/Vault/Transit | `security/keyvault`, `/vault/sets`, `/transit/keys` | existe | API data-plane Azure Key Vault (secrets/keys/certificates), SDK Python/Node/Go, UI/CLI/OpenTofu complets, rotation/leases, policies, remplacement définitif de Vaultwarden |
| Notifications | `notify/notify`, channels/messages | existe | UI/CLI/OpenTofu, delivery failure/health metrics, intégration alertes |
| Sauvegardes | `minicloud_resource_backup`, restore, host backup repo/snapshots | existe | couverture par service, planification/politique, tests de restauration réels |
| Exploitation | audit, opérations, réglages, hôte, runtime local/k3s | existe | observabilité, santé TLS/DB/DNS, docs ops |
| Administration | API, CLI, portail, Terraform/OpenTofu | surfaces partielles | **toute nouvelle capacité administrable dans les 4 surfaces** avec RBAC/audit/tests de parité et matrice `admin-surface-matrix.md` |

### Matrice de compatibilité Azure par composant

| Composant MiniCloud | Surface/Azure-compatible cible | SDK/outils cibles | Authentification |
|---|---|---|---|
| Control plane / ressources | Management-plane ARM-like `/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}?api-version=...`, IDs ARM, LRO/pagination/erreurs | `azure-mgmt-*`, `az` CLI via cloud custom, SDK HTTP | MSI/SPN Bearer, OAuth scopes |
| Identity / OIDC | OIDC/OAuth v2, `/identity/{tenant}/v1` et `/v2.0`, découverte/JWKS, client_credentials applications/service principals, private_key_jwt, refresh, PKCE | MSAL Python/Node/Go/Java/C#, `azure-identity` (`ClientSecretCredential`, `ClientCertificateCredential`, `ManagedIdentityCredential`) | MSI/SPN/user/group |
| PKI / certificats | Key Vault Certificates API + CA interne, trust bundle | `azure-keyvault-certificates`, clients TLS standard | MSI/SPN + RBAC |
| Key Vault | Data plane Azure Key Vault Secrets/Keys/Certificates + CLI/SDK | `azure-keyvault-secrets/keys/certificates` | MSI/SPN + RBAC |
| Stockage objet | **Unifié sur MinIO/S3** : API S3 existante + Azure Blob REST (containers/blobs, SAS/Bearer, snapshots/versioning, metadata, `nextLink`) sur les **mêmes** buckets/objets | `azure-storage-blob`, MinIO/S3 SDKs, CLI | MSI/SPN, clé de compte/SAS optionnelle |
| Stockage fichiers | **MiniCloud Drive partagé (Sync-in)** + `storage/drive` : HTTP/WebDAV, OIDC, compte personnel auto, endpoints stables + management/ARM | clients HTTP/WebDAV, navigateur | OIDC SSO, MSI/SPN pour l’API |
| Services partagés | MiniCloud Chat (XMPP TLS, backend interne Snikket/Prosody, comptes auto), MiniCloud Meet (Jitsi Meet, création utilisateur actif, lien invité, permission `shared/meet/create`), MiniCloud Drive (Sync-in, comptes auto) et MiniCloud VPN (WireGuard, accès personnel self-service, permission `shared/vpn/connect`) : provisioning depuis l’annuaire, permissions RBAC spécifiques, statut/réconciliation, config platform | clients XMPP, HTTP/WebDAV, API/CLI/portail/Terraform | OIDC/SSO utilisateur, MSI/SPN pour l’API |
| SQL PostgreSQL/MariaDB | Protocoles wire standards + `<server>.<internalDomain>` TLS, auth password ET token MSI/SPN (token comme credential via gateway), DSN/outputs Azure-like | `psql`, `mariadb`, `psycopg`, `PyMySQL`, SQLAlchemy, drivers Go/JDBC | MSI/SPN token ou password court |
| Cache Valkey/Memcached | Endpoints `<service>.<internalDomain>` TLS, ACL/AUTH token, stats/health ; auth MSI/SPN via gateway/proxy | clients Valkey/RESP et Memcached standards, `azure-identity` pour obtenir le token | MSI/SPN token, ACL/password |
| Messagerie | **ActiveMQ Artemis unique** : AMQP 1.0, JMS, MQTT 5/TLS + passerelle/adaptateur **AMQP 1.0 + CBS/JWT** pour Service Bus/Event Hubs ; management/ARM | `azure-servicebus`, `azure-eventhub`, clients JMS/AMQP/MQTT | MSI/SPN token/CBS, users/clients |
| DNS | Azure DNS REST management API + records, RFC2136/TSIG, DDNS providers, ACME | `azure-mgmt-dns`, DNS/HTTP clients | MSI/SPN + RBAC |
| Web/Container Apps | Endpoints identiques par service (ingress TLS public/interne), logs/health/management ARM-like | HTTP/HTTPS, `azure-*` management si applicable | OIDC/MSI/SPN |
| VPN | WireGuard standard + management/ARM, peers/secrets | clients WireGuard, CLI/API | MSI/SPN pour l’API, clés peers |
| Notify/Audit/Monitor | API HTTP notify + audit export/metrics OpenTelemetry/Prometheus, management ARM-like | clients HTTP, OpenTelemetry/Prometheus, SDK Azure Monitor si compatible | MSI/SPN + RBAC |

Toute incompatibilité mineure (opération SDK non supportée, algorithme non disponible, fonctionnalité ARM absente) est listée dans `docs/compatibility/azure-sdk-matrix.md` avec un statut explicite et un test qui vérifie le refus propre, jamais un succès silencieux ou une fuite de secret.

### Services et contrats à compléter en priorité

- **P0** : MariaDB managée, découverte de services/endpoints internes, credentials DB courts MSI, MSAL `client_credentials` application, reload TLS natif, compatibilité azure-identity testée.
- **P1** : Valkey TLS/ACL/backup et Memcached TLS/health, stockage objet unifié S3+Azure Blob sur MinIO, consolidation Artemis (AMQP/JMS/MQTT + Service Bus/Event Hubs), services partagés MiniCloud Chat (backend interne Snikket/Prosody), MiniCloud Meet (backend interne Jitsi Meet) et MiniCloud Drive (Sync-in) avec comptes/réunions automatiques, intégration complète KeyVault/vault/transit pour toutes les ressources, service discovery k3s Services, ACME/DNS provider configurable par API/UI, santé/observabilité.
- **P2** : durcissement k3s (Services/NetworkPolicy/PVC), portail/CLI/Terraform exhaustifs pour toutes les nouvelles capacités, exemples multi-langages, matrices de compatibilité et docs d’exploitation.

**Règle par tâche :** chaque tâche qui introduit une capacité, un objet, une action, un réglage, un statut ou un protocole doit livrer ou mettre à jour ses quatre surfaces d’administration (API, CLI, portail, Terraform/OpenTofu) et ses entrées dans `docs/reference/admin-surface-matrix.md` ; les tâches 0 et 17 vérifient automatiquement cette couverture. Une tâche ne peut pas être déclarée terminée si une des quatre surfaces manque pour une capacité ajoutée.

---

## Phase 0 — Socle, contrats et harnais de conformité

### Task 0: Matrice de conformité, matrice d’administration et harnais de tests croisés

**Files:**
- Create: `docs/reference/resource-conformance-matrix.md`
- Create: `docs/reference/admin-surface-matrix.md`
- Create: `internal/integration/conformance_test.go`
- Create: `internal/integration/admin_surface_test.go`
- Modify: `scripts/ci_local.sh`

**Interfaces:**
- Produces: fonction `runResourceConformance(t, catalog.Type)` dans les tests d’intégration et tables Markdown listant chaque type provider/kind avec TLS, MSI/SPN, secrets, backup, actions, protocoles/endpoints, tests **et** chaque capacité avec API, CLI, portail, Terraform/OpenTofu, RBAC/audit, tests, limites.
- Produces: `runAdminSurfaceConformance(t)` vérifiant qu’une capacité déclarée est enregistrée dans `/api/v1/openapi.json`, une commande `minicloud` existe, une route/écran portail existe et une ressource/data source provider OpenTofu existe (ou `minicloud_setting` documenté) ; échec CI si une des quatre surfaces manque.
- Consumes: `internal/providers.RegisterAll`, `internal/catalog`, `internal/server`, registre CLI, routes portail et provider OpenTofu test environment.

- [ ] **Step 1:** écrire les tests qui parcourent tous les `ResourceType` visibles et toutes les nouvelles capacités déclarées, et échouent si une ligne de matrice, un test de conformité ou une des quatre surfaces API/CLI/portail/Terraform manque.
- [ ] **Step 2:** implémenter les tables de matérialisation et vérifier l’échec attendu avant remplissage ; inclure les colonnes « moteur unique / OSS réutilisé » et « remplacement legacy ».
- [ ] **Step 3:** ajouter des scénarios de fumée par famille (SQL, stockage objet unifié S3/Blob, Git/Drive, messaging Artemis/AMQP/JMS/MQTT, VPN, web, container, DNS, KeyVault, Notify, backup, identité) et un scénario d’administration via chacune des quatre surfaces.
- [ ] **Step 4:** exécuter `go test ./internal/integration -run 'Conformance|AdminSurface'` et `./scripts/ci_local.sh`.
- [ ] **Step 5:** commit `test: add resource and admin-surface conformance harnesses`.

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
- Modify: `docs/usage.md`, `docs/architecture.md`, `docs/administration.md`, `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*`, `examples/homelab/platform/main.tf`, `examples/homelab/platform/variables.tf`

**Interfaces:**
- Ajouter `sql/mariadb` (image `docker.io/library/mariadb:11.4`, plan small/medium/large), contrat `databases`, `users`, `vault`, `secrets`, `exposure`, `host`, `tls`, `storageGb`, `version`, `image` ; actions `backup`, `restore`, `rotate-secret`, `restart` ; provider admin `mariadbAdmin` via protocole MariaDB TLS vérifié.
- **Retirer MySQL du catalogue utilisateur** : supprimer `sql/mysql` des types visibles, images par défaut, docs, exemples, portail et tests. Un ancien type `sql/mysql` éventuellement conservé comme alias caché de compatibilité doit résoudre vers une erreur explicite de migration ou vers `sql/mariadb`, jamais vers une image MySQL. Le driver SQL interne (protocole MariaDB) reste autorisé mais n’est jamais présenté comme un service MySQL.
- Décision : le control-plane MariaDB (`BuildManagedSpec` mode `mariadb`) reçoit aussi TLS natif et un DSN TLS vérifié, avec `require-secure-transport=ON`.
- Administration : `sql/mariadb` et ses actions/statuts sont disponibles dans l’API, le CLI, le portail et Terraform/OpenTofu via les schémas/contrats partagés, avec tests de parité de la matrice d’administration.

- [ ] **Step 1:** tests rouges : catalogue contient `sql/mariadb` et **ne contient plus `sql/mysql` visible**, création d’une ressource MariaDB avec `databases/users`, réconciliation idempotente via admin mock TLS, secretRefs utilisateur générés, TLS args/CA/key montés, refus d’une connexion admin sans CA vérifiée ; test de migration/erreur claire pour un ancien `sql/mysql`.
- [ ] **Step 2:** implémenter `mariadbProvider` partageant la logique SQL et les hooks TLS ; ajouter `mariadbProviderTLS` (cert/key/CA + args `--ssl-ca --ssl-cert --ssl-key --require-secure-transport=ON`).
- [ ] **Step 3:** implémenter `mariadbAdmin` avec DSN TLS `verify-full` et tests de rotation de password.
- [ ] **Step 4:** ajouter les surfaces CLI/portail/Terraform `sql/mariadb`, les exemples OpenTofu, les variables d’image/version et la documentation de connexion TLS/MSI ; tester la parité API/CLI/portail/Terraform et nettoyer toutes les mentions MySQL du portail, du CLI, des docs et des exemples.
- [ ] **Step 5:** lancer `go test ./internal/providers ./internal/database`, vérifier `grep -R "sql/mysql\|MySQL"` ne laisse que des notes de compatibilité/migration explicites, mettre à jour Graphify, commit `feat(sql): add MariaDB managed service and remove MySQL from public catalog`.

### Task 6: Credentials de base de données courts et sans secret durable côté client

**Files:**
- Create: `internal/store/ent/schema/credentiallease.go`, `internal/domain/credential.go`, `internal/store/credential_leases.go`, `internal/credentials/broker.go`, `internal/credentials/broker_test.go`
- Create: `internal/server/database_credentials_handlers.go`, `internal/server/database_credentials_test.go`
- Modify: `internal/controller/controller.go`, `internal/resources/service.go`, `internal/providers/sql.go`, `internal/providers/sql_test.go`, `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*` (data source/action ou ressource de lecture)

**Interfaces:**
- `type CredentialLease { UID, TenantUID, ResourceUID, Username, ExpiresAt, SecretRef, Status }` (secretRef pointe vers le stockage chiffré ; la valeur n’est jamais journalisée ni retournée hors réponse HTTPS/RBAC).
- Endpoint :
  - `POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue` avec `{user, ttlSeconds}` ; exige `secrets/reveal` ou permission dédiée `credentials/issue` sur la ressource ; exige une identité MSI ou un bearer autorisé.
  - `DELETE /api/v1/.../credentials/{leaseUID}` / contrôleur périodique pour rotation/révocation à expiration.
- `sqlProvider` expose `IssueCredential(ctx, resource, user, ttl)` qui génère un mot de passe aléatoire, l’applique au backend (`ALTER USER`/`CREATE OR REPLACE USER` via connexion admin TLS), l’enregistre chiffré dans un lease, et programme la rotation à l’expiration.
- Administration : émission, liste, révocation et statut des leases accessibles via API (`credentials:issue`, `DELETE`), CLI `minicloud db credentials ...`, portail (sans réaffichage des valeurs après création) et Terraform/OpenTofu (data source/action ou ressource dédiée avec attributs `sensitive`), avec RBAC/audit identiques et tests de parité.

- [ ] **Step 1:** tests rouges : émission de lease via un jeton MSI + RBAC ressource, lecture unique du secret, expiration/rotation par contrôleur, invalidité après suppression de l’identité, audit sans valeur secrète, refus d’un reader non autorisé.
- [ ] **Step 2:** implémenter schéma Ent + store + génération des migrations.
- [ ] **Step 3:** implémenter le broker et l’action provider SQL MariaDB/PostgreSQL avec connexion admin TLS ; ne jamais écrire le mot de passe dans `Resource.Spec`, `Outputs` ou logs.
- [ ] **Step 4:** ajouter la boucle contrôleur de ménage et les hooks de rotation ; tester la concurrence/leases.
- [ ] **Step 5:** ajouter les surfaces CLI/portail/Terraform des leases et tester la parité API/CLI/portail/Terraform ; mettre à jour les exemples Python (`credentials:issue` plutôt que reveal longue durée) et la doc sécurité/RBAC.
- [ ] **Step 6:** commit `feat(data): add short-lived database credential leases`.

### Task 7: Complétude des services restants (Valkey, Memcached, objet unifié, Drive, Git, Artemis, VPN, web, container-app)

**Files:**
- Create: `internal/providers/valkey.go`, `internal/providers/memcached.go`, `internal/providers/objectstorage.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/common.go`, `internal/providers/service_metadata.go`, `internal/providers/storage.go`, `internal/providers/drive.go`, `internal/providers/git.go`, `internal/providers/messaging.go`, `internal/providers/vpn.go`, `internal/providers/web.go`, `internal/providers/containerapp.go`
- Create/Modify tests de conformité par service sous `internal/providers/*_test.go`
- Modify: `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*`, `examples/homelab/platform/main.tf` et docs de chaque service

**Interfaces:**
- Chaque type du catalogue doit avoir : schéma `additionalProperties:false`, TLS vérifié, injecter les variables MSI/trust bundle sans écraser `spec.env`, healthcheck/Observe, actions `backup/restore/rotate-secret/restart` selon pertinence, secretsKeyVault/générés en `secretRefs`, outputs `internalHost`/`internalPort`/`internalUrl`, limite quota/plan, et administration dans API/CLI/portail/Terraform.
- `cache/valkey` : remplacer le nom public `db/redis`/« MiniCloud Redis » ; image `docker.io/valkey/valkey:8`, mot de passe/ACL généré, TLS natif ou sidecar TLS générique, healthcheck `PING`, snapshot/backup si activé ; `db/redis` reste uniquement un alias caché de migration (jamais affiché dans catalogue/UI/docs).
- `cache/memcached` : image Memcached épinglée, aucune exposition publique, TLS obligatoire via sidecar interne (le protocole Memcached n’a pas de TLS natif standard), healthcheck `stats`, limites mémoire/CPU, pas de sauvegarde durable par défaut (cache éphémère) mais action `restart`/`flush` contrôlée ; secrets/SASL uniquement si l’image ciblée le supporte.
- **Stockage objet unifié** : créer le contrat canonique `storage/object` (« MiniCloud Object Storage ») routé vers le même provider/backend MinIO que `storage/s3`, qui reste un alias compatible. Le schéma expose `protocols` (`s3`, `azure-blob`), `buckets`, `versioning`, `quotaGb`/`storageGb`, lifecycle/retention ; un seul namespace de buckets/objets, une seule gestion de credentials/quotas/versioning/backups. L’adaptateur Azure Blob REST réel est livré en Task 10 ; Task 7 ne crée aucun second backend ni synchronisation.
- **Messagerie unique Artemis** : `messaging/broker` utilise ActiveMQ Artemis comme seul backend et expose AMQP 1.0, JMS et MQTT 5 (plus les protocoles Artemis internes utiles), avec files/topics/subscriptions, users/clients, auth MSI/SPN et comptes/clients, TLS, backup. Retirer `messaging/eventbroker` (NATS) et `messaging/mqtt` (Mosquitto) du catalogue public, des images par défaut et des déploiements ; ce ne sont plus que des alias cachés de migration ou des erreurs explicites, jamais un backend déployé. L’alias `messaging/artemis` est consolidé vers `messaging/broker`. La compatibilité Azure Service Bus/Event Hubs est livrée en Task 11 au-dessus d’Artemis.
- `storage/drive`, `dev/git`, `network/vpn`, `web/static`, `compute/container-app` : endpoints internes TLS, admin/backups, variables MSI visibles, tests de non-régression, surfaces API/CLI/portail/Terraform.

- [ ] **Step 1:** tests de conformité génériques et tests spécifiques TLS/MSI/SPN/admin/backup pour chaque service ; échec attendu sur les services incomplets ; tests vérifiant l’absence de Redis/MySQL/NATS/Mosquitto et d’un second stockage Blob dans le catalogue public et les images déployées.
- [ ] **Step 2:** compléter les providers et leurs schémas/actions ; ajouter `cache/valkey`, `cache/memcached`, le contrat `storage/object` + alias `storage/s3` sur MinIO et la consolidation Artemis ; ajouter les migrations/erreurs explicites pour les types legacy.
- [ ] **Step 3:** ajouter les surfaces API/CLI/portail/Terraform pour chaque nouveau type/action/protocole, les tests de parité d’administration et les exemples OpenTofu/CLI.
- [ ] **Step 4:** commit `feat(catalog): complete service contracts, unified object storage and Artemis-only messaging`.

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
- [ ] **Step 4:** ajouter les SDK/tests de compatibilité et exemples `SecretClient(vault_url=..., credential=ManagedIdentityCredential())` ; ajouter/mettre à jour API, CLI, portail et Terraform/OpenTofu pour créer/lire/versionner/rotationner les secrets, keys et certificats via le même modèle, avec tests de parité des quatre surfaces.
- [ ] **Step 5:** purger Vaultwarden et vaultwarden-secrets-api des exemples/docs/catalogues/templates actifs ; mettre à jour les specs et exécuter `grep -R "Vaultwarden\|vaultwarden"` pour ne garder que les notes historiques explicites.
- [ ] **Step 6:** lancer les tests, `scripts/ci_local.sh`, Graphify, commit `feat(keyvault): expose Azure-compatible Key Vault API and retire Vaultwarden`.

### Task 9: Socle transverse de compatibilité Azure (auth universelle MSI/SPN, ARM-like, protocole)

**Files:**
- Create: `internal/azurecompat/middleware.go`, `internal/azurecompat/errors.go`, `internal/azurecompat/arm.go`, `internal/azurecompat/arm_test.go`, `internal/azurecompat/sdk_matrix_test.go`
- Modify: `internal/server/server.go`, `internal/server/identity_provider_handlers.go`, `internal/auth/tokens.go`, `internal/auth/idp.go`, `internal/msi/agent.go`, `internal/msi/msi_test.go`, `internal/rbac/rbac.go`, `internal/audit/audit.go`, `internal/cli/*`, `portal/src/lib/screens/PlatformSettingsScreen.svelte`, `provider-opentofu/resource_setting.go`
- Create: `docs/compatibility/azure-sdk-matrix.md`

**Interfaces:**
- `azurecompat` fournit :
  - `AuthenticateAzureRequest(r, requiredService, requiredPermission) (Principal, error)` acceptant tout Bearer JWT MSI/SPN/user, vérifiant signature JWKS, expiration, `tid`, `aud`/`scp`/`roles` et appliquant le RBAC/service policy ; les scopes Azure par service (`https://vault.azure.net/.default`, `https://storage.azure.com/.default`, `https://ossrdbms-aad.database.windows.net/.default`, `https://servicebus.azure.net/.default`, `https://management.azure.com/.default`, etc.) sont acceptés et mappés au service local ; un jeton SPN et un jeton MSI du même principal ont le même résultat.
  - `WriteAzureError(w, status, code, message, requestID)` avec format `{"error":{"code","message","innererror","requestId"}}`, `x-ms-request-id`, `x-ms-version`, `api-version` validation/tolérance.
  - `WriteAzurePage` / `ParseIfMatch` / LRO helpers `202 + Location + Azure-AsyncOperation + Retry-After` pour le management plane.
  - Management-plane ARM-like router `/subscriptions/{subscription}/resourceGroups/{resourceGroup}/providers/{namespace}/{type}/{name}` (et listes) mappé vers le même modèle/store/opérations/RBAC/audit que l’API MiniCloud ; les IDs/opérations sont stables et documentés. Les routes MiniCloud existantes restent inchangées.
- `docs/compatibility/azure-sdk-matrix.md` : tableau service × SDK × endpoints/opérations supportés × auth MSI/SPN × limites.
- Administration : réglages versionnés `azureCompatibility` (activation des surfaces/protocoles Azure par service, mappings scopes/audiences, endpoints publiés) et statut de compatibilité exposés via API, CLI, portail et Terraform/OpenTofu (`minicloud_setting` ou ressource dédiée) ; secrets et tokens jamais réaffichés.
- Toutes les ressources et tous les endpoints data-plane futurs consomment ce middleware au lieu de dupliquer l’auth ou les formats d’erreur.

- [ ] **Step 1:** tests rouges : un même appel ARM-like/data-plane avec MSI système, MSI user-assigned, SPN secret et SPN certificat produit le même statut/RBAC/audit ; jeton expiré/mauvais tenant/mauvais scope/principal supprimé = 401/403 ; formats d’erreur, `nextLink`, LRO, ETag/If-Match et `x-ms-request-id` conformes.
- [ ] **Step 2:** implémenter `azurecompat`, brancher le middleware sur les routes existantes (KeyVault, storage, SQL/cache, messaging, DNS, web/container, notify, audit) sans casser les réponses MiniCloud existantes.
- [ ] **Step 3:** implémenter le routeur ARM-like pour les ressources et opérations, avec mapping subscription/project/resourceGroup et tests de parité avec `/api/v1/...`.
- [ ] **Step 4:** ajouter les tests de compatibilité SDK (Go d’abord, puis Python/Node en harnais CI conditionnel), la matrice de limites et les surfaces d’administration API/CLI/portail/Terraform des réglages/statuts de compatibilité avec tests de parité.
- [ ] **Step 5:** commit `feat(azurecompat): add universal MSI/SPN auth, admin surfaces and ARM-like API layer`.

### Task 10: Data-plane Azure-compatible — SQL, cache et stockage objet unifié

**Files:**
- Create: `internal/azurecompat/storage_blob.go`, `internal/azurecompat/storage_blob_test.go`, `internal/azurecompat/sql_token_gateway.go`, `internal/azurecompat/sql_token_gateway_test.go`, `internal/azurecompat/cache_gateway.go`, `internal/azurecompat/cache_gateway_test.go`
- Modify: `internal/providers/storage.go`, `internal/providers/objectstorage.go`, `internal/providers/sql.go`, `internal/providers/mariadb.go`, `internal/providers/valkey.go`, `internal/providers/memcached.go`, `internal/providers/common.go`, `internal/server/server.go`, `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*`
- Modify: `examples/homelab/platform/main.tf`, `docs/usage.md`, `docs/architecture.md`

**Interfaces:**
- **Stockage objet unifié** : l’adaptateur `storage_blob.go` expose l’API Azure Blob REST compatible **au-dessus des buckets/objets MinIO existants** du service `storage/object` (`storage/s3` alias) : containers/blobs GET/PUT/HEAD/DELETE, list avec `nextLink`, metadata/tags, content-type, ETag/If-Match, `x-ms-version`, authentification MSI/SPN + éventuellement clé/SAS. Aucun second store, aucune copie/synchronisation : S3 et Blob lisent/écrivent les mêmes objets/versioning/quotas/backups MinIO. Réutiliser les bibliothèques/protocoles open source disponibles pour le wire Azure Blob ; sinon l’adaptateur reste mince et testé wire-level + SDK `azure-storage-blob`.
- **SQL** : chaque ressource MariaDB/PostgreSQL expose un hostname interne stable et accepte soit un mot de passe court, soit un jeton MSI/SPN présenté comme credential via gateway TLS (validation JWKS/audience `https://ossrdbms-aad.database.windows.net` ou scope local, mapping utilisateur DB/RBAC, expiration/rotation) ; aucun mot de passe longue durée dans l’app. Tester avec `psycopg`/`mariadb`/`psql`/`mariadb` CLI et `azure-identity`.
- **Cache** : Valkey/Memcached exposés sur hostnames internes TLS ; Valkey accepte ACL/password ou jeton MSI/SPN via proxy d’auth (username/object_id + token comme password, scope/cache service mapping) ; Memcached TLS via sidecar + auth/SASL si disponible, sinon accès privé documenté et testé ; health/stats et refus propre des credentials invalides.
- Chaque service accepte MSI et SPN avec le même résultat ; les erreurs/audittrails ne contiennent jamais le token/secret. Les protocoles activés, endpoints, credentials/leases et statuts sont administrables via API, CLI, portail et Terraform/OpenTofu.

- [ ] **Step 1:** tests rouges wire-level et tests SDK conditionnels : Blob PUT/GET/list/range/HEAD/ETag/erreurs Azure **sur les mêmes objets qu’un client S3**, absence de second backend/sync ; SQL token login MSI/SPN/expiration/rotation ; Valkey/Memcached TLS + auth token/ACL + refus clair.
- [ ] **Step 2:** implémenter les gateways/adaptateurs (Blob au-dessus de MinIO) et brancher les providers sur les endpoints internes ; conserver S3 et les DSN standards.
- [ ] **Step 3:** ajouter les exemples Python/Node/Go `azure-storage-blob` + S3 sur le même bucket, `psycopg`/`mariadb` + `ManagedIdentityCredential`, Valkey/Memcached TLS avec MSI/SPN.
- [ ] **Step 4:** ajouter les surfaces API/CLI/portail/Terraform des protocoles/endpoints/statuts/leases et les tests de parité ; tester rotation/expiration/révocation et non-fuite dans logs/audit ; mettre à jour la matrice SDK.
- [ ] **Step 5:** commit `feat(azurecompat): add unified object storage, SQL token auth and cache gateways`.

### Task 11: Data-plane Azure-compatible — messagerie Artemis, DNS, edge et observabilité

**Files:**
- Create: `internal/azurecompat/servicebus.go`, `internal/azurecompat/servicebus_test.go`, `internal/azurecompat/dns_azure.go`, `internal/azurecompat/dns_azure_test.go`, `internal/azurecompat/http_endpoint.go`, `internal/azurecompat/http_endpoint_test.go`
- Modify: `internal/providers/messaging.go`, `internal/providers/dnszone.go`, `internal/providers/vpn.go`, `internal/providers/web.go`, `internal/providers/containerapp.go`, `internal/ingress/ingress.go`, `internal/observability/health.go`, `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*`

**Interfaces:**
- **Messagerie** : ActiveMQ Artemis reste l’unique backend. Exposer au-dessus du même service Artemis une passerelle/adaptateur **AMQP 1.0 + CBS/JWT** compatible Service Bus/Event Hubs (files/topics/subscriptions, send/receive, auth MSI/SPN), ainsi que les endpoints AMQP 1.0, JMS et MQTT 5 natifs et le management/ARM-like des files/topics/subscriptions. Réutiliser les composants/bibliothèques AMQP/CBS open source maintenus ; aucun second courtier, aucun déploiement NATS/Mosquitto. Refuser proprement les opérations SDK non supportées et documenter la matrice.
- **DNS** : management-plane Azure DNS-like (`/subscriptions/.../dnsZones/{zone}/...` ou ARM-like `/providers/Microsoft.Network/dnsZones/...`) mappé aux zones/records MiniCloud + RFC2136/DDNS/ACME existants ; tester `azure-mgmt-dns`/wire-level.
- **Edge/Web/Container** : endpoints HTTP(S) internes/publics identiques par service, `internalHost`/`internalUrl`, health/management API ; pas de différence de comportement MSI/SPN ; VPN expose management/ARM-like et clés peers via secrets.
- **Observabilité** : `/metrics` Prometheus/OpenTelemetry et endpoints d’audit/health acceptant MSI/SPN, sans secrets ; compatible avec les patterns Azure Monitor/Log Analytics à documenter (ou limites explicites).
- **Administration** : protocoles/endpoints de messagerie, opérations SDK supportées, zones/records DNS, endpoints edge/VPN et santé/métriques sont administrables dans API, CLI, portail et Terraform/OpenTofu avec RBAC/audit et tests de parité.

- [ ] **Step 1:** tests rouges wire-level/SDK pour Service Bus/Event Hubs AMQP/CBS sur Artemis (au moins un scénario send/receive + refus), absence de backend NATS/Mosquitto, DNS Azure management + records, endpoint HTTP interne/public, métriques/health avec MSI/SPN.
- [ ] **Step 2:** implémenter les adaptateurs au-dessus d’Artemis et des services existants (sans nouveau backend) et le mapping RBAC/ARM ; maintenir les protocoles standards existants et réutiliser les bibliothèques open source.
- [ ] **Step 3:** ajouter les surfaces API/CLI/portail/Terraform pour les protocoles/opérations/endpoints DNS-edge-observabilité et les tests de parité ; tests de non-régression TLS/MSI/SPN et exemples SDK ; documenter les limites.
- [ ] **Step 4:** commit `feat(azurecompat): add Artemis-backed messaging, DNS and edge surfaces`.

### Task 12: Gestion API/UI des providers DNS/ACME et de la PKI

**Files:**
- Modify: `internal/settings/service.go`, `internal/server/dns_providers.go`, `internal/ddns/provider.go`, `cmd/cloudd/main.go`, `internal/ingress/ingress.go`
- Create: `internal/server/dns_provider_handlers.go`, `internal/server/dns_provider_handlers_test.go`, `provider-opentofu/resource_dns_provider_config.go` (ou setting)
- Modify: `portal/src/lib/screens/PlatformSettingsScreen.svelte` / écran Réseau

**Interfaces:**
- Section de réglage versionnée `dns` (ou ressource `network/dns-provider`) : providers `name/provider/zone/hostname/endpoint/ttl/options/secretFiles/secretEnv/updateIp/dns01`, secrets en champs write-only/chiffrés ; `GET /api/v1/dns/providers` reste le catalogue ; `GET/PUT /api/v1/settings/dns` recharge les providers à chaud sans redémarrage.
- Ajouter le statut ACME/certificats : `GET /api/v1/pki/status` (CA, dates, feuilles, prochain renouvellement, erreurs des derniers challenges) sans exposer de clé privée.

- [ ] **Step 1:** tests rouges de réglage versionné + hot reload des routes DNS/ACME, secrets jamais relus, validation des schémas provider, conflit 409.
- [ ] **Step 2:** implémenter le stockage settings/chiffré et brancher `cloudd`/ingress sur le rechargement.
- [ ] **Step 3:** ajouter les endpoints `/api/v1/dns/providers`, `/api/v1/pki/status`, le CLI `minicloud dns providers ...`, les écrans portail et la ressource/réglage Terraform/OpenTofu, avec tests de parité des quatre surfaces.
- [ ] **Step 4:** test d’échec provider (DNS-01 challenge) : statut visible, pas de secret dans l’erreur, route non supprimée.
- [ ] **Step 5:** commit `feat(dns): manage DNS/ACME providers through versioned settings`.

### Task 13: Couverture DNS/ACME/DDNS et durcissement production

**Files:**
- Modify: `internal/ddns/provider.go`, `internal/ddns/providers_api.go`, `internal/ddns/providers_rfc2136.go`, `internal/ingress/dns01_ovh.go`, `internal/ddns/ddns_test.go`
- Create: `internal/ddns/providers_extra_test.go`, `docs/operations/certificates-dns.md`

**Interfaces:**
- Ajouter au minimum les providers courants attendus par les utilisateurs : PowerDNS API, Gandi LiveDNS, Scaleway/OVH variantes si retenues, plus les presets DynDNS2 ; conserver OVH/Cloudflare/Hetzner/deSEC/DigitalOcean/RFC2136/DuckDNS/Dynv6/Dynu/No-IP/FreeDNS.
- Garantir `DNS01Router`, propagation configurable, retries/backoff, ACME staging CA configurable (`settings/tls.letsencryptStaging`), rotation CA, sauvegarde/restauration de `pki/` et trust bundle.

- [ ] **Step 1:** tests httptest/mock pour chaque nouveau provider + tests d’erreurs (auth, quota, propagation) sans chemin secret dans les messages.
- [ ] **Step 2:** implémenter les providers manquants et les options de configuration TLS/ACME staging ; les exposer via les surfaces API/CLI/portail/Terraform existantes (mêmes réglages versionnés) et tester leur parité.
- [ ] **Step 3:** tests de reprise après échec challenge et nettoyage TXT ; tests de rotation CA avec validations anciennes/nouvelles.
- [ ] **Step 4:** documenter le runbook (comptes ACME, zones, DNS-01 wildcard, DDNS, migration CA).
- [ ] **Step 5:** commit `feat(dns): expand provider coverage and harden ACME/DDNS operations`.

---

## Phase 5 — Runtime, praticité, exploitation et sécurité

### Task 14: k3s production-ready et parité locale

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

### Task 15: Observabilité, santé, sauvegardes et durcissement sécurité

**Files:**
- Create: `internal/observability/health.go`, `internal/observability/health_test.go`
- Modify: `internal/server/server.go` (endpoints `/api/v1/health`/`/metrics` selon décision), `internal/server/architecture_handlers.go`, `internal/controller/controller.go`, `internal/notify/*`, `internal/audit/*`, `internal/server/platform_services.go`, `internal/cli/*`, `portal/src/lib/screens/*`, `provider-opentofu/*`
- Modify: `internal/backup/*`, `internal/lifecycle/*`, `scripts/ci_local.sh`, `.github/workflows/security.yml`

**Interfaces:**
- Health : statut global par composant (PKI/certs expirant, DB/DSN/TLS, DNS providers, runtime/systemd/k3s, sauvegardes, OAuth/JWKS), sans secret ; événements audit/notify sur échec renouvellement/sauvegarde/DB.
- Backups : vérifier backup/restore réel par service (au moins SQL, S3, Drive, Git, Vault), test de restauration dans CI hors PODMAN optionnel ; documenter RPO/RTO.
- Sécurité : SBOM/Trivy, rotation clés maître/signature/JWKS avec overlap, rate-limits, audit des actions sensibles, vérification des permissions de fichiers.
- Administration : santé, métriques, sauvegardes/restauration et alertes accessibles dans API, CLI, portail et Terraform/OpenTofu (data source/status ou ressource backup), avec tests de parité.

- [ ] **Step 1:** tests de santé (cert expiré, DB down, DNS provider down, backup en retard) et absence de fuites de secrets dans `/health`/logs/audit.
- [ ] **Step 2:** implémenter les endpoints/contrôleurs, les surfaces CLI/portail/Terraform de santé/backups/notifications et les notifications Gotify/Notify ; tester la parité des quatre surfaces.
- [ ] **Step 3:** ajouter les tests de backup/restore par service et les drills documentés.
- [ ] **Step 4:** mettre à jour le workflow sécurité et le scan CI.
- [ ] **Step 5:** commit `feat(ops): add health, observability, backup drills and security hardening`.

---

## Phase 6 — OpenTofu, CLI, portail, documentation et exemples

### Task 16: Services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et MiniCloud VPN avec comptes, réunions et permissions

**Files:**
- Create: `internal/sharedservices/registry.go`, `internal/sharedservices/provisioner.go`, `internal/sharedservices/provisioner_test.go`, `internal/sharedservices/chat.go`, `internal/sharedservices/meet.go`, `internal/sharedservices/drive.go`, `internal/sharedservices/vpn.go`
- Create: `internal/store/ent/schema/shared_service_account.go`, `internal/store/shared_service_accounts.go`
- Create: `internal/server/shared_services_handlers.go`, `internal/server/shared_services_test.go`, `internal/controller/shared_services.go`
- Modify: `internal/server/platform_services.go`, `internal/server/server.go`, `internal/server/local_users.go`, `internal/providers/drive.go`, `internal/cli/*`, `portal/src/lib/screens/PlatformServicesScreen.svelte`, `portal/src/lib/screens/IdentityUsersScreen.svelte`, `provider-opentofu/*`, `examples/homelab/...`, `docs/architecture.md`, `docs/administration.md`, `docs/usage.md`

**Interfaces:**
- `SharedService` : IDs `chat` (`shared/chat`, **MiniCloud Chat**, backend interne Snikket/Prosody), `meet` (`shared/meet`, **MiniCloud Meet**, backend interne Jitsi Meet), `drive` (`shared/drive`, **MiniCloud Drive** / Sync-in) et `vpn` (`shared/vpn`, **MiniCloud VPN**, accès personnel self-service), `scope: platform`, `shared: true`, `enabled`, `autoProvision`, endpoints, domaine XMPP, quota personnel par défaut/plan, mapping groupes→rôles/permissions, limites/réunions Jitsi (JVB, participants, lobby/mot de passe, expiration), état/dernière réconciliation. `GET /api/v1/platform/services` les expose avec leurs liens ; `GET/PUT /api/v1/platform/services/{id}` (ou réglage versionné équivalent) les configure et déclenche un backfill/réconciliation autorisé. Le nom `Snikket` reste interne (adaptateur/registre OSS), jamais exposé dans l’API/CLI/portail/Terraform publics.
- `SharedServiceAccount { UID, TenantUID, PrincipalUID, ServiceID, ExternalID/JID/URI, Status, Quota, LastSyncedAt, Error }` : clé unique `(tenantUID, principalUID, serviceID)`, états `Pending|Active|Disabled|Failed|Deleted`, identifiant externe déterministe et unique par tenant, aucune valeur secrète sérialisée. Endpoints de lecture par tenant `GET /api/v1/tenants/{tenant}/shared-services/{service}/accounts` et action de resynchronisation RBAC/auditée.
- `sharedservices.Provisioner` : `Ensure(ctx, account)`, `Update(ctx, account)`, `Disable(ctx, account)`, `Delete(ctx, account)`, `Reconcile(ctx, service)`. Adaptateur **MiniCloud Chat** (implémentation interne Snikket/Prosody) : instance partagée, compte XMPP automatique, groupes/MUC, SSO OIDC/authentification externe supporté par la version épinglée ou, à défaut, création via l’interface officielle + lien/secret court à usage unique remis par le portail/KeyVault sans secret dans les logs. Adaptateur **MiniCloud Meet** (implémentation interne Jitsi Meet) : instance partagée Jitsi (Prosody/Jicofo/JVB/web), authentification OIDC/JWT MiniCloud, création de salle uniquement pour utilisateur actif authentifié (jamais anonyme/désactivé), lien invité partageable avec lobby/mot de passe/modération/expiration, quotas et limites homelab, audit `SharedMeeting` sans secret, backup/restore de la config. Adaptateur **MiniCloud Drive** : instance partagée Sync-in, SSO OIDC MiniCloud, espace personnel et quota automatiques ; les ressources `storage/drive` restent des drives dédiés sur le même moteur. Adaptateur **MiniCloud VPN** : peers personnels WireGuard par utilisateur, quotas, révocation, clés privées uniquement via réponse TLS/KeyVault, jamais dans l’audit ; permission `shared/vpn/connect` sans rôle admin, liste/création/suppression limitées à ses propres accès. Backups/restauration et health des quatre services partagés.
- Cycle de vie : hooks dans la création/modification/désactivation/suppression utilisateur, changements de groupes/tenant, activation/désactivation de service ; backfill de tous les utilisateurs actifs existants, réconciliation périodique, retries/backoff idempotents, audit/notify sans secret. Aucun second moteur XMPP ou Drive.
- Administration : API, CLI `minicloud platform services ...` / `minicloud platform shared-accounts ...`, portail Services MiniCloud (liens MiniCloud Chat, MiniCloud Meet et MiniCloud Drive, état du compte/réunion) et Terraform/OpenTofu (`minicloud_shared_service` pour la configuration, data source `minicloud_shared_service_accounts` pour l’état ; pas de création manuelle des comptes en HCL).

- [ ] **Step 1:** tests rouges : activation d’un service → backfill des utilisateurs actifs existants ; création utilisateur → comptes MiniCloud Chat et Drive `Active` automatiquement ; création de réunion MiniCloud Meet autorisée pour utilisateur actif, refusée pour invité anonyme/utilisateur désactivé, lien invité + lobby/mot de passe, quota respecté, audit sans secret ; mise à jour nom/email/groupes, désactivation/suppression → propagation et blocage d’accès ; collision de noms inter-tenant impossible ; échec backend → statut `Failed` + retry/backoff + reprise ; aucune fuite de secret dans API/logs/audit ; aucun second moteur XMPP/visio/Drive.
- [ ] **Step 2:** implémenter schéma Ent/store du registre de comptes, contrôleur de réconciliation et hooks d’annuaire, avec migrations générées.
- [ ] **Step 3:** implémenter `sharedservices.Provisioner` et les adaptateurs MiniCloud Chat (Snikket/Prosody), MiniCloud Meet (Jitsi Meet) et MiniCloud Drive (Sync-in) (chemins officiels/SSO, credentials courts via KeyVault, quotas, groupes, backup/restore) ; enregistrer les trois services dans `platformServices()` et les réglages versionnés.
- [ ] **Step 4:** ajouter les surfaces API/CLI/portail/Terraform (configuration, liens, statut des comptes, resynchronisation) et les tests de parité d’administration ; ajouter exemples OpenTofu/tests de sauvegarde/restauration.
- [ ] **Step 5:** documenter le fonctionnement (comptes automatiques, SSO/accès court, backfill, désactivation/rétention, limites) et commit `feat(shared): add MiniCloud Chat, Meet and Drive with automatic accounts and meetings`.

### Task 17: Complétude API/CLI/portail/Terraform pour toutes les capacités

**Files:**
- Modify: `provider-opentofu/main.go`, `provider-opentofu/*.go`
- Modify: `internal/cli/*.go`, `internal/server/*.go` (endpoints manquants), `docs/reference/admin-surface-matrix.md`, `internal/integration/admin_surface_test.go`
- Modify: `portal/src/lib/screens/*`, `portal/src/lib/portalRoutes.ts`, `portal/src/lib/components/*`
- Create: `provider-opentofu/resource_dns_provider_config.go`, `provider-opentofu/resource_database_credential.go` (ou data source/action selon design), `provider-opentofu/resource_azure_compat_setting.go` (si réglage), extensions `portal/src/lib/screens/IdentityManagedIdentitiesScreen.svelte`

**Interfaces:**
- Toute nouvelle capacité (providers DNS, credentials DB, UAI, credentials fédérés, sauvegardes, réglages TLS/ingress/backup/azureCompatibility, certificats/PKI, stockage objet unifié et protocoles S3/Blob, messagerie Artemis et protocoles AMQP/JMS/MQTT/Service Bus, SQL/cache gateways et leases, services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et MiniCloud VPN, comptes, réunions et permissions automatiques, santé/métriques) possède une représentation Terraform/OpenTofu typée (ressource/data source/attribut sensible) **ou** est couverte par une ressource `minicloud_setting` documentée ; aucun objet ou réglage d’infrastructure ne reste API-only, CLI-only ou portail-only.
- API : routes OpenAPI, RBAC/audit et opérations correspondantes pour chaque capacité ; les surfaces Azure-compatibles sont listées dans la matrice SDK.
- CLI : `minicloud dns providers`, `minicloud identity user-assigned`, `minicloud identity federated-credential`, `minicloud db credentials`, `minicloud pki status`, `minicloud system health`, `minicloud platform services`, `minicloud platform shared-accounts`, et commandes pour les protocoles/statuts objet/messagerie/Azure compat.
- Portail : écrans identité/MSI/UAI/fédération, réseau/DNS providers, certificats/PKI, santé, credentials DB, stockage objet (S3/Blob), messagerie (Artemis/AMQP/JMS/MQTT/Service Bus), services partagés MiniCloud Chat/MiniCloud Meet/MiniCloud Drive/MiniCloud VPN et comptes/réunions/permissions, compatibilité Azure ; formulaires générés depuis les schémas, erreurs sans secrets.

- [ ] **Step 1:** tests provider/CLI/API/portail pour chaque nouvel objet/capacité (Create/Read/Update/Delete/Import, 404 drift, sensibilité, conflits, RBAC, audit) et exécution de `runAdminSurfaceConformance` qui échoue si une des quatre surfaces manque.
- [ ] **Step 2:** implémenter les ressources/provider et endpoints manquants ; mettre à jour l’OpenAPI.
- [ ] **Step 3:** ajouter les écrans portail et tests statiques/build ; ne régénérer les captures que si l’UI change visuellement.
- [ ] **Step 4:** étendre `examples/homelab/platform/main.tf` : **MariaDB uniquement** (aucun exemple MySQL), stockage objet unifié S3+Azure Blob, messagerie Artemis (AMQP/JMS/MQTT), services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et MiniCloud VPN (`minicloud_shared_service`), comptes automatiques en data source, MSI système + UAI, fédération, credentials DB courts, DNS providers, TLS interne, sauvegardes, réglages ; ajouter `examples/homelab/bootstrap` variables correspondantes.
- [ ] **Step 5:** commit `feat(iac): complete API/CLI/portal/Terraform coverage for all capabilities`.

### Task 18: Documentation de compatibilité, exemples et critères d’acceptation

**Files:**
- Create: `docs/compatibility/msal-azure-identity.md`, `docs/operations/mariadb-msi.md`, `docs/operations/dns-certificates.md`, `docs/operations/shared-services.md` (MiniCloud Chat — backend Snikket/Prosody, MiniCloud Meet/Jitsi Meet et limites homelab, MiniCloud Drive/Sync-in, provisioning automatique, SSO/accès court, rétention, backup), `docs/reference/open-source-components.md` (composants, versions, licences, surfaces supportées)
- Modify: `README.md`, `docs/architecture.md`, `docs/usage.md`, `docs/administration.md`, `docs/examples/homelab.md`, `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`, `docs/superpowers/specs/2026-12-23-minicloud-azure-compatible-platform-design.md`
- Modify: `examples/python/msi_mariadb/app.py`, `examples/node/...`, `examples/homelab/...`

**Interfaces:**
- Documentation honnête : matrice « promesse / implémenté / testé / limite » pour MSAL, MSI, azure-identity, MariaDB, stockage objet unifié S3/Blob, Artemis/AMQP/JMS/MQTT/Service Bus, services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et MiniCloud VPN (comptes/réunions/permissions), service discovery, k3s, PKI/ACME, DNS providers, sauvegardes, administration API/CLI/portail/Terraform.
- Exemple Python final utilisant `azure-identity.ManagedIdentityCredential` → `credentials:issue` (ou fallback secretRefs/KeyVault documenté) → MariaDB TLS vérifié, avec hôte interne/service discovery et variables de pod.

- [ ] **Step 1:** vérifier tous les exemples avec tests statiques et scénarios Go/httptest ; ajouter un smoke test Python/Node si l’environnement CI le permet, sinon documenter la commande de validation locale.
- [ ] **Step 2:** mettre à jour toutes les mentions obsolètes (`127.0.0.1` inter-pods, `sql/mariadb` absent, MSAL partiel, k3s future, `identity_key`, etc.) ; vérifier par `grep`/tests qu’aucun exemple, doc ou UI actif ne propose MySQL, Redis, Vaultwarden, NATS/Mosquitto ou un second stockage Blob, et que chaque composant OSS retenu est documenté.
- [ ] **Step 3:** ajouter la checklist d’acceptation finale (dont les quatre surfaces API/CLI/portail/Terraform pour chaque capacité) et le tableau des limites restantes assumées (mono-nœud, pas HA, seuils de compatibilité MSAL/SDK Azure).
- [ ] **Step 4:** lancer `./scripts/ci_local.sh`, `go vet`, scans sécurité, `graphify update .`, puis commit `docs: document mini-cloud target reality and examples`.

---

## Ordre d’exécution recommandé et dépendances

1. **Lot A (bloquant l’ambition « pratique »)** : Tâche 0 → Tâche 1 (MSAL application) → Tâche 2 (MSI SDK) → Tâche 3 (service discovery) → Tâche 5 (MariaDB) → Tâche 6 (credentials courts).
2. **Lot B (sécurité et exploitation)** : Tâche 4 (reload TLS natif) → Tâche 8 (API Key Vault Azure + suppression Vaultwarden) → Tâches 9/10/11 (socle Azure-compatible, data plane SQL/cache/storage, messagerie/DNS/edge) → Tâche 12 (DNS/ACME settings) → Tâche 13 (providers/ACME hardening) → Tâche 15 (santé/backups/sécurité).
3. **Lot C (couverture produit)** : Tâche 7 (services restants, objet unifié, Artemis) → Tâche 14 (k3s/local parity) → Tâche 16 (services partagés MiniCloud Chat/MiniCloud Meet/MiniCloud Drive + comptes/réunions automatiques) → Tâche 17 (API/CLI/portail/Terraform) → Tâche 18 (docs/exemples/acceptation).

Chaque tâche est livrable indépendamment avec son test et son commit ; les lots peuvent être exécutés par des sous-agents parallèles uniquement après la livraison des interfaces partagées des tâches 3, 4 et 6 (service discovery, TLS mount/reload, credential leases).

## Critères d’acceptation globaux

- Un utilisateur peut créer via OpenTofu un tenant/projet/RG, une MariaDB managée, un Container App Python avec MSI, un secret/credential DB, un DNS/ACME interne/public et un backup, puis l’application Python se connecte en TLS vérifié à MariaDB via un hostname interne, sans mot de passe longue durée ni secret monté dans l’application.
- Chaque utilisateur actif dispose automatiquement et sans action administrateur d’un compte MiniCloud Chat et d’un compte/espace personnel MiniCloud Drive (Sync-in) ; backfill à l’activation, synchronisation nom/email/groupes, désactivation/suppression propagée, isolation par tenant, reprise après échec et aucun secret exposé.
- Les services partagés MiniCloud Chat, MiniCloud Meet, MiniCloud Drive et MiniCloud VPN sont configurables et observables dans API, CLI, portail et Terraform/OpenTofu (statut des comptes, réconciliation), sauvegardés/restaurés, et n’introduisent aucun second moteur XMPP, visio, Drive ou VPN.
- `ManagedIdentityCredential` (Python/azure-identity) et les clients MSAL pour l’autorité MiniCloud (`/identity/<tenant>/v1` et `/v2.0`) fonctionnent sur les flux documentés ; les limites non supportées sont explicites et testées comme refusées.
- Chaque type du catalogue est dans la matrice de conformité et passe les tests TLS, RBAC, secrets, backup/action, protocoles/endpoints et surfaces d’administration ; le catalogue public expose **MariaDB/PostgreSQL**, **Valkey/Memcached**, **stockage objet unifié MinIO (S3 + Azure Blob REST)**, **Artemis (AMQP/JMS/MQTT + compatibilité Service Bus/Event Hubs)** et les services partagés **MiniCloud Chat** (backend interne Snikket/Prosody), **MiniCloud Meet** (backend interne Jitsi Meet), **MiniCloud Drive (Sync-in)** et **MiniCloud VPN**, jamais MySQL, Redis, Vaultwarden, NATS/Mosquitto, second stockage Blob ni second moteur XMPP/visio/Drive/VPN.
- Les permissions spécifiques `shared/chat/use`, `shared/meet/create`, `shared/drive/use` et `shared/vpn/connect` sont contrôlées au scope tenant ; un utilisateur avec `shared/vpn/connect` configure ses propres accès sans être admin, et ne peut ni lister ni révoquer ceux des autres.
- Sur un homelab familial, MiniCloud Meet fonctionne avec une seule instance JVB et des quotas par défaut ; les prérequis réseau (UDP/10000 ou TURN/TCP 443), CPU/RAM et les limites (pas de HA, pas d'enregistrement par défaut) sont documentés et testés via la configuration/les quotas.
- Azure Key Vault SDK (`azure-keyvault-secrets/keys/certificates` avec `ManagedIdentityCredential`) peut consommer le vault MiniCloud sur son URL interne TLS ; Vaultwarden/vaultwarden-secrets-api ne sont plus requis ni référencés dans les déploiements et exemples actifs.
- La matrice `docs/compatibility/azure-sdk-matrix.md` est exécutée par des tests de conformité pour chaque surface supportée ; MSI système/user-assigned, service principal secret et service principal certificat sont interchangeables sur toutes les ressources et data planes, avec RBAC/audit/refus homogènes.
- Chaque nouvelle capacité (ressource, action, réglage, statut, protocole, provider DNS, backup, observabilité) est administrable dans l’API, le CLI, le portail et Terraform/OpenTofu, avec RBAC/audit identiques et tests de parité verts dans `docs/reference/admin-surface-matrix.md`.
- PKI/ACME/DNS/DDNS : providers configurables par API/UI, rotation CA/feuilles, reload sans redémarrage manuel, trust bundle vérifié, aucun mode TLS dégradé.
- Runtime local et k3s : endpoints privés internes fonctionnels, ports de sidecar non exposés, manifests testés, suppression/recréation idempotente.
- Les composants open source retenus sont documentés (version, licence, maintenance, tests) et un seul backend sert chaque capacité ; aucun moteur n’est dupliqué ou réimplémenté sans justification.
- `scripts/ci_local.sh`, sécurité, Graphify et documentation sont verts ; aucune promesse infondée dans README/docs.
