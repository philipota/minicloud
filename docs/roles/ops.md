# Parcours ops & exploitation

Cette page est une carte de route pour installer, exploiter et maintenir
MiniCloud au quotidien. Les tutoriels pas-à-pas sont dans
[Installer MiniCloud](../tutorials/installation.md) et
[Administrer et exploiter](../tutorials/operations.md).

## 1. Comprendre ce que vous exploitez

- **`minicloudd`** : API REST, portail embarqué, OIDC, contrôleur, DNS et ingress
  optionnels, lancé par l'unité systemd `minicloudd.service`.
- **Répertoires clés** :
  - `/opt/minicloud/current` : release active (liens `current`/`previous`) ;
  - `/var/lib/minicloud` (`state-dir`) : base, `secrets.key`, `bootstrap.json`,
    `install.json`, `setup.token` avant usage, `pki/`, `backups/`,
    `resources/` (legacy/base locale), `pods/` (volumes lisibles par type,
    tenant, service, instance), `certmagic/` ;
  - `/etc/systemd/system/minicloudd.service` et unités générées des pods/bases
    managées.
- **Secrets et permissions** : répertoires `0700`, fichiers sensibles `0600`,
  compte Unix `app` propriétaire des fichiers générés par les conteneurs
  (`--app-user`/`--app-group`).

## 2. Routine d'exploitation

### Quotidien / hebdomadaire

```bash
sudo /opt/minicloud/current/bin/minicloudctl system status --json
curl -fsS http://127.0.0.1:8443/healthz
curl -fsS -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8443/api/v1/health
systemctl status minicloudd.service --no-pager
journalctl -u minicloudd.service --since "24 hours ago" --no-pager | tail -200
podman ps --pod --format 'table {{.Names}}\t{{.Status}}\t{{.Pod}}'
```

### Sauvegardes

- Vérifier que les sauvegardes automatiques sont activées (`settings/autonomy`)
  ou planifiées côté hôte.
- Tester périodiquement une **restauration** dans un state-dir temporaire :
  `minicloudctl system restore --archive ... --state-dir /tmp/restore-test`.
- Pour un dépôt content-addressed : `backup-repo check`, `snapshot`, `list`,
  `prune --dry-run`, puis `restore`.
- Conserver les sauvegardes hors de l'hôte (stockage objet, disque chiffré
  séparé) et protéger la passphrase/clé age.

### Identité et accès

```bash
minicloudctl identity user list
minicloudctl identity role-assignment list
minicloudctl audit list --project <projet>
```

- Désactiver un compte ou réinitialiser MFA en cas de départ/compromission.
- Révoquer les sessions et jetons applicatifs concernés.
- Vérifier les identités managées : rattachements minimaux, rôles lecteur ou
  custom scopés, jamais `owner`/`rbac/manage`.
- Auditer les applications OIDC, redirect URIs, secrets et dates de rotation.

### PKI, DNS et TLS

- `GET /api/v1/pki/status` : état CA/feuilles et renouvellements.
- Vérifier l'expiration des certificats ACME et la joignabilité des hôtes
  publics (80/443 ou propagation DNS-01).
- Vérifier le DNS autoritaire (`dig @127.0.0.1 ...`) et la résolution publique.
- En cas de rotation CA : la boucle de maintenance MiniCloud gère
  renouvellement et trust bundle ; contrôlez les workloads après rotation.

## 3. Cycle de vie logiciel

```bash
sudo /opt/minicloud/current/bin/minicloudctl system status
sudo /opt/minicloud/current/bin/minicloudctl system update \
  --github-repo philipota/minicloud --version latest
sudo /opt/minicloud/current/bin/minicloudctl system rollback --restore-state --yes
```

- `update` crée un snapshot pré-update, bascule `current`/`previous`,
  redémarre et vérifie `/healthz` ; en cas d'échec, rollback automatique.
