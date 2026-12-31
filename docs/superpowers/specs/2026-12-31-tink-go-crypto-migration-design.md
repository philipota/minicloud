# MiniCloud — Livraison 4 : migration des primitives cryptographiques applicatives vers Google Tink Go — Design

**Statut :** proposé pour validation.
**Date :** 2026-12-31
**Contexte :** la Livraison 3 unifie les KeyVaults et stabilise les contrats de stockage/API. La présente livraison migre les primitives cryptographiques **maîtrisées par l'application** vers `github.com/tink-crypto/tink-go/v2`, avec compatibilité de lecture des données existantes, rotation de clés et migration progressive sans interruption de service.

## Intention

Réduire le code cryptographique maison (AES-GCM, HKDF, enveloppes, keysets, MAC) au profit de primitives éprouvées et de keysets Tink, tout en conservant les garanties actuelles : chiffrement authentifié avec AAD liée au contexte, versionnage, rotation de clé maître, compatibilité des données stockées et absence totale de clés/valeurs en clair dans les logs, erreurs ou réponses non autorisées.

## Périmètre

### Dans le périmètre (primitives applicatives)

- `internal/secrets` : scellement des secrets KeyVault, keyring maître, rotation/re-chiffrement des lignes, key IDs.
- `internal/keyvault` : stockage et opérations cryptographiques des clés/secrets KeyVault (après unification de la Livraison 3), scellement des matériaux de clés, opérations AES-GCM exposées, keysets.
- `internal/vault` : coffres plateforme historiques, jusqu'à leur absorption dans KeyVault unifié (la migration Tink s'applique ensuite au stockage unifié).
- `internal/transit` : chiffrement/déchiffrement AEAD, dérivation de clés de wrap, MAC/HMAC convergent, matériaux de clés versionnés, éventuelles signatures si présentes dans le contrat Transit.
- `internal/configcrypt` : chiffrement de configuration locale, si le format reste interne et sans contrat externe.
- MAC applicatifs assimilés (ex. identifiants d'objets de sauvegarde si le choix est retenu après audit) : traités au cas par cas après inventaire, sans casser les formats de sauvegarde.

### Hors périmètre (conservés tels quels)

- PKI, certificats, ACME, CSR, chaînes X.509 : `crypto/x509` et parcours existants.
- Hachage de mots de passe Argon2id.
- TLS (transport, certificats serveur/client, pinning).
- WireGuard (clés et format de configuration), age, TOTP (RFC 6238, compatibilité applications), WebAuthn/passkeys et vérification des assertions OAuth/OIDC (RSA/ECDSA/Ed25519 standards).
- Formats wire et protocoles externes : JWT/JOSE OIDC, enveloppes LSB1/LibreDB et vecteurs contractuels, signatures/empreintes de release, DNS/DNSSEC/ACME, SSH/Git.
- Clés gérées par des composants externes (Corvus, Jitsi, Prosody, Forgejo, Sync-in, Artemis, bases de données).

## Approches considérées

1. **Tout migrer en une fois** (remplacement direct de tous les appels `crypto/aes` applicatifs) : rapide en apparence, mais impossible à valider sans casser les données existantes et les formats persistés ; rejetée.
2. **Tink uniquement pour les nouvelles données, sans migration** : simple, mais laisse deux piles cryptographiques et des données legacy indéfiniment ; rejetée.
3. **Façade cryptographique versionnée + migration progressive par domaine (retenue)** : les domaines continuent d'appeler une interface interne stable ; la façade écrit un format versionné Tink, lit les anciens formats, et un job migre les données par lots avec suivi et rollback. Permet des livraisons testables (KeyVault/secrets d'abord, Transit ensuite) et une réversibilité tant que le legacy reste lisible.

## Architecture cible

### Façade `internal/cryptox`

- Interface interne stable (indépendante de Tink pour les appelants) :
  - `AEAD` : `Seal(ctx, plaintext, aad) (envelope []byte, keyID string, err error)` et `Open(ctx, envelope, aad) ([]byte, error)` ;
  - `MAC` : `Compute(ctx, message) ([]byte, keyID, error)`, `Verify(ctx, message, tag) error` ;
  - `Signer`/`Verifier` si le besoin Transit est confirmé après spike ;
  - gestion de keysets : `KeyManager`/`KeySetStore` avec version active, versions retirées conservées en lecture, rotation explicite, métadonnées uniquement sans matériel en clair dans l'état/logs.
