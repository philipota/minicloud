# MiniCloud — Sécurité, KeyVault unifié, secret-projection et alignement MSI — Design

**Date:** 2026-12-30
**Statut:** Brouillon pour revue builder (approche secret-projection validée par l'utilisateur)

## Intent

Finaliser le durcissement sécurité de MiniCloud et harmoniser la gestion des
secrets de bout en bout :

1. corriger les constats de l'audit sécurité (cycle de vie des secrets dans le
   portail, cache HTTP, clé de signature, redaction, etc.) ;
2. faire de KeyVault l'unique source de vérité des secrets (le provider
   `security/keyvault` et le plan de données `/api/v1/keyvault` ne doivent plus
   être deux coffres séparés) ;
3. remplacer Podman secrets **pour les secrets fichiers** par une **projection
   de secrets par sidecar** vers un volume partagé, avec écriture atomique et
   sans redémarrage lorsque l'application sait relire ses fichiers ;
4. aligner MSI, les backends MiniCloud et les intégrations tierces sur des
   patterns cohérents (identités courtes, KeyVault, rotation contrôlée) ;
5. **en toute dernière phase, après tous les autres points**, réduire au maximum
   l'usage des variables d'environnement pour les secrets en migrant les
   composants capables vers les fichiers projetés ou KeyVault/MSI ; pour les
   conteneurs strictement env-only, conserver les **Podman secrets montés en
   variable d'environnement** et le restart conteneur/pod à la rotation. Aucune
   image dérivée/wrapper env n'est retenue (voir décision ci-dessous).

## Goals

- Un seul stockage logique et physique pour les secrets KeyVault, avec versions,
  métadonnées, clés et certificats persistés.
- Aucun secret en clair dans `ServiceSpec`, les specs providers, les logs, les
  événements d'audit ou les réponses d'erreur.
- Podman secrets retirés de la livraison des **secrets fichiers** ; le runtime
  local utilise un sidecar `secret-sync` et un volume projeté. Podman secrets
  conservés uniquement pour les **secrets env-only** montés en variables
  d'environnement, avec restart conteneur/pod à la rotation comme aujourd'hui.
- Sidecar capable d'actualiser un secret fichier sans redémarrer l'application
  lorsque celle-ci relit le fichier ou dispose d'un cache borné/reload natif.
- Applications env-only clairement identifiées et inventoriées : elles gardent
  le pattern Podman secret `type=env` + restart ; pas de wrapper/image dérivée
  pour tenter de mettre à jour des variables d'environnement d'un processus
  vivant.
- MSI utilisé pour les workloads/backends MiniCloud qui peuvent le consommer ;
  les composants tiers incapables de MSI restent sur KeyVault + projection ou
  secrets bootstrap clairement bornés.
- Portail : secrets affichés une seule fois, en mémoire uniquement, purgés au
  changement de route/scope/session, avec `Cache-Control: no-store` et
  `Pragma: no-cache` sur toutes les réponses dynamiques sensibles.
- Plan final explicite pour supprimer les variables d'environnement secrètes
  partout où c'est possible.

## Non-goals

- Pas de HSM ou de KMS externe en v1 ; la clé maître reste bootstrap/hôte, mais
  sa rotation et son enveloppe sont rendues possibles.
- Pas de refonte complète du portail au-delà des points sécurité/cycle de vie
  des secrets.
- Pas de remplacement des composants tiers (Jitsi, Snikket, Forgejo, Sync-in,
  Gotify, ntfy, WireGuard) par des versions modifiées arbitraires.
- Pas de suppression immédiate des champs internes legacy avant migration de
  tous les providers ; la compatibilité API/CLI/OpenTofu et les URLs existantes
  sont conservées.

## Constraints

- Ne jamais afficher, journaliser, committer ou mettre en audit un secret en
  clair. Les tests utilisent des valeurs synthétiques.
- Compatibilité rétroactive de l'API, de la CLI, du provider OpenTofu et des
  URLs publiques.
