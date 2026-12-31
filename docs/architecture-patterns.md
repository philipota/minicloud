# Patrons d'intégration et schémas ops/dev

Cette page rassemble les schémas de référence de la plateforme MiniCloud pour
les **opérations** et les **développeurs** : architecture globale et flux
d'une requête, identité par groupes et rôles applicatifs, comptes partagés et
`directory-sync`, KeyVault unifié et projection `secret-sync`, puis patrons
d'intégration par service (Chat, Meet, Drive, Git, Notify, Broker, VPN,
DBStudio).

Les schémas sont écrits en **Mermaid** (rendu natif MkDocs Material, thème
clair et sombre) et complétés par les SVG existants de `docs/assets/diagrams/`.
Ils décrivent uniquement des noms d'endpoints, de rôles et de flux : **aucune
valeur secrète, clé privée ou jeton réel n'y figure**.

## Légende de lecture

| Couleur / forme | Signification |
| --- | --- |
| Bleu / teal | point d'entrée, identité ou plan de contrôle MiniCloud |
| Vert | ressource ou service autorisé / cible saine |
| Orange | job asynchrone, projection ou étape de réconciliation |
| Rouge | refus, révocation, audit ou contrôle de sécurité |
| Cylindre | stockage persistant (base, KeyVault, registre) |

## 1. Architecture globale et flux d'une requête

### 1.1 Vue d'ensemble

```mermaid
flowchart LR
  U["Utilisateur · navigateur<br/>ou client CLI/API"] --> C["Corvus Edge public<br/>TLS ACME · WAF · rate limit"]
  C --> I["Ingress TLS partagé<br/>routage hôtes public/privé"]
  I --> P["Portail SvelteKit embarqué"]
  I --> API["minicloudd · API REST<br/>auth · RBAC · audit"]
  I --> ID["MiniCloud Identity<br/>OIDC · MFA · sessions"]
  I --> S["Services partagés<br/>Chat · Meet · Drive · Git · Notify · VPN · Broker · DBStudio"]

  API --> CP["Control plane<br/>catalogue · providers · contrôleur"]
  ID --> CP
  CP --> DB[("Base Ent<br/>SQLite / MariaDB / PostgreSQL")]
  CP --> KV["KeyVault unifié<br/>plateforme · ressources · interne"]
  CP --> RT["Runtime local-systemd-podman<br/>pods · sidecars MSI/TLS/secret-sync"]
  RT --> R["Ressources de souscription<br/>SQL · S3 · Drive · Git · Broker · VPN · Web"]
  KV -. "projection secret-sync<br/>sans valeur dans l'audit" .-> RT

  C -. "cible technique" .-> I
  S --> ID
  S --> KV
  CP --> AUD["Audit & opérations<br/>sans secret"]

  classDef edge fill:#0f766e,stroke:#115e59,color:#ffffff;
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef job fill:#b45309,stroke:#92400e,color:#ffffff;
  classDef data fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class C,I edge;
  class P,API,ID,CP cp;
  class DB,KV data;
  class RT,S job;
  class AUD sec;
```

Diagrammes SVG existants à consulter en complément :
[composants](assets/diagrams/architecture-components.svg),
[flux de requête](assets/diagrams/request-flow.svg),
[modèle de domaine](assets/diagrams/domain-model.svg) et
[runtime des workloads](assets/diagrams/workload-runtime.svg).

### 1.2 Séquence d'une requête authentifiée

```mermaid
sequenceDiagram
  autonumber
  participant Client as Utilisateur / CLI
  participant Corvus as Corvus Edge
  participant Ingress as Ingress TLS
  participant API as API minicloudd
  participant Auth as Auth + RBAC
  participant Store as Base / Provider
  participant Ctrl as Contrôleur
  participant Pod as Runtime / Pod

  Client->>Corvus: HTTPS + jeton Bearer ou session
  Corvus->>Ingress: requête filtrée TCP/TLS
  Ingress->>API: route hôte /api ou portail
  API->>Auth: vérifier jeton, scope, révocation
  Auth->>Auth: résoudre groupes → rôles → permissions
  alt permission absente
    Auth-->>Client: 403 / access_denied audité
  else autorisé
    Auth-->>API: principal + portée tenant/projet
    API->>Store: écrire l'état désiré (validation)
    Store-->>API: opération asynchrone créée
    API-->>Client: 202 Accepted + uid d'opération
    Ctrl->>Store: réconcilier les opérations en attente
    Ctrl->>Pod: appliquer le workload / secret projeté
    Client->>API: GET /operations/{uid}
    API-->>Client: statut terminal (Succeeded / Failed)
  end
```

