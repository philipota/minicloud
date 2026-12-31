# Architecture MSI — conteneur technique dans le pod

Ce document décrit le fonctionnement de la **Managed System Identity** (MSI)
MiniCloud en mode `local-systemd-podman`. Le principe est le même qu'une
identité de workload Azure : l'application ne manipule **aucun secret durable**
et demande un jeton court à un **sidecar local** via `localhost`.

## 1. Vue macroscopique

![Accès d'une application à une ressource via le conteneur MSI](assets/diagrams/msi-high-level.svg)

Lecture du schéma, dans l'ordre chronologique des étapes numérotées :

1. **Déclaration** — l'utilisateur ou OpenTofu déclare les ressources au
   control plane `minicloudd`.
2. **Déploiement** — le control plane déploie et configure le pod sur l'hôte
   (systemd + Podman).
3. **Demande locale de jeton** — le conteneur applicatif demande un jeton au
   conteneur technique MSI sur la boucle locale du pod (`127.0.0.1:42690`).
4. **Authentification MSI** — le sidecar MSI signe une assertion avec son
   certificat et la présente à MiniCloud Identity & PKI.
5. **Émission du jeton** — Identity & PKI vérifie l'identité et émet un jeton
   court (JWT RS256 de 5 minutes).
6. **Réponse locale** — le sidecar MSI renvoie le jeton court à l'application
   (il le met en cache avant expiration).
7. **Accès à la ressource** — l'application appelle l'API MiniCloud avec
   `Authorization: Bearer <jeton>` ; le control plane vérifie la signature, les
   droits et la révocation avant de donner accès à la ressource.

Le détail du pod, des certificats et de la séquence est décrit dans les
sections suivantes.

## 2. Vue d'ensemble — implémentation locale

![Implémentation locale de la MSI : control plane, state-dir et pod Podman avec le conteneur technique MSI](assets/diagrams/msi-local-implementation.svg)

### Ce que contient le pod

| Élément | Rôle |
|---|---|
| `minicloud-UID-pod` | Pod Podman : les conteneurs partagent le namespace réseau. Le port MSI n'est **jamais publié** sur l'hôte. |
| Conteneur applicatif | Exécute l'image de la ressource. Il ne reçoit ni certificat ni clé privée MSI ; uniquement les variables `IDENTITY_ENDPOINT`, `IDENTITY_HEADER`, `MSI_ENDPOINT`, `MSI_SECRET`, `AZURE_POD_IDENTITY_AUTHORITY_HOST` et le trust bundle de la CA interne. |
| `minicloud-UID-msi` | Conteneur technique (`minicloud-sidecar msi`) : lit `/run/minicloud/msi/config.json` et les certificats montés en lecture seule, expose `GET`/`POST` sur `127.0.0.1:42690`, sélectionne l'identité et échange l'assertion contre un jeton. |
| `minicloud-UID-secret-sync` | Conteneur technique jumeau (optionnel) qui projette les **secrets fichiers** depuis KeyVault dans le volume partagé `/run/minicloud/secrets` avec une identité dédiée (même mécanisme d'assertion courte durée que la MSI). Voir [secret-projection.md](operations/secret-projection.md). |
| `minicloud-UID-tls` | Sidecar TLS optionnel qui termine TLS sur les ports publiés et relaie vers le conteneur applicatif. Indépendant de la MSI. |
| `<state-dir>/msi/UID/` | Bundle généré par `minicloudd` : `config.json`, `*-fullchain.pem`, `*-key.pem`, `*-ca.crt`. Monté **uniquement** dans le sidecar MSI. |
| `<state-dir>/pki/leaves/msi-*` | Stockage PKI des feuilles : identité système (`msi-UID`) ou user-assigned (`msi-uai-principalUID`). Seule l'empreinte est stockée en base. |

## 3. Séquence complète

![Séquence complète de la MSI : provisionnement du certificat, échange de jeton et accès à la ressource](assets/diagrams/msi-sequence.svg)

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
3. L'endpoint `POST /identity/{tenantUid}/v1/token` vérifie la chaîne contre le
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
- **Révocation d'un jeton** : `POST /identity/{tenantUid}/v1/revoke` révoque le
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

### Cas hors MSI : comptes applicatifs et console Message Broker

La MSI fournit des jetons courts aux workloads et ne porte pas les comptes
applicatifs personnels. En particulier, les comptes console ActiveMQ Artemis du
service **MiniCloud Message Broker** sont des comptes par utilisateur MiniCloud
actif : leur mot de passe est généré par le control plane, chiffré dans le
coffre (`secret://shared-services/broker/accounts/{tenantUid}/{principalUid}/password`),
révélé/roté via le portail et jamais injecté comme identité MSI. La console est
exposée sur `broker.<domain>` et le bouton **Ouvrir MiniCloud Message Broker**
utilise un ticket SSO court à usage unique pour connecter automatiquement la
session Artemis (page de bootstrap servie par le courtier, échange via l'API de
contrôle puis login Artemis en même origine). Les opérations de gestion Artemis
(`addUser`/`removeUser` via Jolokia loopback dans le conteneur) reçoivent le mot
de passe via stdin/environnement, sans jamais le placer dans l'argv du processus
hôte, le journaliser ou le renvoyer dans une erreur.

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