- Les données existantes (Drive, bases, volumes, réponses des ressources) ne
  doivent pas être détruites par la migration.
- Le runtime cible principal est le runtime local systemd/Podman ; les
  abstractions doivent rester compatibles avec un futur runtime multi-nœuds.
- La clé maître, la clé de signature OIDC/MSI, les clés de CA internes et le
  token de setup sont des secrets racines de bootstrap : ils ne peuvent pas
  être stockés uniquement dans le KeyVault qu'ils permettent de déchiffrer.

## Approches considérées

### KeyVault

**A. KeyVault canonique adossé au coffre central et à la base (retenu).**
Les payloads secrets restent chiffrés par `secrets.Service` (ou son évolution
avec AAD/version) et les métadonnées KeyVault (vault, versions, attributs,
tags, clés, certificats) sont en base. Le plan de données HTTP et les actions
du provider `security/keyvault` écrivent/lisent le même service. Avantages :
une seule clé maître, cohérence multi-instances, migration directe des refs
`secret://<vaultUID>/<name>` existantes. Contrainte : ajouter le versioning et
la migration des snapshots existants.

**B. Garder le snapshot fichier et y brancher les actions provider.**
Rejeté : le snapshot reste local au processus, non verrouillé multi-instances,
et nécessite deux clés maîtres distinctes.

**C. Nouveau magasin KeyVault dédié.**
Rejeté pour v1 : duplique le chiffrement, la rotation de clé et la migration,
sans bénéfice immédiat.

### Livraison des secrets aux conteneurs

**A. Résolution provider + Podman secret (existant).**
Conservé uniquement pour les secrets destinés aux variables d'environnement :
le provider résout la valeur et le runtime monte un Podman secret `type=env` ;
la rotation impose un restart conteneur/pod. Rejeté pour les secrets fichiers.

**B. Sidecar `secret-sync` + volume projeté pour les secrets fichiers (retenu).**
Le provider/contrôleur déclare des bindings de références KeyVault pour les
secrets fichiers ; le sidecar récupère les valeurs avec une identité dédiée,
écrit atomiquement dans un volume partagé, l'application monte ce volume en
lecture seule. Avantages : rotation sans restart pour les applications qui
relisent leurs fichiers, source de vérité unique, pas de Podman secret pour les
fichiers. Limites : les applications strictement env-only restent sur Podman
secret env + restart ; le volume reste une copie en clair à protéger sur
l'hôte.

**C. Sidecar/agent de fichiers externe type CSI.**
Rejeté pour v1 : plus de composants et de surface d'attaque pour un bénéfice
faible en mono-nœud ; le sidecar intégré au runtime suffit.

**D. Accès direct MSI → KeyVault.**
Retenu comme **complément** pour les workloads MiniCloud/cloud-native qui savent
consommer l'API KeyVault ou un credential broker ; pas adapté aux images tierces
existantes.

## Décisions de design

### 1. Durcissement sécurité portail et API

- Supprimer la persistance du bearer token dans `sessionStorage` ; le garder en
  mémoire ou utiliser la session cookie HttpOnly existante. Au logout, révoquer
  le bearer côté serveur et toujours tenter le logout cookie, même si un bearer
  est présent. Vider `clientId`/`clientSecret` en cas d'échec de login.
- Purger tous les états de secrets au changement de tenant/subscription/scope,
  au logout et sur `401` : `reveal`, `issuedCredential`, `resourceCredentials`,
  `createdApplication`, `vpnPeerConfig`, `settingsDoc`, `selectedMeeting`,
  `notifySelf`, cache API, etc.
- Étendre la garde `captureSecretRequest`/`secretRequestIsCurrent` à toutes les
  requêtes qui rapportent un secret, avec un epoch incluant
  tenant/subscription/route/session. Une réponse obsolète ne doit jamais
  repeupler un secret.
- Appliquer centralement `Cache-Control: no-store`, `Pragma: no-cache` et
  `Expires: 0` aux réponses dynamiques `/api/`, `/auth/`, `/identity/` (hors
  assets/JWKS/discovery cacheables). Retirer les ETag des réponses de reveal.
  Utiliser `cache: "no-store"` côté client pour les appels API sensibles.
