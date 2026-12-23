# MiniCloud — PKI interne, TLS, ACME, DNS/DDNS et Managed Identity (état d'implémentation)

Date : 2026-12-23

Ce document décrit l'architecture effectivement implémentée dans le dépôt et
liste sans ambiguïté les écarts restants par rapport à la cible « mini Cloud ».

## 1. PKI interne et rotation

- Paquet Go `internal/pki` : CA racine **ECDSA P-384** (SHA-384, 5 ans) et CA
  intermédiaire **ECDSA P-384** (SHA-384, 1 an), feuilles **ECDSA P-256**
  (SHA-256, 90 jours par défaut). Clés privées PKCS#8 PEM en `0600`,
  certificats publics et bundles en `0644`, écritures atomiques.
- État sur disque : `<state-dir>/pki/{root.pem,root.key,intermediate.pem,intermediate.key,trust-bundle.pem}`,
  feuilles nommées dans `<state-dir>/pki/leaves/<nom>/` (`cert.pem`,
  `chain.pem`, `fullchain.pem`, `key.pem`, `ca.crt`) et archives de
  chevauchement dans `<state-dir>/pki/previous/`.
- Renouvellement : seuil `< 1/3` de la durée de vie ou `< 30 jours`
  (`ShouldRenew`), renouvellement des feuilles nommées par `EnsureLeaf`, rotation
  automatique racine/intermédiaire par `CheckAndRotate` avec conservation de
  l'ancienne racine et de l'ancien intermédiaire dans `trust-bundle.pem`
  jusqu'à expiration ; les feuilles existantes restent valides pendant le
  chevauchement.
- Boucle de maintenance : `server.RunMaintenance` (CA + certificats des
  identités managées) et `ingress.RenewInternalCertificates` (CA + feuilles
  d'ingress) tournent périodiquement dans `cloudd`.

## 2. TLS interne, ingress et ACME

- `internal/ingress` gère des routes publiques (ACME certmagic/Let's Encrypt
  existant, HTTP-01/TLS-ALPN-01, certificat statique) et des routes internes
  dans `internalDomain` (défaut `home.lab`). Un hôte interne reçoit
  systématiquement une feuille signée par la CA interne, sélectionnée par SNI
  via `GetCertificate`, et n'est jamais envoyé à ACME public. Les feuilles
  internes sont renouvelées automatiquement et supprimées avec la route.
- Chaque conteneur applicatif reçoit le bundle de confiance interne monté en
  lecture seule dans `/etc/minicloud/ca/trust-bundle.pem` avec les variables
  `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`,
  `PGSSLROOTCERT` et `CURL_CA_BUNDLE`.
- PostgreSQL du control plane managé (`database.BuildManagedSpec`) est démarré
  avec `ssl=on`, certificat/clé/CA internes, `pg_hba.conf` limité à `hostssl`
  (les connexions `hostnossl` sont rejetées) et le DSN renvoyé utilise
  `sslmode=verify-full&sslrootcert=<state-dir>/pki/trust-bundle.pem`. Les
  ressources `sql/postgresql` reçoivent le même profil TLS et les connexions
  d'administration PostgreSQL utilisent `sslmode=verify-full` avec la racine
  interne.
- ACME public : Let's Encrypt via certmagic reste optionnel (activé par
  `--acme-email` avec un ingress HTTPS), avec HTTP-01/TLS-ALPN-01.

## 3. DNS, IP publique dynamique et DDNS OVH

- `internal/ddns` : résolveur d'IP publique (IP statique ou URLs HTTP(S)
  configurables), client **OVH DynHost** (HTTPS Basic Auth, jamais de mot de
  passe dans l'URL) et client **API OVH** signé (`X-Ovh-Application`,
  `X-Ovh-Consumer`, `X-Ovh-Timestamp`, `X-Ovh-Signature`, mise à jour
  d'enregistrement A/AAAA puis refresh de zone).
- `ddns.Service` résout périodiquement l'IP, met à jour le handler DNS local
  (`dnsserver.Handler.SetPublicIP`) sans redémarrage, publie les changements
  vers les cibles configurées et persiste l'état dans `<state-dir>/ddns.json`
  (`0600`, sans secret). Un échec fournisseur ne persiste pas la nouvelle IP.
- Le serveur DNS autoritaire répond toujours en priorité aux enregistrements
  explicites, puis aux hôtes `spec.exposure: "public"` avec l'IP publique
  courante (A ou AAAA), et écoute UDP + TCP.
- Configuration : champs `bootstrap.json` (`internalDomain`,
  `publicIpResolvers`, `ddnsIntervalSeconds`, `ovhDynHost*`, `ovhApi*`),
  variables d'environnement de secours (`MINICLOUD_INTERNAL_DOMAIN`,
  `MINICLOUD_PUBLIC_IP_RESOLVERS`, `MINICLOUD_OVH_DYNHOST_PASSWORD`,
  `MINICLOUD_OVH_API_APP_SECRET`, `MINICLOUD_OVH_API_CONSUMER_KEY`), options
  CLI `minicloud system install/update` et attributs
  `minicloud_host_installation` correspondants. Les secrets OVH sont lus depuis
  des fichiers `0600` ou l'environnement, jamais écrits dans `bootstrap.json`.

