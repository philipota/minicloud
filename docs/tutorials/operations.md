# Tutoriel — administrer et exploiter MiniCloud

Ce tutoriel complète [l'installation](installation.md) avec les gestes
d'exploitation courants : supervision, cycle de vie, sauvegardes/restauration,
identité, secrets, PKI/DNS/TLS et gestion d'incident. Pour la référence
exhaustive des commandes et options, voir [Administration](../administration.md).

Conventions utilisées :

```bash
export PATH="/opt/minicloud/current/bin:$PATH"
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
```

## 1. Vérifier la santé

```bash
minicloudctl system status
minicloudctl system status --json
curl -fsS "$MINICLOUD_URL/healthz"
```

Pour un contrôle authentifié :

```bash
# Jeton court de service principal (ou utiliser un profil CLI)
TOKEN=$(curl -fsS -X POST "$MINICLOUD_URL/api/v1/auth/token" \
  -H 'Content-Type: application/json' \
  -d "{\"clientId\":\"$MINICLOUD_CLIENT_ID\",\"clientSecret\":\"$MINICLOUD_CLIENT_SECRET\"}" \
  | jq -r .access_token)

curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/health" | jq .
curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/pki/status" | jq .
curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/me" | jq .
```

Surveillez aussi systemd, les pods et les journaux :

```bash
systemctl status minicloudd.service --no-pager
journalctl -u minicloudd.service -n 200 --no-pager
podman ps --pod --format 'table {{.Names}}\t{{.Status}}\t{{.Pod}}'
```

## 2. Mettre à jour et revenir en arrière

```bash
# Mise à jour depuis GitHub Releases
sudo minicloudctl system update --github-repo philipota/minicloud --version latest

# Ou depuis une archive locale
sudo minicloudctl system update --archive /tmp/minicloud-0.2.0-linux-amd64.tar.gz
```

`update` crée un snapshot pré-update, bascule `current`/`previous`, redémarre
et vérifie `/healthz`. En cas d'échec, il revient automatiquement à la version
précédente.

Rollback manuel :

```bash
sudo minicloudctl system rollback
sudo minicloudctl system rollback --restore-state --yes   # restaure le snapshot pré-update
```

!!! warning "Base externe"
    Avec `--database postgresql-external`, `mariadb-external` ou
    `tidb-external`, MiniCloud ne restaure pas automatiquement la base : le
    rollback applicatif repose sur une restauration SGBD coordonnée.

## 3. Sauvegarder et restaurer

### 3.1 Archive chiffrée age

```bash
umask 077
printf '%s' '<passphrase-de-sauvegarde>' > /tmp/backup.pass

sudo minicloudctl system backup \
  --state-dir /var/lib/minicloud \
  --output /var/backups/minicloud-$(date +%Y%m%d-%H%M%S).age \
  --passphrase-file /tmp/backup.pass
```

### 3.2 Dépôt content-addressed (snapshots vérifiables)

```bash
sudo minicloudctl system backup-repo init --repo /var/backups/minicloud-repo --passphrase-file /tmp/backup.pass
sudo minicloudctl system backup-repo snapshot --repo /var/backups/minicloud-repo --state-dir /var/lib/minicloud --passphrase-file /tmp/backup.pass
sudo minicloudctl system backup-repo list --repo /var/backups/minicloud-repo --passphrase-file /tmp/backup.pass --json
sudo minicloudctl system backup-repo check --repo /var/backups/minicloud-repo --passphrase-file /tmp/backup.pass
sudo minicloudctl system backup-repo prune --repo /var/backups/minicloud-repo --passphrase-file /tmp/backup.pass --keep-last 7 --keep-daily 7 --keep-weekly 4 --dry-run
```

### 3.3 Tester une restauration (obligatoire)

Testez une restauration dans un répertoire temporaire, sans toucher à la
production :

```bash
sudo minicloudctl system restore \
  --archive /var/backups/minicloud-20261223-020000.age \
  --state-dir /tmp/minicloud-restore-test \
  --passphrase-file /tmp/backup.pass

# Vérifier les fichiers restaurés puis supprimer le répertoire de test
sudo ls -la /tmp/minicloud-restore-test
```

Pour restaurer une seule ressource : ajoutez `--resource <uid>`.

La sauvegarde automatique et sa fréquence se configurent via la section
`autonomy` (`autoBackup`, `backupIntervalHours`) dans les réglages ou via
OpenTofu (`minicloud_setting`). Conservez toujours une copie **hors de
l'hôte**.

## 4. Gérer identités, rôles et accès

```bash
minicloudctl identity user list --output table
minicloudctl identity group list --output table
minicloudctl identity role-assignment list --output table
minicloudctl audit list --project demo --output table
```

Créer un utilisateur et un rôle lecteur limité à un projet :

```bash
printf '%s' '<mot-de-passe>' | minicloudctl identity user create \
  --name "Alice" --email alice@example.test --password-stdin

minicloudctl role create --name demo-reader \
  --permissions resources/read,quotas/read
minicloudctl identity role-assignment create \
  --principal <userUid> --role demo-reader \
  --scope-type project --scope-uid <projectUid>
```

Gestion d'un départ ou d'une compromission :

1. `minicloudctl identity user update <uid> --disabled true` (ou suppression) ;
2. `minicloudctl identity user mfa reset <uid>` si nécessaire ;
3. révoquer les sessions/jetons applicatifs émis par MiniCloud Identity ;
4. retirer les attributions RBAC et appartenances de groupes ;
5. vérifier les événements dans `minicloudctl audit list --project demo`.

Pour un service principal, préférez un secret dédié par application,
rotationnez-le régulièrement et limitez ses rôles.

## 5. Faire tourner secrets et certificats

### Secrets applicatifs

- **KeyVault natif** : action `rotate-secret` sur la ressource
  (`minicloudctl resource secret rotate <vaultUid> <nom>`) ; les Container Apps
  qui référencent ce secret sont réconciliés et redémarrés.
- **Coffres plateforme (ex-vault sets, KeyVault unifié)** : `minicloudctl vault update <uid> ...` puis `minicloudctl vault rotate` ; l'écran **Coffres & clés** (`/vault`) affiche aussi les KeyVaults de ressources et les coffres internes.
- **Transit** : `minicloudctl transit keys rotate <nom>` puis `rewrap` des
  ciphertexts si nécessaire.
- **Config chiffrée** : `minicloudctl config rotate`.

### PKI interne et TLS

- La CA et les feuilles sont renouvelées par la boucle de maintenance ; le
  trust bundle est mis à jour et les sidecars rechargent les certificats.
- Contrôlez l'état :

```bash
curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/pki/status" | jq .
```

- Pour ACME public : vérifiez que les ports 80/443 ou les challenges DNS-01
  sont joignables et que les enregistrements DNS pointent vers l'hôte.

## 6. Exploiter les ressources et opérations

```bash
minicloudctl catalog list --output table
minicloudctl resource list --output table
minicloudctl operations list --project demo --output table
minicloudctl operations run <operationUid>
```

Actions utiles :

```bash
# Redémarrer une Container App, sauvegarder SQL, révéler un secret si autorisé
minicloudctl resource action <containerAppUid> restart
minicloudctl resource action <sqlUid> backup
minicloudctl resource secret reveal <vaultUid> <nom>
```

Chaque action est soumise au RBAC et auditée. Les valeurs de secrets ne sont
jamais écrites dans les sorties de ressources ni dans l'audit.

## 7. DNS et réseau

```bash
# Tester le DNS autoritaire local
dig @127.0.0.1 -p 53 cloud.home.lab A
dig @127.0.0.1 -p 53 example.test ANY

# Vérifier les hôtes publics/privés déclarés
minicloudctl resource list --output json | jq '.[] | select(.outputs.host != null)'
```

Si l'IP publique est dynamique, configurez `--public-ip-resolver` ou un
provider DDNS (OVH DynHost/API, DynDNS2, DuckDNS, etc.) et vérifiez
`GET /api/v1/dns/providers`.

## 8. Runbook incident

### 8.1 Service MiniCloud indisponible

```bash
systemctl status minicloudd.service
journalctl -u minicloudd.service -n 300 --no-pager
sudo minicloudctl system status --json
ss -lntup | grep -E ':(8443|80|443|53)\b'
```

Consultez `install.json`, l'espace disque (`df -h`), les permissions du
`state-dir` et la connectivité de la base. Si le dernier update a échoué,
vérifiez les snapshots dans `<state-dir>/backups/` et utilisez `system rollback`.

### 8.2 Pod applicatif en échec

```bash
podman ps -a --pod --format 'table {{.Names}}\t{{.Status}}\t{{.Pod}}'
podman logs --tail 200 <conteneur>
minicloudctl operations list --project demo --output table
```

Vérifiez l'état de la ressource dans le portail (onglet Activité), les
quotas, les secrets référencés, les droits du compte `app` et la santé des
bases/backends. Une action `restart` ou une réconciliation contrôleur peut
relancer la charge.

### 8.3 Erreur TLS / certificat

Contrôlez l'horloge (`timedatectl`), les dates des certificats, le trust
bundle dans `state-dir/pki/`, le DNS et l'état ACME. En interne, vérifiez que
les clients utilisent le bundle de confiance (`SSL_CERT_FILE`,
`REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT`).

### 8.4 Compromission suspectée

1. Désactiver les principals et révoquer les jetons via
   `POST /identity/{tenantUid}/v1/revoke` ou l'API d'administration.
2. Faire tourner les secrets dans le **KeyVault unifié / Coffres & clés**
   (coffres plateforme, ressources et internes ; alias `/vault/sets`) ou
   Transit, ainsi que mots de passe, certificats et secrets de service
   principal.
3. Auditer `audit list`, les journaux systemd et les accès réseau.
4. Restaurer si nécessaire depuis une sauvegarde vérifiée.
5. Appliquer les correctifs et mettre à jour la release.

## 9. Checklist d'exploitation

- [ ] Sauvegarde automatique active et copie hors hôte vérifiée.
- [ ] Test de restauration réalisé et documenté.
- [ ] Surveillance `/healthz`, `/api/v1/health`, espace disque et systemd.
- [ ] Alertes ou revue régulière des échecs d'opérations et erreurs 5xx.
- [ ] Certificats internes/ACME valides et renouvellement supervisé.
- [ ] Revue périodique des utilisateurs, groupes, rôles et applications OIDC.
- [ ] Veille sur les releases et les résultats des scans de sécurité CI.

Pour aller plus loin : [Parcours ops](../roles/ops.md),
[Administration](../administration.md), [Santé](../operations/health.md),
[Database Studio](../operations/libredb-studio.md).
