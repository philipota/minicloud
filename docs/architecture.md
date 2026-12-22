# Architecture arp-homelab

Date : 2026-12-17

Ce document décrit l'architecture cible de la plateforme d'infrastructure
`arp-homelab` : réseau, couches, flux, ports, dépendances, secrets et
déploiement. Il accompagne le design
`docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md`.

## 1. Vue d'ensemble

```mermaid
flowchart TB
    Internet(("Internet / LAN"))

    subgraph BOX["Box / Routeur"]
        NAT["NAT & port forwarding<br/>443 → 4430<br/>80 → 8000<br/>51820 → 51820<br/>22 → 22"]
    end

    subgraph HOST["N100 — Fedora · Podman rootless · systemd utilisateur"]
        FW["firewalld + Cockpit<br/>(hôte)"]

        subgraph NET["Réseau Podman : homelab-net"]
            CADDY["Caddy<br/>:80 / :443<br/>TLS · reverse proxy · forward_auth · bouncer CrowdSec"]

            subgraph L0["Couche 0 — Fondation"]
                TECH["Technitium DNS<br/>*.home.lab"]
            end

            subgraph L1["Couche 1 — Identité"]
                LLDAP["LLDAP<br/>annuaire"]
                AUTHELIA["Authelia<br/>OIDC · MFA · forward_auth"]
            end

            subgraph L2["Couche 2 — Données"]
                PG["PostgreSQL 18"]
                SILO["Silo S3 local<br/>API S3 · console"]
                ARTEMIS["ActiveMQ Artemis 2.57+<br/>MQTT · WebSocket"]
            end

            subgraph L3["Couche 3 — Applicatif"]
                FORGEJO["Forgejo"]
                RUNNER["Forgejo Runner<br/>(limité)"]
                VAULT["Vaultwarden"]
                VWAPI["vaultwarden-secrets-api"]
                WGEASY["wg-easy"]
                SYNCIN["Sync-in"]
                GOTIFY["Gotify"]
                PORTAL["Portail mini-cloud<br/>SvelteKit UI + API REST Go"]
                STATIC["Site statique Nginx"]
            end

            subgraph L4["Couche 4 — Sécurité"]
                STEP["step-ca<br/>CA interne · ACME"]
                CROWDSEC["CrowdSec"]
            end
        end

        QM["quadletman<br/>(service hôte, compartiments apps externes)"]
        PAGENT["portal-agent<br/>(systemd --user, socket Unix)"]
        SYS["Services systemd --user<br/>(Caddy, Authelia, Quadlets)"]
    end

    Internet --> NAT --> FW
    FW -->|"80/443"| CADDY
    FW -->|"53/udp+tcp (LAN)"| TECH
    FW -->|"51820/udp"| WGEASY
    FW -->|"22/tcp"| SSH["SSH hôte"]
    FW -->|"9090 (LAN)"| COCKPIT["Cockpit (hôte)"]

    CADDY -->|"HTTPS · cert step-ca<br/>forgejo.home.lab:443"| FORGEJO
    CADDY -->|"HTTPS · cert step-ca<br/>vault.home.lab:443"| VAULT
    CADDY -->|"HTTPS · cert step-ca<br/>gotify.home.lab:443"| GOTIFY
    CADDY -->|"HTTPS + OIDC natif<br/>portal.home.lab:443"| PORTAL
    CADDY -->|"HTTPS · cert step-ca<br/>sync.home.lab:443"| SYNCIN
    CADDY -->|"HTTPS · cert step-ca<br/>site.home.lab:443"| STATIC
    CADDY -->|"HTTPS · cert step-ca<br/>artemis.home.lab:443"| ARTEMIS
    CADDY -->|"HTTPS natif step-ca<br/>silo.home.lab:9001 · s3.home.lab:9000"| SILO
    CADDY -->|"HTTPS · cert step-ca<br/>vpn.home.lab:443"| WGEASY
    CADDY -->|"HTTPS · cert step-ca<br/>quadletman.home.lab:443"| QM
    CADDY -->|"HTTPS · forward_auth<br/>auth.ar-philipot.fr (internal-tls):443"| AUTHELIA
    CADDY -->|"HTTPS · cert step-ca<br/>crowdsec.home.lab:443"| CROWDSEC
    CADDY -->|"HTTPS · vérification racine step-ca"| STEP

    AUTHELIA -->|"LDAPS · cert step-ca"| LLDAP
    AUTHELIA -->|"TLS · cert step-ca<br/>sessions / OIDC"| PG
    AUTHELIA -->|"ACME interne"| STEP
    TECH -.->|"résolution *.home.lab"| CADDY

    FORGEJO --> PG
    FORGEJO --> AUTHELIA
    RUNNER --> FORGEJO
    VAULT --> PG
    VAULT --> AUTHELIA
    VWAPI --> VAULT
    SYNCIN --> PG
    SYNCIN --> AUTHELIA
    GOTIFY --> PG
    GOTIFY --> AUTHELIA
    PORTAL -->|"OIDC natif"| AUTHELIA
    PORTAL -.->|"socket Unix + jeton"| PAGENT
    PAGENT -->|"systemctl/journalctl --user"| SYS
    ARTEMIS -.->|"console protégée par forward_auth"| AUTHELIA
    SILO -->|"OIDC natif (admins + MFA)"| AUTHELIA
    WGEASY --> AUTHELIA
    QM --> AUTHELIA

    CADDY -.->|"logs"| CROWDSEC
    CROWDSEC -.->|"décisions / bouncer"| CADDY
```

## 2. Couches et dépendances de démarrage

```mermaid
flowchart LR
    subgraph P0["Phase 0 — Fondation"]
        T["Technitium DNS"]
        S["step-ca"]
        C["Caddy"]
        T --> S --> C
    end

    subgraph P1["Phase 1 — Identité"]
        L["LLDAP"]
        A["Authelia"]
        L --> A
    end

    subgraph P2["Phase 2 — Données"]
        P["PostgreSQL 18"]
        M["ActiveMQ Artemis 2.57+"]
    end

    subgraph P3["Phase 3 — Applicatif"]
        F["Forgejo"] --> R["Forgejo Runner"]
        V["Vaultwarden"] --> VS["vaultwarden-secrets-api"]
        W["wg-easy"]
        SY["Sync-in"]
        G["Gotify"]
        S3["Silo S3 + console OIDC"]
        ST["Site statique Nginx"]
        Q["quadletman (hôte)"]
    end

    subgraph P4["Phase 4 — Sécurité"]
        CS["CrowdSec"]
    end

    C --> A
    A --> F
    A --> V
    A --> SY
    A --> G
    A --> S3
    A --> M
    A --> W
    P --> A
    P --> F
    P --> V
    P --> SY
    P --> M
    P --> G
    C -. "logs" .-> CS
    CS -. "bouncer" .-> C
```

