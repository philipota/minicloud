# Tutoriel — installer MiniCloud

Ce tutoriel installe MiniCloud depuis zéro sur un hôte Linux, effectue le
premier démarrage, crée le tenant administrateur et déploie une première
ressource. Pour une découverte sans root, commencez par l'option A.

## 1. Prérequis

- Linux avec **systemd** et **Podman** pour le mode géré (ou un simple shell
  pour l'essai local sans root) ;
- Go **1.27.5+** et Node **22** pour compiler depuis les sources ;
- `curl` et `jq` pour les exemples shell (optionnels mais pratiques) ;
- OpenTofu (`tofu`) pour le provider et l'exemple homelab (optionnel).

Vérifiez :

```bash
go version
node --version
podman --version
systemctl --version | head -1
```

MiniCloud n'ajoute jamais de secret dans Git : préparez des fichiers `0600`
ou des variables d'environnement pour les valeurs sensibles.

## 2. Option A — essai local sans root

```bash
git clone https://github.com/philipota/minicloud.git
cd minicloud

# Portail embarqué + CLI
(cd portal && npm ci && npm run build)
go build -o /tmp/minicloudctl ./cmd/minicloudctl

# Initialiser un état local (sans systemd)
/tmp/minicloudctl system bootstrap \
  --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443
```

Le bootstrap affiche un `setupToken` et l'URL de setup. Gardez ce terminal ou
copiez le jeton (il n'est affiché qu'une fois). Dans un second terminal :

```bash
go run ./cmd/minicloudd --state-dir /tmp/minicloud-dev
```

Passez ensuite directement à la section **4. Premier démarrage**.

## 3. Option B — installation système (recommandée pour un hôte)

### 3.1 Construire une release versionnée

```bash
# Depuis la racine du dépôt
(cd portal && npm ci && npm run check && npm run build)
go build -o /tmp/minicloudctl ./cmd/minicloudctl

# Archive + checksums pour l'architecture de l'hôte
/tmp/minicloudctl release build \
  --version 0.1.0 --output dist --source-dir . --os linux --arch amd64
cat dist/minicloud-SHA256SUMS
```

Utilisez `--arch arm64` sur ARM. L'archive contient `minicloudd`,
`minicloudctl`, `minicloud-sidecar` et le provider OpenTofu.

### 3.2 Installer le service

Exemple avec SQLite (défaut), DNS et ingress activés :

```bash
sudo /tmp/minicloudctl system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --sha256 "$(awk '/minicloud-0.1.0-linux-amd64.tar.gz/ {print $1}' dist/minicloud-SHA256SUMS)" \
  --prefix /opt/minicloud \
  --state-dir /var/lib/minicloud \
  --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test \
  --admin-email admin@example.test \
  --dns-listen 0.0.0.0:53 \
  --ingress-http 0.0.0.0:80 --ingress-https 0.0.0.0:443 \
  --internal-domain home.lab
```

Variantes utiles :

```bash
# Base PostgreSQL managée localement
--database postgresql

# Base externe (DSN dans un fichier 0600 hors dépôt)
--database postgresql-external --database-dsn-file /etc/minicloud/postgres.dsn

# ACME public (ports 80/443 joignables)
--acme-email admin@example.test --public-ip 203.0.113.10
```

Le seul backend d'exécution supporté est `local-systemd-podman` (valeur par
défaut). Le mode k3s est un brouillon non supporté : voir
[brouillon k3s](../drafts/k3s-multinode.md).

Options de cycle de vie : `--no-systemd`, `--no-start`, `--dry-run`. Voir le
détail de toutes les options dans
[Administration §3](../administration.md).

### 3.3 Vérifier le service

```bash
sudo /opt/minicloud/current/bin/minicloudctl system status
sudo /opt/minicloud/current/bin/minicloudctl system status --json
curl -fsS http://127.0.0.1:8443/healthz
systemctl status minicloudd.service --no-pager
```

Le service doit être actif et `/healthz` doit répondre `{"status":"ok"}`.
L'installation a initialisé `<state-dir>/setup.token` et affiché le jeton
d'amorçage. Si vous l'avez perdu avant le setup, il reste lisible dans
`/var/lib/minicloud/setup.token` (`0600`).

## 4. Premier démarrage (setup unique)

Récupérez le `setupToken` (sortie de l'installation/bootstrap ou
`sudo cat /var/lib/minicloud/setup.token`) puis échangez-le :

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export SETUP_TOKEN="<setupToken>"

