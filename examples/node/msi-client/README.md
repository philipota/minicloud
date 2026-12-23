# MiniCloud MSI — exemple Node

Client minimal utilisant l'endpoint local du sidecar MSI
(`IDENTITY_ENDPOINT`/`MSI_ENDPOINT`) avec `api-version`, `scope` et
`client_id` optionnel (`MINICLOUD_CLIENT_ID`) pour sélectionner une identité
user-assigned parmi celles attachées au pod (sans sélecteur, l'identité système
est utilisée par défaut). Le sidecar fournit aussi
`AZURE_POD_IDENTITY_AUTHORITY_HOST`, attendue par MSAL pour le fallback
IMDS/VM. Aucun secret n'est stocké dans l'application et l'exemple n'a aucune
variable à définir lui-même.

```bash
node client.mjs
```
