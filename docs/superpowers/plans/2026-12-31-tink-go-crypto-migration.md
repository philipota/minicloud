# Google Tink Go v2 — Migration des primitives cryptographiques applicatives Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** migrer les primitives cryptographiques applicatives de MiniCloud vers `github.com/tink-crypto/tink-go/v2` avec compatibilité de lecture des données existantes, rotation de clés et migration progressive sans interruption de service.

**Architecture:** une façade interne `internal/cryptox` expose AEAD/MAC/signature et keysets indépendamment de Tink ; l'implémentation Tink chiffre les nouvelles écritures dans un format versionné, l'ancien format restant lisible. La migration s'applique d'abord à KeyVault/secrets (après unification Livraison 3), puis Transit et ConfigCrypt ; les formats standards/PKI restent hors périmètre.

**Tech Stack:** Go 1.27, `github.com/tink-crypto/tink-go/v2` (épinglé), KeyVault unifié, `internal/secrets`, `internal/transit`, `internal/configcrypt`, store SQLite/PostgreSQL.

**Spec:** `docs/superpowers/specs/2026-12-31-tink-go-crypto-migration-design.md`

## Global Constraints

- Ne jamais journaliser, mettre en erreur ou exposer de clé, keyset ou plaintext ; formats persistés versionnés et testés.
- Compatibilité obligatoire des données existantes, des refs `secret://`, des API KeyVault/Transit et des sauvegardes/restaurations.
- Hors périmètre : `crypto/x509`/PKI/ACME, Argon2, TLS, WireGuard, age, TOTP, WebAuthn, JWT/OIDC standards, formats wire LSB1/LibreDB/rélease/DNS.
- La migration Tink démarre après la Livraison 3 (KeyVault unifié) pour ne pas migrer deux fois le même stockage.
- Chaque phase garde un chemin de lecture legacy et un rollback tant que la phase suivante n'est pas validée.

## Review Focus

- Un enregistrement legacy (ancien ciphertext + key ID) doit rester lisible après déploiement Tink et après rotation de clé maître.
- Une enveloppe Tink ne doit pas être acceptée avec un autre tenant/ref/version/AAD ni avec une clé absente.
- Une migration interrompue ou concurrente ne doit ni perdre ni corrompre de ligne, et doit reprendre de façon idempotente.
- Le mode Transit convergent/dérivé doit rester compatible ou documenter précisément une limitation Tink sans casser les contrats.
- Aucun keyset ni clé en clair ne doit apparaître dans les logs, erreurs, fichiers non protégés ou backups.

---

### Task 0: Spike Tink Go et décision de dépendance

**Files:**
- Modify: `go.mod`, `go.sum`
- Create: `docs/superpowers/notes/2026-12-31-tink-spike.md` (résultats, versions, templates, limites)
- Test: petit programme/package spike hors production ou tests de faisabilité

**Interfaces:**
- Produces: version Tink retenue, API confirmée (AEAD/MAC/deterministic ou absence), choix KMS local/enveloppe pour keysets, décision sur Transit convergent.

- [ ] Ajouter la dépendance épinglée et `govulncheck`/scan dépendances ; vérifier licence et absence de CVE.
- [ ] Prototyper AEAD AES-GCM/AES-SIV-ChaCha, MAC HMAC, keyset chiffré/déchiffré via adaptateur local ; tester AAD, rotation, mauvais AAD.
- [ ] Vérifier l'existence/équivalent d'un AEAD déterministe pour Transit convergent ; consigner la décision et le repli documenté.
- [ ] Documenter les primitives hors périmètre qui restent en crypto standard.

### Task 1: Façade `internal/cryptox` et format d'enveloppe versionné

**Files:**
- Create: `internal/cryptox/cryptox.go`, `internal/cryptox/envelope.go`, `internal/cryptox/tink.go`, tests `internal/cryptox/*_test.go`
- Modify: aucun appelant encore (ou branchement minimal contrôlé)

**Interfaces:**
- Produces: interfaces `AEAD.Seal(ctx, plaintext, aad) (Envelope, error)`/`Open(ctx, envelope, aad) ([]byte, error)`, `MAC.Compute/Verify`, `KeyRing`/`KeySetStore` avec `ActiveKeyID`, `Rotate`, `WithKey` ; `Envelope` sérialisable avec version/format/keyID/ciphertext.
- Produces: préfixe/format legacy reconnu (ex. `mc-enc:v1`) et format Tink (`mc-enc:v2`), AAD transmise intacte.

- [ ] Écrire tests : aller-retour Tink, mauvais AAD rejeté, enveloppe altérée rejetée, clé inconnue rejetée, sérialisation stable, pas de secret dans `Error()`.
- [ ] Implémenter la façade et l'implémentation Tink ; refuser toute clé non chargée et ne jamais révéler le coffre dans les erreurs.
- [ ] Tests de concurrence/rotation ; commit.

### Task 2: KeyVault/secrets — keysets et scellement Tink

**Files:**
- Modify: `internal/keyvault/*`, `internal/secrets/secrets.go`, `internal/secrets/keyring.go`, store migrations éventuelles
- Test: `internal/secrets/*_test.go`, `internal/keyvault/*_test.go`

