# Architecture MiniCloud — vue d'ensemble

Ce document est le point d'entrée architectural pour les **architectes**, les
**ops** et les **développeurs**. Il présente les composants, leurs
responsabilités, les flux principaux, les frontières de sécurité et les choix
structurants. L'inventaire exhaustif des fonctions et contrats se trouve dans
[la référence technique détaillée](architecture.md).

## 1. Objectifs et principes

MiniCloud est un **control plane homelab** qui expose un modèle de cloud
générique et des services applicatifs auto-hébergés sur un hôte Linux ou un
cluster k3s mono-nœud.

Objectifs :

- fournir une API et un portail cohérents pour gérer tenants, projets, groupes
  de ressources, ressources et opérations asynchrones ;
- rester **vendor-neutral** : les contrats publics ne dépendent pas d'un
  fournisseur cloud commercial ni de ses noms de services ;
- fonctionner **sans dépendance à un orchestrateur externe** en mode
  `local-systemd-podman`, tout en gardant un backend d'exécution modulaire
  (`k3s`) ;
- garantir la sécurité par défaut : moindre privilège RBAC, secrets chiffrés,
  journaux d'audit sans valeurs sensibles, artefacts et sauvegardes `0600` ;
- rester exploitable et testable localement, avec des releases versionnées,
  des mises à jour et des rollbacks transactionnels.

Non-objectifs à ce stade :

- haute disponibilité multi-nœuds active/active du control plane ;
- orchestrateur conteneur multi-nœuds avec stockage partagé ;
- compatibilité exhaustive avec tous les SDK cloud commerciaux (voir les
  matrices pour le périmètre réellement couvert) ;
- fournir une base de données cliente TiDB : TiDB est réservé à la base de
  travail externe optionnelle du control plane (`--database tidb-external`).

Principes structurants :

| Principe | Implémentation |
| --- | --- |
| Source de vérité unique | base du control plane via l'ORM Ent (SQLite, MariaDB/PostgreSQL managés ou externes, TiDB externe) |
| Séparation plan de contrôle / plan de données | le control plane persiste l'état et réconcilie ; les workloads tournent dans des pods et exposent leurs propres ports |
| Déclaratif plutôt qu'impératif | ressources, réglages, identité et configurations initiales sont déclarables via l'API et le provider OpenTofu |
| Défense en profondeur | RBAC + scopes OIDC + chiffrement des secrets + PKI interne + audit + validation d'entrée |
| Extensibilité par contrats | catalogue de types, interfaces Go de providers/runtime, capacités runtime typées |
| Traçabilité | opérations asynchrones, audit, activité par ressource, réconciliation périodique |

## 2. Vue d'ensemble des composants

```mermaid
flowchart TB
    subgraph Clients["Clients"]
        CLI["minicloud CLI"]
        Portal["Portail SvelteKit"]
        API["Clients API / SDK"]
        Tofu["OpenTofu provider"]
    end

    subgraph ControlPlane["Control plane (cloudd)"]
        HTTP["API REST /api/v1\n+ OpenAPI + auth OIDC/SPN"]
        IDP["MiniCloud Identity\n/identity/{tenant}/v1|v2"]
        RBAC["RBAC hiérarchique\n+ audit"]
        Store["Store Ent\nSQLite / MariaDB / PostgreSQL / TiDB"]
        Ctrl["Contrôleur\nopérations, réconciliation, auto-heal, backups"]
        Secrets["Services chiffrés\nKeyVault, Vault sets, Transit, PQ, config"]
        PKI["PKI interne\nCA ECDSA, feuilles, trust bundle"]
        DNS["DNS autoritaire\n+ DDNS"]
    end

    subgraph Runtime["Runtime d'exécution"]
        Podman["local-systemd-podman\nPodman pods + systemd"]
        K3s["k3s\nDeployments + sidecars"]
        Pods["Pods applicatifs\napp + sidecar MSI + sidecar TLS"]
        ManagedDB["Bases managées locales\nMariaDB / PostgreSQL"]
    end

    subgraph Network["Bordure réseau"]
        Ingress["Ingress Go\nTLS interne + ACME"]
        ACME["Let's Encrypt / ACME DNS-01"]
    end

    CLI --> HTTP
    Portal --> HTTP
    API --> HTTP
    Tofu --> HTTP
    HTTP --> RBAC --> Store
    HTTP --> IDP --> Store
    HTTP --> Secrets --> Store
    Ctrl --> Store
    Ctrl --> Runtime
    Runtime --> Pods
    Runtime --> ManagedDB
    PKI --> Pods
    Ingress --> Pods
    ACME --> Ingress
    DNS --> Network
```

