# Services partagés MiniCloud

Les services partagés sont activés au niveau plateforme et accessibles aux utilisateurs
des tenants sans déployer une ressource par souscription. Les droits effectifs sont
exposés par :

```http
GET /api/v1/tenants/{tenant}/shared-services/access
```

avec les booléens `canUse` (chat/drive), `canCreate` (meet), `canConnect` et
`canManageOwn` (VPN). Le portail et la CLI (`minicloud platform access`) affichent ces
droits.

## Comptes automatiques (Chat, Meet, Drive, VPN)

- Endpoint : `GET /api/v1/tenants/{tenant}/shared-services/{service}/accounts`
  (`service` ∈ `chat`, `meet`, `drive`, `vpn`).
- La liste est en lecture seule et ne contient jamais de secret ni de clé privée.
- Permission : `settings/read` pour lister le registre ; les droits d'usage par service
  restent contrôlés par les actions `shared/*`.
- CLI : `minicloud platform shared-accounts [--service chat|meet|drive|vpn]`.
- Terraform : data sources `minicloud_shared_service_accounts` et
  `minicloud_shared_service_access`.
- Limitations : il n'existe pas de route API de création, mise à jour, désactivation
  ou réconciliation manuelle d'un compte ; ces comptes suivent le cycle de vie des
  utilisateurs.

## MiniCloud Chat

- Backend interne : Snikket/Prosody.
- Permission RBAC : `shared/chat/use`.
- Administrable via l'API des comptes partagés, la CLI, le portail (écran Services
  MiniCloud) et Terraform (data sources comptes/accès).

## MiniCloud Meet

- Backend interne : Jitsi Meet (Prosody, Jicofo, JVB, web).
- Permission RBAC : `shared/meet/create`.
- Endpoints :
  - `POST /api/v1/tenants/{tenant}/shared-services/meet/meetings` (titre, lobby,
    mot de passe optionnel, durée 5 à 480 min, participants max selon configuration)
  - `GET /api/v1/tenants/{tenant}/shared-services/meet/meetings`
- La création renvoie le lien invité ; lorsque l'adaptateur Meet est configuré, la
  réponse contient aussi le JWT/lien modérateur et la limite de participants. Ces
  secrets ne sont jamais listés par `GET .../meetings`.
- Configuration serveur : adaptateur injecté ou variables `MINICLOUD_MEET_BACKEND_URL`,
  `MINICLOUD_MEET_JWT_SECRET`, `MINICLOUD_MEET_DOMAIN`, `MINICLOUD_MEET_PUBLIC_URL`,
  `MINICLOUD_MEET_JOIN_BASE_URL`, `MINICLOUD_MEET_MAX_PARTICIPANTS`,
  `MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS`, `MINICLOUD_INTERNAL_DOMAIN`.
- Surfaces : CLI `minicloud platform meet list|create`, portail **Plateforme → Services
  MiniCloud → MiniCloud Meet**, Terraform data source `minicloud_meet_meetings` (sans
  mot de passe).
- Limites : pas de route `GET`/`DELETE /shared-services/meet/meetings/{uid}` ; pas de
  ressource Terraform de réunion complète ni de révocation de réunion depuis le
  portail ; le portail n'affiche pas encore le JWT modérateur. Homelab : une instance
  JVB, pas de HA multi-nœuds, pas d'enregistrement/transcription par défaut,
  UDP/10000 ou TURN/TCP 443.

## MiniCloud Drive

- Backend interne : Sync-in.
- Permission RBAC : `shared/drive/use`.
- Les ressources `storage/drive` restent disponibles pour les drives dédiés.

## MiniCloud VPN self-service

- Service partagé WireGuard ; permission RBAC : `shared/vpn/connect`.
- Routes (montées paresseusement par les handlers shared-services ; elles ne figurent
  pas encore dans `/api/v1/openapi.json`) :
  - `GET /api/v1/tenants/{tenant}/shared-services/vpn/peers` : liste des pairs de
    l'utilisateur courant, sans clé privée ni configuration ;
  - `POST /api/v1/tenants/{tenant}/shared-services/vpn/peers` : crée un pair et renvoie
    `config` + `privateKey` une seule fois ;
  - `GET /api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}/config` (alias
    `GET .../shared-services/vpn/config/{peer}`) : renvoie la configuration du pair
    depuis le cache mémoire du serveur ;
  - `DELETE /api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}` : révoque le
    pair.
- Chaque utilisateur ne voit, ne configure et ne révoque que ses propres pairs ; un
  pair d'un autre utilisateur répond `404`. La configuration et la clé privée ne
  figurent jamais dans l'audit, les logs ou les listes.
- Configuration serveur : adaptateur injecté ou `MINICLOUD_VPN_BACKEND_URL`,
  `MINICLOUD_VPN_ENDPOINT`, `MINICLOUD_VPN_SERVER_PUBLIC_KEY`, `MINICLOUD_VPN_DNS`,
  `MINICLOUD_VPN_ALLOWED_IPS`, `MINICLOUD_VPN_MAX_PEERS`,
  `MINICLOUD_VPN_KEEPALIVE`. Sans configuration, les routes peers répondent `503
  shared_service_unavailable`.
- Surfaces : CLI `minicloud platform vpn status`, `platform vpn peers
  list|create|config|revoke`, `platform shared-accounts --service vpn`, portail
  **Plateforme → Services MiniCloud → MiniCloud VPN** (état, pairs, configuration,
  révocation), Terraform `minicloud_vpn_peer` et data source `minicloud_vpn_peers`.
- Limite importante : la configuration d'un pair n'est servie que depuis le cache
  mémoire du serveur après sa création ; après un redémarrage, `GET .../config` peut
  renvoyer `404 config_unavailable` tant que le pair n'a pas été recréé.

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
curl -fsS -H "Authorization: Bearer $TOKEN" \
  https://cloud.example/api/v1/tenants/acme/shared-services/vpn/peers
```
