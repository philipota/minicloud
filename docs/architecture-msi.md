# Architecture MSI — conteneur technique dans le pod

Ce document décrit le fonctionnement de la **Managed System Identity** (MSI)
MiniCloud en mode `local-systemd-podman`. Le principe est le même qu'une
identité de workload Azure : l'application ne manipule **aucun secret durable**
et demande un jeton court à un **sidecar local** via `localhost`.

## 1. Vue macroscopique orientée Kubernetes

> **Statut** : cette vue est le **modèle logique cible** orienté Kubernetes/k3s.
> Le runtime k3s n'est pas encore implémenté dans le code actif (voir le
> [brouillon k3s](drafts/k3s-multinode.md)) ; le mode local supporté réalise la
> même logique avec un pod Podman et une unité systemd.

```mermaid
flowchart TB
    subgraph CP["CONTROL PLANE MINICLOUD — minicloudd"]
        direction LR
        API["API REST + RBAC + Audit"]
        RECON["Reconciler des ressources"]
        IDP["MiniCloud Identity<br/>POST /identity/{tenant}/v1/token"]
        PKI["PKI interne<br/>CA + feuille ECDSA P-256"]
        API --> RECON
        API --> IDP
        RECON --> PKI
    end

    subgraph K8S["CLUSTER KUBERNETES / K3S — namespace minicloud (logique cible)"]
        direction TB
        subgraph OBJ["Objets déclaratifs par ressource"]
            direction LR
            WORK["StatefulSet / Deployment<br/>minicloud-UID — replicas: 1"]
            SVC["Service ClusterIP<br/>ports applicatifs et TLS"]
            SEC["Secret minicloud-UID-msi<br/>config.json + fullchain + key + ca"]
            CA["ConfigMap minicloud-ca<br/>trust bundle CA interne"]
            NP["NetworkPolicy<br/>isolation par pod"]
        end

        KUBELET["kubelet / runtime du nœud<br/>scheduling et montage des volumes"]

        subgraph POD["POD minicloud-UID-0 — une seule unité de scheduling"]
            direction LR
            APP["Conteneur applicatif<br/>aucun secret MSI monté<br/>IDENTITY_ENDPOINT = localhost:42690"]
            MSI["Conteneur technique MSI<br/>image minicloud<br/>commande minicloud-sidecar msi<br/>127.0.0.1:42690"]
            TLS["Conteneur TLS optionnel<br/>minicloud-sidecar tls"]
            APP ---|"loopback du pod"| MSI
            APP --- TLS
            MSI --- TLS
        end
    end

    RECON -->|"applique les objets via l'API K8s"| WORK
    WORK -->|"déploie"| KUBELET
    KUBELET -->|"démarre les conteneurs"| APP
    KUBELET -.->|"monte le Secret read-only"| MSI
    KUBELET -.->|"monte le ConfigMap trust bundle"| APP
    SVC -->|"expose les ports du workload"| TLS
    NP -.->|"restreint le trafic"| APP
    NP -.->|"restreint le trafic"| MSI

    SEC -.->|"volume readOnly<br/>sidecar MSI uniquement"| MSI
    CA -.->|"trust bundle"| APP
    CA -.->|"trust bundle"| MSI
    APP -->|"GET/POST token local<br/>X-IDENTITY-HEADER ou Metadata: true"| MSI
    MSI -->|"assertion ES256<br/>client_credentials"| IDP
    IDP -->|"JWT RS256 5 min"| MSI
    APP -->|"Authorization: Bearer JWT"| API

    classDef cp fill:#e0f2fe,stroke:#0284c7,stroke-width:2px,color:#0c4a6e
    classDef k8s fill:#ecfdf5,stroke:#059669,stroke-width:2px,color:#064e3b
    classDef data fill:#f5f3ff,stroke:#7c3aed,stroke-width:2px,color:#4c1d95
    classDef pod fill:#fff7ed,stroke:#ea580c,stroke-width:2px,color:#7c2d12
    class API,RECON,IDP,PKI cp
    class WORK,SVC,NP,KUBELET k8s
    class SEC,CA data
    class APP,MSI,TLS pod
```

