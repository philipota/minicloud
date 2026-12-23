# Client API MiniCloud — Go

Exemple avec la bibliothèque standard Go (1.22+).

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

go run ./main.go
```

Depuis la racine du dépôt, `go run ./examples/clients/go` fonctionne aussi.
Le programme affiche un résumé JSON du principal, des projets et du catalogue.
Pour un client OIDC plus complet (PKCE, refresh, userinfo, révocation,
introspection), utilisez `sdk/go/minicloudauth`.
