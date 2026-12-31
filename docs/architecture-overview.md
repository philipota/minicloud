# Architecture MiniCloud — vue d'ensemble

Ce document est le point d'entrée architectural pour les **architectes**, les
**ops** et les **développeurs**. Il présente les composants, leurs
responsabilités, les flux principaux, les frontières de sécurité et les choix
structurants. L'inventaire exhaustif des fonctions et contrats se trouve dans
[la référence technique détaillée](architecture.md).

## 1. Objectifs et principes

MiniCloud est un **control plane homelab** qui expose un modèle de cloud
générique et des services applicatifs auto-hébergés sur un hôte Linux.

Objectifs :

- fournir une API et un portail cohérents pour gérer tenants, projets, groupes
  de ressources, ressources et opérations asynchrones ;
- rester **vendor-neutral** : les contrats publics ne dépendent pas d'un
  fournisseur cloud commercial ni de ses noms de services ;
- fonctionner **sans dépendance à un orchestrateur externe** en mode
  `local-systemd-podman` ;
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

![Vue d'ensemble des composants MiniCloud : clients, control plane minicloudd, runtime local et bordure réseau](assets/diagrams/architecture-components.svg)

### Composants exécutables

| Binaire | Rôle |
| --- | --- |
| `minicloudd` | serveur monolithique modulaire : API, portail embarqué, OIDC, contrôleur, DNS autoritaire et ingress optionnels |
| `minicloudctl` | CLI unifié : API, identité, secrets, coffre, sauvegardes, cycle de vie hôte |
| `minicloud-sidecar` | sidecar local (`msi` ou `tls`) : identité managée IMDS/App Service ou terminateur TLS des ports publiés |

Le portail SvelteKit est compilé au build et embarqué dans `minicloudd` par
`go:embed` ; aucun runtime Node n'est requis en production.

## 3. Modèle multi-tenant et domaine

![Modèle multi-tenant et domaine : Tenant, Souscription, Projet, Resource group, Ressource, identité et secrets](assets/diagrams/domain-model.svg)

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

![Séquence d'une requête de bout en bout : authentification, autorisation, traitement et réconciliation asynchrone](assets/diagrams/request-flow.svg)

Les schémas Mermaid interactifs (architecture globale, flux requête, identité
et groupes, comptes partagés, KeyVault/projection et patrons par service) sont
regroupés dans [Patrons d'intégration et schémas ops/dev](architecture-patterns.md).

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
  `/identity/{tenantUid}/v1/` et alias `/v2.0/` ;
- flux `authorization_code` + PKCE, `refresh_token` rotatif,
  `client_credentials` avec secret, `private_key_jwt` par certificat ;
- utilisateurs locaux, groupes, rôles applicatifs, mappings de groupes vers
  rôles, consentement, sessions HttpOnly, CSRF, MFA TOTP et codes de
  récupération ;
- identités managées système/user-assigned et credentials fédérés OIDC ;
- **groupes = seule unité d'affectation** : le groupe `admins` reçoit le rôle
  plateforme `owner` et un rôle applicatif `admin` sur chaque application
  intégrée (admin global), tandis que le groupe `users` n'a aucun accès partagé
  par défaut ; les groupes de service (`chat-users`, `meet-users`,
  `drive-users`, `git-users`, `notify-users`, `vpn-users`, `dbstudio-users`,
  `broker-users`) portent les permissions et rôles de leur service ;
- **double porte d'entrée** : les permissions RBAC plateforme contrôlent le
  portail et l'API ; les rôles applicatifs sont émis dans le claim OIDC
  `roles`, et une application peut déclarer `requiredPermission` pour que
  `/identity/{tenantUid}/v1/authorize` refuse `access_denied` même sur une URL
  directe si le droit a été retiré ;
- les liens d'administration de service (Snikket, Artemis) sont autorisés côté
  serveur et rendus uniquement aux rôles admin d'application ; les services
  standards utilisent l'interface simple MiniCloud.

### Managed Identity dans un pod

Voir le [schéma détaillé de l'architecture MSI](architecture-msi.md) pour le pod
Podman, le conteneur technique `minicloud-UID-msi`, les montages de certificats
et la séquence complète d'émission/utilisation des jetons.

![Flux MSI dans le pod applicatif : demande locale de jeton, assertion, jeton court et appel de l'API](assets/diagrams/msi-pod-flow.svg)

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
- Les jetons MSI sont révocables via `/identity/{tenantUid}/v1/revoke` et
  introspectables ; un service externe qui valide strictement hors ligne doit
  accepter la fenêtre bornée par l'expiration (5 min par défaut) ou utiliser
  l'introspection.

### Chiffrement et secrets

| Mécanisme | Usage | Clé / protection |
| --- | --- | --- |
| `secrets.key` | clé maître du control plane | fichier `0600` dans le state-dir |
| KeyVault unifié | **tous** les coffres : plateforme (ex-`/vault/sets`), ressources `security/keyvault`, coffres internes `secret://` ; secrets/clés/certificats versionnés, API Azure-compatible et alias `/vault/sets` | chiffrement central Tink AEAD AES-256-GCM avec keyset chiffré/clé maître, AAD liée au coffre/version, lecture legacy AES-GCM, migration `security migrate-crypto`, historique, RBAC par coffre, audit sans valeur, valeurs jamais listées |
| Projection `secret-sync` | secrets fichiers des workloads et secrets env-only | fichiers `/run/minicloud/secrets/...` atomiques ou Podman secrets `type=env`, côté env-only redémarrage |
| Transit | chiffrement/déchiffrement applicatif | keysets Tink versionnés AES/ChaCha/AES-SIV convergent, AAD, rotation, rewrap, lecture legacy |
| Enveloppe PQ | fichiers chiffrés multi-destinataires et signatures | hybride X25519 + ML-KEM-768, ML-DSA-65 |
| Config encryption | champs JSON/dotenv/YAML | marqueurs `ENC[MC1,...]` inchangés, Tink AEAD AES-256-GCM, clé chiffrée age scrypt |
| Sauvegardes | archives et dépôt content-addressed | age X25519/scrypt, chunks dédupliqués chiffrés, IDs d'objets Tink HMAC-SHA256 au format historique |

## 6. Runtime et cycle de vie des workloads

![Runtime et cycle de vie : unité systemd, pod Podman, conteneur applicatif, sidecars MSI/TLS, volume et secrets](assets/diagrams/workload-runtime.svg)

- **`local-systemd-podman`** : chaque charge est un pod Podman
  `minicloud-<uid>-pod` écrit dans une unité systemd générée ; conteneur
  applicatif, sidecar MSI et sidecar TLS partagent le namespace réseau du pod.
  Aucun port de sidecar n'est publié ; le sidecar TLS possède les ports
  exposés et termine TLS.
- **k3s** : non supporté dans le code actif ; voir le
  [brouillon k3s](drafts/k3s-multinode.md).
- **Surveillance et auto-réparation** : le contrôleur réconcilie les
  ressources, détecte la dérive, exécute les opérations en attente, applique
  les sondes HTTP et peut redémarrer/réparer selon la section `autonomy`.
- **Mises à jour** : le CLI `minicloudctl system update` crée un snapshot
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
- **Socle d'intégration et jobs récurrents** : contrats génériques
  `ServiceIntegration`/`IntegrationAdapter`, contrôleur de réconciliation,
  scheduler persistant et handlers `directory-sync-shared`/`job-history-cleanup`.
  Voir [Intégration des services et jobs récurrents](architecture-integration.md)
  pour les schémas et le fonctionnement détaillé.

## 9. Portail et expérience utilisateur

- SPA SvelteKit statique servie par `minicloudd`, avec session HttpOnly/CSRF et
  authentification MiniCloud Identity ou service principal.
- Surfaces principales : accueil, ressources, architecture logique et vue
  cloud, organisation, identité & accès, **Coffres & clés** unifié (`/vault`),
  services, messagerie & DNS, réglages, activité.
- **Coffres & clés** affiche tous les KeyVaults (plateforme, ressources,
  internes) dans une seule liste avec onglets Secrets, Clés, Certificats,
  Historique et Accès ; les valeurs passent par une révélation autorisée
  `SecretReveal` et les listes/l'audit n'en contiennent jamais.
- **Interfaces simples** Chat et Broker : état, identité, points de connexion,
  copie (`CopyValue`), QR pertinents (`QrButton`, jamais pour les secrets par
  défaut) et guides « Comment l'utiliser / me connecter » ; liens
  d'administration réservés aux admins.
- Le **Plan logique** d'architecture utilise des tokens sémantiques clair/sombre
  (contraste vérifié par tests) ; le thème par défaut reste sombre.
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
  `minicloudctl system install`, service systemd, healthcheck `/healthz`.
- **Observabilité** : `/healthz`, `/api/v1/health`, état de PKI
  `/api/v1/pki/status`, réglages, audit, journal d'activité, `system status
  --json`, journaux `journalctl -u minicloudd`.
- **Exploitation** : guides [ops](roles/ops.md), [tutoriel d'exploitation](tutorials/operations.md),
  [administration](administration.md) et [santé](operations/health.md).

## 12. Limites et évolutions

- **Mono-nœud** : le control plane et le runtime `local-systemd-podman` ne
  fournissent pas de HA multi-nœuds ni de stockage partagé. Le mode k3s n'est
  pas supporté et reste un [brouillon exploratoire](drafts/k3s-multinode.md).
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
