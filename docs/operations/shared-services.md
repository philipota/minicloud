# Services partagés MiniCloud

Les services partagés sont activés au niveau plateforme et accessibles aux utilisateurs
des tenants sans déployer une ressource par souscription.

## MiniCloud Chat

- Backend interne : Snikket/Prosody.
- Compte utilisateur créé automatiquement dans le registre `SharedServiceAccount`.
- Permission RBAC : `shared/chat/use`.
- Identifiant externe déterministe et isolé par tenant ; désactivation/suppression
  utilisateur propagée.

## MiniCloud Meet

- Backend interne : Jitsi Meet (Prosody, Jicofo, JVB, web).
- Permission RBAC : `shared/meet/create`.
- Seuls les utilisateurs actifs autorisés créent une réunion ; les invités rejoignent via
  le lien partagé avec lobby/mot de passe/modération.
- Endpoints :
  - `POST /api/v1/tenants/{tenant}/shared-services/meet/meetings`
  - `GET /api/v1/tenants/{tenant}/shared-services/meet/meetings`
- Le portail permet de créer une réunion et de copier le lien invité depuis
  **Plateforme → Services MiniCloud → MiniCloud Meet**.
- Limites homelab : une instance JVB, pas de HA multi-nœuds, pas d'enregistrement ni de
  transcription par défaut, quotas de réunions/participants, UDP/10000 ou TURN/TCP 443.

## MiniCloud Drive

- Backend interne : Sync-in.
- Compte et espace personnel automatiques ; permission RBAC : `shared/drive/use`.
- Les ressources `storage/drive` restent disponibles pour les drives dédiés.

## MiniCloud VPN

- Service partagé WireGuard ; permission RBAC : `shared/vpn/connect`.
- Un utilisateur autorisé configure ses propres accès sans rôle administrateur ; il ne
  peut ni lister ni révoquer les accès des autres.
- Les clés privées sont livrées uniquement par une réponse TLS autorisée ou KeyVault,
  jamais dans l'audit, les logs ou les listes non sensibles.
- L'API expose les droits effectifs via
  `GET /api/v1/tenants/{tenant}/shared-services/access` ; le portail signale l'accès
  autorisé ou la permission requise.

## Permissions et administration

Actions RBAC spécifiques au scope tenant :

- `shared/chat/use`
- `shared/meet/create`
- `shared/drive/use`
- `shared/vpn/connect`

Elles sont accordées aux rôles intégrés `owner`/`contributor`/`operator` et peuvent être
attribuées sélectivement via un rôle personnalisé ou un groupe.

Vérifications utiles :

```bash
go test ./internal/server -run 'TestShared'
curl -fsS -H "Authorization: Bearer $TOKEN" \
  https://cloud.example/api/v1/tenants/acme/shared-services/access
```
