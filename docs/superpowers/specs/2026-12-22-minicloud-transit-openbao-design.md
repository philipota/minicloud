# MiniCloud — moteur Transit inspiré d'OpenBao

Date : 2026-12-22

## Source de référence indexée

Dépôt `https://github.com/openbao/openbao` cloné localement (commit
`212185b`) et indexé avec Graphify en mode AST/code-only : 27 970 nœuds,
166 366 arêtes, 752 communautés (`graphify extract . --code-only` puis
`graphify cluster-only . --no-viz`). Les graphes et le code OpenBao sont restés
hors du dépôt produit ; aucune ligne de code externe n'a été copiée.

## Patterns OpenBao étudiés

- **Barrier AES-GCM** (`internal/vault/barrier/aes_gcm.go`,
  `keyring.go`) : chiffrement enveloppé avec clé active et termes de clé
  versionnés, préfixe de terme + octet de version + nonce + tag, AAD liée au
  chemin de stockage, rotation de root key et conservation des anciennes clés
  pour déchiffrer les données existantes.
- **Transit** (`internal/builtin/logical/transit/path_encrypt.go`,
  `path_decrypt.go`, `sdk/helper/keysutil/policy.go`) : clés nommées
  versionnées, types `aes128-gcm96`, `aes256-gcm96`, `chacha20-poly1305`,
  préfixe `vN:` mêlé au ciphertext base64, `key_version`,
  `associated_data` AEAD, `context` de dérivation HKDF-SHA256,
  chiffrement convergent avec nonce `HMAC-SHA256(clé HMAC, plaintext)` (v3),
  rotation ajoutant une version, `min_encryption_version`, `rewrap`, lots
  (`batch_input`).
- **KV versionné** (`internal/builtin/logical/kv/path_data.go`) : CAS optimiste,
  métadonnées de versions, destruction/restauration de versions,
  `delete_version_after` optionnel.
- **Audit** (`internal/audit/format.go`, `hashstructure.go`) : HMAC
  identifié avec sel pour pseudonymiser les données sensibles, format
  requête/réponse séparé, chaînage/tri par horodatage.
- **Shamir** (`sdk/helper/shamir/shamir.go`) : partage de secret GF(2^8) par
  polynômes aléatoires et interpolation de Lagrange, combinaison avec
  vérification des parts dupliquées.
- **Politiques ACL** (`internal/vault/policy/policy.go`) : capacités
  `create/read/update/delete/list/sudo/patch` par chemin avec préfixes et
  jokers.

## Décisions MiniCloud retenues

- Nouveau service Go pur `cloud/internal/transit`, migration additive
  `0011_transit.sql` (`transit_keys`, `transit_key_versions`).
- Clé de version aléatoire (16/32 octets selon le type) stockée chiffrée
  AES-GCM sous la clé maître MiniCloud avec clé d'enveloppe
  HKDF-SHA3-256(master, `key/<tenant>/<uid>/v<version>`) et AAD liant tenant,
  UID, version, type, options derived/convergent et empreinte SHA3.
- Types supportés : `aes256-gcm96` (défaut), `aes128-gcm96`,
  `chacha20-poly1305`.
- Ciphertext `mc:v<version>:<base64(nonce||ciphertext)>` ; la version est lue
  dans le préfixe, liée dans l'AAD de chiffrement avec tenant/UID/nom/type/
  options et les `associatedData` de l'appelant.
- Clés `derived` : matière dérivée par HKDF-SHA256(material, nil, context),
  32/16 octets (ou 32+32 pour convergent), contexte obligatoire.
- Clés `convergent` : exigent `derived` ; nonce = 12 premiers octets de
  `HMAC-SHA256(clé HMAC dérivée, plaintext || AAD)`. Divergence volontaire par
  rapport à OpenBao v3 : inclure l'AAD (nom/version de clé + données associées)
  évite la réutilisation clé/nonce GCM quand un même clair est chiffré sous des
  données associées différentes.
- Rotation : nouvelle version aléatoire, `latestVersion` incrémenté avec
  contrôle optimiste `If-Match`, `minEncryptionVersion` contrôlant les
  nouveaux chiffrements sans empêcher le déchiffrement des anciennes versions.
- `rewrap` déchiffre et rechiffre côté serveur vers la dernière version sans
  renvoyer le clair.
- API REST `/api/v1/tenants/{tenant}/transit/...`, RBAC
  `transit/read|write|encrypt|decrypt`, audit sans clair ni ciphertext, CLI
  `minicloud transit ...`.
- Aucune expiration sur les clés, versions ou ciphertexts ; les secrets
  persistants restent non expirants.

## Idées OpenBao non retenues à ce stade

- `delete_version_after` de KV : contraire à la contrainte produit (pas
  d'expiration systématique des secrets).
- Partage Shamir et scellement/déscellement multi-parts : piste ultérieure
  pour une clé maître scellée hors ligne ; la clé maître MiniCloud reste
  actuellement un fichier local `secrets.key` `0600`.
- Politiques ACL HCL par chemins et plugins de moteurs : le RBAC d'actions
  MiniCloud et les services natifs suffisent pour l'instant.
- Audit HMAC chaîné complet : les événements d'audit MiniCloud restent
  stockés en SQLite avec redaction des champs sensibles ; un chaînage
  cryptographique pourra réutiliser le pattern OpenBao ultérieurement.
- Lots `batch_input` et clés asymétriques/importées : le service expose les
  opérations unitaires ; les lots pourront être ajoutés sans changer le format
  de ciphertext.
