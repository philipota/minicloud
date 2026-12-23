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
