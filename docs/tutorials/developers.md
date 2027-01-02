# Tutoriel — développer et contribuer

Ce tutoriel décrit la boucle de développement locale, les tests, l'appel à
l'API et les points d'extension. Voir aussi
[CONTRIBUTING.md](https://github.com/philipota/minicloud/blob/main/CONTRIBUTING.md)
et [le parcours développeur](../roles/developers.md).

## 1. Préparer l'environnement

Prérequis :

- Go 1.27.5+ ;
- Podman pour exécuter les toolchains Node/mkdocs depuis des images OCI
  épinglées (aucun Node/npm/Python local requis) ;
- Python 3.10+ optionnel pour la sonde MSAL ;
- `podman`/`systemd` pour les tests runtime locaux ;
- `tofu` optionnel pour l'exemple OpenTofu.

```bash
git clone https://github.com/philipota/minicloud.git
cd minicloud

# Portail SvelteKit embarqué (nécessaire pour que go:embed compile)
make portal-install portal-check portal-build

# CLI et tests
go build -o /tmp/minicloudctl ./cmd/minicloudctl
go test ./...
go vet ./...

# Provider OpenTofu
(cd provider-opentofu && go test ./... && go vet ./...)
```

Optionnel : installer les hooks locaux et le site de documentation.

```bash
make hooks
make docs-serve       # http://127.0.0.1:8000 via l'image OCI mkdocs-material
make docs-build       # build strict via l'image OCI mkdocs-material
```

## 2. Lancer un MiniCloud local

### 2.1 Sans root

```bash
/tmp/minicloudctl system bootstrap \
  --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443
```

Le terminal affiche un `setupToken`. Dans un autre terminal :

```bash
go run ./cmd/minicloudd --state-dir /tmp/minicloud-dev
```

Échangez le token une seule fois :

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
curl -fsS -X POST "$MINICLOUD_URL/api/v1/setup" \
  -H 'Content-Type: application/json' \
  -d '{
    "token": "<setupToken>",
    "tenant": "acme",
    "adminSubject": "admin",
    "adminEmail": "admin@example.test"
  }' | tee /tmp/minicloud-setup.json
```

Récupérez `servicePrincipal.clientId` et `.clientSecret` (secret affiché une
seule fois) pour appeler l'API :

```bash
export MINICLOUD_CLIENT_ID=$(jq -r '.servicePrincipal.clientId' /tmp/minicloud-setup.json)
export MINICLOUD_CLIENT_SECRET=$(jq -r '.servicePrincipal.clientSecret' /tmp/minicloud-setup.json)
```

### 2.2 Avec une release locale

```bash
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir .
sudo /tmp/minicloudctl system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test
```

## 3. Tester l'API à la main

```bash
TOKEN=$(curl -fsS -X POST "$MINICLOUD_URL/api/v1/auth/token" \
  -H 'Content-Type: application/json' \
  -d "{\"clientId\":\"$MINICLOUD_CLIENT_ID\",\"clientSecret\":\"$MINICLOUD_CLIENT_SECRET\"}" \
  | jq -r .access_token)

curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/me" | jq .
curl -fsS -H "Authorization: Bearer $TOKEN" "$MINICLOUD_URL/api/v1/catalog" | jq '.items | length'
curl -fsS -H "Authorization: Bearer $TOKEN" \
  "$MINICLOUD_URL/api/v1/tenants/acme/projects" | jq .
```

Le contrat OpenAPI est disponible sur `GET /api/v1/openapi.json`. Pour un
parcours OIDC plus complet (PKCE, refresh, userinfo, révocation,
introspection), utilisez `POST /identity/{tenantUid}/v1/token` ou le client Go
`sdk/go/minicloudauth`.

## 4. Exécuter les clients d'exemple

Les cinq exemples partagent les mêmes variables d'environnement :

```bash
python3 examples/clients/python/client.py
go run ./examples/clients/go
(cd examples/clients/typescript && npm run dev)
(cd examples/clients/java && mvn -q compile exec:java)
(cd examples/clients/csharp && dotnet run --project MiniCloudClient.csproj)
```

Voir [la documentation des clients API](../examples/api-clients.md) et le
[README des exemples](https://github.com/philipota/minicloud/tree/main/examples/clients).

## 5. Tester le portail et les sidecars

```bash
# Vérifier types, build et tests SvelteKit via l'image OCI Node épinglée
make portal-check portal-build portal-test

