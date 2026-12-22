# MiniCloud — dépôt de sauvegardes content-addressed natif

Date : 2026-12-22

## Intention

Améliorer les sauvegardes MiniCloud à partir des idées de restic, age et
gocryptfs sans intégrer ni déployer de code externe : conserver l'archive
age mono-fichier (`minicloud system backup|restore`) et ajouter un dépôt Go
pur, dédupliqué, chiffré et vérifiable (`minicloud system backup-repo`).

## Format du dépôt

- `config.json` : format `minicloud-backup-repo`, version `1`, date de
  création, taille de chunk (1 Mio par défaut), clé publique X25519, cipher
  `age-x25519-scrypt-key`.
- `key.age` : identité privée X25519 chiffrée avec age scrypt à partir du
  mot de passe de sauvegarde. Le mot de passe et l'identité privée ne sont
  jamais écrits en clair.
- `objects/<2 hex>/<id>.age` : chunk gzip compressé puis chiffré age X25519.
  Dans les nouveaux dépôts (`objectId: "hmac-sha256"`), l'identifiant est un
  HMAC-SHA256 clé-dérivée de l'identité du dépôt, vérifié en déchiffrant :
  les noms d'objets n'exposent pas le SHA-256 du clair. Les dépôts existants
  sans `objectId` utilisent l'ancien SHA-256 du clair pour compatibilité. Un
  chunk identique n'est écrit qu'une fois (déduplication).
- `snapshots/<id>.age` : manifeste JSON chiffré (chemins, modes, tailles,
  dates de modification, SHA-256 de fichier, liste ordonnée des hashes de
  chunks). L'identifiant est horodaté UTC + suffixe aléatoire triable.
- Aucune date d'expiration n'est attachée aux secrets ou aux métadonnées ;
  la rétention ne s'applique qu'aux snapshots de sauvegarde.

## Opérations

- `init --repo DIR --passphrase-file FILE` : création atomique du dépôt et de
  la clé chiffrée, refus si un dépôt existe déjà.
- `snapshot --repo DIR --state-dir DIR --passphrase-file FILE` : snapshot
  SQLite cohérent (`VACUUM INTO`), parcours des fichiers d'état hors
  `backups/`, exclusion des fichiers temporaires/WAL/SHM/locks existants,
  chunking fixe, déduplication et écriture atomique des objets/manifeste.
- `list [--json]` : snapshots triés du plus récent au plus ancien.
- `restore --snapshot ID|latest --state-dir DIR [--resource UID]` :
  reconstruction dans un dossier temporaire, vérification chunk + SHA-256
  fichier + taille avant copie, refus des chemins hors racine et des
  identifiants de ressource non sûrs ; restauration complète ou limitée à une
  ressource.
- `check [--snapshot ID|latest] [--json]` : déchiffre chaque chunk référencé,
  vérifie tous les hash, compte les objets orphelins.
- `prune [--keep-last N] [--keep-daily N] [--keep-weekly N] [--keep-monthly N]`
  : sélection union des snapshots à conserver (jour ISO, semaine ISO, mois UTC),
  suppression des autres snapshots puis ramassage des chunks non référencés.
  `--dry-run` n'écrit rien ; la suppression réelle exige `--yes`.

## Sécurité et erreurs

- Mauvais mot de passe : échec de déchiffrement de `key.age` sans détail
  exploitable.
- Objet manquant ou altéré : erreur explicite, restauration annulée avant
  toute écriture dans le répertoire d'état.
- Écritures atomiques (fichier temporaire + rename) et permissions
  `0700`/`0600`.
- Le dépôt n'impose aucun binaire externe ; l'ancien script racine legacy
  utilisant restic n'est pas modifié sans accord explicite.
