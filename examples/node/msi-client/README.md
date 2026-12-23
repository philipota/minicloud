# MiniCloud MSI — exemple Node

Client minimal utilisant l'endpoint local du sidecar MSI
(`IDENTITY_ENDPOINT`/`MSI_ENDPOINT`) avec `api-version`, `scope` et
`client_id` optionnel (`MINICLOUD_CLIENT_ID`). Aucun secret n'est stocké dans
l'application et aucune variable préfixée par un nom de fournisseur cloud n'est requise.

```bash
node client.mjs
```