### Lecture des grosses briques

| Brique Kubernetes | Rôle | Équivalent dans le mode local implémenté |
|---|---|---|
| **Control plane `minicloudd`** | API, réconciliation, RBAC/audit, MiniCloud Identity, PKI interne, émission des bundles | Même binaire `minicloudd` lancé par systemd |
| **StatefulSet / Deployment** | Décrit le workload et son pod ; une seule unité de scheduling par ressource | Unité systemd `minicloud-<uid>.service` |
| **Pod `minicloud-UID-0`** | Conteneurs co-localisés sur un même nœud, **namespace réseau partagé** | Pod Podman `minicloud-<uid>-pod` |
| **Conteneur `app`** | Exécute l'application ; ne voit ni clé privée ni certificat MSI | Conteneur Podman `minicloud-<uid>` |
| **Conteneur `msi-sidecar`** | Conteneur technique du même pod : `minicloud-sidecar msi`, écoute uniquement `127.0.0.1:42690` | Conteneur Podman `minicloud-<uid>-msi` |
| **Conteneur `tls-sidecar`** | Terminaison TLS optionnelle des ports publiés | Conteneur Podman `minicloud-<uid>-tls` |
| **Secret `minicloud-UID-msi`** | Certificat, clé privée et `config.json` de l'identité ; monté **uniquement** dans `msi-sidecar` | Répertoire hôte `<state-dir>/msi/<uid>/` monté read-only dans le sidecar |
| **ConfigMap `minicloud-ca`** | Trust bundle de la CA interne, monté dans les conteneurs qui en ont besoin | Fichier trust bundle monté dans le pod |
| **Service ClusterIP** | Expose les ports applicatifs/TLS **jamais** le port MSI `42690` | Ports Podman publiés sur `127.0.0.1` via le sidecar TLS |
| **NetworkPolicy** | Restreint les flux entrants/sortants du pod | Isolation réseau du pod et publication loopback uniquement |
| **ServiceAccount Kubernetes** | **Non utilisé** pour l'identité MiniCloud : aucun jeton SA Kubernetes n'est nécessaire au workload | Sans objet en mode Podman |

### Points clés de la logique « pod avec conteneur MSI »

1. **Le MSI n'est pas un Service, un DaemonSet ni un pod séparé** : c'est un
   **conteneur sidecar du même Pod**, donc dans le même namespace réseau et sur
   la même boucle locale `127.0.0.1:42690`.
2. Le conteneur applicatif ne monte **jamais** le Secret/certificat MSI ; il
   possède seulement les variables de découverte (`IDENTITY_ENDPOINT`,
   `IDENTITY_HEADER`, `MSI_ENDPOINT`, `MSI_SECRET`,
   `AZURE_POD_IDENTITY_AUTHORITY_HOST`) et le trust bundle CA.
3. Le Secret MSI est monté **volume read-only uniquement dans le conteneur
   `msi-sidecar`**. Le port `42690` n'est jamais exposé par un Service et
   aucune `NetworkPolicy` n'autorise son accès depuis l'extérieur du pod.
4. Le conteneur applicatif appelle le sidecar en local, le sidecar signe une
   assertion ES256 et l'échange contre un jeton RS256 court auprès de
   `MiniCloud Identity` ; l'application n'utilise que le jeton Bearer obtenu.
5. L'identité MiniCloud est **indépendante du ServiceAccount Kubernetes** :
   même si un pod k3s possède un ServiceAccount, le token Kubernetes n'est pas
   utilisé comme identité MSI (et le jeton SA peut être désactivé avec
   `automountServiceAccountToken: false`).
6. En mode local, le pod Podman et l'unité systemd sont l'équivalent exact de
   cette topologie ; le mode k3s ne remplace que la couche d'orchestration,
   pas le rôle du conteneur MSI.

## 2. Vue d'ensemble — mode local implémenté

