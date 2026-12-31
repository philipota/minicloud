# Spike Tink Go v2 — décisions de dépendance et d'API

**Date :** 2026-12-31
**Statut :** validé (spike Task 0)

## Dépendance retenue

- Module : `github.com/tink-crypto/tink-go/v2`
- Version épinglée : `v2.9.0`
- Licence : Apache License 2.0 (fichier `LICENSE` du module)
- `govulncheck ./internal/cryptox` : `No vulnerabilities found.`
- Go requis par le module : 1.25 ; le dépôt utilise Go 1.27.

## API confirmée et templates

- AEAD : `keyset.NewHandle(aead.AES256GCMKeyTemplate())` + `aead.New`.
  `Encrypt`/`Decrypt` avec AAD contextuelle ; mauvais AAD et altération du
  ciphertext rejetés. `keyset.NewManagerFromHandle` + `Add` + `SetPrimary`
  permettent la rotation sans perdre la lecture des anciens ciphertexts.
- MAC : `mac.HMACSHA256Tag256KeyTemplate()` + `mac.New` ; `ComputeMAC` /
  `VerifyMAC` ; un message différent est rejeté.
- Keyset chiffré : `Handle.Write(keyset.NewBinaryWriter(&buf), masterKey)` et
  `keyset.Read(keyset.NewBinaryReader(...), masterKey)`. L'adaptateur KMS local
  s'appuie sur `aead/subtle.NewAESGCM(masterKey)` (primitive Tink) alimenté par
  les 32 octets du keyring maître existant ; un mauvais master key ne peut pas
  ouvrir le keyset. Le keyset sérialisé n'est jamais stocké en clair.
- Déterministe : `keyset.NewHandle(daead.AESSIVKeyTemplate())` + `daead.New`
  fournit `EncryptDeterministically`/`DecryptDeterministically` (AES-SIV,
  RFC 5297), avec AAD et sortie stable pour un même couple clair/AAD.

## Décision Transit convergent

Tink Go fournit un AEAD déterministe standard (AES-SIV). La migration peut donc
écrire les nouvelles enveloppes convergentes avec `daead` AES-SIV ; les
ciphertexts Transit existants (AES-GCM + nonce HMAC-SHA256 dérivé) restent
lisibles par le chemin legacy pendant la fenêtre de compatibilité. Aucun
changement de contrat JSON (`ciphertext`, `keyVersion`) n'est nécessaire : le
format versionné du ciphertext distingue legacy et Tink.

## Limites et hors périmètre

- AES-SIV est déterministe par nature ; il ne doit être utilisé que pour les
  clés Transit `convergent=true` et avec la même AAD/contextuelle qu'avant.
- Les clés asymétriques/certificats, PKI/X.509, ACME, Argon2, TLS, WireGuard,
  age, TOTP, WebAuthn, JWT/OIDC standards, LSB1/LibreDB, signatures release,
  DNS/DNSSEC et SSH/Git restent sur les primitives standard hors Tink.
- Le matériel maître reste dans le fichier `0600`/KeyVault et n'est jamais
  placé dans les objets métier, logs, audit ou réponses d'erreur.
