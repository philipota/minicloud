# MiniCloud — enveloppe post-quantique et corpus de références crypto/messagerie

Date : 2026-12-22

## Corpus indexé avec Graphify

Tous les dépôts ont été clonés en profondeur 1 dans `/home/app/refs/<repo>` (hors
dépôt produit), indexés avec `graphify extract . --code-only` puis
`graphify cluster-only . --no-viz`. Les graphes et rapports restent dans
`/home/app/refs/<repo>/graphify-out/` ; aucune ligne de code externe n'a été
copiée dans MiniCloud. Les docs de protocole (Signal, SimpleX, Threema, age)
ont été lues en complément du graphe code-only.

| Dépôt | Commit | Nœuds | Arêtes | Communautés |
| --- | --- | ---: | ---: | ---: |
| `signalapp/libsignal` | `8e12b152` | 39 516 | 96 921 | 1 154 |
| `signalapp/Signal-Server` | `6bfe101c` | 13 893 | 63 211 | 362 |
| `simplex-chat/simplex-chat` | `99965c78` | 31 991 | 82 853 | 1 028 |
| `simplex-chat/simplexmq` | `8fb4e2f3` | 2 293 | 6 435 | 117 |
| `threema-ch/threema-android` | `991a8e16` | 48 547 | 161 652 | 2 162 |
| `threema-ch/threema-web` | `f755cff0` | 1 773 | 3 487 | 148 |
| `golang/crypto` | `4677eb4e` | 3 940 | 14 737 | 143 |
| `cloudflare/circl` | `db2e4839` | 6 964 | 24 869 | 231 |
| `dedis/kyber` | `3194be03` | 4 262 | 13 594 | 200 |
| `Consensys/gnark-crypto` | `b7834396` | 26 052 | 112 868 | 473 |
| `tink-crypto/tink-go` | `d8ecdaa3` | 10 009 | 55 269 | 228 |
| `letsencrypt/boulder` | `99f7d7c3` | 56 999 | 250 744 | 938 |
| `hashicorp/vault` | `8daa387c` | 45 451 | 312 287 | 1 269 |
| `WireGuard/wireguard-go` | `b3bc704e` | 1 087 | 3 563 | 45 |
| `ethereum/go-ethereum` | `8989011e` | 26 561 | 187 041 | 582 |
| `Consensys/gnark` | `e5c4d221` | 13 928 | 71 165 | 217 |
| `crate-crypto/go-eth-kzg` | `01d14404` | 2 209 | 3 026 | 306 |
| `kilic/bls12-381` | `ca162e8a` | 759 | 2 618 | 23 |
| `umbracle/go-eth-consensus` | `929b6624` | 1 073 | 2 523 | 55 |
| `FiloSottile/age` (déjà indexé) | `27282b6f` | 796 | 2 607 | 42 |
| `openbao/openbao` (déjà indexé) | `212185b8` | 27 970 | 166 366 | 752 |

Le corpus couvre plus de 500 000 nœuds et 2 millions d'arêtes de graphe.

## Patterns retenus des messageries

- **Signal/libsignal** : `TripleRatchet` combine Double Ratchet et SPQR, `PQXDH`
  ajoute des prekeys Kyber, et `zkcredential`/`poksho` fournissent des
  credentials anonymes. `Signal-Server` expose sealed sender, prekeys, devices
  et rate limits (`RateLimiters`, `RateLimitKeys`). MiniCloud retient le
  principe d'un **KEM hybride classique + post-quantique** avec transcript
  authentifié et la règle de non-mélange PQ/non-PQ ; le double ratchet de
  messagerie n'est pas nécessaire pour des fichiers au repos.
- **SimpleX** (`simplexmq/protocol/pqdr.md`, `security.md`) : double ratchet
  augmenté de **deux KEM post-quantiques en parallèle**, en-tête chiffré utilisé
  comme AAD du corps, padding de taille fixe, hash chain des messages et files
  anonymes. MiniCloud retient le **padding par blocs**, la liaison de l'en-tête
  et du compteur dans l'AAD, l'absence d'identifiants de destinataires et la
  séparation de clés par domaine.