```mermaid
flowchart TB
    subgraph Host["Hôte Linux — runtime local-systemd-podman"]
        subgraph CP["Control plane minicloudd"]
            API["API REST / OpenAPI"]
            MSI["Service MSI<br/>émission des certificats et bundles"]
            PKI["PKI interne<br/>CA + feuilles ECDSA P-256"]
            DB[("Base Ent<br/>ManagedIdentity + fingerprint")]
            TOK["POST /identity/{tenant}/v1/token<br/>assertion ES256 → JWT RS256"]
            API --- MSI
            MSI --> PKI
            MSI --> DB
            API --> TOK
        end

        subgraph State["state-dir"]
            Leaves["pki/leaves/msi-*<br/>clé privée + chaîne du certificat"]
            Bundle["msi/UID/<br/>config.json + *-fullchain.pem<br/>*-key.pem + *-ca.crt"]
        end

        subgraph Pod["Podman pod minicloud-UID-pod — namespace réseau partagé"]
            App["Conteneur applicatif<br/>aucun certificat MSI<br/>IDENTITY_ENDPOINT localhost"]
            Sidecar["Conteneur technique MSI<br/>minicloud-UID-msi<br/>minicloud-sidecar msi<br/>127.0.0.1:42690"]
            TLS["Sidecar TLS optionnel<br/>minicloud-UID-tls<br/>porte les ports publiés"]
            App --- Sidecar
            App --- TLS
            Sidecar --- TLS
        end
    end

    API --> MSI
    PKI --> Leaves
    Leaves --> Bundle
    Bundle -.->|"monté read-only<br/>dans le sidecar uniquement"| Sidecar
    App -->|"localhost:42690<br/>X-IDENTITY-HEADER: minicloud<br/>ou Metadata: true"| Sidecar
    Sidecar -->|"POST client_credentials<br/>+ client_assertion ES256"| TOK
    TOK -->|"JWT RS256 5 min<br/>hash enregistré"| Sidecar
    Sidecar -->|"access_token court"| App
    App -->|"Authorization: Bearer"| API
    DB -.->|"principal + rôles"| API
```

### Ce que contient le pod

| Élément | Rôle |
|---|---|
| `minicloud-UID-pod` | Pod Podman : les conteneurs partagent le namespace réseau. Le port MSI n'est **jamais publié** sur l'hôte. |
| Conteneur applicatif | Exécute l'image de la ressource. Il ne reçoit ni certificat ni clé privée MSI ; uniquement les variables `IDENTITY_ENDPOINT`, `IDENTITY_HEADER`, `MSI_ENDPOINT`, `MSI_SECRET`, `AZURE_POD_IDENTITY_AUTHORITY_HOST` et le trust bundle de la CA interne. |
| `minicloud-UID-msi` | Conteneur technique (`minicloud-sidecar msi`) : lit `/run/minicloud/msi/config.json` et les certificats montés en lecture seule, expose `GET`/`POST` sur `127.0.0.1:42690`, sélectionne l'identité et échange l'assertion contre un jeton. |
| `minicloud-UID-tls` | Sidecar TLS optionnel qui termine TLS sur les ports publiés et relaie vers le conteneur applicatif. Indépendant de la MSI. |
| `<state-dir>/msi/UID/` | Bundle généré par `minicloudd` : `config.json`, `*-fullchain.pem`, `*-key.pem`, `*-ca.crt`. Monté **uniquement** dans le sidecar MSI. |
| `<state-dir>/pki/leaves/msi-*` | Stockage PKI des feuilles : identité système (`msi-UID`) ou user-assigned (`msi-uai-principalUID`). Seule l'empreinte est stockée en base. |

## 3. Séquence complète