- Introduire un composant commun `SecretReveal` : affichage, masquage explicite,
  auto-masquage configurable, nettoyage au démontage/fermeture/changement
  d'onglet/scope, copie avec effacement différé du presse-papiers.
- Vider les états locaux de formulaires contenant des secrets à la fermeture,
  l'annulation ou la fin d'action (KeyVault `put-secret`, mots de passe
  utilisateurs, réunions, édition Vault, settings JSON).
- Corriger les URLs de secrets : ntfy SSO avec ticket court à usage unique au
  lieu du token longue durée en fragment ; URL modérateur Meet en fragment ou
  échange one-time, jamais `?jwt=` ; ne pas re-copier le JWT avec le lien
  invité.
- VPN : ne plus dupliquer `config` et `privateKey` dans la même réponse ;
  borner/expirer le cache mémoire, ajouter une politique de récupération
  explicite (step-up/rate limit si la relecture reste nécessaire).
- Nettoyer les secrets de réunion et politiques de salle à la
  révocation/expiration (contrôleur et backend Meet).
- Auditer l'émission/le rafraîchissement des jetons OIDC (client, UID de jeton,
  résultat) sans jamais journaliser le jeton ; conserver `no-store` sur les
  endpoints token/revoke/introspect/logout.
- Portail : `portalApi` force `cache: "no-store"` pour les appels API sensibles
  et `AsyncCache` refuse par pattern les chemins `secret`, `credential`,
  `mfa`, `vault`, `config`, `tokens`, `me`, `sso`, `peers`.
- MFA : le secret TOTP en attente de confirmation expire (par exemple 10 min),
  les codes de récupération peuvent être régénérés avec audit, et la rotation
  TOTP est documentée sans imposer une expiration brutale qui verrouillerait
  les comptes actifs.
- Centraliser la sanitisation des erreurs API/opérations et la redaction
  d'audit (`jwt`, `pass`, `authorization`, `cookie`, `apiKey`,
  `encryptionKey`, `privateKey`, `secretRef`, etc.), limiter la taille des
  corps d'action, et ne jamais persister de paramètres contenant un secret.
- Corriger la rotation DB Studio (mettre à jour `secretRefs["oidcClientSecret"]`
  et redéployer, ou passer à `private_key_jwt`), supprimer les secrets des argv
  Forgejo, et corriger le champ MFA disable + rate limits setup/verify.
- Supprimer `identity_signing_key.pem` en clair après scellement en base et ne
  plus créer de clé persistante en clair dans le fallback serveur. Supprimer
  `setup.token` après consommation/activation.

### 2. KeyVault unifié

- Source de vérité : stockage chiffré central (`secrets.Service`/base) enrichi
  d'un modèle KeyVault :
  - vaults (tenant, nom, métadonnées) ;
  - secrets versionnés (valeur chiffrée, version, attributs, tags, ETag) ;
  - clés et certificats persistés avec métadonnées/versions et matériel
    chiffré ou délégué à PKI/Transit ;
  - opérations atomiques et concurrence optimiste.
- `security/keyvault` (actions `put-secret`, `rotate-secret`, `delete-secret`)
  et le plan de données HTTP utilisent le même service. Les refs existantes
  `secret://<vaultUID>/<name>` continuent de désigner la version courante ; les
  bindings de projection peuvent résoudre une version/ETag précise.
- Migration idempotente :
  - importer les secrets des snapshots `stateDir/keyvault/*.snapshot.json` et
    les refs centrales existantes ;
  - en cas de conflit de valeur pour un même couple vault/nom, échouer avec la
    liste des noms (sans valeurs) et exiger une action explicite, ne jamais
    écraser silencieusement ;
  - conserver les snapshots en archive de secours après vérification ; retirer
    l'usage de `keyvault.key` après migration validée.
