# MiniCloud — stockage virtuel chiffré et chiffrement de configuration

Date : 2026-12-22

## Intention

Dernière étape de la feuille de route issue des projets de référence : ajouter
au produit MiniCloud deux briques natives Go, sans intégrer ni déployer de code
externe :

1. un volume de stockage virtuel chiffré inspiré des idées de gocryptfs,
   Cryptomator et rclone (chemins virtuels, déduplication, synchronisation,
   vérification, récupération d'espace, rotation de mot de passe) ;
2. le chiffrement de fichiers de configuration par champs inspiré de SOPS
   (JSON, dotenv et YAML scalaire), avec rotation de mot de passe.

## Stockage virtuel (`cloud/internal/vfs`)

### Format du volume

- `volume.json` : format `minicloud-vfs-volume`, version `1`, date de création,
  taille de chunk (1 Mio par défaut), cipher
  `aes-256-gcm-hkdf-sha3`. Aucun secret ni mot de passe en clair.
- `key.age` : clé maîtresse aléatoire de 32 octets chiffrée avec age scrypt à
  partir du mot de passe du volume.
- `chunks/<2 hex>/<id>` : chunk chiffré AES-256-GCM. La clé de chunk est
  dérivée par `HKDF-SHA3-256(master, "chunk/<id>")`, le nonce est préfixé au
  ciphertext et l'AAD lie l'identifiant du chunk. L'identifiant est
  `HMAC-SHA-256(master_id_key, plaintext)` pour dédupliquer sans exposer le
  SHA-256 du contenu clair.
- `index.enc` : index JSON chiffré AES-GCM avec clé dérivée HKDF et AAD fixe,
  contenant les entrées `path -> {taille, mode, date, SHA-256, chunks}`.
- `volume.lock` : verrou flock partagé/exclusif pour sérialiser les mutations.

### Opérations

- `init` : création atomique du volume, de la clé maîtresse chiffrée et de la
  configuration ; refus si un volume existe déjà.
- `import` / `PutFile` : normalisation des chemins virtuels POSIX, refus de
  `..`, des caractères de contrôle et des antislashs ; stockage dédupliqué.
- `sync` / `SyncDirectory` : parcours récursif d'un répertoire source, chemins
  virtuels sous un préfixe, comparaison SHA-256/taille, `--delete` optionnel
  pour retirer les entrées absentes, écriture unique de l'index.
- `list`, `stat`, `export` : lecture vérifiée (déduplication non nécessaire à la
  lecture), export fichier ou arborescence avec contrôle de chemin, fichiers de
  sortie `0600`.
- `remove` : fichier exact ou répertoire via `--recursive` et `--yes`.
- `check` : déchiffre chaque chunk référencé, vérifie HMAC, taille et SHA-256
  de chaque fichier, compte les chunks orphelins.
- `gc` : supprime les chunks non référencés (`--yes` requis).
- `rotate-passphrase` : rechiffre uniquement `key.age` avec le nouveau mot de
  passe ; l'ancien mot de passe est immédiatement refusé, les données restent
  lisibles.

### Garanties

- Aucune date d'expiration sur la clé maîtresse, les métadonnées ou les chunks.
- Chiffrement/auth des chunks et de l'index, écritures atomiques, permissions
  `0700`/`0600`.
- Un chunk manquant, altéré ou déplacé fait échouer `check` et `export` avant
  toute écriture finale (fichier temporaire + rename).

## Chiffrement de configuration (`cloud/internal/configcrypt`)

- Formats : JSON récursif (objets, listes, scalaires typés), dotenv
  (`KEY=VALUE`, `export`, commentaires) et YAML à scalaires simples (paires
  `clé: valeur`, listes scalaires, commentaires ; blocs `|`/`>` et collections
  inline refusés).
- Chaque scalaire est remplacé par `ENC[MC1,<base64(nonce||ciphertext)>]` ;
  les clés et la structure restent lisibles.
- Une clé de données aléatoire de 32 octets chiffre les champs en AES-256-GCM ;
  elle est elle-même chiffrée avec age scrypt à partir du mot de passe et
  stockée dans les métadonnées (`_minicloud_config` en JSON, en-tête
  `# minicloud-config:` en dotenv/YAML).
- Version de métadonnées `2` (`pathBinding: hierarchical-v1`) : l'AAD inclut le
  chemin JSON (échappé en pointeur), le chemin hiérarchique YAML (indentation +
  clés + index de liste) ou la clé dotenv avec son occurrence, ce qui empêche de
  déplacer un champ chiffré vers un autre, y compris entre deux parents
  homonymes ou deux clés dupliquées. Les fichiers version `1` (anciens chemins
  plats) restent déchiffrables via leurs anciennes AAD.
- `encrypt`, `decrypt`, `rotate` ; `--in-place` ou `--output`, écriture
  atomique `0600`, format auto-détecté ou explicite.
- Aucune expiration sur la clé de données ou les valeurs.

## CLI

- Ajout de `minicloud storage ...` et `minicloud config ...`.
- Les commandes locales (`system`, `storage`, `config`) sont dispatchées avant
  l'extraction des options globales API afin que leurs flags `--output` ne
  soient pas capturés par `--output json|table`.
