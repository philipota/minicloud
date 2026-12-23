# MiniCloud — Plan d’action de convergence Azure (sans nouvelles fonctions)

Date : 2026-12-23
Statut : exécution
Périmètre : fermer les écarts entre la spécification consolidée et le code existant.
Aucune nouvelle fonctionnalité produit : uniquement câblage, persistance, sécurité,
adaptateurs, surfaces d’administration et tests de bout en bout des fonctions déjà
spécifiées.

## Objectif de sortie

- Chaque capacité déjà spécifiée possède un parcours réel de bout en bout.
- Les briques Azure existantes (`azurecompat`, `keyvault`) sont branchées derrière
  authentification/RBAC/audit et testées.
- Les services partagés Chat/Meet/Drive/VPN appellent leurs adaptateurs réels et
  appliquent leurs permissions.
- Les credentials DB courts sont applicables aux moteurs et nettoyés automatiquement.
- Les surfaces API/CLI/portail/Terraform sont alignées pour les objets concernés.
- La CI locale, les tests Go/provider/portail et Graphify restent verts.

## Ateliers parallèles

### Atelier A — Intégration serveur Azure/Key Vault

Périmètre fichiers : `internal/server/azure_handlers.go`,
`internal/server/azure_handlers_test.go`, `internal/server/server.go` (routes/OpenAPI),
`internal/keyvault/persistent.go` si nécessaire.

- Monter le data plane Key Vault Azure derrière `s.auth`, RBAC et audit ;
- accepter les jetons MSI/SPN et mapper les scopes Azure via `internal/azurecompat` ;
- exposer des routes versionnées/auditées sans fuite de secret ;
- ajouter les tests wire-level et RBAC.

### Atelier B — Key Vault persistant et Blob/SQL/cache

Périmètre fichiers : `internal/keyvault/*` (hors persistent.go si conflit),
`internal/azurecompat/blob.go`, `internal/azurecompat/sql_token.go`,
`internal/azurecompat/cache_token.go` + tests.

- Persister les secrets/versions/metadata Key Vault via le stockage chiffré MiniCloud ;
- ajouter l’adaptateur Azure Blob REST au-dessus de MinIO/S3 (mêmes objets) ;
- ajouter les validateurs/gateways de jetons MSI/SPN pour SQL/cache ;
- tests wire-level et anti-fuite.

### Atelier C — Adaptateurs réels des services partagés

Périmètre fichiers : `internal/sharedservices/` (nouveaux fichiers uniquement).

- Adaptateurs HTTP/TLS injectables pour Chat (Snikket/Prosody), Drive (Sync-in) et
  Meet (Jitsi) ;
- génération de jeton JWT Jitsi, politique salle/lobby/mot de passe/quota ;
- génération/révocation de peers et configuration WireGuard personnels ;
- tests avec faux services HTTP, sans secret dans logs/erreurs.

### Atelier D — Credentials DB et contrôleur

Périmètre fichiers : `internal/credentials/*` (nouveaux fichiers),
`internal/controller/credentials_cleanup.go`, tests associés.

- interface d’application des mots de passe aux moteurs SQL (MariaDB/PostgreSQL) ;
- hooks de rotation/révocation et cleanup périodique des leases expirés ;
- tests d’application et de non-fuite.

### Atelier E — Surfaces Terraform/CLI/portail

Périmètre fichiers : `provider-opentofu/*`, `portal/src/*`, `internal/cli/*`.

- data sources/ressources pour les objets déjà existants : comptes de services
  partagés, réunions Meet, statut PKI/health, credentials DB ;
- commandes CLI correspondantes ;
- affichage portail des comptes/réunions/permissions et accès VPN self-service ;
- tests provider/CLI/portail.

## Critères de sortie

1. Un utilisateur actif crée un Meet réel avec JWT/lien invité ; un lecteur sans
   permission est refusé.
2. Un utilisateur avec `shared/vpn/connect` obtient/configuré/révoque ses propres
   peers sans voir ceux des autres.
3. Un client Azure Key Vault ou les tests wire-level équivalents lisent/écrivent des
   secrets versionnés avec auth MSI/SPN et audit sans valeur.
4. Un credential DB court est appliqué au moteur, expiré/nettoyé par le contrôleur,
   jamais exposé dans l’audit.
5. Blob REST lit/écrit les mêmes objets MinIO qu’un client S3.
6. Les surfaces API/CLI/portail/Terraform couvrent les capacités concernées.
7. `go test ./...`, `go test` provider, `npm run check/build`, CI locale et Graphify
   passent.

## Règles de coordination

- Un agent ne modifie que son périmètre de fichiers.
- Pas de commit/push par les agents : intégration et validation centralisées.
- Aucun secret réel dans les tests, docs, logs ou erreurs.
- Toute décision de câblage hors périmètre est signalée avant modification.

## Deuxième passe — câblage final

### Atelier F — Key Vault persistant dans le serveur

Périmètre : `internal/server/azure_middleware.go`, `azure_handlers_test.go` (+ nouveaux tests).

- Remplacer le service Key Vault en mémoire par le backend persistant chiffré ;
- conserver isolation `(tenant, vault)`, RBAC et audit ;
- vérifier la persistance après recréation du serveur.

### Atelier G — Routes Azure manquantes

Périmètre : nouveaux fichiers serveur uniquement (`azure_blob_handlers.go`,
`azure_sql_cache_handlers.go`, `arm_router.go` + tests). Ne pas modifier `server.go`.

- Handlers prêts à brancher pour Blob REST au-dessus de MinIO, tokens SQL/cache ;
- Routeur ARM-like minimal réutilisant le modèle de ressources existant ;
- tests wire-level, RBAC, erreurs Azure.

### Atelier H — Services partagés branchés

Périmètre : `internal/server/shared_meet.go`, `internal/server/shared_access.go`,
nouveaux fichiers `internal/server/shared_vpn*.go`, `internal/sharedservices/runtime.go`
(+ tests). Ne pas modifier `server.go`.

- Brancher `MeetAdapter` (JWT/lobby/mot de passe/quota) dans la création Meet ;
- exposer la gestion self-service des peers VPN (créer/lister/révoquer/config) ;
- brancher les adaptateurs réels dans le cycle de vie des comptes partagés ;
- respect strict des permissions et non-fuite des secrets.

### Atelier I — Credentials DB et contrôleur

Périmètre : `internal/server/credentials_handlers.go`,
`internal/controller/controller.go`, nouveaux fichiers providers/credentials + tests.

- Appliquer les mots de passe au moteur MariaDB/PostgreSQL lors de l’émission ;
- appeler le cleanup périodique dans le contrôleur ;
- tests avec faux admin DB et absence de fuite.

### Atelier J — Réseau, runtime et TLS

Périmètre : `internal/runtime/k3s/*`, `internal/runtime/local/*`,
`internal/ingress/sync.go`, `internal/providers/common.go`,
`internal/providers/sql.go` (+ tests).

- Résolution des endpoints internes entre pods (DNS/ingress/k3s Service) ;
- branchement de `certreload` dans les moteurs natifs ;
- PVC/NetworkPolicy k3s plus réalistes ;
- tests de non-régression TLS et découverte interne.

### Atelier K — Surfaces et documentation

Périmètre : `provider-opentofu/*`, `portal/src/*`, `internal/cli/*`,
`docs/reference/admin-surface-matrix.md`, docs opérationnelles.

- Exposer VPN self-service et credentials DB dans portail/CLI/Terraform si routes prêtes ;
- compléter la matrice d’administration ;
- valider portail/CLI/provider.