- **Threema** : `MasterKey`/`MasterKeyManager` (Argon2id, verrouillage),
  `NonceStore` avec portées CSP/D2D et hachage des nonces, et
  `ForwardSecurityMessageProcessor`. MiniCloud retient la séparation stricte des
  clés/champs, les permissions `0600`, les écritures atomiques et l'absence de
  date d'expiration sur les secrets persistants. Le protocole Threema lui-même
  n'est pas implémenté.

## Patterns retenus des projets crypto/spécialité

- **age** (`pq.go`, `primitives.go`) : destinataire hybride `MLKEM768-X25519`,
  blocs de destinataire anonymes, MAC d'en-tête dérivé de la clé de fichier,
  clé de flux dérivée par HKDF, restriction de mélange PQ/non-PQ. MiniCloud
  reprend cette architecture avec un format binaire propre et primitives Go standard.
- **Tink Go** : AEAD à usage sûr, templates de clés, keysets, `KMSEnvelopeAEAD`.
  MiniCloud retient la validation stricte des options (cipher, chunk, padding),
  le versionnement JSON des clés et l'enveloppe de clé de fichier ; pas de
  registre de plugins KMS.
- **golang/crypto** : `chacha20poly1305`, HKDF, Argon2, NaCl/SSH. MiniCloud
  utilise `golang.org/x/crypto/chacha20poly1305` déjà présent et les primitives
  standard `crypto/hkdf`, `crypto/mlkem`, `crypto/mldsa`.
- **CIRCL** : ML-KEM 512/768/1024, X-Wing, HPKE, ML-DSA/SLH-DSA, X25519MLKEM768
  et combinateur hybride. MiniCloud utilise les équivalents **Go standard**
  (`crypto/mlkem` FIPS 203, `crypto/mldsa` FIPS 204, `crypto/ecdh` X25519) pour
  éviter une dépendance expérimentale.
- **DEDIS Kyber** : suites constant-time, seuils, pairings, BLS, ECIES. Piste
  future pour des approbations seuillées d'administrateurs ; non intégré ici.
- **gnark-crypto / gnark / go-eth-kzg / kilic/bls12-381 / go-eth-consensus** :
  BLS12-381, pairings, KZG, Poseidon2, circuits zk-SNARK, SSZ, BLS et
  commitments. Non nécessaires au control plane MiniCloud aujourd'hui ; pistes
  futures : preuves de politiques zk, checkpoints BLS seuillés, engagements KZG
  pour de gros objets. Aucune dépendance ajoutée.
- **go-ethereum** : keystore scrypt/AES, trie de Merkle-Patricia, KZG4844,
  BLS/consensus, RLP. Pattern de keystore et d'engagement de données retenu
  comme référence ; non intégré.
- **WireGuard** (`wireguard-go`) : Noise handshake, ChaCha20-Poly1305,
  cookies/replay, rotation de keypairs. MiniCloud retient ChaCha20-Poly1305,
  transcript/domanes de séparation et la rejette des rejeux par numéro de chunk ;
  pas de session longue durée pour des fichiers.
- **Boulder** : séparation WFE/RA/VA/CA/SA/Publisher/CRL et rate limiting ACME.
  L'ingress MiniCloud reste sur certmagic ; la séparation de responsabilités et
  les quotas ACME sont notés comme évolution future.
- **Vault/OpenBao** : barrier AES-GCM avec keyring/termes, seal/unseal Shamir,
  politiques ACL, audit HMAC et transit. MiniCloud réutilise les idées de
  keyring versionné/AAD et le moteur Transit déjà ajouté ; Shamir et le chaînage
  d'audit HMAC restent des pistes futures.
- **threema-web / SimpleX clients / Signal-Server** : fournissent aussi les
  patterns d'architecture client-serveur (files anonymes, sealed sender,
  sessions SaltyRTC) ; non intégrés.

## Enveloppe post-quantique MiniCloud (`cloud/internal/pq`)

### Identité