### Composants exécutables

| Binaire | Rôle |
| --- | --- |
| `cloudd` | serveur monolithique modulaire : API, portail embarqué, OIDC, contrôleur, DNS autoritaire et ingress optionnels |
| `minicloud` | CLI unifié : API, identité, secrets, coffre, sauvegardes, cycle de vie hôte |
| `cloudctl` | shim de compatibilité pour `minicloud system bootstrap|backup|restore` |
| `minicloud-msi-agent` | sidecar MSI local du pod : échange l'assertion certificat contre des jetons courts et expose l'API IMDS/App Service |
| `tls-proxy` | sidecar TLS du pod : termine TLS sur les ports publiés et relaie vers le conteneur applicatif sur la boucle locale |

Le portail SvelteKit est compilé au build et embarqué dans `cloudd` par
`go:embed` ; aucun runtime Node n'est requis en production.

## 3. Modèle multi-tenant et domaine

```mermaid
flowchart LR
    T[Tenant] --> S[Souscription]
    S --> P[Projet]
    P --> RG[Resource group]
    RG --> R[Ressource]
    R --> O[Opérations / Audit / Outputs]
    T --> I[Identité & RBAC]
    T --> K[KeyVault / Vault / Transit / PQ]
```

- **Tenant** : frontière d'isolation principale (identités, rôles, données,
  clients OIDC, coffres, quotas).
- **Souscription** : regroupement de projets et de périmètres de consommation ;
  une souscription `default` est créée automatiquement pour compatibilité.
- **Projet** : unité d'organisation et de RBAC ; porte les resource groups et
  les règles de quotas/autonomie.
- **Resource group** : regroupement logique de ressources dans un projet.
- **Ressource** : instance typée du catalogue (`provider/type`), avec `spec`
  validée par JSON Schema, `plan`, `status`, `outputs`, `tags`, verrous,
  actions et journal d'activité.
- **Opérations** : création/modification/suppression/actions asynchrones,
  suivies par identifiant et exécutées par le contrôleur.

Le catalogue public expose des services versionnés et masque les backends
internes (images, moteurs, alias legacy). Les contrats de service décrivent les
plans, capacités et schémas de `spec`.

## 4. Flux d'une requête de bout en bout

```mermaid
sequenceDiagram
    participant C as Client (CLI/Portail/SDK)
    participant A as API /api/v1
    participant I as Auth & RBAC
    participant S as Store Ent
    participant H as Handler métier
    participant O as Opérations
    participant K as Contrôleur
    participant R as Runtime / Provider

    C->>A: Bearer token (SPN / utilisateur / MI)
    A->>I: Vérifier signature/JWT ou token opaque, principal, révocation
    I->>S: Charger principal, rôles, groupes, portée
    I-->>A: Décision d'autorisation (action + scope)
    A->>H: Requête validée
    H->>S: Transaction / écriture de l'état
    H->>O: Créer une opération asynchrone (si nécessaire)
    O-->>H: UID d'opération
    H-->>C: 200/201/202 + statut/ressources
    K->>S: Poll / réconciliation
    K->>R: Piloter le provider ou le runtime
    R-->>K: État des workloads / sorties
    K->>S: Mettre à jour statut, outputs, audit
```

Points clés :