curl -fsS -X POST "$MINICLOUD_URL/api/v1/setup" \
  -H 'Content-Type: application/json' \
  -d "{
    \"token\": \"$SETUP_TOKEN\",
    \"tenant\": \"acme\",
    \"adminSubject\": \"admin\",
    \"adminEmail\": \"admin@example.test\"
  }" | tee /tmp/minicloud-setup.json
```

La réponse contient le tenant, la souscription `default`, l'utilisateur
administrateur et le service principal `bootstrap-admin` (`clientId`,
`clientSecret`). **Le secret n'est affiché qu'une fois** : stockez-le immédiatement
dans un gestionnaire de secrets ou un fichier `0600` hors dépôt, puis
supprimez la sortie `/tmp` :

```bash
CLIENT_ID=$(jq -r '.servicePrincipal.clientId' /tmp/minicloud-setup.json)
CLIENT_SECRET=$(jq -r '.servicePrincipal.clientSecret' /tmp/minicloud-setup.json)
umask 077
printf '%s\n' "$CLIENT_SECRET" > ~/.config/minicloud-bootstrap.secret
```
(ou utilisez directement les variables d'environnement sans écrire le secret
sur disque). Le endpoint `/api/v1/setup` est ensuite désactivé.

## 5. Se connecter avec le CLI et créer une première ressource

```bash
export PATH="/opt/minicloud/current/bin:$PATH"   # ou /tmp/minicloudctl en mode local
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

minicloudctl login \
  --server "$MINICLOUD_URL" --tenant acme \
  --service-principal --client-id "$CLIENT_ID" --profile admin

minicloudctl project create --name demo
minicloudctl resource-group create --project demo --name apps
minicloudctl catalog list --output table
```

Créez une ressource simple (KeyVault natif) puis vérifiez-la :

```bash
minicloudctl resource create \
  --project demo --group apps \
  --provider security --type keyvault --name secrets \
  --plan standard --spec '{"tier":"standard"}'

minicloudctl resource list --output table
```

Si le runtime Podman est disponible, le contrôleur crée le pod et réconcilie
l'état. Vous pouvez suivre les opérations :

```bash
minicloudctl operations list --project demo --output table
minicloudctl audit list --project demo --output table
```

Ouvrez le portail sur `$MINICLOUD_URL` (ou votre `--public-url`) et connectez-vous
avec l'utilisateur administrateur ou le service principal.

## 6. Installer le provider OpenTofu (optionnel)

```bash
/opt/minicloud/current/bin/minicloudctl system provider install \
  --prefix /opt/minicloud \
  --to ~/.local/share/opentofu/plugins \
  --tfrc ~/.config/opentofu/minicloud.tfrc

export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

Pour déployer l'exemple complet en deux couches, suivez maintenant
[le tutoriel homelab](../examples/homelab.md) :

```bash
cd examples/homelab/bootstrap
cp terraform.tfvars.example terraform.tfvars
# adapter les variables, ne jamais commiter de secret
tofu init && tofu fmt -check && tofu validate && tofu plan && tofu apply
```

## 7. Vérifications finales

- [ ] `minicloudctl system status` indique le service actif et l'URL publique.
- [ ] `curl $MINICLOUD_URL/healthz` répond `ok`.
- [ ] Le setup a créé le tenant, l'administrateur et le service principal owner.
- [ ] Le secret du service principal est stocké de façon sûre (pas dans Git,
      pas dans l'historique shell).
- [ ] `minicloudctl login` fonctionne et `minicloudctl project list` répond.
- [ ] Une ressource de test est `Succeeded` (ou l'erreur runtime est comprise).
- [ ] Les sauvegardes sont planifiées et un test de restauration est prévu.
- [ ] Si exposition publique : DNS et ACME/certificat statique vérifiés.

## 8. Dépannage rapide

| Problème | Piste |
| --- | --- |
| `/healthz` ne répond pas | `systemctl status minicloudd`, `journalctl -u minicloudd -n 200`, port occupé, `install.json` |
| Setup répond `404` | installation déjà initialisée ou jeton consommé ; vérifier `setup.token` / l'état |
| Setup répond `400` | jeton invalide/expiré ou champs `token`/`tenant`/`adminSubject` manquants |
| Pod non démarré | `podman ps --pod`, logs du conteneur, `minicloudctl operations list --project demo`, droits du compte `app` |
| Erreur de certificat | horloge, `GET /api/v1/pki/status`, bundle de confiance, DNS/ports ACME |
| Base externe inaccessible | DSN `0600`, connectivité réseau, droits du SGBD, journal `minicloudd` |

Pour aller plus loin : [Administrer et exploiter](operations.md),
[Administration](../administration.md),
[Architecture](../architecture-overview.md).
