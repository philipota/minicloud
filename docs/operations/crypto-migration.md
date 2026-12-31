# Migration des primitives cryptographiques (Tink)

Cette procédure décrit la migration progressive des lignes `secrets` legacy
(AES-256-GCM brut) vers les enveloppes versionnées Tink (`mc-enc:v2:secrets:`),
utilisées par KeyVault, les secrets plateforme et les matériaux de clés.

La migration ne modifie ni les références `secret://`, ni les versions, ni les
métadonnées/ETags. Le service continue de lire les lignes legacy pendant toute
la fenêtre de compatibilité. Les nouveaux scellés utilisent toujours Tink.

## Prérequis

1. Faire une sauvegarde avant toute migration `--apply` :
   - sauvegarde complète de l'état (`minicloudctl system backup` ou snapshot
     SQLite/export logique selon le mode de base) ;
   - sauvegarder le fichier de clé maître (`<state-dir>/secrets.key`, ou le
     chemin défini par `MINICLOUD_MASTER_KEY_FILE`) et ses permissions `0600`.
   - La sauvegarde doit inclure les tables `secrets` et `settings` (la clé
     chiffrée du keyset Tink est persistée dans `settings`, section
     `crypto/keysets`).
2. Vérifier que la clé maître est disponible et lisible par le compte du
   service. Aucun mot de passe, aucune clé et aucun keyset n'est affiché par la
   commande.

## Analyse à blanc

```bash
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --dry-run --json
```

`--dry-run` ne modifie aucune donnée et ne crée pas de keyset. Le rapport est
agrégé (`scanned`, `alreadyMigrated`, `pending`, `unreadable`, `completed`) et
ne contient aucun nom de clé, aucune valeur de secret et aucun ciphertext.

## Application par lots

```bash
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --apply --batch-size 50
```

- Chaque lot est exécuté sous un verrou d'administration (advisory lock) et
  met à jour les lignes par compare-and-swap.
- Avant d'écrire, le service vérifie que la ligne legacy est déchiffrable. Une
  ligne illisible bloque la migration sans être modifiée ni supprimée.
- Un conflit (ligne modifiée concurremment) est refusé : la ligne n'est pas
  écrasée et la commande échoue avec un message générique.
- Le curseur et les compteurs agrégés sont persistés dans `settings`
  (`security/crypto-migration`) après chaque lot.
- Relancer `--apply` sur une base déjà migrée est idempotent : les lignes Tink
  sont comptées dans `alreadyMigrated` et ne sont pas réécrites.

## Reprise après interruption

```bash
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --apply --resume
```

La commande reprend après le curseur persisté. Les lignes du lot interrompu
peuvent être relues/sautées de façon idempotente ; une ligne illisible ou un
conflit arrête toujours la reprise sans destruction. Pour repartir de zéro,
relancer sans `--resume` (les lignes déjà migrées sont ignorées).

## Vérification et sauvegarde/restauration

1. Contrôler le rapport final : `completed: true`, `unreadable: 0`,
   `conflicts: 0`.
2. Vérifier quelques références via l'API/CLI (`vault reveal`, projection de
   secrets, redémarrage d'une application consommatrice) et l'absence de secret
   dans les logs.
3. Tester une sauvegarde puis une restauration dans un état isolé avec le même
   fichier de clé maître : les lignes Tink et le keyset chiffré sont inclus
   dans la sauvegarde logique/SQLite et restent lisibles.

## Rollback

- **Avant `--apply`** : aucune donnée n'a été réécrite ; il suffit de ne pas
  lancer la migration.
- **Pendant ou après `--apply`** : les binaires précédents ne savent pas lire
  les nouvelles enveloppes Tink. Pour revenir à l'état antérieur, restaurer la
  sauvegarde prise avant migration (base complète, y compris `settings`, avec
  le fichier de clé maître d'origine). Les lignes restaurées restent au format
  legacy et sont relues par les anciennes comme par les nouvelles versions.
- La clé maître n'est pas remplacée par la migration ; ne pas supprimer
  l'ancienne clé tant que les sauvegardes/restaurations ne sont pas validées.

## Formats et périmètre

- Format legacy conservé en lecture : lignes AES-GCM brutes (avec ou sans
  AAD), enveloppes `mc-enc:v1:*`.
- Format d'écriture : enveloppe Tink `mc-enc:v2:secrets:<keyset>:<ciphertext>`,
  AAD `tenant|ref|version`.
- La migration couvre les secrets et matériaux de clés du dépôt KeyVault
  unifié. Les formats hors périmètre (PKI/X.509, TLS, WireGuard, age, TOTP,
  WebAuthn, JWT/OIDC, wire LSB1/LibreDB/rélease/DNS) ne sont pas modifiés.