- Une identité hybride contient :
  - X25519 (32 octets privés, 32 publics) ;
  - ML-KEM-768 (seed 64 octets, clé d'encapsulation 1184 octets, ciphertext
    1088 octets — FIPS 203 via `crypto/mlkem`) ;
  - ML-DSA-65 (seed privé 32 octets, clé publique 1952 octets, signature
    3309 octets — FIPS 204 via `crypto/mldsa`).
- Les fichiers `private-key` et `public-key` sont du JSON versionné
  (`minicloud-pq-identity` / `minicloud-pq-public`) avec empreinte SHA3-256
  tronquée à 16 octets, permissions `0600` et écriture atomique. Aucun champ
  d'expiration.

### Format d'enveloppe

- Magic `MCENV1\n` + longueur `uint32` + en-tête JSON + MAC HMAC-SHA256
  (32 octets) + enregistrements de chunks.
- En-tête : version 1, type `minicloud-envelope`, cipher
  (`chacha20-poly1305` par défaut ou `aes-256-gcm`), `chunkSize` (64 Kio par
  défaut), sel de 16 octets, `paddingBucket` (4 Kio par défaut, 0 = désactivé),
  blocs destinataires `x25519-mlkem768`.
- Bloc destinataire anonyme : `ephemeralX25519` (32 octets),
  `mlkemCiphertext` (1088 octets), `wrappedKey` (nonce AES-GCM 12 octets +
  clé de fichier 32 octets chiffrée + tag 16 octets). Aucun identifiant de
  destinataire n'est écrit en clair ; `open` essaie chaque bloc et échoue en
  `ErrNoIdentity` sans distinguer les destinataires.
- **KEM hybride** : un X25519 éphémère et un ML-KEM-768 produisent deux secrets
  partagés. Un transcript à longueur préfixée (label, clé éphémère, clé publique
  X25519 et ML-KEM du destinataire, ciphertext ML-KEM, deux secrets) est haché
  par SHA3-256 puis dérivé par HKDF-SHA3-256 en clé d'enveloppement AES-256-GCM.
  La clé de fichier est chiffrée avec AAD liant cipher, taille de chunk, sel et
  padding.
- **Intégrité/AAD** : MAC d'en-tête HMAC-SHA256 avec clé HKDF-SHA3-256 dérivée
  de la clé de fichier, couvrant le binding magic+longueur+JSON et le digest
  SHA3-256 des données associées. La clé de charge utile est dérivée par
  HKDF-SHA3-256(fileKey, sel, `payload`). Chaque chunk a un nonce
  `sel[0:4] || compteur uint64`, un drapeau final, et une AAD couvrant binding,
  digest AAD, compteur et drapeau ; toute altération, troncature ou réutilisation
  de chunk échoue.
- **Padding** : le préfixe de taille (8 octets) et le clair sont complétés à un
  multiple du bucket avant chiffrement ; `open` vérifie la taille, les zéros de
  padding et la longueur originale. Taille de clair limitée à 64 Mio.
- **Signatures** : ML-DSA-65 détachées et déterministes via
  `SignDeterministic`, vérifiées par `mldsa.Verify`.

### CLI

`minicloud pq keygen|seal|open|inspect|sign|verify`, dispatché avant
l'extraction des options globales API comme les commandes locales
`system`/`storage`/`config`, afin que `--output` reste disponible. `keygen`
n'affiche jamais la clé privée. `pq seal` accepte `--recipient` répétable,
`--associated-data(-file)`, `--cipher`, `--chunk-size`, `--pad-bucket` ;
`pq inspect` n'expose que les métadonnées d'en-tête.

## Limites

- Enveloppe **one-shot** : pas de ratchet de session, pas de forward secrecy
  entre fichiers (chaque fichier a une clé aléatoire et un X25519 éphémère).
- Clé privée locale non chiffrée par phrase de passe (fichier `0600`) ; un
  stockage scellé/HSM pourra réutiliser les idées Vault/OpenBao/threema.
- Pas de seuil BLS/KZG/ZK ni de politique ACME multi-composants intégrés.