## 4. Managed System Identity façon Cloud

- **Pods** : le runtime `local-systemd-podman` démarre chaque charge dans un
  **Podman pod** (`minicloud-<uid>-pod`) contenant le conteneur applicatif et un
  conteneur jumeau sidecar MSI (`minicloud-<uid>-msi`) sur le même namespace
  réseau. Le sidecar expose `127.0.0.1:42690` uniquement dans le pod ;
  aucun port n'est publié pour ce backend.
- **Aucun secret utilisateur** : plus de `identity_key` ni d'endpoint
  `/api/v1/identity/token`. L'activation d'une identité émet un certificat
  client ECDSA P-256 (90j, renouvelé par la maintenance) stocké sous
  `<state-dir>/pki/leaves/msi-<resourceUid>/`, monté **uniquement** dans le
  sidecar (jamais dans le conteneur applicatif). Seule l'empreinte SHA-256 du
  certificat est liée au principal en base.
- **Échange de jeton** : le sidecar lit `config.json` (URL du endpoint de jeton
  de l'autorité du tenant, `clientId`, `objectId`, `resourceId`), construit une
  assertion JWT **ES256** (`x5c` = chaîne de certificats), l'envoie en
  `client_credentials` / `client_assertion_type=jwt-bearer` au endpoint OIDC
  standard `POST /identity/{tenant}/v1/token`. Le control plane vérifie la
  chaîne contre la CA interne, la signature, l'audience, l'expiration et
  l'empreinte liée au principal, puis émet un JWT RS256 court (5 minutes par
  défaut), enregistré haché dans le magasin de jetons pour révocation et
  introspection immédiates, vérifiable via JWKS et autorisé par le RBAC
  (jeton app-only, sans scopes délégués). Tous les endpoints MiniCloud
  contrôlent l'état du jeton (révoqué/expiré/principal désactivé) à chaque
  requête ; un validateur JWT strictement hors ligne doit utiliser
  l'introspection ou accepter la fenêtre bornée par les 5 minutes.
- **Transparence client** : le conteneur applicatif reçoit les variables
  neutres `IDENTITY_ENDPOINT`, `IDENTITY_HEADER`, `MSI_ENDPOINT`,
  `MSI_SECRET` pointant vers le sidecar
  local, et peut appeler l'API IMDS-compatible
  (`GET /metadata/identity/oauth2/token?resource=...` avec `Metadata: true`) ou
  `/msi/token`. Suppression de l'identité : fichiers certificat/config retirés,
  jeton refusé immédiatement par le control plane.
- **Compatible bibliothèques Microsoft Identity/cloud-identity** : l'endpoint
  IMDS et le format de réponse (`access_token`, `client_id`, `expires_in`,
  `expires_on`, `ext_expires_in`, `not_before`, `resource`, `token_type`) sont
  compatibles avec les SDK qui acceptent `IDENTITY_ENDPOINT`/`MSI_ENDPOINT` ou
  ces variables neutres. Le sidecar binaire statique
  `minicloud-msi-agent` est inclus dans les releases et monté en lecture seule
  depuis le pod.
- **MSAL / OIDC avec autorité propre** : l'autorité est
  `https://<public-url>/identity/<tenant>/v1` (découverte
  `.well-known/openid-configuration`, JWKS, `authorization_code` + PKCE,
  `refresh_token`, `client_credentials` par secret client, `userinfo`,
  `introspect`, `revoke`). Les bibliothèques MSAL/OIDC utilisent cette
  autorité pour les flux utilisateur et service principal à secret. Les flux
  `authorization_code`/PKCE et client credentials sont couverts par les tests
  serveur, et le test E2E CI `TestMSALPythonManagedIdentityEndToEnd` exécute le
  vrai SDK MSAL Python (`ManagedIdentityClient`) contre le sidecar sur un même
  pod avec une identité système et deux identités user-assigned sélectionnées
  par `client_id`.

## 5. Compléments livrés et limites résiduelles

Les limites initialement listées ont été corrigées :

- **ACME DNS-01 multi-providers / wildcard public** : interface
  `RecordProvider` façon Lexicon (List/Create/Update/Delete), adaptateurs
  `DNS01Adapter` + `ingress.DNS01Router` (sélection par zone la plus longue) et
  `acmez.Solver` avec attente de propagation. Providers natifs : OVH DNS API,
  Cloudflare, Hetzner, deSEC, DigitalOcean, RFC2136 TSIG (hmac-sha1/224/256/384/512,
  compatible BIND/Technitium/PowerDNS et le pattern YunoHost), plus DDNS HTTP
  générique DynDNS2 et presets DuckDNS, Dynv6, Dynu, No-IP, FreeDNS, OVH
  DynHost. La configuration est déclarative (`dnsProviders`/`dnsProvidersFile`,
  secrets par fichiers `0600`/env) et `GET /api/v1/dns/providers` expose le
  catalogue comme nginx-proxy-manager.
