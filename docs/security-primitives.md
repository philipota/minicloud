# Primitives cryptographiques — matrice Tink / standard

MiniCloud utilise Google Tink Go v2 (`github.com/tink-crypto/tink-go/v2`,
version épinglée `v2.9.0`, licence Apache-2.0) pour les primitives
cryptographiques applicatives, tout en conservant les formats standards et les
données existantes lisibles.

## Périmètre migré vers Tink

| Domaine | Primitive / format | Implémentation | Compatibilité |
| --- | --- | --- | --- |
| Façade `internal/cryptox` | AEAD, MAC, keysets, enveloppes versionnées `mc-enc:v1` (legacy) / `mc-enc:v2` (Tink) | Tink `aead`, `mac`, keysets chiffrés par KMS local `aead/subtle.NewAESGCM` | lectures legacy conservées ; nouvelles écritures en `mc-enc:v2` |
| KeyVault unifié / `internal/secrets` | secrets, matériaux de clés et lignes centrales `secret://` | Tink AEAD AES-256-GCM, keyset `secrets` persisté chiffré dans `settings` (`crypto/keysets`), création atomique et rechargement du keyset persisté en cas de conflit inter-processus, AAD `tenant\|ref\|version` | lignes AES-GCM brutes et enveloppes `mc-enc:v1` lisibles ; rotation de clé maître et `migrate-crypto` |
| KeyVault persistant (`EncryptedSecretBackend`) | secrets versionnés et snapshots | Tink AEAD keyset `keyvault-secrets` (fichier v2), AES-GCM via `aead/subtle` pour snapshots/legacy | fichiers v1 AES-GCM lisibles et migrés à la première écriture |
| KeyVault AES-GCM exposé | opérations `encrypt`/`decrypt`/`wrapKey`/`unwrapKey` A128/A192/A256 GCM | Tink `aead/subtle.NewAESGCM` | format `nonce\|ciphertext` inchangé |
| Transit | AEAD par clé/version (`aes128-gcm96`, `aes256-gcm96`, `chacha20-poly1305`), MAC/HMAC convergé | keysets Tink AES-128/256-GCM, ChaCha20-Poly1305, AES-SIV pour les nouvelles écritures convergentes ; préfixe `mc:v<version>:` et marqueur interne Tink | anciens ciphertexts Transit lisibles ; dérivation legacy conservée pour les anciennes versions de clés |
| ConfigCrypt | champs JSON/dotenv/YAML | Tink `aead/subtle.NewAESGCM` pour chaque champ, clé de données chiffrée age scrypt | marqueurs `ENC[MC1,...]`, AAD de chemin et format `nonce\|ciphertext` inchangés (double compatibilité) |
| Sauvegardes content-addressed (`internal/backup/repo.go`) | identifiant d'objet MAC | Tink `mac/subtle.NewHMAC("SHA256", key, 32)` | identifiants HMAC-SHA256 historiques strictement identiques ; dépôts existants restent valides |
| `internal/cryptox` MAC | HMAC-SHA256 Tag256 | Tink `mac` keysets | nouvelle API applicative, rotation de keyset |

## Formats et compatibilité

- **KeyVault/secrets** : nouveau format `mc-enc:v2:secrets:<ciphertext>` dans
  la colonne `ciphertext`, `nonce` vide, `key_id = secrets`. Les lignes legacy
  brutes AES-GCM (avec ou sans AAD) et `mc-enc:v1` restent lisibles. La
  migration par lots est décrite dans
  [Migration cryptographique Tink](operations/crypto-migration.md).
- **Transit** : le préfixe API `mc:v<version>:` et les champs
  `ciphertext`/`keyVersion` restent inchangés. Les nouvelles enveloppes portent
  un marqueur Tink dans la charge base64 (`mc-tink:v1:`) ; les anciens
  ciphertexts sans marqueur restent déchiffrés avec les matériaux legacy. Les
  keysets sont stockés chiffrés par clé/version (`mc-tkey:v2:`), jamais en
  clair. Le mode convergent utilise AES-SIV déterministe avec AAD contextualisée
  pour les nouvelles données ; les anciens ciphertexts à nonce HMAC restent
  lisibles.
- **ConfigCrypt** : le format documenté `ENC[MC1,...]` et les en-têtes
  `_minicloud_config`/`# minicloud-config:` restent stables ; seules les
  primitives internes passent sur Tink, sans changer les marqueurs ni l'AAD.
- **Sauvegardes** : les identifiants d'objets sont des MAC HMAC-SHA256 avec la
  clé dérivée du dépôt ; migrer l'implémentation vers Tink conserve exactement
  les mêmes sorties et donc la déduplication/restauration des dépôts existants.
- **Legacy volontairement conservé pour compatibilité** : dérivation HKDF et
  format AES-GCM historique des `vault_sets` migrés (double écriture/lecture de
  compatibilité, désormais exécutée avec `aead/subtle.NewAESGCM` de Tink sans
  changer le format wire) et anciens ciphertexts/keysets non réécrits. Les
  lecteurs legacy (lignes `secrets`, keysets KeyVault v1, Transit legacy,
  ConfigCrypt, sauvegardes) restent en place pendant la fenêtre de
  compatibilité : ils ne seront retirés qu'après migration complète validée,
  sauvegarde/restauration testée et au moins une release de support ; en cas de
  rollback binaire après migration, restaurer la sauvegarde pré-migration.

## Hors périmètre (primitives standards conservées)

Ces primitives ne sont pas réécrites en Tink, conformément au périmètre de la
Livraison 4 :

- PKI, certificats, CSR, ACME, chaînes X.509 (`crypto/x509`).
- Hachage de mots de passe Argon2id.
- TLS (transport et certificats), WireGuard, `age`.
- TOTP (RFC 6238), WebAuthn/passkeys, validation des assertions JWT/OIDC
  (RSA/ECDSA/Ed25519), jetons HMAC applicatifs hors stockage interne.
- Formats wire et protocoles externes : JWT/JOSE OIDC, enveloppes
  LSB1/LibreDB, signatures/empreintes de release, DNS/DNSSEC/ACME, SSH/Git.
- Enveloppe post-quantique `minicloudctl pq` (Go standard `crypto/mlkem`,
  `crypto/mldsa`, X25519 hybride).
- Stockage virtuel `minicloudctl storage` (formats de volume, chunks et index
  persistés hors du périmètre de migration).
- Clés gérées par des composants externes (Corvus, Jitsi, Prosody, Forgejo,
  Sync-in, Artemis, bases de données).