Ordre de démarrage imposé par les dépendances systemd/Quadlet :

1. Technitium DNS ;
2. step-ca ;
3. Caddy ;
4. PostgreSQL, LLDAP ;
5. Authelia ;
6. ActiveMQ Artemis, Forgejo, Vaultwarden, Gotify, Sync-in, Silo, Portail, wg-easy, site statique, quadletman ;
7. Forgejo Runner, vaultwarden-secrets-api, portal-agent (systemd --user) ;
8. CrowdSec (peut démarrer tôt mais n'est utile qu'une fois Caddy actif).

## 3. Flux réseau, NAT et pare-feu

```mermaid
flowchart TB
    U(("Utilisateur<br/>Internet")) -->|"443/tcp, 80/tcp"| R["Box<br/>NAT 443→4430 · 80→8000"]
    U -->|"51820/udp"| R
    Admin(("Admin LAN/VPN")) -->|"53/udp+tcp"| R

    R --> FW["firewalld (hôte)"]

    FW -->|"8000/4430 (NAT actuel)<br/>ou 80/443 si NAT modifié"| CADDY["Caddy<br/>Podman rootless"]
    FW -->|"53"| TECH["Technitium DNS"]
    FW -->|"51820/udp"| WG["wg-easy"]
    FW -->|"22/tcp"| SSH["SSH hôte"]
    FW -->|"9090"| CP["Cockpit (hôte)"]

    CADDY -->|"HTTPS · cert signé step-ca<br/>homelab-net · service.home.lab:443"| APPS["Services applicatifs<br/>(Forgejo, Vaultwarden, Gotify, Sync-in, static, ...)"]
    CADDY -->|"HTTPS natif step-ca<br/>silo.home.lab:9001 · s3.home.lab:9000"| S3["Silo S3<br/>console + API"]
    CADDY -->|"HTTPS · cert step-ca"| AUTH["Authelia"]
    CADDY -->|"HTTPS · vérification racine"| STEP["step-ca"]
    CADDY -->|"HTTPS · cert step-ca"| CS["CrowdSec"]
```

Règles de conception :

- **Seul Caddy** est joignable depuis Internet sur HTTP/HTTPS.
- Le NAT actuel de la box (`80→8000`, `443→4430`) peut être conservé via
  une redirection firewalld `8000→80` / `4430→443` vers Caddy, ou simplifié
  en `80→80` / `443→443` si la box est mise à jour. Les ports hôtes de
  Caddy sont configurables (`CADDY_HTTP_PORT`, `CADDY_HTTPS_PORT`).
- `net.ipv4.ip_unprivileged_port_start=53` permet à Caddy rootless de lier
  80/443 et à Technitium de lier 53.
- DNS (53) et Cockpit ne sont ouverts qu'à la zone LAN/VPN configurable
  (`LAN_CIDR`).
- Les services applicatifs ne publient **aucun port hôte** ; Caddy les
  atteint par leur nom sur `homelab-net` et leur port interne.
- **Tout upstream Caddy passe en HTTPS** avec un certificat signé par la
  CA interne step-ca (nom interne `<service>.home.lab`). Caddy vérifie la
  chaîne et le SAN avec la racine step-ca ; aucun `http://` inter-conteneur
  ni `tls_insecure_skip_verify` n'est autorisé.
- **Silo expose deux endpoints publics** : la console `silo.ar-philipot.fr`
  (OIDC Authelia `admins` + MFA) et l'API S3 `s3.ar-philipot.fr`. Les mêmes
  services sont disponibles en interne sur `silo.home.lab` et `s3.home.lab`.
  L'API S3 utilise des signatures SigV4 qui couvrent `Host` : Caddy préserve
  donc l'en-tête `Host` et parle TLS natif à Silo (certificat step-ca avec
  SAN `silo.home.lab` et `s3.home.lab`).

## 4. Réseau Podman et résolution interne

```mermaid
flowchart LR
    subgraph HNET["homelab-net (DNS interne Podman)"]
        CADDY["caddy"]
        AUTHELIA["authelia"]
        LLDAP["lldap"]
        TECH["technitium"]
        STEP["step-ca"]
        PG["postgres"]
        ARTEMIS["artemis"]
        FORGEJO["forgejo"]
        VAULT["vaultwarden"]
        VWAPI["vaultwarden-secrets-api"]
        GOTIFY["gotify"]
        SILO["silo"]
        SYNCIN["sync-in"]
        STATIC["static-site"]
        WGEASY["wg-easy"]
        CROWDSEC["crowdsec"]
    end

    CADDY -->|"HTTPS<br/>authelia.home.lab:443"| AUTHELIA
    CADDY -->|"HTTPS<br/>forgejo.home.lab:443"| FORGEJO
    CADDY -->|"HTTPS<br/>vault.home.lab:443"| VAULT
    CADDY -->|"HTTPS<br/>gotify.home.lab:443"| GOTIFY
    CADDY -->|"HTTPS natif step-ca<br/>silo.home.lab:9001 · s3.home.lab:9000"| SILO
    SILO -->|"OIDC discovery/JWKS<br/>auth.ar-philipot.fr (internal-tls):443"| AUTHELIA
    CADDY -->|"HTTPS<br/>sync.home.lab:443"| SYNCIN
    CADDY -->|"HTTPS<br/>site.home.lab:443"| STATIC
    CADDY -->|"HTTPS<br/>artemis.home.lab:443"| ARTEMIS
    CADDY -->|"HTTPS<br/>vpn.home.lab:443"| WGEASY
    CADDY -->|"HTTPS<br/>step-ca.home.lab:443"| STEP
    CADDY -->|"HTTPS<br/>crowdsec.home.lab:443"| CROWDSEC
    AUTHELIA -->|"LDAPS · cert step-ca<br/>lldap.home.lab:636"| LLDAP
    AUTHELIA -->|"TLS · cert step-ca<br/>postgres.home.lab:5432"| PG
    FORGEJO -->|"TLS · cert step-ca<br/>postgres.home.lab:5432"| PG
    VAULT -->|"TLS · cert step-ca<br/>postgres.home.lab:5432"| PG
    VWAPI -->|"HTTPS<br/>vault.home.lab:443"| VAULT
    SYNCIN -->|"TLS · cert step-ca<br/>postgres.home.lab:5432"| PG
    GOTIFY -->|"TLS · cert step-ca<br/>postgres.home.lab:5432"| PG
    CADDY -.->|"logs"| CROWDSEC
```

Chaque service est un `.container` Quadlet individuel attaché à
`homelab-net`. Le nom de conteneur/alias réseau est le nom utilisé par
Caddy et les autres services. Aucun pod n'est utilisé pour la plateforme.