# Tests ciblés du sidecar MSI / identité / store
go test ./internal/msi ./internal/server ./internal/store

# Test E2E MSAL réel (optionnel localement, requis en CI)
python3 -m venv /tmp/msal-venv
/tmp/msal-venv/bin/pip install 'msal>=1.29,<2' requests
MINICLOUD_TEST_PYTHON=/tmp/msal-venv/bin/python MINICLOUD_REQUIRE_MSAL=1 \
  go test ./internal/server -run TestMSALPythonManagedIdentityEndToEnd -count=1
```

## 6. Ajouter une ressource ou un provider

1. **Contrat** : définir le type `provider/type`, les plans, le schéma JSON
   de `spec`, les sorties, actions et capacités dans le catalogue.
2. **Backend/provider** : implémenter l'interface du domaine dans
   `internal/providers` (ou le contrat runtime adapté), avec tests de
   conformité et gestion des erreurs.
3. **Runtime** : si la ressource crée des workloads, utiliser les contrats
   `internal/runtime` (pods, sidecars, volumes, secrets) et non des commandes
   shell arbitraires.
4. **API/CLI/portail/OpenTofu** : exposer la surface publique si nécessaire,
   avec RBAC et audit, et garder la parité des quatre surfaces.
5. **Documentation** : mettre à jour la matrice de conformité, les exemples et
   les guides concernés.
6. **Tests** : ajouter tests unitaires, tests de conformité, tests serveur et
   cas provider le cas échéant.

Les opérations d'administration doivent passer par des capacités runtime
typées (`argv` validé) et jamais par du shell fourni en HCL.

## 7. Provider OpenTofu

```bash
cd provider-opentofu
go test ./... && go vet ./...
# Acceptance réelle si tofu est installé
tofu version
cd ../examples/homelab/bootstrap
tofu fmt -check -diff && tofu validate
```

Le provider utilise `host` (`local`/`ssh`) pour découvrir les credentials
écrits par `minicloud_host_setup`, ou un endpoint/token explicite. Voir
[Utilisation §5](../usage.md) et [l'exemple homelab](../examples/homelab.md).

## 8. Qualité, sécurité et CI

```bash
./scripts/ci_local.sh
./scripts/scan-secrets.sh .
```

La CI GitHub exécute `prek`, `scripts/ci_local.sh`, et le workflow de sécurité
(Gitleaks, Semgrep, `govulncheck`, `npm audit`, `actionlint`, ShellCheck,
Trivy). Le site de documentation est construit et publié par le workflow
`docs` sur la branche `main`.

Avant d'ouvrir une PR :

- [ ] tests Go et provider passent ;
- [ ] `npm run check && npm run build` passe si le portail est modifié ;
- [ ] aucun secret/clé/state dans le diff ;
- [ ] documentation et exemples mis à jour ;
- [ ] commit clair, PR avec résumé et validations exécutées.

## 9. Construire le site de documentation

```bash
python3 -m pip install -r requirements-docs.txt
mkdocs build --strict
# Prévisualiser localement
mkdocs serve
```

Le workflow `.github/workflows/pages.yml` déploie le site sur GitHub Pages à
chaque push sur `main` (ou manuellement via `workflow_dispatch`). La source
Pages du dépôt doit être réglée sur **GitHub Actions** dans
`Settings → Pages`.

## 10. Publier une release (mainteneurs)

```bash
# Construire et tester
./scripts/ci_local.sh
git tag minicloud-v0.2.0
git push origin minicloud-v0.2.0
```

Le workflow `.github/workflows/minicloud-release.yml` construit les archives
Linux `amd64`/`arm64`, génère `minicloud-SHA256SUMS` et publie la release
GitHub. Vérifiez les assets et les notes de release après publication.