## 2. Identité, groupes, rôles plateforme et rôles applicatifs

Le **groupe est la seule unité d'affectation** : un groupe porte des
attributions RBAC plateforme (permissions) et des mappings vers des rôles
applicatifs. Un utilisateur cumule les attributions de tous ses groupes
effectifs (groupes locaux, claims OIDC et groupes imbriqués).

```mermaid
flowchart LR
  U["Utilisateur<br/>homelab-user ou compte standard"] --> G1["Groupe admins"]
  U --> G2["Groupe chat-users"]
  U --> G3["Groupe git-users"]

  G1 --> R1["Rôle plateforme owner<br/>toutes permissions · admin global"]
  G2 --> R2["Rôle personnalisé<br/>shared/chat/use"]
  G3 --> R3["Rôle personnalisé<br/>shared/git/use"]

  G1 --> MA["Mapping application<br/>admin sur chaque app"]
  G2 --> MC["minicloud-chat<br/>chat-users → user"]
  G3 --> MG["minicloud-git<br/>git-users → write"]

  R1 --> AUTHZ["Autorisation portail/API<br/>double porte d'entrée"]
  R2 --> AUTHZ
  R3 --> AUTHZ

  MA --> CLAIMS["Claim OIDC roles<br/>+ userinfo + introspection"]
  MC --> CLAIMS
  MG --> CLAIMS

  AUTHZ --> PORTAL["Portail & API MiniCloud<br/>affichage / actions"]
  CLAIMS --> APP["Application OIDC<br/>Forgejo · Drive · Gotify · DBStudio…"]
  AUTHZ --> CTRL["Services non-OIDC<br/>Broker Artemis · ntfy"]

  PORTAL --> AUTHZCHK{"requiredPermission<br/>déclarée sur l'app ?"}
  AUTHZCHK -- "oui" --> OIDC["/identity/{tenant}/v1/authorize<br/>vérifie la permission"]
  AUTHZCHK -- "non" --> OIDC
  OIDC -- "permission absente" --> DENY["access_denied · aucun code"]
  OIDC -- "permission présente ou owner/admin" --> CODE["Code OIDC + rôles applicatifs"]
  CODE --> APP

  classDef group fill:#0f766e,stroke:#115e59,color:#ffffff;
  classDef role fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef deny fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class U group;
  class R1,R2,R3,MA,MC,MG role;
  class APP,CODE app;
  class DENY deny;
```

Points ops/dev :

- **Admin global** : le groupe `admins` reçoit le rôle `owner` (toutes les
  permissions, y compris `shared/chat/admin` et `shared/broker/admin`) et un
  mapping `admin` sur chaque application intégrée. Le compte d'administration
  global reste administrateur de la plateforme et des applications.
- **Groupe `users` sans accès partagé par défaut** : ne portez aucune permission
  `shared/*` ni rôle applicatif sur `users` ; créez des groupes dédiés
  (`chat-users`, `meet-users`, `drive-users`, `git-users`, `notify-users`,
  `vpn-users`, `dbstudio-users`, `broker-users`).
- **Permissions plateforme** : `shared/chat/use`, `shared/chat/admin`,
  `shared/meet/create`, `shared/drive/use`, `shared/git/use`,
  `shared/notify/use`, `shared/broker/use`, `shared/broker/admin`,
  `shared/vpn/connect`, `shared/dbstudio/use` (+ `databases/read`), etc.