- Chiffrement central : format versionné avec AAD lié à
  `tenant|vault/ref|version` ; lecture des anciennes lignes sans AAD et
  ré-écriture progressive ; commande de rotation de clé maître avec
  re-chiffrement.
- RBAC KeyVault : autorisation par vault/secret/binding, pas seulement au niveau
  tenant ; une identité de projection ne lit que les références autorisées.
  Les lectures sont auditées sans valeur.
- Validation/cohérence multi-instances : plus de réécriture complète d'un
  snapshot par processus ; les mises à jour sont transactionnelles en base.

### 3. Runtime `secret-projection`

- Pour les **secrets fichiers** (y compris les fichiers secrets de sidecars),
  remplacer `ServiceSpec.Files[].Secret` et les entrées fichiers de
  `buildSecretPlan`/`applySecrets` par des **bindings de projection** ;
  `ServiceSpec.SecretEnv`, `buildSecretPlan` et `applySecrets` restent en place
  pour les Podman secrets `type=env` des composants env-only :

  ```go
  type SecretBinding struct {
      Name      string // identifiant logique, nom de fichier projeté
      Ref       string // référence KeyVault (secret://<vault>/<name>)
      Version   string // optionnel: version/ETag attendu
      Mode      uint32 // permissions du fichier, ex. 0600
      Path      string // chemin relatif dans le volume projeté
  }
  ```

- Chaque pod avec bindings reçoit un volume dédié
  (`stateDir/runtime/<resourceUID>/secret-projection`, `0700`, propriétaire
  compte applicatif) :
  - sidecar `secret-sync` : accès `rw` ;
  - conteneur applicatif : accès `ro` sur `/run/minicloud/secrets` (ou chemin
    standard documenté) ;
  - aucun secret dans `resource.json`, les specs système, les variables d'env du
    sidecar ou les arguments de commande.