- Implémentation Tink Go v2 : templates `AEAD` (AES-GCM 128/256, ChaCha20-Poly1305 si disponible), `MAC` (HMAC-SHA256), keysets Tink sérialisés et stockés chiffrés dans KeyVault/état ; le déverrouillage du keyset racine passe par un adaptateur KMS local adossé au keyring maître existant (le matériel maître reste dans le fichier 0600/KeyVault, jamais dans les objets métier).
- Enveloppe persistée versionnée : préfixe/format explicite (`mc-enc:v1` legacy, `mc-enc:v2:tink`, ou colonne de format si le schéma le permet) ; l'AAD métier existante (tenant, ref, version, contexte) est transmise à Tink telle quelle pour conserver l'authentification contextuelle.
- Aucune donnée existante n'est réécrite sans lecture préalable réussie ; les conflits ou lignes illisibles stoppent la migration sans destruction.

### Compatibilité et migration des données

- **Double lecture** : au déploiement, l'application lit les lignes legacy AES-GCM et les lignes Tink ; les nouvelles écritures utilisent Tink.
- **Migration en lot** : commande/API d'administration idempotente (`minicloudctl security migrate-crypto --dry-run|--apply`) ou job contrôlé, avec lock d'administration, curseur, journalisation sans secret (nombre de lignes, versions, erreurs génériques), reprise après incident.
- **Ordre imposé** : les clés de keyset sont créées et accessibles avant toute écriture Tink ; la rotation de clé maître reste opérationnelle pendant et après migration ; les anciens key IDs restent lisibles jusqu'à la fin de la fenêtre de compatibilité.
- **Rollback** : tant que les lignes legacy restent lisibles et sauvegardées, un retour à la version précédente du binaire est possible ; la migration n'est déclarée terminée qu'après validation en lecture/écriture et sauvegarde/restauration testées.

### Mapping par domaine

- **Secrets/KeyVault** : secrets et matériaux de clés scellés via Tink AEAD ; les opérations KeyVault AES-GCM utilisent les templates Tink ; les métadonnées/versions/ETags et l'API Azure-compatible restent inchangées ; les clés asymétriques/certificats gardent leur représentation standard hors Tink si nécessaire.
- **Transit** : AEAD Transit chiffré avec Tink ; enveloppe API conserve le préfixe de version et les champs `keyVersion`/`ciphertext` ; les modes convergents/dérivés sont couverts par un spike Tink (PRF/MAC/déterministe) et, à défaut de primitive Tink équivalente, conservent leur construction actuelle sous façade avec documentation explicite ; les types de clés existants restent acceptés.
- **Config crypt** : migré seulement si le format est interne et compatible avec double lecture.

## Contraintes et sécurité

- Dépendance épinglée `github.com/tink-crypto/tink-go/v2` (version vérifiée, revue sécurité/dépendances, licences, absence de CVE connue).
- Aucune clé en clair, aucun keyset non chiffré, aucun secret dans les logs/audit/erreurs ; pas de clé dans les variables d'environnement ou argv.
- Les primitives hors périmètre restent documentées comme telles (pas de réécriture silencieuse des formats standards).
- Tests de compatibilité bidirectionnelle : données produites par l'ancienne version doivent rester lisibles après migration binaire, et les sauvegardes/restaurations doivent fonctionner.
- Tests de mauvais AAD, mauvaise version de clé, altération d'enveloppe, clé absente, rotation, migration interrompue/reprise, concurrence, absence de fuite dans les erreurs.

## Vérification

- Vecteurs de test figés de l'ancien format + tests Tink ; tests unitaires de façade ; tests d'intégration KeyVault/secrets/transit ; tests de rotation de clé et migration dry-run/apply.
- Vérification que les réponses API, les ETags, les refs `secret://` et les contrats OpenAPI restent compatibles.
- Tests E2E homelab après déploiement : secrets projetés toujours résolus, rotation/redémarrage, création/révélation/rotation KeyVault, Transit, sauvegarde/restauration.
- `go test ./...`, `go vet ./...`, `govulncheck`/scan dépendances, `gofmt`, `graphify update .`.

## Risques

- Tink Go ne fournit pas forcément un équivalent déterministe/convergent identique à Transit : spike obligatoire avant de promettre la migration complète de ce mode ; le plan prévoit un repli conservé et documenté.
- Le format de clé maître et les sauvegardes existantes sont critiques : toute migration doit être testée sur copie de données et jamais destructive avant validation.
- La migration Tink doit suivre l'unification KeyVault de la Livraison 3 pour éviter de migrer deux fois le même stockage.