```mermaid
sequenceDiagram
    autonumber
    participant Admin as Administrateur / OpenTofu
    participant API as minicloudd API
    participant PKI as PKI interne
    participant State as state-dir
    participant RT as systemd + Podman
    participant App as Conteneur applicatif
    participant Sidecar as Conteneur MSI
    participant Token as Endpoint token

    Admin->>API: PUT .../resources/UID/identity
    API->>API: crée ManagedIdentity + Principal + assignment
    API->>PKI: EnsureLeaf(msi-* ou msi-uai-*)
    PKI-->>API: certificat ECDSA P-256 + clé privée
    API->>State: écrit le bundle msi/UID/ + fingerprint en base
    API->>RT: régénère l'unité systemd et démarre le pod
    RT-->>Sidecar: monte le bundle en read-only dans /run/minicloud/msi
    RT-->>App: injecte les variables IDENTITY_*/MSI_* et le trust bundle
    Note over App,Sidecar: même namespace réseau, aucun port MSI publié

    App->>Sidecar: GET/POST http://127.0.0.1:42690/msi/token?resource=api://minicloud/all
    Note over App,Sidecar: X-IDENTITY-HEADER: minicloud ou Metadata: true
    Sidecar->>Sidecar: sélectionne l'identité (système par défaut ou sélecteur)
    Sidecar->>Token: POST /identity/{tenant}/v1/token<br/>client_credentials + client_assertion ES256
    Token->>PKI: vérifie chaîne x5c + fingerprint + JTI
    PKI-->>Token: assertion valide
    Token->>API: vérifie principal actif + tenant
    Token-->>Sidecar: JWT RS256 5 min + token enregistré haché
    Sidecar-->>App: access_token (cache local avant expiration)

    App->>API: GET/POST ... avec Authorization: Bearer JWT
    API->>API: signature + jeton présent et non révoqué + RBAC
    API-->>App: 200 ou 403
```

## 4. Détail des échanges

### 4.1 Émission et montage du certificat

1. `PUT .../identity` attache une identité système, ou remplace la liste des
   identités user-assigned rattachées à la ressource.
2. `minicloudd` crée le principal `managed_identity`, l'identité et
   l'assignation ; il émet ou réutilise une feuille **ECDSA P-256** via la PKI
   interne, avec `ClientAuth` et l'URI `urn:minicloud:msi:<principalUID>`.
3. L'empreinte du certificat est enregistrée en base ; la clé privée reste
   dans `<state-dir>/pki/leaves/...` puis est copiée dans
   `<state-dir>/msi/<uid>/` avec les permissions `0700`/`0600`.
4. Le runtime génère l'unité systemd `minicloud-<uid>.service` et crée le pod
   Podman. Le répertoire `msi/<uid>` est monté uniquement sur
   `/run/minicloud/msi` dans le conteneur `minicloud-<uid>-msi` ; le conteneur
   applicatif ne le voit pas.
5. Le conteneur applicatif reçoit seulement les variables de découverte et le
   trust bundle `SSL_CERT_FILE`/`REQUESTS_CA_BUNDLE`/`NODE_EXTRA_CA_CERTS`/
   `PGSSLROOTCERT`/`CURL_CA_BUNDLE` pointant sur `/etc/minicloud/ca/trust-bundle.pem`.

### 4.2 Sélection de l'identité par le sidecar

Le sidecar expose :

- `GET|POST http://127.0.0.1:42690/msi/token` avec l'en-tête
  `X-IDENTITY-HEADER: minicloud` ;
- `GET|POST http://127.0.0.1:42690/metadata/identity/oauth2/token` avec
  `Metadata: true` (compatibilité IMDS/MSAL).

Paramètres acceptés : `resource` ou `scope`, et au plus un sélecteur parmi
`client_id`, `object_id`, `msi_res_id` (ou `mi_res_id`). Règles :

- une seule identité attachée → elle est utilisée par défaut ;
- plusieurs identités dont une `SystemAssigned` → l'identité système est
  utilisée par défaut ;
- plusieurs identités user-assigned sans identité système → un sélecteur est
  obligatoire ;
- un sélecteur inconnu ou plusieurs sélecteurs simultanés → erreur `400`.

### 4.3 Assertion et jeton