- **Authentification** : jeton opaque émis par `/api/v1/auth/token` (service
  principal) ou jeton JWT émis par MiniCloud Identity (`client_credentials`,
  `authorization_code` + PKCE). Les jetons utilisateurs et service principal
  portent des scopes ; les jetons MSI sont des JWT RS256 courts (5 min),
  enregistrés hachés pour révocation/introspection immédiates côté MiniCloud.
- **Autorisation** : RBAC hiérarchique par portée `tenant`, `project`,
  `resource_group`, `resource` ; les rôles sont composés de permissions
  (`resources/read`, `secrets/reveal`, `rbac/manage`, etc.) et les groupes
  héritent les attributions.
- **Validation** : `decodeJSON` strict, validation des noms, schémas JSON des
  ressources, vérification des verrous et quotas.
- **Asynchronisme** : toute opération longue (création de ressource, action,
  sauvegarde, rotation) crée une opération tracée ; `POST .../run` déclenche
  l'exécution en arrière-plan et répond `202 Accepted`, puis le client interroge
  `GET /api/v1/operations/{uid}` jusqu'à un statut terminal (`Succeeded`,
  `Failed` ou `Canceled`).
- **Audit** : chaque mutation et action sensible écrit un événement d'audit
  avec principal, tenant, cible, résultat et détails expurgés.

## 5. Identité, accès et secrets

### MiniCloud Identity

Chaque tenant dispose d'une autorité OIDC intégrée :

- découverte `.well-known/openid-configuration`, JWKS, `authorize`, `token`,
  `userinfo`, `revoke`, `introspect`, `logout` sous
  `/identity/{tenant}/v1/` et alias `/v2.0/` ;
- flux `authorization_code` + PKCE, `refresh_token` rotatif,
  `client_credentials` avec secret, `private_key_jwt` par certificat ;
- utilisateurs locaux, groupes, rôles applicatifs, mappings de groupes vers
  rôles, consentement, sessions HttpOnly, CSRF, MFA TOTP et codes de
  récupération ;
- identités managées système/user-assigned et credentials fédérés OIDC.

### Managed Identity dans un pod

```mermaid
flowchart LR
    App["Conteneur applicatif\nIDENTITY_ENDPOINT / MSI_ENDPOINT"] -->|localhost| Sidecar["Sidecar MSI\n127.0.0.1:42690"]
    Sidecar -->|"assertion ES256\n(certificat court)"| IDP["POST /identity/{tenant}/v1/token"]
    IDP -->|"JWT RS256 5 min\n+ hash enregistré"| Sidecar
    Sidecar -->|"token court"| App
    App -->|"Bearer"| API["API MiniCloud / services"]
```

- Le certificat et la clé privée sont montés **uniquement** dans le sidecar ;
  le conteneur applicatif ne voit aucun secret durable.
- Un pod peut porter une identité système **et** plusieurs identités
  user-assigned (modèle Azure). Sans sélecteur : identité système si activée,
  sinon l'unique identité user-assigned si elle est seule, sinon sélecteur
  `client_id`/`object_id`/`msi_res_id` obligatoire.
- Les permissions sensibles (`rbac/manage`, `providers/manage`,
  `serviceprincipals/manage`, `settings/manage`, `backups/manage`,
  `secrets/reveal`, `resources/delete`, `locks/manage`) sont refusées pour une
  identité managée ; les usages workload `vault/*` et `credentials/issue`
  restent possibles via un rôle personnalisé scopé. Appliquez le moindre
  privilège RBAC.
- Les jetons MSI sont révocables via `/identity/{tenant}/v1/revoke` et
  introspectables ; un service externe qui valide strictement hors ligne doit
  accepter la fenêtre bornée par l'expiration (5 min par défaut) ou utiliser
  l'introspection.

### Chiffrement et secrets

