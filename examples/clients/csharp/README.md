# Client API MiniCloud — C# / .NET 8+

Exemple console .NET 8 avec `HttpClient` et `System.Text.Json`.

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

dotnet run --project MiniCloudClient.csproj
```

Le code échange les credentials via `POST /api/v1/auth/token`, vérifie le
principal via `/api/v1/me`, puis interroge les projets du tenant et le
catalogue.