1. Le sidecar lit la chaîne et la clé privée de l'identité sélectionnée.
2. Il construit une assertion **ES256** (`client_assertion_type=
   urn:ietf:params:oauth:client-assertion-type:jwt-bearer`) avec en-tête
   `x5c`, `iss=sub=client_id`, `aud=<URL token>`, `jti` aléatoire et une durée
   courte (5 min par défaut, 10 min maximum).
3. L'endpoint `POST /identity/{tenant}/v1/token` vérifie la chaîne contre le
   trust bundle interne, l'audience, la fenêtre temporelle, le `jti` (anti-rejeu
   persistant), l'empreinte stockée et l'état du principal. Pour une identité
   user-assigned sans certificat interne valide, il peut aussi vérifier une
   assertion OIDC fédérée selon les `federatedIdentityCredentials` configurés.
4. Le jeton émis est un **JWT RS256 de 5 minutes** (`idtyp=app`, `tid`, `oid`,
   `client_id`, `resource_uid`, `sub`, `aud`, `jti`), enregistré haché dans le
   magasin de jetons pour révocation/introspection immédiates.
5. Le sidecar met en cache le jeton pour la clé
   `(client_id, resource, empreinte du certificat)` jusqu'à moins d'une minute
   de l'expiration, puis le renvoie à l'application.

### 4.4 Utilisation par l'application

L'application appelle l'API MiniCloud avec `Authorization: Bearer <JWT>`. À
chaque requête, le serveur :

1. vérifie la signature RS256 et la durée de vie ;
2. vérifie que le jeton est présent et non révoqué dans le magasin de jetons ;
3. résout l'identité managée et le principal associés (`idtyp=app`, `tid`,
   `client_id`, `oid`, `resource_uid`) ;
4. refuse si le principal est désactivé ou si l'identité a été supprimée ;
5. applique le RBAC et les restrictions propres aux identités managées
   (permissions d'administration/sensibles interdites).

## 5. Révocation, rotation et limites

- **Suppression d'identité** : `DELETE .../identity` retire l'assignation ou
  l'identité, supprime le bundle et les feuilles associées ; les jetons ne
  résolvent plus et sont refusés.
- **Révocation d'un jeton** : `POST /identity/{tenant}/v1/revoke` révoque le
  jeton ; `introspect` renvoie `active: false`. Les validateurs strictement
  hors ligne ne voient la révocation qu'à l'expiration (5 min par défaut) ;
  utiliser l'introspection pour une révocation immédiate.
- **Rotation PKI** : la maintenance de `minicloudd` fait tourner la CA et les
  feuilles, met à jour les empreintes et resynchronise les bundles ; les
  redémarrages de pod rechargent les certificats.
- **Isolation** : le côté applicatif ne contient ni clé privée ni certificat ;
  le port `42690` reste sur la boucle locale du pod ; le sidecar tourne avec
  les mêmes restrictions de privilèges que les autres conteneurs du pod
  (`--cap-drop=ALL`, limites CPU/mémoire, utilisateur non-root configuré).
- **Compatibilité** : les variables `IDENTITY_ENDPOINT`/`IDENTITY_HEADER` et
  `MSI_ENDPOINT`/`MSI_SECRET` suivent le contrat App Service/MSAL ; le sidecar
  accepte aussi `client_id`/`object_id`/`msi_res_id` et `scope=.../.default`.

## 6. Références de code

- Émission des certificats, bundles et synchronisation :
  `internal/server/msi.go` (`ensureManagedIdentityCertificate`,
  `syncResourceSidecarBundle`, `SyncManagedIdentityCertificates`,
  `RunMaintenance`).
- Endpoint token et vérification des assertions :
  `internal/server/identity_provider_handlers.go` (`handleIdentityToken`),
  `internal/msi/assertion.go` (`BuildAssertion`, `VerifyAssertion`).
- Sidecar HTTP : `internal/msi/agent.go` (`Agent.handleToken`, `Agent.token`).
- Unité systemd, pod et montages : `internal/runtime/local/unit.go`
  (`renderUnit`), `internal/runtime/local/driver.go`.
- Chemins et constantes : `internal/msi/path.go`.
- Spécification détaillée historique :
  `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`.