**TLS interne** : chaque endpoint `<service>.home.lab` est servi en HTTPS
avec un certificat signé par step-ca. Les flux qui parlent TLS nativement
(PostgreSQL, LLDAP/LDAPS, ActiveMQ Artemis MQTTS/WSS, Silo S3/console,
step-ca, Caddy) utilisent directement un certificat step-ca monté et
renouvelé. Le certificat Silo couvre `silo.home.lab` et `s3.home.lab` ;
`cert-renewer` le renouvelle puis redémarre Silo. Les applications HTTP
(Forgejo, Vaultwarden, Gotify, Sync-in, etc.) délèguent la terminaison TLS
au gateway `internal-tls` qui obtient ses certificats par ACME step-ca et
relaie en HTTP sur `homelab-net` (choix homelab assumé). Caddy principal
n'utilise que `https://` avec `tls_trust_pool` pointant sur la racine
step-ca et `tls_server_name = <service>.home.lab`.

**SSO de bout en bout** : Authelia émet le cookie `authelia_session` sur le
domaine public `ar-philipot.fr` (12 h, inactivité 1 h), partagé par le portail
et tous les sous-domaines publics (OIDC et `forward_auth`). Tous les clients
OIDC utilisent `consent_mode: implicit` : après la première connexion MFA au
portail, ouvrir une application obtient un code sans écran de consentement ni
nouvelle authentification. Sur `homelab-net`, `auth.ar-philipot.fr` est un
alias de `internal-tls` (certificat step-ca) : les conteneurs joignent
l'issuer public avec leur bundle de confiance existant. Caddy fait son
`forward_auth` vers ce même endpoint HTTPS. Les interfaces d'administration
supplémentaires (`lldap-ui`, `crowdsec`, `quadletman`,
`vaultwarden-secrets-api`) sont exposées sur le domaine public derrière
`forward_auth` + `group:admins` + MFA ; les URLs `*.home.lab` restent
disponibles en LAN/VPN avec une session distincte (domaine différent).
Forgejo consomme les en-têtes `Remote-*` (`ENABLE_REVERSE_PROXY_AUTHENTICATION`),
LLDAP UI passe par un proxy SSO interne au portail qui transforme les
en-têtes `Remote-User`/`Remote-Groups` en session administrateur LLDAP
(secret `lldap_admin_password` monté côté serveur, aucun login local), et la
console Artemis/Hawtio passe par un second proxy SSO qui exécute un vrai login
JAAS admin sur Hawtio avec le secret `artemis_admin_password`. Les rôles et
l'authentification du broker Artemis (OIDC MQTT + comptes locaux + JAAS) sont
donc conservés, sans login local dans le navigateur.

**Passkeys / WebAuthn** : Authelia active `enable_passkey_login` et
`experimental_enable_passkey_uv_two_factors` avec `user_verification: required`
(le RP est `auth.ar-philipot.fr`). Une passkey avec PIN/biométrie vaut donc
`two_factor` et ouvre la même session SSO ; les utilisateurs gèrent leurs
passkeys/TOTP via l'espace Authelia
(`/settings/two-factor-authentication`, lien « Passkeys & MFA » du portail).
Le mot de passe LLDAP + TOTP reste disponible comme facteur de secours.

## 5. Flux OIDC

```mermaid
sequenceDiagram
    autonumber
    participant U as Utilisateur
    participant C as Caddy
    participant APP as Application (Vaultwarden, Gotify, Silo, ...)
    participant A as Authelia (OIDC Provider)
    participant L as LLDAP
    participant P as PostgreSQL

    U->>C: https://vault.ar-philipot.fr
    C->>APP: reverse_proxy vault:80
    APP-->>U: redirection OIDC (client_id=vaultwarden)
    U->>A: 1re connexion seulement (mot de passe + MFA)
    A->>L: bind LDAP/LDAPS
    L-->>A: identité + groupes
    A->>P: session (cookie partagé .ar-philipot.fr) / facteurs
    A-->>U: code d'autorisation (redirect_uri, consentement implicite)
    U->>APP: callback avec code
    APP->>A: échange code + client_secret (via secret Podman)
    A-->>APP: access_token / id_token / refresh_token
    APP-->>U: session applicative
    Note over U,A: Pour une autre application du domaine public,<br/>la session Authelia existante est réutilisée sans consentement
```

## 6. Flux forward_auth

```mermaid
sequenceDiagram
    autonumber
    participant U as Utilisateur
    participant C as Caddy
    participant A as Authelia
    participant S as Service protégé (UI admin, site, ...)

    U->>C: requête HTTPS
    C->>A: forward_auth /api/authz/forward-auth
    alt Session valide
        A-->>C: 200 + en-têtes identité (Remote-User, Remote-Groups, ...)
        C->>S: requête proxifiée vers nom:port interne
        S-->>C: réponse
        C-->>U: réponse
    else Non authentifié
        A-->>C: 401 / redirection
        C-->>U: redirection vers Authelia
    end
```