**Interfaces:**
- Consomme: `internal/cryptox` de Task 1.
- Produces: dépôt KeyVault écrit les secrets/matériaux de clés avec enveloppe Tink ; `secrets.Service` reste l'API de chiffrement/révélation/rotation et accepte le format legacy.

- [ ] Écrire tests de compatibilité golden : lignes legacy scellées avec l'ancien format restent lisibles ; nouvelles lignes écrites Tink ; rotation de clé maître relit les deux formats.
- [ ] Brancher KeyVault/secrets sur `cryptox` ; conserver `secret://` refs, versions, AAD et audit.
- [ ] Implémenter l'adaptateur KMS local/keyset chiffré sans exposer de clé ; tester mauvais key ID, rupture d’enveloppe, restauration sauvegarde.
- [ ] Vérifier qu'aucun keyset/clé n'apparaît dans les logs/erreurs/audit.

### Task 3: Migration des données secrets/KeyVault existantes

**Files:**
- Create: `cmd/minicloudctl` sous-commande `security migrate-crypto` ou job admin dédié, package migration associé
- Modify: `internal/cli/*`, documentation ops `docs/operations/*`
- Test: migration idempotente, dry-run, interruption/reprise, conflit, rollback lecture legacy.

**Interfaces:**
- Produces: commande `minicloudctl security migrate-crypto --dry-run|--apply [--resume]` ; rapport agrégé sans secret ; lock d'administration ; lecture legacy conservée.

- [ ] Tests : migration d'un jeu mixte, double exécution idempotente, reprise après interruption, refus d'écraser un conflit, données illisibles bloquent sans destruction.
- [ ] Implémenter la migration par lots avec curseur et lock ; journalisation agrégée uniquement.
- [ ] Tester sauvegarde/restauration et compatibilité après migration complète ; documenter runbook et rollback.

### Task 4: Transit — AEAD, MAC, keysets et mode convergent

**Files:**
- Modify: `internal/transit/transit.go`, `internal/transit/*_test.go`
- Create: adaptateur `internal/transit/cryptox_adapter.go` ou équivalent ; tests vecteurs.

**Interfaces:**
- Consomme: `internal/cryptox` ; conserve les API `CreateKey`, `Rotate`, `Encrypt`, `Decrypt`, `Wrap/Unwrap` et champs JSON `ciphertext`/`keyVersion`.
- Produces: nouveau préfixe d'enveloppe ciphertext compatible avec l'ancien (lecture des deux), keysets Tink par clé/version ; comportement convergent/dérivé couvert par décision Task 0.

- [ ] Écrire tests de compatibilité : anciens ciphertexts lisibles, nouveaux ciphertexts déchiffrables, mauvais contexte/AAD rejeté, rotation de version, wrap/unwrap, types AES-GCM/ChaCha, mauvais key ID.
- [ ] Implémenter AEAD/MAC/keyset via Tink ; pour le mode convergent, appliquer la décision du spike (Tink si équivalent, sinon construction conservée sous façade et documentée).
- [ ] Vérifier les contrats API/JSON et l'absence de régression Transit ; tests de performance raisonnable.

### Task 5: ConfigCrypt et MAC applicatifs retenus

**Files:**
- Modify: `internal/configcrypt/configcrypt.go` (si retenu), `internal/backup/repo.go` (MAC éventuel après inventaire)
- Test: tests dédiés + compatibilité de lecture des configurations/sauvegardes existantes.

**Interfaces:**
- Produces: chiffrement config/MAC via `cryptox` si format interne ; sauvegardes existantes restent lisibles/restaurables.

- [ ] Auditer les formats concernés et le risque de compatibilité ; consigner ce qui reste volontairement hors Tink.
- [ ] Tests ancien/nouveau format et sauvegarde/restauration ; implémenter uniquement les périmètres sûrs.
- [ ] Mettre à jour la documentation des primitives.

### Task 6: Nettoyage, documentation et validation finale

**Files:**
- Modify: `docs/architecture*.md`, `docs/operations/*`, `docs/security*` ; supprimer/retirer le code legacy devenu inutile après fenêtre de compatibilité.
- Test: `go test ./...`, `go vet ./...`, `govulncheck`, E2E homelab.

**Interfaces:**
- Produces: matrice des primitives (Tink vs standard conservé), runbook migration/rollback, preuve de compatibilité.

- [ ] Après validation complète (tous les environnements migrés/sauvegardés), supprimer ou isoler le legacy uniquement si le rollback n'en a plus besoin ; sinon documenter sa durée de vie.
- [ ] Exécuter tests complets, scan dépendances, E2E homelab (KeyVault, projection secrets, révélation/rotation, Transit, sauvegarde/restauration).
- [ ] Mettre à jour graphify et les docs ; vérifier `mkdocs build --strict`.

## Self-review

- Couverture spec : Task 0–6 couvrent dépendance/spike, façade, KeyVault/secrets, migration, Transit, ConfigCrypt/MAC, nettoyage/docs ; les exclusions sont explicites.
- Ordre : dépend de la Livraison 3 (KeyVault unifié) ; compatibilité legacy maintenue jusqu'à Task 6.
- Points de vigilance : mode convergent Transit et clé maître/keyset sont testés et documentés avant migration.