| Mécanisme | Usage | Clé / protection |
| --- | --- | --- |
| `secrets.key` | clé maître du control plane | fichier `0600` dans le state-dir |
| KeyVault natif | secrets versionnés par vault de ressource | AES-GCM, valeurs jamais réexposées dans les sorties |
| Vault sets | coffre structuré utilisateur | AES-256-GCM, clé HKDF-SHA3-256, AAD contextuelle, versions |
| Transit | chiffrement/déchiffrement applicatif | clés versionnées AES/ChaCha, AAD, rotation, rewrap |
| Enveloppe PQ | fichiers chiffrés multi-destinataires et signatures | hybride X25519 + ML-KEM-768, ML-DSA-65 |
| Config encryption | champs JSON/dotenv/YAML | marqueurs `ENC[MC1,...]`, clé chiffrée age scrypt |
| Sauvegardes | archives et dépôt content-addressed | age X25519/scrypt, chunks dédupliqués chiffrés |

## 6. Runtime et cycle de vie des workloads

```mermaid
flowchart TB
    Spec["Ressource + spec/plan"] --> Controller["Contrôleur"]
    Controller --> Backend{"runtime-backend"}
    Backend -->|local-systemd-podman| Unit["Unité systemd\nPodman pod"]
    Backend -->|k3s| Deploy["Deployment k3s\nkubectl apply"]
    Unit --> App["Conteneur applicatif"]
    Unit --> MSI["Sidecar MSI\ncertificat en lecture seule"]
    Unit --> TLS["Sidecar TLS\nports publiés"]
    Deploy --> Pod["Pod applicatif + sidecars"]
    App --> Data["Volume persistant\n<state-dir>/resources/<uid>"]
    App --> Secrets["Secrets Podman / Kubernetes"]
```

- **`local-systemd-podman`** : chaque charge est un pod Podman
  `minicloud-<uid>-pod` écrit dans une unité systemd générée ; conteneur
  applicatif, sidecar MSI et sidecar TLS partagent le namespace réseau du pod.
  Aucun port de sidecar n'est publié ; le sidecar TLS possède les ports
  exposés et termine TLS.
- **`k3s`** : Deployment Kubernetes avec les mêmes sidecars, Secrets
  Kubernetes pour les variables sensibles et volumes `hostPath` mono-nœud.
- **Surveillance et auto-réparation** : le contrôleur réconcilie les
  ressources, détecte la dérive, exécute les opérations en attente, applique
  les sondes HTTP et peut redémarrer/réparer selon la section `autonomy`.
- **Mises à jour** : le CLI `minicloud system update` crée un snapshot
  pré-update, bascule les liens `current`/`previous`, redémarre et vérifie
  `/healthz` ; en cas d'échec, il restaure automatiquement l'état précédent.
- **Sauvegardes** : archives age complètes ou sélectives, dépôt
  content-addressed avec snapshots vérifiables et rétention.

## 7. Réseau, DNS, TLS et PKI

- **PKI interne** : CA racine + intermédiaire ECDSA P-384 et feuilles ECDSA
  P-256 (90 jours), rotation automatique avec chevauchement dans le trust
  bundle ; les charges reçoivent `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`,
  `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT` et `CURL_CA_BUNDLE`.
- **Ingress** : reverse proxy Go avec terminaison TLS interne pour
  `internalDomain` et ACME/certmagic pour les hôtes publics
  (HTTP-01/TLS-ALPN-01 ou DNS-01 multi-providers).
- **DNS** : serveur autoritaire UDP/TCP optionnel, zones et enregistrements
  stockés dans le control plane, DDNS multi-providers pour l'IP publique.
- **Exposition** : une ressource déclare `spec.exposure` et `spec.host` ;
  le graphe d'architecture et les endpoints normalisés publics/privés sont
  dérivés des sorties réelles.

## 8. Extensibilité et déclaratif

- **Catalogue** : types de ressources versionnés avec schémas, plans,
  capacités et contrats de service ; les alias legacy restent résolus mais
  masqués dans le catalogue public.
- **Providers / backends** : contrats Go par domaine (SQL, stockage, cache,
  messagerie, DNS, KeyVault, runtime, sauvegardes…), validés par tests de
  conformité. Les backends éprouvés restent derrière les contrats de service.
- **Actions typées** : les opérations d'administration passent par des
  capacités runtime à `argv` typé, jamais par un shell fourni en HCL.