Les applications avec OIDC natif utilisent le flux §5. Les autres
(interfaces d'administration, Forgejo, site statique, services sans OIDC)
sont protégées par `forward_auth` ; pour les applications publiques, le cookie
Authelia `ar-philipot.fr` est reconnu sans nouvelle authentification. Forgejo
consomme directement les en-têtes `Remote-User` / `Remote-Email` /
`Remote-Name` (`ENABLE_REVERSE_PROXY_AUTHENTICATION`), avec auto-création du
compte et sans formulaire de connexion local. L'API des clients de
notification (Gotify) utilise ses tokens applicatifs natifs.

## 7. Flux TLS interne (step-ca) et public (Let's Encrypt)

```mermaid
sequenceDiagram
    autonumber
    participant C as Caddy
    participant D as Technitium DNS
    participant S as step-ca (CA interne + ACME)
    participant LE as Let's Encrypt
    participant H as Helper/Sidecar TLS du service
    participant SVC as Service interne (ex. Forgejo, Gotify, Authelia...)
    participant CL as Client LAN

    C->>D: résolution step-ca.home.lab
    D-->>C: adresse du conteneur step-ca
    C->>S: ACME directory (endpoint interne)
    C->>S: commande de certificat pour *.home.lab (côté client)
    S-->>C: certificat serveur signé par la CA interne
    C->>LE: ACME HTTP-01/TLS-ALPN-01 pour ar-philipot.fr et sous-domaines publics
    LE-->>C: certificat public
    Note over C,S: Caddy charge aussi la racine publique step-ca dans son pool de confiance<br/>pour valider les certificats des services internes.

    H->>S: demande de certificat pour service.home.lab (ACME/provisioner)
    S-->>H: certificat + clé signés par la CA interne
    H->>SVC: configure l'endpoint TLS (natif ou sidecar terminateur)
    C->>SVC: reverse_proxy https://service.home.lab:443<br/>SNI service.home.lab
    SVC-->>C: certificat signé step-ca
    C->>C: vérifie chaîne + SAN avec tls_trust_pool step-ca
    alt Certificat valide
        C->>SVC: requête HTTPS proxifiée
    else Certificat invalide / non signé
        C-->>C: erreur TLS, pas de repli HTTP
    end
    Note over CL,S: La racine step-ca est distribuée aux clients LAN via le<br/>bundle de confiance ; les composants de la plateforme le montent<br/>automatiquement et le mettent à jour lors des rotations.
```

- Domaines internes (Caddy → clients LAN) : `*.home.lab`, certificats émis
  par step-ca via ACME.
- Domaines publics : `ar-philipot.fr` et les sous-domaines publics choisis,
  certificats Let's Encrypt via HTTP-01/TLS-ALPN-01.
- **Caddy → composants internes** : tous les upstreams sont en HTTPS avec
  des certificats signés par step-ca ; Caddy vérifie la chaîne et le SAN
  via `tls_trust_pool` (racine step-ca) et `tls_server_name`.
- Les certificats internes des services sont émis/renouvelés par step-ca
  (ACME/provisioner) et montés dans les conteneurs, ou servis par un
  sidecar terminateur TLS si l'application ne supporte pas TLS.
- Caddy ne fait aucun `tls_insecure_skip_verify` et aucun fallback HTTP
  entre Caddy et un composant interne.

### 7.1 Rotation automatique des certificats (interne et externe)

```mermaid
flowchart TB
    subgraph EXT["Certificats publics (Let's Encrypt)"]
        CADDY_A["Caddy<br/>ACME HTTP-01 / TLS-ALPN-01"]
        LE["Let's Encrypt"]
        CADDY_A -->|"demande / renouvellement auto"| LE
        LE -->|"certificat public"| CADDY_A
    end

    subgraph INT["Certificats internes (step-ca)"]
        CADDY_B["Caddy<br/>ACME step-ca"]
        STEP["step-ca<br/>(CA interne + ACME)"]
        RENEW["cert-renewer<br/>(timer systemd utilisateur)"]
        VOL[("volumes certs<br/>cert + key chmod 600")]
        SVC["Services internes /<br/>sidecars TLS"]

        CADDY_B -->|"demande / renouvellement auto<br/>*.home.lab"| STEP
        STEP -->|"certificat serveur *.home.lab"| CADDY_B
        RENEW -->|"vérifie expiration<br/>renouvelle si < seuil"| STEP
        STEP -->|"cert + key signés CA"| RENEW
        RENEW -->|"écriture atomique"| VOL
        VOL -->|"montage lecture"| SVC
        RENEW -->|"reload / restart ciblé"| SVC
    end

    CADDY_A -->|"tls_trust_pool racine step-ca"| SVC

    subgraph MON["Supervision"]
        LOGS["logs sans secret"]
        GOTIFY["Gotify<br/>notification échec"]
    end
    RENEW -.-> LOGS
    RENEW -.->|"en cas d'échec"| GOTIFY
    CADDY_B -.-> LOGS
```

### 7.0 Profil cryptographique : certificats internes alignés Let's Encrypt

```mermaid
flowchart TB
    subgraph INT["PKI interne — step-ca — profil aligné Let's Encrypt (ECDSA)"]
        ROOT["Racine ECDSA P-256<br/>(défaut step-ca validé)"]
        INTER["Intermédiaire ECDSA P-256"]
        LEAF["Feuille ECDSA P-256<br/>(Caddy interne, services, PostgreSQL)"]
        ROOT --> INTER --> LEAF
    end

    subgraph TLS["TLS interne — TLS 1.3 (ou 1.2 min) + ML-KEM hybride si supporté"]
        KEX["X25519MLKEM768<br/>ou SecP256r1MLKEM768"]
        UP["Upstream HTTPS Caddy → service"]
        KEX --> UP
    end

    subgraph SSH["SSH — hybride PQ (indépendant de LE)"]
        KEXS["mlkem768x25519-sha256"]
        SIGS["ssh-mldsa44-ed25519<br/>(host, user, CA)"]
    end

    subgraph PUB["Public — Let's Encrypt"]
        LE["Feuilles ECDSA P-256 aujourd'hui<br/>PUIS profil PQ/hybride dès disponibilité<br/>(alignement automatique de la PKI interne)"]
    end

    ROOT --> LEAF
    LEAF --> UP
    ROOT -.->|"trust bundle"| UP
```

| Type de certificat | Algorithme | Signature | Durée de vie | Renouvellement |
|---|---|---|---|---|
| Racine step-ca (interne) | **ECDSA P-256** | SHA-256 | 10 ans (défaut step-ca) | Automatique avec chevauchement |
| Intermédiaire step-ca (interne) | **ECDSA P-256** | SHA-256 | 10 ans (défaut step-ca) | Automatique avant seuil |
| Feuilles internes (Caddy `*.home.lab`, services, PostgreSQL) | **ECDSA P-256** | SHA-256 | 24 h (défaut step-ca) | Auto (Caddy ACME + timer cert-renew) |
| Let's Encrypt public | **ECDSA P-256** | ECDSA/SHA-256 | 90 jours | Auto Caddy |
| SSH host/user/CA | **ssh-mldsa44-ed25519** (OpenSSH >= 10.6) | Composite ML-DSA-44 + Ed25519 | rotation auto | Auto ; KEX **`mlkem768x25519-sha256`** |

Règles cryptographiques :

- Aujourd'hui, les certificats X.509 internes (CA racine, intermédiaire,
  feuilles) suivent le profil par défaut validé de step-ca 0.31 : ECDSA
  P-256 pour la hiérarchie et les feuilles (aligné sur les feuilles ECDSA
  Let's Encrypt ; bascule PQ préparée).
- Échange de clés TLS interne : TLS 1.3 privilégié (TLS 1.2 minimum) +
  groupe hybride ML-KEM (`X25519MLKEM768` ou `SecP256r1MLKEM768`) quand
  les deux pairs le supportent.
- **Bascule post-quantique** : quand Let's Encrypt activera les
  certificats PQ/hybrides, la PKI interne basculera sur le même profil
  (ML-DSA-87 ou hybride selon le choix de LE) via la config step-ca/Caddy
  et la rotation automatique, sans refonte ni rotation manuelle.
- SSH reste en hybride post-quantique dès maintenant, indépendamment de
  Let's Encrypt : `mlkem768x25519-sha256` en KEX et
  `ssh-mldsa44-ed25519` en signatures/clés (puis `ssh-mldsa87-p384`
  quand ce sera disponible en release OpenSSH stable ; step-ca SSH
  ML-DSA dès support step-cli).
- Chaînes ECDSA compactes (~1,5 Ko/handshake) aujourd'hui ; les tests de
  handshake seront rejoués avec les chaînes PQ plus volumineuses lors de
  la bascule.

Règles de rotation :

- **Let's Encrypt (externe)** : renouvellement automatique intégré à Caddy
  (aucun cron, aucun script manuel).
- **Caddy côté client `*.home.lab`** : renouvellement automatique via ACME
  step-ca intégré à Caddy.
- **Certificats des services internes** : unité `cert-renewer` déclenchée
  par un timer systemd utilisateur (par exemple deux fois par jour avec
  jitter) ; elle lit l'expiration, renouvelle via step-ca lorsque le seuil
  est atteint (par ex. < 1/3 de la durée de vie ou < 30 jours), écrit
  `cert`/`key` atomiquement avec permissions restrictives, puis recharge ou
  redémarre uniquement le service concerné (`systemctl --user
  try-reload-or-restart` ou reload applicatif). Un reliquat/ancien
  certificat valide n'est remplacé qu'après succès du renouvellement.
- **PostgreSQL** : certificat serveur renouvelé par `cert-renewer`, puis
  rechargement automatique de PostgreSQL (`SELECT pg_reload_conf()` ou
  reload systemd) pour prendre en compte le nouveau `server.crt`/`server.key`.
- **Racine et intermédiaires step-ca** : rotation automatisée avec
  chevauchement (l'ancienne et la nouvelle racine sont acceptées pendant la
  transition) ; le bundle de confiance partagé des composants est mis à
  jour automatiquement et atomiquement, tous les conteneurs le remontent
  sans redéploiement manuel. Les clients LAN reçoivent le bundle mis à jour
  via la procédure d'exploitation automatisée/documentée.
- Toute erreur est journalisée sans secret et notifiée via Gotify si
  disponible.
- **Aucune rotation manuelle** n'est nécessaire pour les certificats
  feuilles, intermédiaires ou la racine côté plateforme.

### 7.2 PostgreSQL : TLS obligatoire et confiance CA dans tous les composants

```mermaid
flowchart LR
    subgraph CLIENTS["Clients PostgreSQL"]
        AUTH["Authelia"]
        FORGEJO["Forgejo"]
        VAULT["Vaultwarden"]
        SYNC["Sync-in"]
        GOTIFY["Gotify"]
        ARTEMIS["ActiveMQ Artemis"]
        VWAPI["vaultwarden-secrets-api"]
    end

    BUNDLE[("bundle de confiance partagé<br/>/etc/arp-homelab/ca/step-ca-root.crt<br/>(mise à jour atomique)")]
    SYNCER["cert-renewer /<br/>trust-bundle sync"]

    subgraph PGSVC["postgres.home.lab"]
        PG["PostgreSQL 18<br/>ssl=on<br/>pg_hba: hostssl uniquement"]
        PGCERT[("cert/clé serveur<br/>signés step-ca")]
    end

    AUTH -->|"TLS · sslmode=verify-full"| PG
    FORGEJO -->|"TLS · sslmode=verify-full"| PG
    VAULT -->|"TLS · sslmode=verify-full"| PG
    SYNC -->|"TLS · sslmode=verify-full"| PG
    GOTIFY -->|"TLS · sslmode=verify-full"| PG
    VWAPI -->|"TLS · sslmode=verify-full"| PG

    BUNDLE -->|"PGSSLROOTCERT /<br/>SSL_CERT_FILE / trust store"| CLIENTS
    BUNDLE -->|"vérification côté serveur"| PG
    SYNCER -->|"renouvelle + écrit atomique"| BUNDLE
    SYNCER -->|"renouvelle cert/clé + reload"| PGCERT
    PGCERT --> PG
```

Règles PostgreSQL :

- PostgreSQL écoute uniquement avec `ssl=on`, certificat et clé signés
  step-ca ; `pg_hba.conf` n'accepte que `hostssl` (les lignes `host` en
  clair sont interdites).
