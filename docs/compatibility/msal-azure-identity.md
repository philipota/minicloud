# Compatibilité MSAL, OIDC et azure-identity

## Autorités MiniCloud Identity

- `/identity/{tenant}/v1` : découverte OIDC, JWKS, `authorize`, `token`, `userinfo`, `revoke`, `introspect` ;
- `/identity/{tenant}/v2.0` : alias compatible MSAL v2.0 avec les mêmes endpoints ;
- méthodes d'authentification client : `client_secret_basic`, `client_secret_post`, `private_key_jwt` (certificat ES256/RS256/PS256/EdDSA), `none` pour PKCE ;
- grants : `authorization_code` + PKCE, `refresh_token` rotatif, `client_credentials`.

## Tableau de compatibilité

| Besoin | Bibliothèque recommandée | Flux | Statut | Limites / remarques |
|---|---|---|---|---|
| Utilisateur (web/CLI) | MSAL Python/Node/Go/Java/C# | `authorization_code` + PKCE, refresh, userinfo | Supporté | L'application doit déclarer ses redirect URIs et ses scopes. |
| Application/service principal (secret) | MSAL `ConfidentialClientApplication` | `client_credentials` avec secret | Supporté | Le service principal lié porte le RBAC et l'audit. |
| Application/service principal (certificat) | MSAL `ClientCertificateCredential` / `private_key_jwt` | `client_credentials` avec assertion certificat | Supporté | Le certificat doit être enregistré sur l'application ; assertion courte et anti-rejeu `jti`. |
| Service principal explicite | `azure-identity.ClientSecretCredential` | `client_credentials` | Supporté | Utiliser le `clientId`/secret d'un service principal MiniCloud. |
| MSI dans un pod | `azure-identity.ManagedIdentityCredential` (Python/Node/Go/Java/C#) | Endpoint local du sidecar (`IDENTITY_ENDPOINT`/`MSI_ENDPOINT`) | Supporté | Le certificat reste dans le sidecar ; `client_id`/`object_id`/`msi_res_id` (`mi_res_id` côté App Service/MSAL) sélectionne une identité user-assigned. |
| MSI via MSAL | `msal.ManagedIdentityClient` (Python ≥ 1.29), `ManagedIdentityApplication` (MSAL Node/Go) | Endpoint local du sidecar (`IDENTITY_ENDPOINT`/`IDENTITY_HEADER` ou `MSI_ENDPOINT`/`MSI_SECRET`) | Supporté | Détection de source compatible App Service/ML/IMDS ; sélecteur explicite pour une identité user-assigned ; plusieurs identités exigent un sélecteur ; aucune variable `AZURE_*` requise quand le sidecar fournit `IDENTITY_ENDPOINT`/`IDENTITY_HEADER`. |
| MSAL avec autorité Azure publique | — | — | Hors périmètre | Les autorités MiniCloud `/v1` et `/v2.0` sont les autorités à configurer. |

## Variables d'environnement sans préfixe `AZURE_`

Pour les flux OIDC standards (utilisateur ou `client_credentials`), MSAL ne
lit pas lui-même de variables d'environnement : c'est l'application qui lit ses
propres variables et construit la configuration. Des noms neutres sont donc
possibles, par exemple `MINICLOUD_URL`, `MINICLOUD_TENANT`,
`MINICLOUD_CLIENT_ID`, `MINICLOUD_CLIENT_SECRET` (ou un chemin de certificat
`MINICLOUD_CLIENT_CERTIFICATE_PATH`) et `MINICLOUD_SCOPE`. Pour une application
confidentielle MSAL Python (≥ 1.28), on utilise `oidc_authority` afin que MSAL
lise la découverte `.well-known/openid-configuration` de MiniCloud :

```python
import os
import msal

base = os.environ["MINICLOUD_URL"].rstrip("/")
authority = f"{base}/identity/{os.environ['MINICLOUD_TENANT']}/v2.0"
app = msal.ConfidentialClientApplication(
    os.environ["MINICLOUD_CLIENT_ID"],
    oidc_authority=authority,
    client_credential=os.environ["MINICLOUD_CLIENT_SECRET"],
)
result = app.acquire_token_for_client(
    scopes=[os.environ.get("MINICLOUD_SCOPE", "api://minicloud/.default")]
)
```

Les clients MSAL Node/Go/Java/C# se configurent de la même façon avec
`authority`/`knownAuthorities` ou `authorityMetadata` alimentés par les
variables neutres de l'application. Côté `azure-identity`, seuls
`EnvironmentCredential` et la configuration par environnement de
`DefaultAzureCredential` imposent les noms `AZURE_TENANT_ID`,
`AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET` et `AZURE_AUTHORITY_HOST` ; pour les
éviter, instancier explicitement `ClientSecretCredential` /
`ClientCertificateCredential` avec les valeurs lues depuis les variables
`MINICLOUD_*`.

### Managed Identity avec MSAL

Les clients MSAL Managed Identity lisent uniquement les variables standard de
détection d'environnement fournies par le sidecar : `IDENTITY_ENDPOINT` +
`IDENTITY_HEADER` (source App Service, prioritaire) ou `MSI_ENDPOINT` +
`MSI_SECRET` (source Azure ML/Cloud Shell). Ces noms ne contiennent pas
`AZURE`. Le runtime MiniCloud fournit `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` :
MSAL choisit donc la source App Service avant IMDS et n'a pas besoin de
`AZURE_POD_IDENTITY_AUTHORITY_HOST` (qui reste injecté comme alias de
compatibilité pour les SDK qui l'exigent).

MSAL Python ≥ 1.29 expose `ManagedIdentityClient` ; le sélecteur d'identité
user-assigned peut venir d'une variable neutre :

```python
import json
import os
import msal
import requests

raw = os.environ.get("MINICLOUD_MANAGED_IDENTITY")
if raw:
    identity = json.loads(raw)
elif os.environ.get("MINICLOUD_CLIENT_ID"):
    identity = msal.UserAssignedManagedIdentity(
        client_id=os.environ["MINICLOUD_CLIENT_ID"]
    )
else:
    identity = msal.SystemAssignedManagedIdentity()
client = msal.ManagedIdentityClient(identity, http_client=requests.Session())
result = client.acquire_token_for_client(
    resource=os.environ.get("MINICLOUD_RESOURCE", "api://minicloud")
)
```

MSAL Node (`ManagedIdentityApplication`) et MSAL Go
(`apps/managedidentity`) détectent les mêmes variables ; pour une identité
user-assigned, passer `client_id`/`object_id`/`resource_id` depuis
`MINICLOUD_CLIENT_ID`/`MINICLOUD_OBJECT_ID`/`MINICLOUD_RESOURCE_ID` (le
sidecar accepte `mi_res_id` et `msi_res_id`). Avec `azure-identity`,
`ManagedIdentityCredential(client_id=os.environ.get("MINICLOUD_CLIENT_ID"))`
fonctionne de la même manière. En cas d'identités multiples, un sélecteur
explicite est obligatoire ; une identité absente est refusée proprement.

## Formes de jetons MSI

Le sidecar accepte GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`,
`api-version`, `resource` ou `scope`, et `client_id` / `object_id` /
`msi_res_id` (ou `mi_res_id` pour la source App Service/MSAL). La réponse
contient `access_token`, `token_type`, `expires_in`, `expires_on`, `not_before`,
`ext_expires_in`, `resource` et `client_id`. Les identités multiples exigent un sélecteur ; une identité
absente renvoie une erreur propre sans exposer de secret.

## Sécurité

- Aucun secret longue durée dans le conteneur applicatif : le certificat MSI
  est monté uniquement dans le sidecar ; les jetons sont courts (15 min par
  défaut) et révoqués avec l'identité.
- Les assertions `private_key_jwt` sont limitées à 10 minutes et leur `jti`
  est mis en cache pour empêcher le rejeu.
- Les tests de compatibilité sont des tests Go wire-level ; les exemples
  Python/Node sont fournis dans `examples/` et vérifiés par la CI statique.

## Scopes Azure et surfaces data plane exposées

- Les jetons MSI/SPN émis par MiniCloud Identity peuvent être présentés avec un
  scope Azure (`https://vault.azure.net/.default`, `https://storage.azure.com/.default`,
  `https://ossrdbms-aad.database.windows.net/.default`, etc.) ; `internal/azurecompat`
  mappe le scope vers le service MiniCloud et les permissions RBAC, sans remplacer le
  RBAC.
- Sont montés dans `internal/server/server.go` : le data plane Key Vault
  (`/api/v1/keyvault/{vault}/secrets|keys|certificates`, persistance chiffrée locale
  par vault, routage hostname `*.vault.*`), Blob REST (`/api/v1/storage/objects/...`,
  backend MinIO ou injecté), ARM-like en lecture `GET/HEAD`, les endpoints de
  validation de jeton SQL/cache (`POST /api/v1/sql/token` et
  `/api/v1/cache/token`), Service Bus/Event Hubs HTTP
  (`/api/v1/messaging/...`) et Azure DNS management (`/api/v1/dns/zones/...`).
- Service Bus, DNS et Blob exigent des adaptateurs injectés ou configurés (broker/admin
  Service Bus, `DNSBackend`, backend MinIO/objet) ; sans eux, les routes répondent
  `503 ServiceUnavailable`. Il n'y a pas de listener AMQP 1.0/CBS wire ni de listener
  proxy réseau SQL/cache monté par défaut. Voir
  `docs/compatibility/azure-sdk-matrix.md` et
  `docs/operations/azure-compat-surfaces.md` pour les limites exactes.