- **Rôles applicatifs** : Git/Forgejo `read`/`write`/`admin`, Drive `user`/`admin`
  (ou `read`/`write`/`admin` selon l'app gérée), DBStudio `user`/`admin`,
  Gotify `user`/`admin`, Chat `user`/`admin`, Meet `user`/`admin`,
  Broker `user`/`admin`. Ils sont émis dans le claim `roles`.
- **Application des droits côté OIDC** : une application peut déclarer
  `requiredPermission` (par exemple `shared/drive/use`, `shared/git/use`,
  `shared/notify/use`). `/identity/{tenant}/v1/authorize` renvoie
  `access_denied` si l'utilisateur n'a plus la permission : retirer un groupe
  coupe aussi l'URL directe, pas seulement le bouton du portail.
- **Administration des services** : les liens « Administration Snikket » et
  « Administration Artemis » ne sont rendus et autorisés côté serveur que pour
  les utilisateurs disposant du rôle admin applicatif (`minicloud-chat` /
  `minicloud-broker`) ou de la permission dédiée. Snikket accepte
  `shared/chat/admin`, le rôle applicatif admin Chat ou un admin tenant
  (`rbac/manage`/`settings/manage`) ; Artemis accepte `shared/broker/admin`, le
  rôle applicatif admin Broker (`minicloud-broker`) ou `owner`. Un utilisateur
  `user` ne voit que l'interface simple MiniCloud.

Voir aussi [Services partagés](operations/shared-services.md) et
[Administration — Identité et RBAC](administration.md#identit%C3%A9-et-rbac).

## 3. Comptes partagés et job `directory-sync`

Les mutations utilisateur/groupe/rôle écrivent l'état désiré dans le registre
`SharedServiceAccount` et rendent la main immédiatement. Le planificateur
persistant exécute `directory-sync-shared` par scope
`tenant:<tenantUid>/service:<service>`, avec lots bornés, curseur, backoff et
reprise après crash.

```mermaid
flowchart TB
  subgraph SRC["Sources de vérité"]
    U["Utilisateur / groupe / rôle<br/>identité MiniCloud"]
    OIDC["Claims OIDC<br/>groups · roles"]
  end

  U --> REG[("Registre partagé<br/>SharedServiceAccount<br/>comptes par utilisateur")]
  OIDC --> REG
  REG --> DESIRED["État désiré<br/>profil · groupes effectifs · rôles"]
  DESIRED --> JOB["Job persistant directory-sync-shared<br/>scope tenant/service · 30 s · lot 500"]

  JOB --> AD1["Adaptateurs OIDC / HTTP<br/>Chat · Meet · Drive · Git · Gotify · ntfy"]
  JOB --> AD2["Adaptateurs / contrôleurs MiniCloud<br/>Broker Artemis · VPN WireGuard"]

  AD1 --> SVC["Comptes backend<br/>un compte actif par utilisateur"]
  AD2 --> SVC
  SVC --> ACT["Réponse / interface simple<br/>SSO ou mot de passe révélé à la demande"]

  U -- "suppression" --> TOMB["Tombstone Deleted<br/>accès MiniCloud révoqué immédiatement"]
  TOMB --> JOB
  JOB -- "DELETE confirmé backend" --> PURGE["Purge registre"]
  JOB -- "échec backend" --> RETRY["Backoff borné 15 min<br/>tombstone conservé"]
  RETRY --> JOB

  AD1 -. "application OIDC<br/>audience client_id" .-> AUD["Jeton OIDC<br/>roles applicatifs"]
  AD2 -. "permissions RBAC<br/>+ rôle admin applicatif" .-> GATE["Garde admin serveur"]

  classDef job fill:#b45309,stroke:#92400e,color:#ffffff;
  classDef data fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  class JOB,AD1,AD2 cp;
  class REG,DESIRED data;
  class TOMB,RETRY,AUD,GATE sec;
```

Bonnes pratiques d'exploitation :

- ne créez pas de compte à la main dans un backend : le registre et le job sont
  la source de vérité ; les routes `GET .../accounts` sont en lecture seule ;
- les comptes sont **par utilisateur** (identifiant externe déterministe
  `<tenant>:<principal>@<service>.minicloud`) ; les groupes effectifs sont
  projetés et les rôles applicatifs sont calculés pour les services qui les
  consomment (Git/Forgejo, Chat) ;
- les **audiences** OIDC (`aud`) et les rôles sont émis par MiniCloud Identity
  pour l'application cible ; les services non-OIDC (Broker, ntfy, VPN) restent
  autorisés par RBAC et contrôleurs serveur ;
- après une suppression, l'accès MiniCloud est révoqué immédiatement et le
  tombstone `Deleted` est rejoué jusqu'à confirmation backend ; aucun contenu
  applicatif (dépôts, fichiers) n'est supprimé par le job ;
- surveillez les runs en échec via `GET /api/v1/jobs` et
  `POST /api/v1/jobs/directory-sync-shared/run` (audit sans secret).

Voir [Intégration des services et jobs récurrents](architecture-integration.md)
pour les schémas du socle générique.

## 4. KeyVault unifié, projection `secret-sync`, rotation et audit

Tous les coffres de secrets sont des **KeyVault** : coffres plateforme
(héritage `/vault/sets`), ressources `security/keyvault` et coffres internes
`secret://`. Un dépôt canonique unique porte les secrets versionnés, clés et
certificats, avec chiffrement central, contrôle de version optimiste,
historique de métadonnées et audit sans valeur.

```mermaid
flowchart TB
  subgraph SRC["Sources & compatibilité"]
    PLAT["Coffres plateforme<br/>ex-/vault/sets"]
    RES["Ressources security/keyvault"]
    INT["Coffres internes<br/>secret://namespace/name"]
    AZ["API Azure KeyVault compatible<br/>/api/v1/keyvault/{vault}/secrets|keys|certificates"]
    LEGACY["Alias /vault/sets<br/>façade compatibilité"]
  end

  PLAT --> REPO[("Dépôt KeyVault unifié<br/>vaults · versions · secrets/clés/certificats<br/>chiffrés par secrets.Service")]
  RES --> REPO
  INT --> REPO
  AZ --> REPO
  LEGACY --> REPO

  REPO --> INV["Inventaire portail<br/>Coffres & clés<br/>/vault · /vault/{uid}?tab=..."]
  REPO --> RBAC["RBAC par coffre/secret<br/>vault/read · vault/write · vault/reveal"]
  REPO --> AUD["Audit métadonnées<br/>jamais de valeur"]
  REPO --> RESOLVE["Résolution secret://<br/>vault UID · nom · version épinglée"]

  RESOLVE --> SYNC["Sidecar secret-sync<br/>assertion certificat courte durée"]
  SYNC --> FILES["Fichiers projetés<br/>/run/minicloud/secrets/...<br/>écriture atomique · reloadMode"]
  RESOLVE --> ENV["Secrets env-only<br/>Podman secret type=env<br/>restart conteneur/pod"]

  ROT["Rotation d'un secret ou clé maître<br/>nouvelle version · verrou rotateur"] --> REPO
  REPO --> PROJ["Projection / réconciliation<br/>bindings versionnés"]
  PROJ --> SYNC
  PROJ --> ENV

  MIG["Migration idempotente<br/>legacy snapshots + refs"] --> REPO
  MIG --> CONFLICT["Conflits persistés<br/>identifiants seulement<br/>GET .../vault/migration/conflicts"]
  CONFLICT -. "aucun écrasement silencieux" .-> REPO

  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef data fill:#15803d,stroke:#166534,color:#ffffff;
  classDef job fill:#b45309,stroke:#92400e,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class REPO,INV,RBAC cp;
  class FILES,ENV,PROJ data;
  class SYNC,MIG,CONFLICT job;
  class AUD,ROT sec;
```

### 4.1 Séquence de rotation et projection

```mermaid
sequenceDiagram
  autonumber
  participant Admin as Admin / Provider / App
  participant KV as KeyVault unifié
  participant Audit as Audit
  participant Ctrl as Contrôleur / Réconciliation
  participant Sidecar as Sidecar secret-sync
  participant App as Conteneur applicatif

  Admin->>KV: Écrire / roter un secret (nouvelle version)
  KV->>KV: Chiffrer (clé maître, AAD vault/ref/version) + ETag
  KV->>Audit: métadonnées + version (jamais la valeur)
  KV-->>Ctrl: notification / binding à réconcilier
  Ctrl->>Sidecar: nouvelle version de référence
  Sidecar->>KV: Lire secret via certificat court (RBAC scoped)
  Sidecar->>Sidecar: fichier tmp + chmod/chown + fsync
  Sidecar->>App: rename atomique dans /run/minicloud/secrets
  alt reloadMode = file-reload
    App->>App: relit le fichier au prochain usage (sans restart)
  else reloadMode = container-restart ou env-only
    Ctrl->>App: redémarrage unique après confirmation projection
  end
  Sidecar-->>Audit: succès/échec (référence + version, pas de valeur)
```

Règles de sécurité et d'exploitation :

- une **lecture KeyVault** ne renvoie jamais de valeur dans les listes,
  l'historique, l'audit ou les erreurs ; seule une révélation explicitement
  autorisée (`vault/reveal`) l'affiche via `SecretReveal` ;
- la **rotation de clé maître** ré-encapsule progressivement les
  enregistrements sans fenêtre de maintenance ; la rotation d'un secret crée
  une version et la version précédente reste disponible pour rollback ;
- les **conflits de migration** sont rapportés par identifiant (nom/UID/ref)
  sans valeur et ne sont jamais écrasés silencieusement ;
- les fichiers projetés ne sont pas inclus dans les sauvegardes de volumes :
  ils sont régénérés depuis KeyVault ; les sauvegardes portent la base chiffrée.

Voir [KeyVault, projection de secrets et rotation](operations/secret-projection.md).

## 5. Patrons d'intégration par service

Chaque service expose une **interface simple** dans MiniCloud (état, identité,
points de connexion, copie/QR, guide « Comment l'utiliser / me connecter ») et
des points d'administration réservés aux rôles admin. Les mots de passe et
jetons ne sont jamais affichés en QR par défaut.

### 5.1 MiniCloud Chat (Snikket / XMPP)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/chat/use"] --> P["Panneau Chat MiniCloud<br/>JID · serveur · port 5223"]
  P --> SSO["SSO web<br/>/shared-services/chat/sso"]
  P --> PW["Mot de passe applicatif<br/>SecretReveal · affiché une seule fois"]
  SSO --> WEB["Portail web Chat<br/>Navigateur"]
  PW --> AND["Snikket Android"]
  PW --> DESK["Gajim / Dino / Conversations"]
  AND --> XMPP["XMPP c2s TLS direct<br/>chat.<domaine>:5223"]
  DESK --> XMPP
  WEB --> XMPP
  ADMIN["Admin Chat<br/>shared/chat/admin ou app admin"] --> SADM["Administration Snikket<br/>lien admin serveur"]
  XMPP --> PROSODY["Prosody / Snikket embarqué"]
  PROSODY --> KV["KeyVault plateforme<br/>secrets internes Chat"]
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class P,SSO,SADM cp;
  class WEB,AND,DESK,XMPP,PROSODY app;
  class PW,ADMIN,KV sec;
```

Clients : Snikket Android (JID + mot de passe applicatif, serveur et port 5223,
TLS direct), Gajim/Dino/Conversations (desktop), portail web via SSO.
Points de connexion : `chat.<domaine>` (web), `5223` TLS direct/XEP-0368,
`/xmpp-websocket`, `/http-bind`. Admin : **Administration Snikket** visible et
autorisée uniquement pour les admins.

### 5.2 MiniCloud Meet (Jitsi natif, lobby et expiration)

```mermaid
flowchart LR
  OWN["Créateur / propriétaire<br/>shared/meet/create"] --> CREATE["Création réunion<br/>titre · lobby · mot de passe · durée"]
  CREATE --> MEET["Backend Meet embarqué<br/>Jitsi + Prosody"]
  CREATE --> LINKS["Lien invité · lien modérateur<br/>copie/QR invité"]
  GUEST["Invité"] --> LOBBY["Lobby Jitsi<br/>persistent_lobby"]
  LOBBY --> MOD["Modérateur propriétaire<br/>file d'attente · Admettre / Refuser"]
  MOD -- "approve" --> MEET
  MOD -- "deny" --> REFUSE["Invité refusé"]
  OWN --> MEET
  MEET --> EXP["Expiration / révocation<br/>nettoyage idempotent"]
  EXP --> PURGE["Carte et liens masqués<br/>réunions expirées purgées"]
  OWN -. "shared/meet/create" .-> OWNLIST["Liste propriétaire<br/>réunions actives uniquement"]
  OWN -. "settings/manage" .-> LIST["Liste admin<br/>?includeExpired=true"]
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef warn fill:#b45309,stroke:#92400e,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class OWN,CREATE,MOD,LIST cp;
  class MEET,LOBBY,PURGE app;
  class LINKS,EXP warn;
  class REFUSE,GUEST sec;
```

Endpoints de modération (propriétaire ou `settings/manage`, jamais un autre
utilisateur ni un invité) :
`GET .../meet/meetings/{uid}/lobby`,
`POST .../lobby/{requestId}/approve|deny`, `POST .../meet/meetings/cleanup`.
Le créateur rejoint directement en modérateur et n'est jamais bloqué par son
propre lobby. Un adaptateur externe sans capacité lobby affiche un état honnête
« modération native indisponible » et propose le lien modérateur Jitsi en
repli. Les réunions expirées sont masquées côté API par défaut et côté portail
dès `expiresAt`.

### 5.3 MiniCloud Drive (Sync-in)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/drive/use"] --> BTN["Ouvrir MiniCloud Drive"]
  BTN --> RELAY["Relais SSO MiniCloud<br/>/shared-services/drive/sso"]
  RELAY --> ID["MiniCloud Identity"]
  ID --> OIDC["Entrée OIDC native Drive<br/>/api/auth/oidc/login"]
  OIDC --> DRIVE["Application Drive / Sync-in<br/>espace personnel · quota"]
  U --> WEB["Web / WebDAV / clients sync"]
  WEB --> DRIVE
  RELAY -. "vérifie requiredPermission" .-> ID
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  class U,BTN,RELAY,ID,OIDC cp;
  class DRIVE,WEB app;
```

Points de connexion : entrée OIDC native Drive, espace personnel et quota
automatiques, WebDAV/synchronisation. Le relais serveur exige
`shared/drive/use` et l'application OIDC peut déclarer
`requiredPermission = "shared/drive/use"` pour bloquer aussi l'URL directe.

### 5.4 MiniCloud Git (Forgejo entièrement privé)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/git/use + rôle app<br/>read / write / admin"] --> BTN["Ouvrir MiniCloud Git"]
  BTN --> RELAY["Relais SSO MiniCloud<br/>/shared-services/git/sso"]
  RELAY --> ID["MiniCloud Identity<br/>requiredPermission = shared/git/use"]
  ID --> FORGEJO["Forgejo privé<br/>REQUIRE_SIGNIN_VIEW · FORCE_PRIVATE"]
  ANON["Visiteur anonyme"] --> DENY["Redirection connexion / 401<br/>aucune page ni dépôt public"]
  FORGEJO --> REPO["Dépôts / organisations / utilisateurs<br/>privés après migration"]
  ADMIN["Admin Forgejo<br/>spec.admin"] --> RECON["Réconciliation privée idempotente<br/>gitPrivacyReport sans secret"]
  RECON --> FORGEJO
  U --> CLIENT["git clone HTTPS/SSH"]
  CLIENT --> FORGEJO
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  classDef warn fill:#b45309,stroke:#92400e,color:#ffffff;
  class U,BTN,RELAY,ID cp;
  class FORGEJO,REPO,CLIENT app;
  class ANON,DENY sec;
  class ADMIN,RECON warn;
```

Points de connexion : `git.<domaine>/user/oauth2/minicloud`, clone HTTPS/SSH
authentifié, rôles applicatifs `read`/`write`/`admin`. Les valeurs Forgejo par
défaut forcent `REQUIRE_SIGNIN_VIEW=true`, `DEFAULT_PRIVATE=private`,
`FORCE_PRIVATE=true`, visibilité privée des utilisateurs/organisations et
création d'organisation désactivée par défaut. À chaque `Apply` avec `spec.admin`,
les dépôts/organisations/utilisateurs existants sont passés en privé de façon
idempotente et le rapport `gitPrivacyReport` ne contient que des compteurs.

### 5.5 MiniCloud Notify (Gotify et ntfy)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/notify/use"] --> PANEL["Panneau Notify<br/>compte · topic · jetons"]
  PANEL --> GOT["Gotify<br/>OIDC natif + Android"]
  PANEL --> NTFY["ntfy<br/>SSO centralisé + topic personnel"]
  GOT --> GOIDC["MiniCloud Identity<br/>requiredPermission = shared/notify/use"]
  NTFY --> TICKET["Bootstrap SSO<br/>ticket court à usage unique"]
  TICKET --> ID["MiniCloud Identity"]
  PANEL --> PW["Mot de passe applicatif<br/>JSON Basic / clients mobiles"]
  PW --> NTFY
  GOT --> TOKEN["Jetons personnels<br/>révocation · rotation"]
  NTFY --> TOKEN
  GOT --> ADMIN["Admin Gotify<br/>admins / app admin"]
  NTFY --> NADMIN["Admin ntfy<br/>réservé admins"]
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class U,PANEL,TICKET,ID cp;
  class GOT,NTFY,TOKEN app;
  class PW,ADMIN,NADMIN,GOIDC sec;
```

Points de connexion : Gotify OIDC (web et callback Android
`gotify://oidc/callback`), ntfy SSO à ticket court sans jeton longue durée dans
l'URL, topic personnel ntfy, mot de passe applicatif à affichage unique pour
les clients sans OIDC. Les secrets ne sont jamais relus après l'affichage
initial.

### 5.6 MiniCloud Message Broker (ActiveMQ Artemis)

```mermaid
flowchart LR
  U["Utilisateur standard<br/>shared/broker/use"] --> SIMPLE["Interface simple MiniCloud<br/>compte console · endpoints MQTT/WSS/AMQP"]
  U --> CRED["Révéler / roter le mot de passe<br/>SecretReveal"]
  SIMPLE --> MQTT["Clients MQTT / MQTT-WSS / AMQP<br/>mosquitto_pub/sub · apps"]
  SIMPLE --> SUMMARY["Résumé files / topics / adresses<br/>sans console brute"]
  ADMIN["Admin Broker<br/>shared/broker/admin · rôle app admin Broker · owner"] --> SSO["SSO court à ticket<br/>/shared-services/broker/sso"]
  SSO --> CONSOLE["Administration Artemis<br/>console broker.<domaine>"]
  MQTT --> ARTEMIS["ActiveMQ Artemis<br/>ressource messaging/broker du tenant"]
  CONSOLE --> ARTEMIS
  CRED --> ARTEMIS
  ARTEMIS --> KV["KeyVault<br/>secret://shared-services/broker/..."]
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class U,SIMPLE,SUMMARY,CRED cp;
  class ADMIN,SSO,CONSOLE app;
  class MQTT,ARTEMIS,KV sec;
```

Points de connexion : `broker.<domaine>` pour la console (admin uniquement),
`mqtt.<domaine>` en MQTT TLS/WSS et AMQP lorsque la ressource
`messaging/broker` les expose ; le panneau simple n'invente jamais d'hôte
absent. Les utilisateurs standards ne voient pas le lien **Administration
Artemis** ; le serveur refuse le SSO console et la liste des comptes sans rôle
admin (`shared/broker/admin`, rôle applicatif `admin` sur `minicloud-broker`
ou `owner`).

### 5.7 MiniCloud VPN self-service (WireGuard)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/vpn/connect"] --> PANEL["Panneau VPN MiniCloud<br/>pairs personnels · télémétrie"]
  PANEL --> CREATE["Créer un pair<br/>clé publique · preshared key"]
  CREATE --> CONF["Télécharger .conf mc-xxxxxxxx.conf<br/>QR WireGuard · import Fedora/nmcli"]
  CONF --> CLIENT["Client WireGuard<br/>Android / desktop"]
  CLIENT --> WG["UDP 51820 WireGuard<br/>vpn.<domaine>"]
  WG --> BACKEND["Backend VPN embarqué<br/>wg-easy / wg + iptables"]
  PANEL --> REVOKE["Révoquer le pair"]
  REVOKE --> BACKEND
  BACKEND --> SEC["KeyVault / SecretRef<br/>config chiffrée · jamais dans les listes"]
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef sec fill:#b91c1c,stroke:#991b1b,color:#ffffff;
  class U,PANEL,CREATE,REVOKE cp;
  class CONF,CLIENT,WG,BACKEND app;
  class SEC sec;
```

Points de connexion : pair personnel isolé par utilisateur, serveur
`vpn.<domaine>`, UDP 51820, configuration `.conf` et QR téléchargeables
uniquement à la création ou via l'endpoint de configuration autorisé ; DNS
filtrants par défaut sur les nouveaux pairs, jamais de clé privée dans
l'audit, les listes ou les journaux.

### 5.8 MiniCloud Database Studio (LibreDB gouverné)

```mermaid
flowchart LR
  U["Utilisateur<br/>shared/dbstudio/use + databases/read"] --> PANEL["Panneau DBStudio<br/>état · connexions autorisées"]
  PANEL --> BTN["Ouvrir MiniCloud Database Studio"]
  BTN --> OIDC["OIDC minicloud-dbstudio<br/>rôles user / admin"]
  OIDC --> STUDIO["LibreDB Studio 2.5.0<br/>db.<tenant>.<domaine>"]
  STUDIO --> GOV[("PostgreSQL de gouvernance<br/>dbstudio-db · schéma bridge")]
  STUDIO --> DB["Bases PostgreSQL / MariaDB autorisées<br/>lecture seule · credentials scellés lsb1"]
  ADMIN["Admin DBStudio<br/>app admin / admins"] --> CTRL["Config · rotation client secret · resync"]
  CTRL --> GOV
  classDef cp fill:#1d4ed8,stroke:#1e3a8a,color:#ffffff;
  classDef app fill:#15803d,stroke:#166534,color:#ffffff;
  classDef data fill:#b45309,stroke:#92400e,color:#ffffff;
  class U,PANEL,BTN,OIDC,CTRL cp;
  class STUDIO,DB app;
  class GOV,ADMIN data;
```

Points de connexion : `https://db.<tenant>.<domaine>`, OIDC
`minicloud-dbstudio`, connexions SQL autorisées par RBAC (`databases/read` par
ressource), credentials read-only scellés côté serveur. La base de gouvernance
`dbstudio-db` n'est pas exposée dans les connexions utilisateur.

## 6. Checklist de revue ops/dev

- [ ] Un nouvel accès partagé est porté par un **groupe dédié** (permission
      plateforme + mapping rôle applicatif), jamais par le groupe `users`.
- [ ] L'application OIDC déclare `requiredPermission` si elle expose une URL
      directe ; l'accès sans permission est refusé par `/authorize`.
- [ ] Les liens d'administration (Snikket, Artemis) sont autorisés côté serveur
      et conditionnels côté portail.
- [ ] Les secrets ne figurent jamais dans les listes, l'audit, les logs, les
      QR par défaut ou les URLs.
- [ ] Git reste privé par défaut et la réconciliation `gitPrivacyReport` est
      vérifiée sans exposer de nom ou de secret.
- [ ] Les réunions Meet expirées disparaissent et le lobby n'est modérable que
      par le propriétaire (ou `settings/manage`).
- [ ] `npm test`, `npm run check`, `npm run build`, `mkdocs build --strict` et
      `graphify update .` passent avant livraison.

## Documents liés

- [Vue d'ensemble architecturale](architecture-overview.md)
- [Référence technique détaillée](architecture.md)
- [Intégration des services et jobs récurrents](architecture-integration.md)
- [Services partagés](operations/shared-services.md)
- [KeyVault, projection de secrets et rotation](operations/secret-projection.md)
- [Administration](administration.md)
- [Matrice d'administration](reference/admin-surface-matrix.md)
- [Inventaire services et homelab](reference/services-homelab-inventory.md)