- Tous les clients utilisent TLS avec `sslmode=verify-full` et
  `PGSSLROOTCERT` (ou le trust store système alimenté par le bundle
  step-ca) ; aucune connexion en clair, aucun `sslmode=require`/`prefer`.
- Le bundle de confiance step-ca est monté dans chaque composant de la
  plateforme (`/etc/arp-homelab/ca/step-ca-root.crt`) et mis à jour
  automatiquement lors des rotations ; les clients non-PostgreSQL utilisent
  les variables adaptées (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`,
  `NODE_EXTRA_CA_CERTS`, trust store système, etc.).
- PostgreSQL recharge automatiquement son certificat après renouvellement
  (`SELECT pg_reload_conf()`), sans redémarrage manuel.

### 7.3 Silo S3 local : TLS natif step-ca, console OIDC et API publique

- **Rôle** : stockage objet S3/MinIO-compatible local (images `pgsty/silo`
  épinglée `RELEASE.2026-12-16T00-00-00Z`, rootless, volume
  `~/.local/share/arp-homelab/silo` en `app:app 0700`). Utilisable par les
  applications et comme cible de sauvegarde restic (`s3:https://s3.home.lab/...`).
- **Endpoints** :
  - console admin : `https://silo.ar-philipot.fr` (public, Let's Encrypt) et
    `https://silo.home.lab` (interne, step-ca) ;
  - API S3 : `https://s3.ar-philipot.fr` (public, Let's Encrypt) et
    `https://s3.home.lab` (interne, step-ca). Aucun port n'est publié sur l'hôte.
- **TLS** : Silo parle TLS nativement avec un certificat step-ca dédié
  (`certs/silo/server.crt`, SAN `silo.home.lab` + `s3.home.lab`, liens
  `public.crt`/`private.key`), renouvelé par `cert-renewer` puis redémarrage
  de `silo.service`. Caddy préserve `Host` pour les signatures S3 SigV4 et
  vérifie le certificat backend avec la racine step-ca.
- **Authentification** :
  - console : client OIDC Authelia `silo`, `authorization_policy: admins`
    (MFA + groupe LLDAP `admins`), claim `groups` ; la politique IAM Silo
    `admins` (équivalente à `consoleAdmin`) est créée idempotemment par
    `scripts/silo_init.sh` ; le mot de passe root de secours est un Podman
    secret 512 bits (`silo_root_password`).
  - API S3 : clés d'accès/secret par application créées dans la console
    (ou compte de service), signatures S3 compatibles ; aucun bucket anonyme par
    défaut.
- **Sauvegarde** : si restic cible Silo, `scripts/backup.sh` exclut
  `$HOMELAB_DATA_DIR/silo` pour éviter une sauvegarde récursive du dépôt dans
  son propre volume ; copie offsite possible via `rclone crypt` vers pCloud.

### 7.4 Portail mini-cloud : frontend SvelteKit, API REST Go, OIDC et opérations réelles

- **Frontend** : SvelteKit + Svelte 5 + TypeScript + Tailwind CSS, compilé en
  SPA statique (`adapter-static`, `ssr = false`) dans `portal/web/build` puis
  embarqué dans le binaire Go par `go:embed all:build`. Pages Vue d'ensemble,
  Services, Fiche service, Architecture et Compte ; thème clair/sombre,
  recherche globale `Ctrl/Cmd+K`, filtres instantanés, états de chargement/
  erreur/vide et confirmations d'actions. Node 22/npm ne sont présents que pour
  le développement, la CI et le stage de build du Containerfile ; le runtime
  reste une image distroless Go sans Node. Le catalogue est en lecture seule ;
  aucune page de création/modification/suppression de service n'est exposée.
- **Page `/architecture`** : schéma SVG global interactif généré côté serveur
  (accès, edge, identité/PKI, applications, données/hôte), zoom/déplacement,
  sélection d'un composant et détail de son rôle/URLs/état, mise en surbrillance
  des flux liés. JS local sans dépendance externe. La page embarque aussi la
  vue **Archify** multi-niveaux (iframe same-origin + sélecteur Contexte /
  Blocs logiques / Déploiement détaillé / Flux SSO & passkeys + plein écran) :
  sources typées `docs/archify/arp-homelab-*.architecture.json` et
  `arp-homelab-sso.sequence.json`, artefacts autonomes
  `portal/web/static/architecture-archify-*.html`. Le niveau détaillé couvre
  SSO, passkeys/WebAuthn, proxys LLDAP 17171 et Artemis 17172, flux OIDC/TLS
  et frontière hôte ; le niveau blocs logiques regroupe les responsabilités.
- **API REST + Huma** : `/api/v1/services` (lecture seule), `/api/v1/status`,
  `/api/v1/system`, `/api/v1/units`, actions/logs d'unités, `/api/v1/me`
  (avec `passkeys_url`), `/api/v1/architecture`, `/api/v1/identity`,
  `/api/v1/directory/users`, `/api/v1/directory/groups`, documentés et validés
  avec **Huma v2** (`humago` sur `http.ServeMux`). OpenAPI 3.1 généré en direct
  à `/api/v1/openapi.json` et `/api/v1/openapi.yaml` ; Swagger UI intégrée au
  portail à `/api/docs` avec assets `swagger-ui-dist 5.34.0` vendorisés
  localement. Une **API GraphQL unifiée** complète REST sur
  `POST /api/v1/graphql` (identité, annuaire, services, santé, système,
  unités, logs, architecture et mutation `unitAction` mirrorant les actions
  REST). La page `/identity` expose Authelia (identité centralisée) et LLDAP
  (équivalent AD/groupes) en lecture seule avec lien vers LLDAP UI pour
  l'administration. Authentification par session OIDC Authelia, CSRF et
  contrôle d'origine ; actions et logs réservés au groupe `admins`. La CSP
  stricte du portail autorise `script-src 'self'` plus le hash SHA-256 du
  script inline de fallback SvelteKit, calculé depuis `build/index.html`.
- **SSO** : la session OIDC du portail crée le cookie Authelia partagé
  `.ar-philipot.fr` ; les liens « Ouvrir » pointent vers les URLs publiques
  des services (consentement OIDC implicite) pour éviter toute reconnexion
  par ressource. Le catalogue est re-fusionné depuis le seed au démarrage
  pour propager ces URLs. Le portail expose aussi « Passkeys & MFA »
  (espace Authelia), un listener interne `17171` de proxy SSO LLDAP et un
  listener interne `17172` de proxy SSO Artemis/Hawtio ; tous deux acceptent
  uniquement les requêtes de `internal-tls`, exigent
  `Remote-User`/`Remote-Groups` (`admins`) et ouvrent une session
  administrateur côté serveur sans login local.
- **Opérations réelles** : le portail interroge `portal-agent` via un socket
  Unix local et un jeton Podman secret. L'agent systemd utilisateur expose une
  API allowlistée (`start`, `stop`, `restart`, `reload`, logs
  `journalctl --user`, métriques système CPU/RAM/swap/partitions clés) ;
  l'arrêt et le redémarrage des unités critiques (`step-ca`, `caddy`,
  `internal-tls`, `authelia`, `lldap`, `postgres`, `portal`, agent) sont
  refusés sauf `force: true` explicite par un administrateur (confirmation et
  audit).
  Le conteneur du portail n'a **jamais** accès au socket Podman ni à D-Bus.
- **Audit** : actions et échecs journalisés en JSON dans `journald` sans secret.

## 8. Flux CrowdSec

```mermaid
flowchart LR
    Internet(("Internet")) --> CADDY["Caddy<br/>(bouncer CrowdSec)"]
    CADDY -->|"requêtes"| APPS["Applications<br/>homelab-net"]
    CADDY -->|"logs JSON / fichiers"| CROWDSEC["CrowdSec<br/>(parser + décisions)"]
    CROWDSEC -->|"API décisions"| BOUNCER["Bouncer CrowdSec<br/>(module Caddy)"]
    BOUNCER -.->|"blocage IP"| CADDY
    CROWDSEC -->|"notifications"| GOTIFY["Gotify"]
```

## 9. Flux des secrets

```mermaid
sequenceDiagram
    autonumber
    participant Admin as Admin
    participant Boot as bootstrap / Makefile
    participant Local as ~/.config/arp-homelab/secrets<br/>(chmod 600, hors Git)
    participant PS as Podman secrets
    participant Units as Quadlets systemd --user
    participant Svc as Services
    participant VW as Vaultwarden + vaultwarden-secrets-api
    participant App as Application externe

    Admin->>Boot: make deploy
    Boot->>Local: génère les secrets manquants (sans affichage)
    Boot->>PS: podman secret create depuis les fichiers
    Boot->>Units: rend les configs (placeholders) + installe les Quadlets
    Units->>Svc: démarre avec Secret= / EnvironmentFile=
    Svc->>PS: monte les secrets (fichiers /run/secrets ou env)
    Note over Boot,App: Les secrets de bootstrap ne transitent jamais par Git,<br/>les logs ou les réponses de l'agent.
    Svc->>VW: stocke/consomme les secrets applicatifs
    App->>VW: appel API avec clé à scope (une clé par app)
    VW-->>App: secret applicatif (ex. identifiants MQTT, OIDC)
```

Règles :

- Aucune valeur réelle dans le dépôt, les templates, les exemples ou les
  fichiers de config rendus avec des placeholders.
- `.env`, `secrets/`, `*.pem`, `*.key`, `*.kdbx` etc. sont ignorés par Git.
- Les secrets de bootstrap sont générés localement (`chmod 600`) et
  exposés aux conteneurs via Podman secrets ou fichiers montés.
- Les secrets applicatifs sont gérés à terme par Vaultwarden +
  vaultwarden-secrets-api avec des clés API à scope par application.
- Le dépôt interdit la lecture/écriture des dossiers `.ssh` et des fichiers
  de credentials JSON connus.

## 10. Déploiement et structure du dépôt

```mermaid
flowchart LR
    Repo["arp-homelab<br/>(Git platform/infra)"] --> Make["Makefile"]
    Make --> Check["make check<br/>lint · validate · scan anti-secrets"]
    Make --> Secrets["make secrets-init"]
    Make --> Render["make render"]
    Make --> Install["make install / deploy"]
    Secrets --> PS[("Podman secrets")]
    Secrets --> Local[("~/.config/arp-homelab/secrets<br/>chmod 600 · gitignored")]
    Render --> Cfg[("~/.config/arp-homelab/")]
    Install --> Q[("~/.config/containers/systemd/")]
    Q --> SD["systemd --user"]
    SD --> Ctr["Conteneurs rootless<br/>homelab-net"]
    Cfg --> Ctr
    PS --> Ctr
```

```mermaid
flowchart TB
    subgraph Repo["arp-homelab (dépôt platform/infra)"]
        DOC["docs/architecture.md<br/>docs/operations.md<br/>docs/external-apps.md"]
        HOST["host/<br/>firewalld · sysctl · cockpit · quadletman"]
        QUAD["quadlet/<br/>00-dns · 01-security-pki · 02-ingress · 03-security-detection · 04-data · 05-identity · 06-messaging · 07-applications"]
        CONF["config/<br/>templates par service"]
        APPS["apps/<br/>contrat applications externes<br/>(pas de code métier)"]
        SCRIPTS["scripts/<br/>bootstrap · secrets-init · render · install · validate · scan-secrets"]
    end
    QUAD --> SD["systemd --user"]
    CONF --> RENDER["configs rendues"]
    SCRIPTS --> RENDER
    SCRIPTS --> SD
    APPS -.->|"plus tard"| QM["quadletman<br/>compartiments applications externes"]
    HOST --> SYS["firewalld · sysctl · Cockpit · quadletman"]
```

## 11. Contrat applications externes (prévu pour plus tard)

```mermaid
flowchart LR
    AppRepo["Dépôt application métier<br/>(séparé)"] -->|build / push| Image["Image Podman<br/>localhost/... ou registre OCI"]
    AppRepo -->|"contrat : nom, variables, secrets,<br/>domaine, volumes, ressources"| Platform["arp-homelab<br/>(platform/infra)"]
    Image --> Runtime["Conteneur / compartiment quadletman"]
    Platform -->|"Quadlet / config rendue"| Runtime
    Runtime --> Net["homelab-net ou compartiment"]
    Caddy["Caddy"] -->|"reverse_proxy nom:port"| Runtime
    Authelia["Authelia"] -.->|"OIDC / forward_auth"| Caddy
    VW["vaultwarden-secrets-api"] -.->|"secrets à scope"| Runtime
```

Les applications métier ne sont pas dans `arp-homelab`. Leur code vit
dans des dépôts séparés et produit une image Podman locale ou distante.
Leur déploiement runtime utilisera quadletman (compartiments dédiés) et
le contrat documenté dans `docs/external-apps.md`.

## 12. Tableau récapitulatif des composants

| Composant | Couche | Accès public | Accès interne (HTTPS step-ca) | Port interne | Dépend de |
|---|---|---|---|---|---|
| Technitium DNS | 0 | `technitium.ar-philipot.fr` (OIDC natif/Authelia) | `technitium.home.lab` (TLS step-ca, OIDC natif) | 5380 UI sur 127.0.0.1 uniquement, 53 DNS | — |
| step-ca | 4 (Sécurité/PKI) | non | `step-ca.home.lab` | 9000 ACME | Technitium |
| Caddy | 0 | 80/443 | — | 80/443 | Technitium, step-ca |
| LLDAP | 1 | `lldap-ui.ar-philipot.fr` (forward_auth + proxy SSO portail, aucun login local) | `lldap.home.lab` (LDAP/LDAPS), `lldap-ui.home.lab` | 3890 LDAP, 636 LDAPS, 17170 UI, 17171 proxy SSO interne | Technitium |
| Authelia | 1 | `auth.ar-philipot.fr` (OIDC + passkeys/WebAuthn + MFA) | `authelia.home.lab` | 9091 | LLDAP, PostgreSQL, Technitium |
| PostgreSQL 18 | 2 | non | `postgres.home.lab` | 5432 TLS | — |
| Silo S3 | 2 (Données) | `silo.ar-philipot.fr` (console OIDC), `s3.ar-philipot.fr` (API S3) | `silo.home.lab` (console), `s3.home.lab` (API S3) | 9000 API TLS, 9001 console TLS | Authelia (OIDC `admins` + MFA), step-ca |
| ActiveMQ Artemis 2.57+ | 2 (Sécurité/MQTT) | non | `artemis.home.lab` (console via proxy SSO portail) | 8883 MQTTS, 8884 WSS, 8161 UI Interne, 17172 proxy SSO interne, 61616 CORE cluster interne | Authelia (OIDC JWT MQTT + forward_auth console + proxy SSO), comptes locaux admin/mqtt |
| Forgejo | 3 | `forgejo.ar-philipot.fr` (forward_auth + trusted headers SSO) | `forgejo.home.lab` | 3000 TLS | PostgreSQL, Authelia |
| Forgejo Runner | 3 | non | interne | — | Forgejo |
| Vaultwarden | 3 | `vault.ar-philipot.fr` (OIDC) | `vault.home.lab` | 80 TLS | PostgreSQL, Authelia |
| vaultwarden-secrets-api | 3 | `vaultwarden-secrets-api.ar-philipot.fr` (forward_auth) | `vaultwarden-secrets-api.home.lab` | 8080 TLS | Vaultwarden |
| wg-easy | 3 | `vpn.ar-philipot.fr` (UI) + 51820/udp | `wg-easy.home.lab` | 51821 UI TLS, 51820/udp | Authelia |
| Sync-in | 3 | `sync.ar-philipot.fr` | `sync.home.lab` | 3000 TLS | PostgreSQL, Authelia |
| Gotify | 3 | `gotify.ar-philipot.fr` | `gotify.home.lab` | 80 TLS | PostgreSQL, Authelia |
| Site statique Nginx | 3 | `ar-philipot.fr` | `static.home.lab` | 80 TLS | — |
| Portail mini-cloud | 3 | `portal.ar-philipot.fr` (OIDC natif) | `portal.home.lab` (OIDC natif) | 8080 HTTP derrière `internal-tls` | Authelia (OIDC PKCE + MFA), `portal-agent` (actions systemd) |
| quadletman | 3 | `quadletman.ar-philipot.fr` (forward_auth admins + MFA) | `quadletman.home.lab` | 8080 hôte TLS/Authelia | Authelia, Caddy |
| CrowdSec | 4 | `crowdsec.ar-philipot.fr` (forward_auth admins + MFA) | `crowdsec.home.lab` | 8080 API TLS | Caddy logs |

Tous les upstreams internes de Caddy sont en HTTPS avec un certificat signé
par step-ca (natif ou sidecar terminateur TLS). Aucun port applicatif n'est
publié sur l'hôte en dehors de Caddy, DNS, VPN, SSH et Cockpit.

## 13. Domaines et secrets attendus

| Élément | Variable / référence | Valeur par défaut |
|---|---|---|
| Domaine interne | `INTERNAL_DOMAIN` | `home.lab` |
| Domaine public | `PUBLIC_DOMAIN` | `ar-philipot.fr` |
| Sous-domaines publics | `PUBLIC_HOSTS` | `ar-philipot.fr`, `auth`, `vault`, `forgejo`, `gotify`, `sync`, `vpn`, `technitium`, `artemis`, `silo`, `s3`, `portal`, `lldap-ui`, `crowdsec`, `quadletman`, `vaultwarden-secrets-api` |
| Sous-domaines internes | `INTERNAL_HOSTS` | `technitium`, `lldap`, `lldap-ui`, `authelia`, `artemis`, `quadletman`, `step-ca`, `cockpit`, `silo`, `s3`, `portal`, `crowdsec`, `vaultwarden-secrets-api` |
| Domaines Silo | `SILO_DOMAIN`, `S3_DOMAIN` | `silo.ar-philipot.fr` (console), `s3.ar-philipot.fr` (API S3) |
| Domaine Portail | `PORTAL_DOMAIN` | `portal.ar-philipot.fr` (public), `portal.home.lab` (interne) |
| Port Portail | `PORTAL_PORT` | 8080 (non publié sur l'hôte) |
| Ports Silo | `SILO_API_PORT`, `SILO_CONSOLE_PORT` | 9000 API S3, 9001 console (non publiés sur l'hôte) |
| Zone LAN | `LAN_CIDR` | à définir selon l'interface (configurable) |
| Port HTTP Caddy | `CADDY_HTTP_PORT` | `80` (ou `8000` si NAT box inchangé) |
| Port HTTPS Caddy | `CADDY_HTTPS_PORT` | `443` (ou `4430` si NAT box inchangé) |
| Secrets bootstrap | fichiers `~/.config/arp-homelab/secrets/*` + Podman secrets | générés localement |
| Secrets OIDC/apps | Vaultwarden / vaultwarden-secrets-api | clés à scope par application |
| Rotation certificats publics | Caddy ACME Let's Encrypt | automatique |
| Rotation certificats internes Caddy | Caddy ACME step-ca | automatique |
| Rotation certificats services internes | `cert-renewer` + timer systemd | automatique (seuil/expiration) |

## 13bis. Cycle de vie : update, rollback (outils natifs)

```mermaid
flowchart TB
    subgraph CFG["Configs / unités — Git + Quadlet idempotent"]
        GIT["Git tags/commits<br/>(historique des releases)"] --> INST["./install.sh"]
        INST --> QUAD["Render configs + Quadlets<br/>systemctl --user daemon-reload"]
        RBG["Rollback config:<br/>git checkout <tag> && ./install.sh"] --> INST
    end

    subgraph IMG["Images de conteneurs — Podman auto-update natif"]
        TIMER["podman-auto-update.timer<br/>(timer systemd Podman + drop-in)"] --> AU["podman auto-update<br/>--rollback (défaut)"]
        AU -->|"tire nouvelle image"| RESTART["Redémarre l'unité systemd/Quadlet"]
        RESTART -->|"succès healthcheck/ready"| KEEP["Nouvelle image conservée"]
        RESTART -->|"échec"| RBIMG["Podman revient à l'image précédente<br/>et redémarre l'unité"]
    end

    subgraph DATA["Données / sauvegardes — outils standards"]
        BACKUP["restic / borgmatic + pg_dump<br/>(hors dépôt infra)"]
        MIG["Migrations DB : expand/contract<br/>(compatible N-1)"]
    end

    GIT -.-> BACKUP
```

- **Pas de gestionnaire de releases maison** : Git (tags/commits) est la
  source de vérité et l'historique de configuration ; un rollback est
  `git checkout <tag-ou-commit> && ./install.sh`.
- **Podman auto-update** (natif) gère les images : `AutoUpdate=registry|local`
  dans chaque Quadlet, timer systemd `podman-auto-update.timer`, rollback
  automatique en cas d'échec de redémarrage (`--rollback` par défaut),
  `make check-updates` = `podman auto-update --dry-run`.
- **Secrets/certificats/données** ne sont pas versionnés dans Git ; les
  sauvegardes utilisent restic/borgmatic/`pg_dump` (outils standards).
- Migrations de données : modèle expand/contract pour rester compatible N-1.

## 14. Ce que le déploiement ne fait pas

- Il ne lit, ne copie et ne modifie aucun fichier de `~/src`, aucun script
  cron ni aucun conteneur de l'ancienne stack.
- Il ne contient aucun secret réel dans Git.
- Il ne publie pas les ports des applications sur l'hôte.
- Il ne supprime rien de l'ancien déploiement sans décision explicite de
  bascule.

## 15. Notes d'implémentation (garanties opérationnelles)

- **Secrets** : générés localement une seule fois dans
  `~/.config/arp-homelab/secrets/` (`0600`) avec `secrets.token_urlsafe(64)`
  (64 octets CSPRNG = 512 bits, ~86 caractères). Jamais dans Git, jamais
  affichés, jamais écrasés lors des mises à jour.
- **Configs rendues vs fichiers persistants** : les templates `.tpl` et
  `*.env.example` sont régénérés à chaque `./install.sh` (mode `0600` pour les
  `.env` locaux, secrets substitués depuis les fichiers locaux). Les secrets,
  `install.env` et les données ne sont créés que s'ils sont absents.
- **Propriété des données** : `HOMELAB_DATA_DIR` appartient à `app:app`
  (`0700`), l'install refuse root/sudo, et un contrôle post-install échoue si
  un fichier sort de `app:app`. Les images non-root reçoivent
  `UserNS=keep-id:uid=<uid>,gid=<gid>` (auto-détecté ou override
  `USERNS_<SERVICE>`), les images root utilisent le mapping rootless
  `conteneur 0 → app`.
- **Pare-feu** : firewalld ouvre HTTP/HTTPS, ports Caddy et VPN ; DNS et
  Cockpit sont limités au `LAN_CIDR` par rich rules.
- **Logs** : tous les conteneurs utilisent `LogDriver=journald` ; Caddy écrit
  en plus son fichier JSON pour CrowdSec.
- **Limites connues avant bascule réelle** : initialisation step-ca/émission
  des certificats services et sidecars TLS, healthchecks/Notify=healthy pour
  le rollback Podman, sauvegardes restic/borgmatic + pg_dump, test de bout en
  bout sur clone/VM. Côté SSO, les URLs `*.home.lab` gardent une session
  distincte du domaine public ; LLDAP UI et la console Artemis/Hawtio sont
  couvertes par les proxys SSO du portail (sans désactivation de la sécurité
  de l'annuaire ni du broker).