- **Provider OpenTofu** : ressources pour l'organisation, l'identité, les
  secrets, les réglages, les sauvegardes et les configurations initiales des
  services, avec validation JSON Schema stricte et découverte des credentials
  via le bloc `host`.
- **Export HCL** : l'API expose des exports Terraform/OpenTofu sans secret au
  niveau tenant, projet, groupe ou ressource.

## 9. Portail et expérience utilisateur

- SPA SvelteKit statique servie par `cloudd`, avec session HttpOnly/CSRF et
  authentification MiniCloud Identity ou service principal.
- Surfaces principales : accueil, ressources, architecture logique et vue
  cloud, organisation, identité & accès, coffre, services, messagerie & DNS,
  réglages, activité.
- Les mêmes actions et RBAC que l'API/CLI ; le portail n'accède jamais
  directement aux backends ni aux secrets en clair.

## 10. Sécurité : frontières et menaces

Frontières de confiance :

1. **Internet / réseau utilisateur → ingress/API** : TLS, authentification,
   limitation de taille, validation stricte, protection CSRF/SSRF.
2. **API → control plane** : RBAC et vérification de révocation à chaque
   requête ; audit systématique.
3. **Control plane → runtime** : secrets transmis via Podman/Kubernetes
   secrets et fichiers `0600`, certificats MSI limités au sidecar.
4. **Pod applicatif → sidecar MSI** : accès local uniquement ; le certificat
   d'identité n'est pas monté dans le conteneur applicatif.
5. **Services externes hors ligne** : un JWT validé strictement hors ligne
   reste accepté jusqu'à son expiration ; utiliser l'introspection ou des
   durées de vie courtes.

Principes de réduction de risque : rattachements d'identités minimaux,
moindre privilège RBAC imposé pour les identités managées, rotation des
secrets, scan anti-secrets et analyse de dépendances en CI.

## 11. Déploiement, exploitation et observabilité

- **Modes de base** : SQLite local multi-processus, MariaDB/PostgreSQL
  managés locaux, ou bases externes MariaDB/PostgreSQL/TiDB (`*-external`).
- **Installation** : release versionnée avec archive + checksums,
  `minicloud system install`, service systemd, healthcheck `/healthz`.
- **Observabilité** : `/healthz`, `/api/v1/health`, état de PKI
  `/api/v1/pki/status`, réglages, audit, journal d'activité, `system status
  --json`, journaux `journalctl -u minicloud`.
- **Exploitation** : guides [ops](roles/ops.md), [tutoriel d'exploitation](tutorials/operations.md),
  [administration](administration.md) et [santé](operations/health.md).

## 12. Limites et évolutions

- **Mono-nœud** : le control plane et le runtime `local-systemd-podman` ne
  fournissent pas de HA multi-nœuds ni de stockage partagé ; `k3s` cible un
  cluster mono-nœud avec `hostPath`.
- **Bases externes** : les modes `*-external` sont des DSN hors gestion
  (pas de backup/restauration automatique par MiniCloud).
- **Validation JWT hors ligne** : la révocation immédiate ne s'applique
  qu'aux services qui passent par MiniCloud ou l'introspection ; les JWT MSI
  ont une durée de vie courte (5 min).
- **Compatibilité cloud** : les surfaces compatibles sont documentées avec
  leurs limites dans [la matrice SDK](compatibility/cloud-sdk-matrix.md) et
  [les surfaces compatibilité](operations/cloud-compat-surfaces.md).
- **Sécurité opérationnelle** : la responsabilité du durcissement de l'hôte,
  du réseau, des secrets et des sauvegardes reste celle de l'exploitant.

## Pour aller plus loin

- [Référence technique détaillée](architecture.md)
- [Parcours architecte](roles/architects.md) · [Parcours ops](roles/ops.md) ·
  [Parcours développeur](roles/developers.md)
- [Compatibility SDK](compatibility/cloud-sdk-matrix.md) ·
  [MSAL et identité](compatibility/msal-cloud-identity.md)
- [Spécifications de conception](superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md)
