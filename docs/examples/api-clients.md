# Exemples clients API — Python, Java, C#, Go, TypeScript

Cette page montre comment appeler l'API MiniCloud depuis les cinq langages
demandés. Les exemples complets et exécutables se trouvent dans
[`examples/clients/`](https://github.com/philipota/minicloud/tree/main/examples/clients).

Tous les exemples suivent le même scénario :

1. obtention d'un jeton auprès de `POST /api/v1/auth/token` avec un service
   principal ;
2. appel de `GET /api/v1/me` pour identifier le principal ;
3. lecture des projets du tenant et du catalogue.

## Configuration commune

Créez un service principal via l'API/CLI/OpenTofu, ou réutilisez le service
principal `bootstrap-admin` créé par `POST /api/v1/setup` (secret affiché une
seule fois). Exportez les variables **sans les mettre dans un script versionné** :

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"
```

!!! tip "Dans un pod MiniCloud"
    Pour une application déployée dans un pod, n'utilisez pas de secret de
    service principal : attachez une identité managée et consommez le sidecar
    local. Voir [MSAL et identité](../compatibility/msal-cloud-identity.md),
    [exemple Python MSI](https://github.com/philipota/minicloud/tree/main/examples/python/msi_mariadb)
    et [exemple Node MSI](https://github.com/philipota/minicloud/tree/main/examples/node/msi-client).

## Python

Source complète : [`examples/clients/python/client.py`](https://github.com/philipota/minicloud/blob/main/examples/clients/python/client.py).
Aucune dépendance externe (bibliothèque standard).

```python
import json, os, urllib.request

base = os.environ.get("MINICLOUD_URL", "http://127.0.0.1:8443").rstrip("/")
req = urllib.request.Request(
    base + "/api/v1/auth/token",
    data=json.dumps({
        "clientId": os.environ["MINICLOUD_CLIENT_ID"],
        "clientSecret": os.environ["MINICLOUD_CLIENT_SECRET"],
    }).encode(),
    headers={"Content-Type": "application/json"},
    method="POST",
)
with urllib.request.urlopen(req, timeout=15) as res:
    token = json.load(res)["access_token"]

me_req = urllib.request.Request(
    base + "/api/v1/me",
    headers={"Authorization": "Bearer " + token},
)
with urllib.request.urlopen(me_req, timeout=15) as res:
    print(json.dumps(json.load(res), indent=2))
```

```bash
python3 examples/clients/python/client.py
```

## Java

Sources : [`examples/clients/java/`](https://github.com/philipota/minicloud/tree/main/examples/clients/java)
(Maven, JDK 17+, `java.net.http` + Jackson).

```java
var http = HttpClient.newHttpClient();
var authBody = MAPPER.writeValueAsString(Map.of(
        "clientId", System.getenv("MINICLOUD_CLIENT_ID"),
        "clientSecret", System.getenv("MINICLOUD_CLIENT_SECRET")));
var authReq = HttpRequest.newBuilder(URI.create(base + "/api/v1/auth/token"))
        .header("Content-Type", "application/json")
        .POST(HttpRequest.BodyPublishers.ofString(authBody))
        .build();
var token = MAPPER.readTree(http.send(authReq, HttpResponse.BodyHandlers.ofString()).body())
        .path("access_token").asText();

var meReq = HttpRequest.newBuilder(URI.create(base + "/api/v1/me"))
        .header("Authorization", "Bearer " + token)
        .GET()
        .build();
System.out.println(http.send(meReq, HttpResponse.BodyHandlers.ofString()).body());
```

```bash
cd examples/clients/java
mvn -q compile exec:java
```

## C# / .NET

Sources : [`examples/clients/csharp/`](https://github.com/philipota/minicloud/tree/main/examples/clients/csharp)
(.NET 8+, `HttpClient` + `System.Text.Json`).

```csharp
using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(15) };
var authBody = JsonSerializer.Serialize(new Dictionary<string, string>
{
    ["clientId"] = Environment.GetEnvironmentVariable("MINICLOUD_CLIENT_ID")!,
    ["clientSecret"] = Environment.GetEnvironmentVariable("MINICLOUD_CLIENT_SECRET")!,
});
using var authReq = new HttpRequestMessage(HttpMethod.Post, $"{baseUrl}/api/v1/auth/token")
{
    Content = new StringContent(authBody, Encoding.UTF8, "application/json"),
};
var tokenJson = JsonNode.Parse(await (await http.SendAsync(authReq)).Content.ReadAsStringAsync())!;
var accessToken = tokenJson["access_token"]!.GetValue<string>();

