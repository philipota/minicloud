# MiniCloud Platform Completion — Design

**Date:** 2026-12-30
**Status:** Approved by explicit user instruction to prepare plan and start without stopping.

## Intent

Compléter la plateforme MiniCloud/homelab pour qu'elle soit réellement utilisable :
portail réactif et complet (VPN visible), Chat XMPP et Meet Jitsi fonctionnels,
fédération Notify/Gotify/ntfy avec MiniCloud Identity, et édition Euro-Office/Draw.io
dans le Drive.

## Constraints

- Aucun secret/password/jeton affiché ou commité.
- Compatibilité rétroactive des API/CLI/provider OpenTofu.
- Drive existant et données utilisateurs préservés (updates in-place).
- Gotify conserve l'admin local `minicloud` et son application de service ;
  ntfy conserve `homelab` et son jeton de service.
- Toute intégration est vérifiée par tests unitaires + E2E live avec nettoyage.

## Decisions

### 1. Portail et VPN
- Pagination opt-in côté API (`limit`/`cursor`/`offset` + métadonnées) sans
  changer le comportement sans paramètres.
- Chargement du portail par bootstrap minimal puis requêtes parallèles/lazy par
  route, cache/déduplication court, debounce des recherches.
- VPN dispose d'une route `/vpn`, d'une entrée sidebar et d'un écran dédié ;
  l'UI distingue clairement les comptes utilisateur des service principals.

### 2. Drive : Euro-Office + Draw.io
- Sync-in est configuré via `SYNCIN_SERVER_PUBLICURL` et
  `SYNCIN_APPLICATIONS_FILES_EDITORS_{EUROOFFICE,DRAWIO}_*`.
- Euro-Office est exposé sur `eurooffice.homelab.ar-philipot.fr` (profil edge
  streaming, JWT secret KeyVault, stockage dédié, exception root/capabilities
  encapsulée dans un provider dédié si retenu).
- Draw.io est un `container-app` non-root sur `drawio.homelab.ar-philipot.fr`
  (profil edge service).
- Les deux hôtes publics sont ajoutés au Drive via `editors` (update in-place),
  la CSP Sync-in est générée automatiquement à partir des `externalServer`.

### 3. Fédération Notify/Gotify/ntfy
- Gotify 3.2.0 utilise son OIDC natif (application OIDC MiniCloud dédiée,
  auto-registration, mapping groupes `admins` → admin).
- ntfy 2.14.0 n'a pas d'OIDC : adaptateur MiniCloud de comptes/ACL/topics et
  jetons personnels, avec secrets chiffrés et suppression = révocation.
- Notify natif est identitaire : canaux sanitisés, destinataire/audience,
  inbox/filtrage et API self-service protégée RBAC/audit.

### 4. Chat XMPP
- Backend embarqué calqué sur `vpnbackend` : pod plateforme avec shim Go et
  **serveur officiel Snikket** (`snikket/snikket-server` + `snikket/snikket-web-portal`,
  modules Prosody Snikket, API admin/invitations interne 5280) ; le portail web
  Snikket et les clients natifs sont exposés via `https://chat.minicloud.ar-philipot.fr`
  (plus `groups.chat...` et `share.chat...` pour les MUC/partage Snikket).
- **App Android Snikket** : accès XMPP c2s public en TLS direct sur le port
  5223 (XEP-0368), certificat public ACME de `chat.minicloud.ar-philipot.fr`
  terminé par Corvus puis forwardé vers le c2s interne Snikket, DNS SRV
  `_xmpps-client._tcp.chat.minicloud.ar-philipot.fr -> 0 1 5223 chat.minicloud.ar-philipot.fr`,
  NAT/pare-feu TCP 5223. Les credentials applicatifs renvoient JID, serveur,
  port 5223, TLS direct, URL portail/WebSocket réelles et mot de passe unique/rotation.
- Comptes auto-provisionnés via le flux officiel Snikket (invitation compte +
  `/register_api/register`, puis gestion `/admin_api/users` et reset invite) ;
  JID canonique séparé de l'identifiant externe ; mot de passe applicatif
  généré/rotationné et remis une seule fois via API authentifiée.

### 5. Meet Jitsi
- Pod plateforme Jitsi (web, prosody, jicofo, jvb) + shim Go persistant pour
  comptes/politiques/révocations, JWT HS256 partagé, route publique
  `https://meet.minicloud.ar-philipot.fr`, port JVB UDP 10000 documenté/NAT.
- Politique de salle (lobby, mot de passe, quota, expiration, révocation)
  appliquée côté Prosody/Jitsi via module dédié ou contrôle équivalent.

## Non-goals

- Pas de TURN Jitsi dédié en v1 (fallback UDP 10000), pas de fédération S2S XMPP
  5269 en v1 (accès client c2s 5223 TLS direct pour Snikket Android + WSS web).
- Pas de refonte complète du portail au-delà de la performance, pagination et
  des surfaces demandées.
