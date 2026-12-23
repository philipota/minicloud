# Client API MiniCloud — Python

Exemple sans dépendance externe (bibliothèque standard Python 3.10+).

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

python3 client.py
```

Le script échange `clientId`/`clientSecret` contre un jeton via
`POST /api/v1/auth/token`, appelle `/api/v1/me`, liste les projets du tenant et
compte les types du catalogue. Le jeton et le secret ne sont jamais journalisés.
