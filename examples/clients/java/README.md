# Client API MiniCloud — Java 17+

Exemple Maven avec `java.net.http.HttpClient` et Jackson.

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

mvn -q compile exec:java
```

Le secret est lu depuis l'environnement et n'est jamais imprimé. Le résumé
JSON affiché contient le principal authentifié, les noms des projets et le
nombre d'entrées du catalogue.
