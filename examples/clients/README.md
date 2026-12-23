# Exemples clients API MiniCloud

Ces exemples appellent l'API REST MiniCloud avec un service principal :

1. `POST /api/v1/auth/token` (JSON `clientId`/`clientSecret`) ;
2. `GET /api/v1/me` pour vérifier le principal authentifié ;
3. `GET /api/v1/tenants/{tenant}/projects` et `GET /api/v1/catalog`.

Ils n'utilisent que des bibliothèques standard ou des dépendances minimales et
ne contiennent aucun secret.

| Langage | Dossier | Prérequis |
| --- | --- | --- |
| Python 3.10+ | [`python/`](python/README.md) | Python 3 (stdlib uniquement) |
| Java 17+ | [`java/`](java/README.md) | JDK 17+, Maven 3.9+ |
| C# / .NET 8+ | [`csharp/`](csharp/README.md) | .NET SDK 8+ |
| Go 1.22+ | [`go/`](go/README.md) | Go 1.22+ (stdlib uniquement) |
| TypeScript / Node 22+ | [`typescript/`](typescript/README.md) | Node 22+ (typescript optionnel pour le typecheck) |

Variables d'environnement communes :

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"
```

La documentation complète est dans
[`docs/examples/api-clients.md`](../../docs/examples/api-clients.md).

Pour un code exécuté **dans un pod MiniCloud**, utilisez plutôt le sidecar
Managed Identity : voir [`../python/msi_mariadb/`](../python/msi_mariadb/README.md)
et [`../node/msi-client/`](../node/msi-client/README.md).