- Le sidecar `secret-sync` :
  - tourne dans un conteneur distinct (ou sous-commande séparée du binaire
    sidecar existant) avec une identité propre dédiée ;
  - s'authentifie auprès du control plane/KeyVault via assertion de certificat
    courte durée (matériel monté uniquement dans ce conteneur, jamais dans
    l'application) ;
  - récupère les secrets en pull-only ; n'expose aucun port/API locale ;
  - écrit atomiquement : fichier temporaire dans le même répertoire,
    `chmod/chown`, `fsync`, `rename`, `fsync` du répertoire ;
  - pour plusieurs fichiers devant être cohérents, écrit un répertoire de
    version puis bascule un lien `current` atomiquement ;
  - conserve la version précédente pour rollback ; en cas d'échec KeyVault,
    conserve le dernier bon état et signale un health dégradé sans supprimer les
    fichiers ;
  - journalise uniquement référence, version, digest tronqué et résultat ;
  - vérifie le digest/version pour ne rien réécrire si inchangé ; polling avec
    jitter/backoff et ETag/version.
- Démarrage et ordre :
  - le runtime actuel démarre les sidecars en `podman run -d` sans attendre ;
    ce comportement doit changer pour la projection ;
  - exécuter un premier sync **bloquant** (`secret-sync --once` en
    `ExecStartPre` ou conteneur d'init) avant de lancer l'application ; échouer
    le démarrage de l'unité si le premier sync échoue ;
  - démarrer ensuite le watcher long-running avant l'application, ou après le
    sync initial, avec un marqueur `.ready` dans le volume.
- Consommation par l'application :
  - chaque pod avec des **secrets fichiers** a un sidecar de projection qui
    injecte ces secrets dans un volume partagé monté dans le conteneur
    applicatif ; l'application voit des secrets montés en fichiers classiques ;
  - les **secrets env-only** restent livrés par Podman secret `type=env` comme
    aujourd'hui, avec restart conteneur/pod à la rotation ; un pod peut donc
    avoir des secrets fichiers projetés par sidecar et des secrets env via
    Podman secret ;
  - l'écriture des fichiers projetés est **strictement atomique** : jamais
    d'écriture progressive dans le fichier final (temp même répertoire +
    `fsync` + `rename` + `fsync` répertoire ; plusieurs fichiers cohérents =
    répertoire versionné + bascule atomique de `current`) ;
  - si l'application sait lire des secrets fichiers, elle est configurée pour
    consommer les fichiers projetés (adaptateur/configuration provider, pas de
    variable d'environnement) ;
  - les fichiers projetés sont montés par répertoire (pas par bind-mount de
    fichier individuel, pour que le `rename` atomique soit visible) ;
  - les applications qui relisent le fichier à chaque utilisation, ou avec un
    cache borné (TTL renouvelé toutes les N minutes), ou via un reload natif
    vérifié, profitent de la rotation **sans restart conteneur/pod** ; le
    déploiement est marqué `restartRequired: false` après vérification du code
    et test de rotation ;
  - les applications qui ne lisent les secrets qu'au démarrage, avec un cache
    perpétuel sans reload, ou uniquement via des variables d'environnement, sont
    marquées `restartRequired: true` ; le runtime planifie le restart
    conteneur/pod à la rotation. Les secrets env-only correspondants restent
    des Podman secrets `type=env` ;
  - **aucune image dérivée/wrapper env n'est utilisée** : les variables
    d'environnement d'un processus vivant ne peuvent pas être modifiées de
    l'extérieur et un superviseur qui relance le processus enfant ne fournit
    pas le hot reload simple recherché. Pour les cas env-only, on reste simple :
    Podman secret env + restart comme aujourd'hui ;
  - note : une application qui appelle `getenv` à chaque requête ne voit pas
    pour autant une variable modifiée par un autre processus ; seuls les
    fichiers relus/rechargés permettent un vrai zéro-restart sans redémarrage
    du processus applicatif.
- Périmètre de suppression des Podman secrets :
  - retirer Podman secrets pour les **secrets fichiers** : après migration des
    providers, supprimer `FileMount.Secret`/le plan de secrets fichiers du
    runtime et ne plus créer de Podman secret pour ces cas ;
  - conserver `SecretEnv` et le plan Podman secret `type=env` pour les seuls
    composants env-only allowlistés (avec restart) ;
  - pendant la transition, un mode de compatibilité peut maintenir l'ancien
    chemin fichiers, mais aucun nouveau provider ne doit l'utiliser ;
  - nettoyer les Podman secrets fichiers historiques
    (`minicloud.resource=<uid>`) après bascule réussie ; ne pas supprimer les
    Podman secrets env encore utilisés.
- Le seul secret monté directement hors projection est le bootstrap du sidecar
  (identité/certificat), fichier `0600` monté en lecture seule uniquement dans
  son conteneur ; ce n'est pas un secret Podman.

### 4. Intégrations, rotation et MSI

- Backends MiniCloud embarqués Chat/Meet/VPN :
  - identités dédiées pour les sidecars de projection et les composants Go qui
    accèdent à KeyVault/control plane ;
  - remplacer les tokens bearer statiques internes par mTLS PKI ou jetons
    courts émis par MiniCloud Identity, avec fallback bootstrap borné pendant
    la transition ;
  - ne pas exposer le endpoint MSI à des sidecars tiers non concernés : isoler
    les identités (certificat seulement dans le conteneur concerné) ou
    désactiver le sidecar MSI dormant quand aucune identité n'est attribuée ;
  - pour les composants tiers qui ne peuvent pas consommer MSI (Jitsi,
    Snikket, Forgejo, Gotify, ntfy, WireGuard), stocker les secrets bootstrap
    dans KeyVault et les projeter en fichiers/config ; rotation contrôlée avec
    redéploiement/reload selon les capacités réelles.
- Adaptateurs de services partagés : supporter `_FILE` et les références
  KeyVault pour tous les tokens, en plus de l'existant pour Gotify/ntfy ;
  privilégier les références explicites pour éviter les scans ambigus de noms
  entre tenants.
- Secrets hôtes/services statiques hors base : S3/Blob (`MINICLOUD_S3_*`),
  DDNS/OVH et DSN base de données doivent accepter `_FILE` et/ou une référence
  KeyVault explicite, ne jamais être écrits dans `bootstrap.json` ni les logs,
  avec documentation de sauvegarde/rotation.
- Dérive documentation/compatibilité : aligner `identityResponse.identityHeader`
  sur l'en-tête réellement attendu par le sidecar et mettre à jour la matrice
  de compatibilité pour refléter le support effectif des credentials fédérés
  et des identités managées.
- Analyse statique : qualifier et corriger les findings semgrep du workflow
  sécurité (MD5/SHA1 à annoter si protocole imposé, redirections ouvertes à
  valider avec allowlist de destinations, cookie `Secure` conditionnel HTTPS)
  pour rendre la CI sécurité verte sans supprimer les contrôles.
- Plateformes : créer/attacher de vraies identités aux pods plateforme lorsque
  nécessaire, ou désactiver le sidecar MSI inutile. Le sidecar `secret-sync`
  doit être la seule voie d'accès aux secrets projetés.
- Fournisseurs : centraliser les secrets générés dans KeyVault, supporter la
  rotation via action/endpoint et mise à jour des bindings ; les mots de passe
  longs par défaut doivent migrer vers les leases courtes/gateways existants
  lorsque le composant cible le supporte.
- OIDC gérés : utiliser les helpers de clients gérés pour Git/Drive et corriger
  la rotation DB Studio ; ne plus demander des secrets OIDC statiques en HCL
  pour les nouveaux déploiements.
- Observabilité/exploitation : métriques de synchronisation par pod et par
  binding (dernière version, dernier succès, échec, âge), événements d'audit
  sans secret, tests de rotation/migration et E2E homelab.

### 5. Précisions issues de la revue builder

Ces points complètent les décisions ci-dessus et ne sont pas laissés à
l'appréciation du planificateur :

- **Clés et certificats KeyVault** : KeyVault persiste les métadonnées, versions
  et le matériel privé chiffré des clés qu'il crée. Les opérations
  cryptographiques symétriques/wrap sont déléguées à `internal/transit` ; les
  certificats et leur renouvellement sont délégués à `internal/pki` (émission,
  renouvellement, conservation des versions). Les clés RSA/EC nécessitant
  sign/verify sont soit implémentées avec la crypto Go dans le backend dédié,
  soit refusées explicitement en v1 — jamais un succès silencieux. Les
  certificats d'identité du sidecar `secret-sync` restent des feuilles PKI/MSI
  classiques, pas des objets KeyVault. Les snapshots existants ne contiennent
  que des secrets ; aucun matériel de clé/cert historique n'est à migrer.
- **Identité et renouvellement du sidecar `secret-sync`** : identité
  système/user-assigned par pod ou ressource, feuille ECDSA émise par la PKI
  interne comme les identités MSI existantes. Seuls le certificat, la clé et le
  bundle CA sont montés dans le conteneur `secret-sync` (répertoire dédié,
  `0600`/`0700`, lecture seule). Le sidecar s'authentifie directement auprès de
  l'endpoint de jetons avec une assertion de certificat courte durée, puis lit
  les références KeyVault autorisées. La maintenance PKI existante renouvelle
  les fichiers ; le sidecar relit le certificat à chaque nouvelle assertion
  (cache invalidé par empreinte/date du certificat), sans redémarrage du pod.
  La révocation se fait par désactivation de l'identité/du binding et
  suppression des autorisations ; le conteneur applicatif ne reçoit jamais ce
  matériel.
- **Clé maître et rotation** : format d'enveloppe versionné avec `key_id` par
  enregistrement chiffré ; le keyring contient la clé active et les clés
  précédentes nécessaires à la lecture. La rotation est possible en ligne :
  ajout d'une nouvelle version de clé, verrou/base de données pour un seul
  rotateur, nouvelles écritures avec la nouvelle clé, ré-chiffrement
  progressif en tâche de fond et conservation des anciennes clés jusqu'à
  achèvement. Le keyring est distribué aux instances via le fichier/config de
  bootstrap partagé ou un secret d'orchestration versionné, rechargé sans
  exposition dans les logs ; l'ancien fichier `secrets.key` devient la version
  de clé 1. Une fenêtre de maintenance reste possible mais n'est pas requise.
- **Contrat de rotation des bindings** : un binding sans `Version` suit
  automatiquement la version courante du secret (poll/ETag) ; un binding avec
  `Version` est un pin immuable, mis à jour uniquement par le provider lors
  d'un apply/rotate explicite. Chaque binding déclare `reloadMode` :
  - `file-reload` (défaut pour les secrets fichiers) : le sidecar projette le
    fichier, l'application relit le fichier à chaque usage ou avec un cache
    borné, ou recharge sur SIGHUP/API ; `restartRequired: false`, aucun restart
    conteneur/pod ;
  - `container-restart` (secrets env-only, cache perpétuel ou lecture au
    démarrage sans reload) : pour un secret env-only, le secret reste un Podman
    secret `type=env` ; pour un secret fichier non rechargeable, le sidecar
    projette la nouvelle version puis le runtime recrée/redémarre l'unité. Le
    restart est automatique après confirmation de la nouvelle version, avec
    période de grâce et conservation de la version précédente pour rollback ;
    le provider coordonne la rotation côté serveur avant de publier la nouvelle
    version (par ex. mot de passe DB). Aucune image dérivée ni supervision de
    processus n'est utilisée pour contourner cette limite.
- **Compatibilité des URLs et tickets** : les chemins publics restent
  identiques. Pour Meet, les JWT déjà émis restent valides jusqu'à leur
  expiration ; les nouvelles URLs modérateur utilisent un fragment/échange
  one-time et Jitsi/Prosody continue d'accepter temporairement l'ancien
  `?jwt=` pour les liens non expirés. Pour ntfy, aucune nouvelle émission de
  jeton longue durée dans le fragment ; les nouveaux SSO passent par un ticket
  court à usage unique échangé par un composant contrôlé par MiniCloud. Les
  jetons ntfy déjà émis restent acceptés jusqu'à révocation ou prochaine
  connexion SSO (qui les révoque/remplace), avec fenêtre de compatibilité
  documentée et endpoint de révocation explicite.
- **Pas d'images dérivées/wrappers env-only** : décision explicite. Les
  conteneurs qui ne lisent les secrets que via des variables d'environnement
  conservent les Podman secrets `type=env` et un restart conteneur/pod à la
  rotation, comme aujourd'hui. On ne construit pas d'image dérivée pour
  convertir des fichiers en env ni de superviseur de processus, car cela
  n'apporte pas de mise à jour à chaud fiable et ajoute de la complexité
  supply-chain inutile.
- **Relecture de la config VPN** : la fonctionnalité de re-téléchargement reste
  supportée pour le propriétaire (pas de rupture API/UI), mais avec step-up
  récent (mot de passe/MFA selon politique), rate limit, audit et suppression
  du cache mémoire longue durée. La réponse canonique n'expose plus qu'un seul
  champ de configuration complet ; si un client externe exige encore
  `privateKey`, il est conservé temporairement comme alias déprécié mais jamais
  dupliqué dans l'UI. Le secret reste chiffré au repos et supprimé à la
  révocation du pair.
- **Entrées de secrets littérales existantes** : les specs providers
  actuelles référencent des noms de secrets KeyVault (`secrets: [{name, env,
  path, mode}]`) et restent acceptées ; `path` est traduit en binding de
  projection fichier, `env` conserve le chemin Podman secret `type=env` avec
  restart (allowlist env-only). Aucune valeur littérale de secret n'est acceptée
  dans une spec provider (`value`, `secretValue`, etc.) : rejet au plan/apply.
  L'action `put-secret` reste l'API d'entrée explicite, écrit directement dans
  KeyVault canonique et n'est jamais persistée dans `Resource.Spec`, l'audit ou
  les logs. Une migration unique scanne les specs persistées héritées : si des
  valeurs littérales legacy sont trouvées, elles sont importées dans KeyVault
  puis retirées de la spec ; en cas d'échec, le plan/apply échoue sans afficher
  la valeur.

## Ordre d'implémentation

1. **Lot 1 — Sécurité portail/API P0** : bearer/logout, purge par scope et epoch,
   `no-store`/`Pragma` global, `SecretReveal`, URLs ntfy/Meet, nettoyage des
   secrets de réunion, redaction/erreurs, clé de signature, `setup.token`.
2. **Lot 2 — KeyVault unifié** : modèle/stockage canonique, versioning, clés et
   certificats, RBAC par vault, AAD/rotation clé maître, migration des
   snapshots/refs, tests multi-instances.
3. **Lot 3 — Runtime de projection fichiers** : contrat `SecretBinding`,
   sidecar `secret-sync` (init bloquant + watcher), volume projeté atomique,
   identité dédiée, health/metrics ; suppression progressive des Podman secrets
   **fichiers** ; conservation explicite du chemin Podman secret `type=env`
   pour les secrets env-only ; pilote sur un provider fichier.
4. **Lot 4 — Migration des providers/services et MSI** : migrer les secrets
   fichiers des providers/plateformes vers les bindings de projection ; garder
   `SecretEnv`/Podman secret env pour les composants strictement env-only ;
   supprimer `FileMount.Secret` du runtime et nettoyer les Podman secrets
   fichiers ; rotation, leases courts, MSI.
5. **Lot 5 — Finitions sécurité et documentation** : MFA, Forgejo argv,
   DB Studio, settings atomiques, tests E2E et docs ; vérification complète CI
   locale + déploiement.
6. **Lot 6 — Phase finale, après tous les autres points — Réduction de l'usage
   des variables d'environnement secrètes** :
   - inventorier tous les composants qui reçoivent encore des secrets via des
     variables d'environnement (`SecretEnv`, `Env` contenant des secrets,
     `_FILE`/config générée, plateformes et providers), et classer chacun par
     comportement réel vérifié dans le code + tests ;
   - pour chaque composant, préférer la lecture directe de fichiers projetés ou
     de KeyVault/MSI, avec rechargement natif si disponible ; migrer les
     composants capables vers `file-reload` (`restartRequired: false`) ;
   - pour les composants qui ne peuvent fonctionner qu'avec des variables
     d'environnement, ou qui ne relisent les secrets qu'au démarrage/cache
     perpétuel sans reload : conserver le Podman secret `type=env` et le restart
     conteneur/pod à la rotation (`restartRequired: true`), comme aujourd'hui ;
     ne pas créer d'image dérivée/wrapper env ;
   - mettre à jour les providers pour allowlister explicitement les rares
     secrets env-only, retirer les usages env qui peuvent passer en fichier,
     et ajouter des tests/CI qui signalent toute nouvelle injection de secret
     par env non justifiée ; couvrir chaque composant par un test de lecture et
     de rotation, vérifier le comportement réel dans le code (pas seulement la
     documentation de l'image), et consigner les exceptions env-only dans la
     documentation d'exploitation.

## Validation

- Tests unitaires Go pour KeyVault unifié (CRUD/version/rotation/RBAC/AAD/
  migration/concurrence), secret-sync (écriture atomique, versions, reprise
  après erreur, permissions, digests), runtime (ordre init/app, volume ro/rw,
  absence de Podman secret pour les fichiers, conservation du Podman secret
  `type=env` pour les secrets env-only, nettoyage), providers et plateformes.
- Tests portail (état mémoire, purge sur scope/logout, epoch/stale responses,
  headers, `SecretReveal`, URLs sans secret longue durée).
- Tests de sécurité : scan anti-secrets, absence de valeurs dans logs/audit/
  erreurs/artefacts, `go vet`, semgrep qualifié.
- E2E homelab : déploiement, rotation sans restart d'un composant fichier,
  restart d'un composant env-only documenté, vérification KeyVault via API et
  provider, scénarios OIDC/SSO existants et nettoyage des comptes/artefacts.
