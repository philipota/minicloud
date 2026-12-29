# MiniCloud Platform Completion — Design

**Date:** 2026-12-30
**Status:** Approved by explicit user instruction to prepare plan and start without stopping.

## Intent

Compléter la plateforme MiniCloud/homelab pour qu'elle soit réellement utilisable :
portail réactif et complet (VPN visible), Chat XMPP et Meet Jitsi fonctionnels,
fédération Notify/Gotify/ntfy avec MiniCloud Identity, et édition OnlyOffice/Draw.io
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

### 2. Drive : OnlyOffice + Draw.io
- Sync-in est configuré via `SYNCIN_SERVER_PUBLICURL` et
  `SYNCIN_APPLICATIONS_FILES_EDITORS_{ONLYOFFICE,DRAWIO}_*`.
- OnlyOffice est exposé sur `onlyoffice.homelab.ar-philipot.fr` (profil edge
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
- Backend embarqué calqué sur `vpnbackend` : pod plateforme avec shim Go,
  Prosody (auth HTTP via shim) et client Converse ; connexion publique via
  `https://chat.minicloud.ar-philipot.fr` (WebSocket/BOSH, pas de 5222/5269 en v1).
- JID canonique séparé de l'identifiant externe ; mot de passe applicatif
  généré/rotationné et remis une seule fois via API authentifiée.

### 5. Meet Jitsi
- Pod plateforme Jitsi (web, prosody, jicofo, jvb) + shim Go persistant pour
  comptes/politiques/révocations, JWT HS256 partagé, route publique
  `https://meet.minicloud.ar-philipot.fr`, port JVB UDP 10000 documenté/NAT.
- Politique de salle (lobby, mot de passe, quota, expiration, révocation)
  appliquée côté Prosody/Jitsi via module dédié ou contrôle équivalent.

## Non-goals

- Pas de TURN Jitsi dédié en v1 (fallback UDP 10000), pas d'accès XMPP natif
  5222/5269 en v1.
- Pas de refonte complète du portail au-delà de la performance, pagination et
  des surfaces demandées.