using var meReq = new HttpRequestMessage(HttpMethod.Get, $"{baseUrl}/api/v1/me");
meReq.Headers.Authorization = new AuthenticationHeaderValue("Bearer", accessToken);
Console.WriteLine(await (await http.SendAsync(meReq)).Content.ReadAsStringAsync());
```

```bash
cd examples/clients/csharp
dotnet run --project MiniCloudClient.csproj
```

## Go

Source complète : [`examples/clients/go/main.go`](https://github.com/philipota/minicloud/blob/main/examples/clients/go/main.go)
(bibliothèque standard uniquement).

```go
payload, _ := json.Marshal(map[string]string{
	"clientId":     os.Getenv("MINICLOUD_CLIENT_ID"),
	"clientSecret": os.Getenv("MINICLOUD_CLIENT_SECRET"),
})
resp, err := http.Post(baseURL+"/api/v1/auth/token", "application/json", bytes.NewReader(payload))
if err != nil {
	log.Fatal(err)
}
defer resp.Body.Close()
var token struct {
	AccessToken string `json:"access_token"`
}
_ = json.NewDecoder(resp.Body).Decode(&token)

req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/me", nil)
req.Header.Set("Authorization", "Bearer "+token.AccessToken)
meResp, err := http.DefaultClient.Do(req)
if err != nil {
	log.Fatal(err)
}
defer meResp.Body.Close()
```

```bash
go run ./examples/clients/go
```

Pour un client OIDC complet en Go (PKCE, refresh, userinfo, révocation,
introspection), utilisez [`sdk/go/minicloudauth`](https://github.com/philipota/minicloud/tree/main/sdk/go/minicloudauth).

## TypeScript

Source complète : [`examples/clients/typescript/client.ts`](https://github.com/philipota/minicloud/blob/main/examples/clients/typescript/client.ts)
(Node 22+, `fetch` natif).

```typescript
interface TokenResponse {
  access_token: string;
}

const baseUrl = (process.env.MINICLOUD_URL ?? "http://127.0.0.1:8443").replace(/\/+$/, "");
const tokenResponse = await fetch(`${baseUrl}/api/v1/auth/token`, {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({
    clientId: process.env.MINICLOUD_CLIENT_ID,
    clientSecret: process.env.MINICLOUD_CLIENT_SECRET,
  }),
});
const token = (await tokenResponse.json()) as TokenResponse;

const meResponse = await fetch(`${baseUrl}/api/v1/me`, {
  headers: { Authorization: `Bearer ${token.access_token}` },
});
console.log(await meResponse.json());
```

```bash
cd examples/clients/typescript
npm run dev
```

## Erreurs et bonnes pratiques

- Les erreurs API ont la forme `{"error":{"code":"...","message":"..."}}` ;
  ne logguez jamais le jeton d'accès ni le secret client.
- Utilisez HTTPS et vérifiez le certificat (bundle PKI MiniCloud dans un pod
  ou sur l'hôte) en dehors du développement local.
- Stockez les secrets dans un gestionnaire de secrets ou l'environnement, pas
  dans le code, les images ou les fichiers versionnés.
- Limitez les rôles RBAC du service principal au strict nécessaire et
  rotationnez le secret (`POST .../applications/{clientId}/secret` pour une
  application OIDC ou recréation/rotation selon le type de principal).
- Le contrat complet et les routes disponibles sont exposés par
  `GET /api/v1/openapi.json` ou `GET /api/v1/openapi.yaml` ; la documentation
  interactive est servie par `GET /api/docs`.
