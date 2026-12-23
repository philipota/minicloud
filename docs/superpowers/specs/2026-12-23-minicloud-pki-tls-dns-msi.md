# MiniCloud — PKI interne, TLS, ACME, DNS/DDNS et Managed Identity (état d'implémentation)

Date : 2026-12-23

Ce document décrit l'architecture effectivement implémentée dans le dépôt et
liste sans ambiguïté les écarts restants par rapport à la cible « mini Azure ».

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

## 4. Managed System Identity façon Azure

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
  l'empreinte liée au principal, puis émet un JWT RS256 court (15 minutes)
  vérifiable via JWKS et autorisé par le RBAC (jeton app-only, sans scopes
  délégués).
- **Transparence client** : le conteneur applicatif reçoit les variables
  standard `AZURE_POD_IDENTITY_AUTHORITY_HOST`, `IDENTITY_ENDPOINT`,
  `IDENTITY_HEADER`, `MSI_ENDPOINT`, `MSI_SECRET` pointant vers le sidecar
  local, et peut appeler l'API IMDS-compatible
  (`GET /metadata/identity/oauth2/token?resource=...` avec `Metadata: true`) ou
  `/msi/token`. Suppression de l'identité : fichiers certificat/config retirés,
  jeton refusé immédiatement par le control plane.
- **Compatible bibliothèques Microsoft Identity/azure-identity** : l'endpoint
  IMDS et le format de réponse (`access_token`, `client_id`, `expires_in`,
  `expires_on`, `ext_expires_in`, `not_before`, `resource`, `token_type`) sont
  compatibles avec les SDK qui acceptent `IDENTITY_ENDPOINT`/`MSI_ENDPOINT` ou
  `AZURE_POD_IDENTITY_AUTHORITY_HOST`. Le sidecar binaire statique
  `minicloud-msi-agent` est inclus dans les releases et monté en lecture seule
  depuis le pod.
- **MSAL / OIDC avec autorité propre** : l'autorité est
  `https://<public-url>/identity/<tenant>/v1` (découverte
  `.well-known/openid-configuration`, JWKS, `authorization_code` + PKCE,
  `refresh_token`, `client_credentials` par secret client, `userinfo`,
  `introspect`, `revoke`). Les bibliothèques MSAL/OIDC utilisent cette
  autorité pour les flux utilisateur et service principal à secret. Les flux
  `authorization_code`/PKCE et client credentials sont couverts par les tests
  serveur ; aucun test avec un binaire MSAL réel n'est exécuté dans la CI.

## 5. Écarts et limites restants (explicites)

1. **ACME DNS-01 OVH / certificats wildcard publics non implémentés** :
   Let's Encrypt reste en HTTP-01/TLS-ALPN-01. Le client API OVH existe pour le
   DDNS (A/AAAA), pas encore comme solveur DNS-01 certmagic.
2. **TLS des charges privées arbitraires** : l'ingress émet et renouvelle les
   certificats internes pour les routes internes qu'il sert, mais les
   conteneurs applicatifs génériques exposent encore leur port loopback en
   HTTP ; il n'y a pas encore de sidecar terminateur TLS automatique par pod
   pour imposer HTTPS à tout endpoint privé. PostgreSQL (control plane managé et
   ressource `sql/postgresql`) est en TLS ; les autres moteurs (MySQL, S3,
   messaging, Git, Drive, etc.) n'ont pas encore leur profil TLS interne.
3. **Renouvellement des certificats de charges hors ingress** : les feuilles
   d'identité managée et d'ingress sont renouvelées et rechargées
   automatiquement ; les certificats des conteneurs PostgreSQL/SQL et des
   autres services ne sont réconciliés qu'au prochain `Ensure`/apply, sans
   timer de renouvellement ni reload applicatif générique.
4. **Managed Identity** : identités **system-assigned** uniquement (pas
   d'identités user-assigned ni de credentials fédérés) ; pas de mise en cache
   d'assertion/JTI anti-replay global (TLS + courte durée + liaison empreinte) ;
   le sidecar utilise l'image de la charge avec le binaire agent monté (les
   images sans glibc nécessitent le binaire statique `minicloud-msi-agent` de
   la release).
5. **MSAL** : autorité au format `/identity/<tenant>/v1` uniquement (pas
   d'alias `/v2.0`), pas d'authentification par certificat pour les
   applications OIDC ordinaires (seules les identités managées utilisent
   l'assertion certificat), pas de test d'intégration avec les SDK MSAL réels.
6. **DDNS** : le résolveur d'IP publique dépend d'URLs HTTP(S) externes
   configurées (aucune URL par défaut n'est appelée sans configuration) ; OVH
   est le seul fournisseur DDNS/API implémenté.
7. **Runtime** : backend `k3s`/Kubernetes non implémenté ; les pods sont des
   pods Podman locaux mono-nœud. `tofu` n'étant pas installé dans
   l'environnement de développement, la validation HCL utilise les tests Go et
   la CI.