- Au démarrage après reboot, `minicloudd` attend la disponibilité réelle de la
  base (ping conditionnel, sans délai fixe) avant les migrations et l'écoute
  HTTP, que ce soit SQLite, une base managée locale ou une base externe
  PostgreSQL/MariaDB/TiDB (systemd rootless/system, conteneur/k3s). Les unités
  systemd générées désactivent le start-limit pour ne jamais rester bloquées en
  `start-limit-hit`.
- Sur base externe, le rollback automatique ne restaure jamais la base :
  planifier la restauration avec l'équipe qui gère le SGBD.
- Tester d'abord sur un environnement de préproduction ; lire les notes de
  release et garder le provider OpenTofu aligné avec la version serveur.

## 4. Incidents fréquents

| Symptôme | Premiers contrôles |
| --- | --- |
| Service inactif / healthz KO | `systemctl status minicloudd`, `journalctl -u minicloudd -n 200`, `install.json`, port d'écoute |
| Échec au démarrage après update | vérifier le rollback automatique, snapshot pré-update, logs, relancer `system update` vers version connue |
| Pod applicatif arrêté | `podman ps --pod`, logs conteneur, `minicloudctl operations list --project <projet>`, état de la ressource dans le portail, événements contrôleur |
| Certificat TLS expiré/refusé | `pki/status`, dates des feuilles, horloge, trust bundle, challenge ACME/DNS |
| Erreur base de données | mode (`sqlite`/managé/externe), espace disque, `database.dsn` `0600`, connectivité, migrations |
| Accès refusé inattendu | `minicloudctl identity role-assignment list`, scope, groupe, jeton expiré/révoqué, logs d'audit |
| Secret compromis | révoquer/rotationner le secret dans **Coffres & clés** (`/vault`, KeyVault unifié) ou Transit, faire tourner l'identité ou le service principal, révoquer les jetons, auditer les accès |
| Disque plein | volumes `pods/` (et ancien `resources/`), `backups/`, `pki/`, images Podman ; purger avec `backup-repo prune`, `podman system prune` après sauvegarde |

## 5. Runbook de sécurité

1. **Identifier** le principal, la portée et les ressources concernées via
   l'audit et les journaux.
2. **Contenir** : désactiver l'utilisateur/service principal ou l'identité
   managée, révoquer les jetons (`/identity/{tenantUid}/v1/revoke`), retirer les
   attributions RBAC.
3. **Éradiquer** : rotation des secrets concernés dans le **KeyVault unifié /
   Coffres & clés** (coffres plateforme, ressources et internes ; alias
   `/vault/sets`) ou Transit, ainsi que mots de passe et certificats, puis mise
   à jour de la version vulnérable.
4. **Récupérer** : vérifier l'intégrité (`backup-repo check`, restauration de
   test), redémarrer/reconcilier les ressources concernées.
5. **Apprendre** : documenter chronologie, portée, actions et renforcer les
   contrôles (RBAC, réseau, MFA, scan CI).

## 6. Supervision recommandée

- Disponibilité HTTP `/healthz` et `/api/v1/health`.
- Espace disque du `state-dir`, de `/opt/minicloud`, de `/var/lib/containers`
  et des volumes de données.
- État systemd du service et des unités générées ; état des pods.
- Expiration des certificats et jobs de renouvellement.
- Échecs d'opérations, sauvegardes manquées, erreurs 5xx et pics d'accès
  refusés dans les journaux/audit.
- Mises à jour disponibles et veille sécurité (workflows Gitleaks, Semgrep,
  `govulncheck`, `npm audit`, Trivy).

## 7. Documents liés

- [Tutoriel d'installation](../tutorials/installation.md)
- [Tutoriel d'exploitation](../tutorials/operations.md)
- [Administration complète](../administration.md)
- [Santé et observabilité](../operations/health.md)
- [Services partagés](../operations/shared-services.md)
- [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md)
- [KeyVault, projection de secrets et rotation](../operations/secret-projection.md)
- [Exemple homelab OpenTofu](../examples/homelab.md)
- [Diagnostic et limites connues](../administration.md#7-diagnostic-et-exploitation)
