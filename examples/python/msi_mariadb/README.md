# MiniCloud Managed Identity — exemple Python

Cet exemple utilise `azure-identity.ManagedIdentityCredential` dans un pod
MiniCloud. Le sidecar MSI local expose `IDENTITY_ENDPOINT` / `MSI_ENDPOINT`
et détient seul le certificat court de l'identité ; le conteneur applicatif ne
voit jamais de clé privée ni de secret longue durée.

## Variables fournies par le pod

- `IDENTITY_ENDPOINT` / `MSI_ENDPOINT` — endpoint local du sidecar ;
- `IDENTITY_HEADER` / `MSI_SECRET` — en-tête d'authentification du sidecar ;
- `REQUESTS_CA_BUNDLE` (et `SSL_CERT_FILE`) — bundle de confiance de la PKI interne ;
- optionnel : `MINICLOUD_CLIENT_ID` pour sélectionner une identité user-assigned.

Aucune variable d'environnement `AZURE_*` n'est requise par cet exemple : le
client `ManagedIdentityCredential` reçoit `client_id` explicitement et le
sidecar est découvert via `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` (ou
`MSI_ENDPOINT`/`MSI_SECRET`). L'alias standard `AZURE_POD_IDENTITY_AUTHORITY_HOST`
reste injecté par le runtime pour les SDK qui l'exigent, mais l'exemple ne
l'utilise pas.

## Exécution

```bash
pip install -r requirements.txt
python app.py
```

L'exemple demande un jeton court `api://minicloud/.default` puis appelle
l'API MiniCloud en TLS vérifié. Il ne contient aucun secret et ne nécessite
aucune variable de mot de passe. La connexion MariaDB sans secret durable
utilisera le broker de credentials courts décrit dans la spécification.