- **TLS des workloads privés** : chaque pod non-natif reçoit un second sidecar
  `minicloud-<uid>-tls` qui possède les ports publiés, termine TLS avec une
  feuille de la CA interne (rechargée par handshake lors d'une rotation) et
  relaie en clair uniquement sur la boucle locale du pod vers le conteneur
  applicatif. Les moteurs natifs PostgreSQL/MySQL sont configurés avec TLS
  (`ssl=on`/`--require-secure-transport=ON`), les clients d'administration Go
  (PG, MySQL, Forgejo HTTP, MinIO S3, sondes Container App) vérifient la CA
  interne.
- **Renouvellement générique** : chaque feuille nommée stocke `meta.json` ;
  `pki.RenewDueLeaves` renouvelle automatiquement les feuilles échues ou dans
  la fenêtre ; les sidecars TLS/MSI relisent les fichiers à chaque requête et
  l'ingress recharge ses certificats. La boucle de maintenance de `cloudd`
  exécute rotation CA + renouvellement des feuilles.
- **Managed Identity façon Cloud complète** : identités **user-assigned**
  (`/api/v1/tenants/{tenant}/userAssignedIdentities`), rattachement compatible
  Azure d'une identité système **et** de plusieurs identités user-assigned par
  ressource/pod (`PUT .../identity` avec la liste `userAssignedIdentities`),
  bundle sidecar multi-identités avec sélection `client_id`/`object_id`/
  `msi_res_id` (sans sélecteur : identité système par défaut si activée, sinon
  l'unique identité user-assigned si elle est seule ; sélecteur requis pour
  plusieurs user-assigned sans système), refus des rôles à privilèges
  élevés (`owner`, `rbac/manage`, `providers/manage`,
  `serviceprincipals/manage`, `settings/manage`) pour les identités managées,
  et **federated identity credentials**
  (`/userAssignedIdentities/{ref}/federatedIdentityCredentials`) permettant
  l'échange d'un jeton OIDC externe (issuer/subject/audiences) contre un jeton
  plateforme via `client_credentials` + `client_assertion`.
- **MSAL / OIDC** : alias d'autorité `/identity/{tenant}/v2.0` en plus de
  `/v1`, authentification `private_key_jwt` des applications confidentielles
  par certificat client (ES256/RS256/PS256/EdDSA), cache anti-rejeu des `jti`
  d'assertions. Les flux OAuth2/OIDC sont testés avec des assertions de
  certificat et un fournisseur OIDC fédéré local.
- **Runtime k3s** : backend `k3s` implémenté (`kubectl apply` d'un Deployment
  + Secret avec pods applicatif + sidecars MSI/TLS, volumes hostPath, Exec via
  `kubectl exec`), sélectionnable par `--runtime-backend k3s`.
- **DDNS / DNS** : providers multiples (voir ci-dessus) ; les URLs de
  résolution d'IP publique doivent être configurées explicitement (aucun appel
  externe par défaut, par choix de confidentialité). Le format de configuration
  `dnsProviders` et le catalogue `/api/v1/dns/providers` suivent les patterns
  observés dans nginx-proxy-manager (catalogue de plugins DNS/credentials),
  YunoHost (RFC2136/TSIG + Lexicon) et les autres providers indexés.
- **Provider OpenTofu** : `minicloud_user_assigned_identity`,
  `minicloud_federated_identity_credential`, rattachement
  `user_assigned_identities` sur `minicloud_resource_identity`, et
  `client_certificate` sur `minicloud_application`.

Limites environnementales restantes (hors code) :

- `tofu` n'est pas installé dans l'environnement de développement ; la CI Go
  valide les schémas/provider et l'exemple HCL est couvert par les tests
  statiques.
- Les bibliothèques MSAL ne sont pas embarquées dans le dépôt ; la CI installe
  `msal` Python et exécute le test E2E réel `ManagedIdentityClient` (identité
  système et plusieurs identités user-assigned sur un même pod). Les autres
  langages restent vérifiés au niveau protocole OAuth2/OIDC (découverte, JWKS,
  PKCE, private_key_jwt, v2.0).
- Le backend k3s cible un cluster mono-nœud avec stockage `hostPath` ; il ne
  fournit pas de stockage partagé multi-nœuds.
- Les certificats natifs PostgreSQL/MySQL renouvelés sur disque nécessitent le
  reload/reconcile du moteur (le sidecar TLS générique, lui, recharge sans
  redémarrage).
