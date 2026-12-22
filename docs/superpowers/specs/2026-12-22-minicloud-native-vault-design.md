# MiniCloud — coffre natif de secrets et remplacement de Vaultwarden

Date : 2026-12-22

## Intention

Remplacer la dépendance Vaultwarden du homelab par un coffre natif MiniCloud,
en Go, intégré au control plane, au portail, au CLI et au RBAC. Le coffre
s’inspire des projets de référence indexés avec Graphify : `java-db-sealed-sets`
(AAD, versions de clé, audit), age/sigtool/SOPS (enveloppes et métadonnées),
Picocrypt-NG (chiffrement authentifié, effacement mémoire), Cryptomator/gocryptfs
(répartition par coffres, intégrité), Vaultwarden/KeePassDX (identifiants
structurés, historique), webapp-template/Keycloak/Authelia (sécurité des
sessions et permissions), restic/rclone/Caddy (exploitation et robustesse).

## Décisions retenues

- Nouveau service Go `cloud/internal/vault`.
- Tables additives `vault_sets` et `vault_set_versions` (schémas Ent `VaultSet` et `VaultSetVersion`).
- Un coffre est un **secret set** `clé → valeur` stocké en JSON chiffré.
  Plusieurs coffres peuvent partager le même nom : l’identité est l’UID.
- Chiffrement AES-256-GCM. Clé dérivée de la clé maître MiniCloud via
  HKDF-SHA3-256, domaine `minicloud-vault/v1`, liée au tenant, au coffre et à
  `keyVersion`.
- AAD = tenant + UID + nom + `keyVersion` + empreinte de clé. Toute altération
  de métadonnée ou substitution de clé échoue à l’authentification.
- Chaque création/mise à jour/rotation incrémente `version` et ajoute une
  entrée chiffrée dans `vault_set_versions` (historique). Le contrôle de
  concurrence utilise `version` / `If-Match`.
- Rotation : `vault rotate` incrémente `keyVersion`, dérive une nouvelle clé,
  rechiffre les entrées et conserve l’historique.
- API REST `/api/v1/tenants/{tenant}/vault/sets` : liste, création, lecture
  métadonnées, mise à jour, révélation, rotation, suppression, historique.
- RBAC : `vault/read` (métadonnées), `vault/reveal` (déchiffrement),
  `vault/write` (mutations). `owner` et `contributor` ont les trois ;
  `operator` et `reader` ont `vault/read`.
- Les valeurs secrètes ne sont jamais renvoyées par les listes, créations,
  mises à jour, rotations, logs ou événements d’audit ; seul `reveal` les
  renvoie.
- CLI : `minicloud vault list|show|create|update|reveal|rotate|history|delete`,
  avec fusion des entrées sur `update --entry`, `--entries-json`, `--clear-entries`
  et `--version`/`If-Match`.
- Portail : nouvel espace **Coffre** (`/vault`) avec liste, création, édition,
  révélation, rotation, historique et suppression, affiché selon les permissions.
- Homelab : retrait de la ressource Vaultwarden, de ses variables, du secret
  `vaultwarden-admin-token`, de l’hôte `vault.<domain>` et des références docs.

## Limites actuelles

- Le coffre est chiffré côté serveur (comme `java-db-sealed-sets`) et non
  zéro-connaissance côté navigateur ; un chiffrement client E2E pourra réutiliser
  l’enveloppe et les formats dérivés de Cryptomator/Picocrypt/age.
- Pas encore de restauration d’une version historique via l’API/UI (l’historique
  est conservé et listé).
- Pas encore de partage fin par groupe/collection ni de TOTP/passkeys intégrés
  au coffre (chantiers ultérieurs inspirés de Vaultwarden/KeePassDX/Authelia).
