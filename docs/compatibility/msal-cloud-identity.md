# Compatibilité MSAL, OIDC et identité

## Autorités MiniCloud Identity

- `/identity/{tenantUid}/v1` : découverte OIDC, JWKS, `authorize`, `token`, `userinfo`, `revoke`, `introspect` ;
- `/identity/{tenantUid}/v2.0` : alias compatible MSAL v2.0 avec les mêmes endpoints ;
- méthodes d'authentification client : `client_secret_basic`, `client_secret_post`, `private_key_jwt` (certificat ES256/RS256/PS256/EdDSA), `none` pour PKCE ;
- grants : `authorization_code` + PKCE, `refresh_token` rotatif, `client_credentials`.

## Tableau de compatibilité

| Besoin | Bibliothèque recommandée | Flux | Statut | Limites / remarques |
|---|---|---|---|---|
| Utilisateur (web/CLI) | MSAL Python/Node/Go/Java/C# | `authorization_code` + PKCE, refresh, userinfo | Supporté | L'application doit déclarer ses redirect URIs et ses scopes. |
| Application/service principal (secret) | MSAL `ConfidentialClientApplication` | `client_credentials` avec secret | Supporté | Le service principal lié porte le RBAC et l'audit. |
| Application/service principal (certificat) | MSAL `ClientCertificateCredential` / `private_key_jwt` | `client_credentials` avec assertion certificat | Supporté | Le certificat doit être enregistré sur l'application ; assertion courte et anti-rejeu `jti`. |
| Service principal explicite | `azure-identity.ClientSecretCredential` (bibliothèque externe) | `client_credentials` | Supporté | Utiliser le `clientId`/secret d'un service principal MiniCloud. |
| MSI dans un pod | `azure-identity.ManagedIdentityCredential` (bibliothèque externe) (Python/Node/Go/Java/C#) | Endpoint local du sidecar (`IDENTITY_ENDPOINT`/`MSI_ENDPOINT`) | Supporté | Le certificat reste dans le sidecar ; `client_id`/`object_id`/`msi_res_id` (`mi_res_id` côté App Service/MSAL) sélectionne une identité user-assigned. Comme sur Azure, un pod peut porter son identité système **et** plusieurs identités user-assigned. Identité par défaut sans sélecteur : système si activée, sinon l'unique identité user-assigned si elle est seule, sinon sélecteur obligatoire. |
| MSI via MSAL | `msal.ManagedIdentityClient` (Python ≥ 1.29), `ManagedIdentityApplication` (MSAL Node/Go), `ManagedIdentityApplication` (Java), `ManagedIdentityClient` (C#) | Endpoint local du sidecar (`IDENTITY_ENDPOINT`/`IDENTITY_HEADER`, `MSI_ENDPOINT`/`MSI_SECRET`, `AZURE_POD_IDENTITY_AUTHORITY_HOST`) | Supporté | Détection de source compatible App Service/ML/IMDS ; `AZURE_POD_IDENTITY_AUTHORITY_HOST` est injectée car lue explicitement par MSAL pour le fallback IMDS/VM ; test E2E CI réel avec le SDK **MSAL Python** (`ManagedIdentityClient`) sur un même pod avec identité système et plusieurs identités user-assigned (sélection `client_id`). |
| MSAL avec autorité publique | — | — | Hors périmètre | Les autorités MiniCloud `/v1` et `/v2.0` sont les autorités à configurer. |

## Variables d'environnement neutres

Pour les flux OIDC standards (utilisateur ou `client_credentials`), MSAL ne
lit pas de variables d'environnement pour l'identité (`client_id`, secret,
tenant) : c'est l'application qui lit ses propres variables et construit la
configuration. Des noms neutres sont donc possibles, par exemple
`MINICLOUD_URL`, `MINICLOUD_TENANT`, `MINICLOUD_CLIENT_ID`,
`MINICLOUD_CLIENT_SECRET` (ou un chemin de certificat
`MINICLOUD_CLIENT_CERTIFICATE_PATH`) et `MINICLOUD_SCOPE`. MSAL lit toutefois
quelques variables de comportement ou de région (`BROWSER`,
`REGION_NAME`, `MSAL_FORCE_REGION`, etc.) ; MiniCloud ne les définit pas. Pour
une application confidentielle MSAL Python (≥ 1.28), on utilise
`oidc_authority` afin que MSAL lise la découverte
`.well-known/openid-configuration` de MiniCloud :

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
variables neutres de l'application. Côté de la bibliothèque `azure-identity`, seuls
`EnvironmentCredential` et la configuration par environnement de
`DefaultAzureCredential` imposent les noms de variables standard de cette
bibliothèque ; pour les éviter, instancier explicitement
`ClientSecretCredential` / `ClientCertificateCredential` avec les valeurs lues
depuis les variables `MINICLOUD_*`.

### Managed Identity avec MSAL — contrat vérifié sur les dépôts upstream

Vérification effectuée le 2026-12-23 sur les dépôts upstream indexés avec
`graphify --code-only` : Python `58efb89`, TypeScript/msal-node `e554cdf`,
Java `162d526`, Go `2f73061`, C# `fa1bb90`.

| Variable | Python | TypeScript | Java | Go | C# | Rôle MSAL | MiniCloud |
|---|---|---|---|---|---|---|---|
| `IDENTITY_ENDPOINT` + `IDENTITY_HEADER` | oui | oui | oui | oui | oui | source App Service, prioritaire quand les deux sont définies | injectées (`http://127.0.0.1:42690/msi/token`, `minicloud`) |
| `MSI_ENDPOINT` (+ `MSI_SECRET`) | oui (les deux) | oui (les deux) | `MSI_ENDPOINT` seul (Cloud Shell ; `MSI_SECRET` non lu) | oui (les deux) | oui (les deux) | source Machine Learning (les deux) ou Cloud Shell (`MSI_ENDPOINT` seul) | injectées toutes les deux |
| `AZURE_POD_IDENTITY_AUTHORITY_HOST` | oui (fallback VM/IMDS) | oui (source IMDS) | oui (source IMDS) | constante définie, non référencée dans cette révision | oui (source IMDS) | base URL de l'IMDS de secours ; MSAL ajoute `/metadata/identity/oauth2/token` | **injectée** (`http://127.0.0.1:42690`) : nom imposé par MSAL, non renommable |
| `IMDS_ENDPOINT` | oui (Azure Arc) | oui (Azure Arc) | oui (Azure Arc) | oui (Azure Arc) | oui (Azure Arc) | avec `IDENTITY_ENDPOINT`, active la source Azure Arc | **non injectée** (changerait la source) |
| `IDENTITY_SERVER_THUMBPRINT` | oui | oui | oui | oui | oui | active Service Fabric + pinning TLS | **non injectée** |
| `DEFAULT_IDENTITY_CLIENT_ID` | non | oui (Machine Learning) | non | oui (Azure ML) | oui (Machine Learning) | sélection system-assigned en source ML | non injectée : App Service passe avant ML ; le sidecar accepte l'alias `clientid` si l'application force ML |
| `REGION_NAME` | oui | oui | oui | oui | oui | détection de région | non injectée ; à laisser vide |
| `MSAL_FORCE_REGION` | oui | oui | non | oui | oui | forçage de région | non injectée ; à laisser vide |

Variables complémentaires vues dans le code : `MSAL_DISABLE_REGION` et
`COSMIC_LOCATION` (C#), `MSAL_MI_DISABLE_IMDS_V2` et
`MSAL_MI_DISABLE_PERSISTENT_CERT_CACHE` (C#), `MSAL_REDUCED_LOGGING`,
`MSAL_ENABLE_EXTENDED_TOKEN_METRICS`, `MSAL_ALLOW_SYSTEM_BROWSER_PORT_FORWARDING`
(C#), `BROWSER` (Python), `AZUREPS_HOST_ENVIRONMENT` (détection Cloud Shell
Python), `MSAL_MINIFY_LOGS` (build TypeScript), ainsi que `ProgramData` /
`ProgramFiles` (chemins Windows Azure Arc). Aucune de ces variables n'est
injectée par MiniCloud ; elles sont optionnelles ou spécifiques à un système
hôte. `MY_MANAGED_IDENTITY_CONFIG` n'est qu'un exemple dans la documentation
Python, pas une variable lue par le code MSAL.

Les cinq implémentations choisissent d'abord la source App Service lorsque
`IDENTITY_ENDPOINT` et `IDENTITY_HEADER` sont définies. MiniCloud injecte
néanmoins `AZURE_POD_IDENTITY_AUTHORITY_HOST`, explicitement lu par MSAL
Python, TypeScript, Java et C# pour le fallback IMDS/VM : le retirer
casserait ce fallback et contredirait le contrat MSAL. En revanche,
`IMDS_ENDPOINT` et `IDENTITY_SERVER_THUMBPRINT` ne doivent pas être injectées :
elles feraient basculer MSAL vers Azure Arc ou Service Fabric. Les variables
de région doivent rester absentes car MiniCloud n'expose pas d'autorité
régionale.

Aucune implémentation MSAL indexée ne lit `AZURE_CLIENT_ID`,
`AZURE_TENANT_ID`, `AZURE_CLIENT_SECRET` ou `AZURE_AUTHORITY_HOST` : ces noms
appartiennent à la configuration par environnement de `azure-identity`
(`EnvironmentCredential` / `DefaultAzureCredential`), pas aux bibliothèques
MSAL elles-mêmes. Les variables `MINICLOUD_*` restent donc la convention
neutre pour l'application.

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
fonctionne de la même manière. Comme sur Azure, un pod peut porter son
identité système **et** plusieurs identités user-assigned en même temps
(`PUT .../identity` avec la liste `userAssignedIdentities`). Le sidecar expose
toutes les identités attachées et les sélectionne avec `client_id`/`object_id`/
`msi_res_id`. La règle d'identité par défaut suit celle documentée par Azure
pour IMDS : sans sélecteur, l'identité système est utilisée si elle est
activée ; si aucune identité système n'existe et qu'une seule identité
user-assigned est attachée, cette unique identité user-assigned est utilisée
par défaut ; si plusieurs identités user-assigned existent sans identité
système, un sélecteur explicite est obligatoire (`400` sinon). Une identité
absente est refusée proprement.

Le test E2E `internal/server/msal_e2e_test.go` (`TestMSALPythonManagedIdentityEndToEnd`)
installe et exécute le vrai SDK **MSAL Python** (`msal.ManagedIdentityClient`)
dans la CI GitHub sur un même pod avec une identité système et deux identités
user-assigned, en sélectionnant chacune par `client_id` ; les exemples
Python/Node restent également vérifiés par la CI statique.

## Formes de jetons MSI

Le sidecar accepte GET/POST, `Metadata: true` ou `X-IDENTITY-HEADER`,
`api-version`, `resource` ou `scope`, et `client_id` (ou `clientid` pour la
source Machine Learning) / `object_id` / `msi_res_id` (ou `mi_res_id` pour la
source App Service/MSAL). La réponse
contient `access_token`, `token_type`, `expires_in`, `expires_on`, `not_before`,
`ext_expires_in`, `resource` et `client_id`. Une identité absente ou un
sélecteur non concordant renvoie une erreur propre sans exposer de secret.

## Sécurité, révocation et moindre privilège

- **Modèle multi-identités compatible Azure** : un pod peut porter son
  identité système et plusieurs identités user-assigned, toutes disponibles
  via le sidecar. Comme sur Azure, une application compromise dans le pod
  pourrait demander un jeton pour chacune des identités qui lui sont
  rattachées : garder les rattachements minimaux, créer des ressources/pods
  distincts pour les charges qui ne doivent pas partager d'identités, et
  surveiller les émissions de jetons.
- **Moindre privilège RBAC imposé** : l'attribution, directe, via un groupe ou
  un rôle personnalisé, d'une permission sensible (`rbac/manage`,
  `providers/manage`, `serviceprincipals/manage`, `settings/manage`,
  `backups/manage`, `secrets/reveal`, `resources/delete`, `locks/manage`) à une
  identité managée est refusée en `422` ; le contrôle est également appliqué à l'exécution. Les rôles `reader`
  et les rôles personnalisés sans ces permissions restent autorisés. Les usages
  workload documentés restent possibles via un rôle personnalisé à moindre
  privilège : `vault/*` (dont `vault/reveal`) pour consommer KeyVault avec le
  SDK via MSI, et `credentials/issue` pour les credentials SQL courts via MSI.
  Les rôles intégrés `contributor`/`operator` restent refusés car ils combinent
  d'autres permissions interdites.
- **Révocation immédiate en ligne** : chaque jeton MSI est enregistré haché dans
  le magasin de jetons ; tous les endpoints MiniCloud vérifient sa présence et
  son état de révocation à chaque requête. `POST /identity/{tenantUid}/v1/revoke`
  révoque un JWT MSI immédiatement, et `POST /identity/{tenantUid}/v1/introspect`
  renvoie `active: false` immédiatement. Les validateurs JWT **hors ligne**
  doivent utiliser l'introspection ou accepter un délai borné par la durée de
  vie courte des jetons (5 minutes par défaut) ; un service qui vérifie
  seulement la signature et `exp` ne peut pas connaître une révocation avant
  expiration.
- **Aucun secret longue durée** dans le conteneur applicatif : le certificat MSI
  est monté uniquement dans le sidecar.
- Les assertions `private_key_jwt` sont limitées à 10 minutes et leur `jti`
  est mis en cache pour empêcher le rejeu.
- Les tests de compatibilité sont des tests Go wire-level complétés par le test
  E2E CI avec le SDK MSAL Python réel.

## Identité fédérée (Workload Identity)

En plus du sidecar MSI, une identité **user-assigned** peut porter des
**credentials fédérés** (`federatedIdentityCredentials`, exposés par
`GET|POST|DELETE /api/v1/tenants/{tenantUid}/userAssignedIdentities/{ref}/federatedIdentityCredentials`).
Chaque credential déclare un `issuer`, un `subject` et une liste `audiences` ;
il autorise l'échange d'une assertion OIDC courte (le *subject token* émis par
un IdP de workload, par exemple un cluster Kubernetes, un CI OIDC ou un
fédérateur tiers) contre un jeton MiniCloud, sans secret de longue durée.
L'échange est l'équivalent du `WorkloadIdentityCredential` / de l'échange
`client_assertion` OAuth 2.0 :

- l'appelant présente `client_assertion_type=
  urn:ietf:params:oauth:client-assertion-type:jwt-bearer` et le subject token
  en `client_assertion` sur `POST /identity/{tenantUid}/v1/token`
  (`client_credentials`) ;
- MiniCloud vérifie `issuer`, `subject` et l'une des `audiences` déclarées
  contre le credential fédéré de l'identité, la signature/validité du subject
  token et l'état du principal ;
- en cas d'échec, l'échange est refusé (`401 invalid_client`) sans exposer le
  subject token ni aucun secret.

L'attribution d'un credential fédéré reste soumise au RBAC (les permissions
d'administration de l'identité sont requises) et les identités managées
restent soumises aux restrictions de moindre privilège (permissions sensibles
refusées, y compris via les groupes). Les jetons émis sont enregistrés hachés
pour révocation/introspection immédiates, comme les jetons MSI.

## Scopes et surfaces data plane exposées

- Les jetons MSI/SPN émis par MiniCloud Identity peuvent être présentés avec un
  scope compatible (`https://vault.azure.net/.default`, `https://storage.azure.com/.default`,
  `https://ossrdbms-aad.database.windows.net/.default`, etc.) ; `internal/cloudcompat`
  mappe le scope vers le service MiniCloud et les permissions RBAC, sans remplacer le
  RBAC.
- Sont montés dans `internal/server/server.go` : le data plane Key Vault
  (`/api/v1/keyvault/{vault}/secrets|keys|certificates`, dépôt KeyVault unifié
  chiffré via `secrets.Service`, inventaire `/api/v1/tenants/{tenant}/keyvault/vaults`,
  routage hostname `*.vault.*`), Blob REST (`/api/v1/storage/objects/...`,
  backend MinIO ou injecté), lecture de ressources `GET/HEAD`, les endpoints de
  validation de jeton SQL/cache (`POST /api/v1/sql/token` et
  `/api/v1/cache/token`), Messaging/Event Streams HTTP
  (`/api/v1/messaging/...`) et DNS management (`/api/v1/dns/zones/...`).
- Messaging, DNS et Blob exigent des adaptateurs injectés ou configurés (broker/admin
  Messaging, `DNSBackend`, backend MinIO/objet) ; sans eux, les routes répondent
  `503 ServiceUnavailable`. Il n'y a pas de listener AMQP 1.0/CBS wire ni de listener
  proxy réseau SQL/cache monté par défaut. Voir
  `docs/compatibility/cloud-sdk-matrix.md` et
  `docs/operations/cloud-compat-surfaces.md` pour les limites exactes.

## Console Message Broker

Les comptes console ActiveMQ Artemis du service **MiniCloud Message Broker**
sont des comptes utilisateur MiniCloud actifs : le mot de passe est généré par
le control plane, chiffré dans KeyVault et révélé/roté dans le portail. Ils ne
sont pas des identités MSI/MSAL et ne doivent pas être confondus avec les
jetons courts émis par le sidecar MSI pour les workloads ; les jetons de
service principal n'ont pas accès à ces comptes personnels.
