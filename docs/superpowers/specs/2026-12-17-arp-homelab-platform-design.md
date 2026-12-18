# arp-homelab — Plateforme d'infrastructure déclarative (design)

Date : 2026-12-17

## 1. Intention et pourquoi

Construire **from scratch** la plateforme homelab cible sur le N100
(Fedora, 4 cœurs, 15 Go de RAM) dans le dépôt `arp-homelab`, qui est le
dépôt **platform/infra** uniquement.

Le dépôt actuel `~/src` et les scripts cron/`podman run` existants servent
de référence fonctionnelle, mais **aucun ancien code, script, secret ou
volume n'est repris**. Portainer, pgAdmin, n8n, ntfy, ActiveMQ Artemis et
les autres briques hors cible sont abandonnés.

Tous les composants **non développés par l'utilisateur** de l'architecture
cible sont prévus et déployables par ce dépôt. Les applications métier
développées par l'utilisateur (kraken, market-checker, paymium, xtb, …)
ne sont pas dans ce dépôt : elles seront traitées plus tard comme des
applications externes, avec leur code dans un ou plusieurs dépôts séparés
et une image Podman locale ou publiée dans un registre.

Le principe directeur est : **fondation et plateforme versionnées en
Quadlet, secrets par références, rien de réel dans Git, zéro dépendance à
l'ancien déploiement**.

## 2. Objectifs

- Déployer une plateforme complète et reproductible avec **Podman rootless
  + Quadlet** et systemd utilisateur, sur un seul hôte Fedora.
- Versionner dans ce dépôt :
  - les unités Quadlet (`.container`, `.network`, `.volume`, `.timer` si besoin) ;
  - les templates de configuration des services ;
  - les fichiers d'exemple de variables et de secrets (placeholders uniquement) ;
  - les scripts de bootstrap, rendu, installation, validation et scan anti-secrets ;
  - la documentation d'architecture et d'exploitation ;
  - le contrat de déploiement des applications externes (image Podman +
  métadonnées runtime), même si aucune application métier n'est encore incluse.
- Inclure **tous les composants tiers** de l'architecture cible :
  - Couche 0 : Technitium DNS, Caddy (avec bouncer CrowdSec) ;
  - Couche 1 : LLDAP, Authelia ;
  - Couche 2 : PostgreSQL 18, ActiveMQ Artemis 2.44+ ;
  - Couche 3 : Forgejo + Forgejo Runner (limité), Vaultwarden,
    vaultwarden-secrets-api, wg-easy, Sync-in, Gotify, site statique Nginx,
    quadletman ;
  - Couche 4 (Sécurité) : step-ca (PKI/ACME) et CrowdSec ;
  - Hôte : firewalld + Cockpit, réglages rootless/linger.
- Uniformiser l'accès : OIDC/OAuth2 via **Authelia** dès que l'application
  le supporte nativement, `forward_auth` Caddy + Authelia sinon.
- Ne jamais écrire de secret réel dans le dépôt, les fichiers de config ou
  les réponses. Les secrets sont générés localement, stockés hors dépôt
  (Podman secrets / fichiers `chmod 600`), puis à terme dans Vaultwarden.

## 3. Non-objectifs et anti-objectifs

**Non-objectifs de ce dépôt :**

- Code source, build, CI ou logique métier des applications développées par
  l'utilisateur.
- Migration ou reprise des données/volumes de l'ancienne stack.
- Reprise des anciens scripts, crontabs, fichiers `start_app.sh`,
  configurations ou templates existants.
- Outil IaC (OpenTofu/Ansible) dans le premier jet.
- Haute disponibilité, multi-nœuds, Kubernetes.
- Sauvegardes automatisées complètes et supervision avancée (à prévoir
  plus tard ; le dépôt doit rester compatible avec leur ajout).

**Anti-objectifs (ce qui serait un échec) :**

- Copier l'ancien code ou des identifiants existants dans le nouveau dépôt.
- Laisser un secret réel dans un fichier suivi par Git.
- Laisser Caddy, UCM/step-ca, Technitium, LLDAP ou Authelia dépendre de
  quadletman pour démarrer (dépendances circulaires).
- Exposer les interfaces d'administration directement sur Internet sans
  reverse proxy/Authelia.
- Reproduire la complexité Portainer/cron : pas de watchdog shell en cron
  pour redémarrer les services, systemd/Quadlet s'en charge.
- Supprimer ou modifier l'ancienne stack tant que la nouvelle n'est pas
  validée.

## 4. Contraintes

- **Matériel** : Intel N100, 4 cœurs, 15 Go de RAM. Budget au repos cible
  ~1,2–2 Go hors runner actif, avec marge > 10 Go. Le runner Forgejo doit
  être limité (`MemoryMax=512M`, `CPUQuota=100%`, capacité 1).
- **Hôte** : Fedora, SELinux activé (contexte `:Z` sur les bind mounts),
  Podman rootless, systemd utilisateur avec `loginctl enable-linger`.
- **Réseau** : un seul hôte. Podman rootless ne lie pas les ports < 1024
  par défaut ; Technitium a besoin de 53/udp+tcp et Caddy de 80/443. On
  abaisse `net.ipv4.ip_unprivileged_port_start` à 53 (couvre 53, 80, 443)
  ou, au minimum, à 80 si le DNS est géré autrement. firewalld ouvre
  uniquement les ports nécessaires (http/https, dns, cockpit) ; les autres
  services ne sont pas publiés hors réseau Podman et passent par Caddy.
- **Accès Internet et routeur** : le N100 est joignable depuis Internet via
  la box. Configuration NAT actuelle (relevée sur le site d'architecture) :
  `443 -> 4430`, `80 -> 8000`, `51820 -> 51820` (VPN) et `22 -> 22` (SSH).
  Les hôtes publics existants sont `ar-philipot.fr`, `auth.`, `lldap.`,
  `pgadmin.`, `portainer.`, `ntfy.`, `cockpit.`, `jenkins.`, `artemis.` et
  `vpn.` sur `ar-philipot.fr`. La nouvelle plateforme ne reprend pas ces
  mappings tels quels : Caddy écoute directement sur 80/443 (rootless,
  `net.ipv4.ip_unprivileged_port_start` <= 53) et le routeur devra être
  mis à jour vers `80 -> 80` et `443 -> 443` (ou, à défaut, un redirect
  firewalld 8000->80 / 4430->443 sera prévu). Le SSH reste sur 22 et le
  VPN sur 51820/udp. Le DNS public est géré hors N100 et n'est pas modifié
  par ce dépôt ; Caddy utilise Let's Encrypt en HTTP-01/TLS-ALPN via 80/443
  pour les domaines publics (pas de token DNS-01 nécessaire par défaut).
- **Domaines** : domaines configurables via variables. Valeurs par défaut :
  `INTERNAL_DOMAIN=home.lab` pour les services internes et
  `PUBLIC_DOMAIN=ar-philipot.fr` pour l'existant public. Caddy utilise
  Let's Encrypt pour les domaines publics et l'ACME interne step-ca pour
  `*.home.lab`. Seuls les services destinés au public sont exposés en
  direct via Caddy ; les UIs d'administration (Technitium, LLDAP, Cockpit,
  quadletman, etc.) restent sur le réseau interne/VPN, protégées par
  Authelia, ou via `forward_auth`.
- **Secrets** : aucun secret réel dans Git. `secrets/` et `.env` locaux
  sont ignorés. Les configs rendues référencent des variables ou des
  fichiers de secrets Podman. Le dépôt fournit des `.env.example` et des
  templates à placeholders.
- **Réseau Podman** : un réseau dédié `homelab-net` (nom configurable)
  permet la résolution par nom de conteneur. Les services communiquent par
  ce réseau ; seuls Caddy (et les ports strictement nécessaires : DNS, VPN)
  publient des ports. **Pas de pods pour les services de la plateforme** :
  chaque service est un `.container` individuel attaché à `homelab-net`.
  Caddy joint chaque service directement par son nom et son port interne
  (ex. `reverse_proxy forgejo:3000`), sans qu'aucun port applicatif ne soit
  publié sur l'hôte. Les éventuels pods d'applications externes rejoignent
  `homelab-net` (ou reçoivent un alias réseau) pour être proxifiés de la
  même façon ; un port hôte n'est publié que pour un protocole non HTTP ou
  une contrainte réseau particulière (DNS, VPN).
- **Démarrage** : `[Install] WantedBy=default.target` dans chaque Quadlet
  et dépendances systemd explicites (`After=`, `Requires=`, `Wants=`).
  Ordre : Technitium → step-ca → Caddy → LLDAP → Authelia → PostgreSQL →
  services applicatifs → CrowdSec.
- **OIDC** : Authelia est l'unique fournisseur OIDC. LLDAP reste
  l'annuaire backend d'Authelia. Les applications sans OIDC natif sont
  protégées par `forward_auth` sur Caddy.
- **TLS interne obligatoire partout** : toute communication entre Caddy et
  un composant interne (couches 0 à 4, y compris les applications) se fait
  en **HTTPS avec un certificat signé par la CA interne step-ca**. Caddy
  valide systématiquement la chaîne et le SAN via la racine step-ca
  (`tls_trust_pool`), jamais de `http://` inter-conteneur ni de
  `tls_insecure_skip_verify`. Chaque service expose un endpoint TLS nommé
  `<service>.<INTERNAL_DOMAIN>` : natif s'il le supporte, sinon via un
  sidecar terminateur TLS léger faisant partie du même service. Les
  certificats internes sont émis/renouvelés via step-ca (ACME/provisioner)
  et montés dans les conteneurs concernés ; la racine publique step-ca est
  distribuée à Caddy et aux clients LAN.
- **PostgreSQL toujours en TLS** : toutes les connexions à PostgreSQL
  (Authelia, Forgejo, Vaultwarden, Sync-in, Gotify, ActiveMQ Artemis,
  vaultwarden-secrets-api et tout futur composant) utilisent TLS avec un
  certificat serveur signé par step-ca, `sslmode=verify-full`, validation
  de l'hôte et de la chaîne avec la racine step-ca montée dans chaque
  client. Côté serveur : `ssl=on` avec certificat/clé step-ca,
  `pg_hba.conf` n'autorise que `hostssl` (aucune connexion `host` en
  clair). Le certificat PostgreSQL est renouvelé automatiquement par
  `cert-renewer` puis rechargé (`SELECT pg_reload_conf()` ou reload
  systemd), sans intervention manuelle.
- **Algorithmes cryptographiques — certificats X.509 internes alignés
  sur Let's Encrypt aujourd'hui** : profil identique à celui de Let's
  Encrypt actuellement (ECDSA) pour les certificats internes X.509 :
  racine step-ca **ECDSA P-384** (SHA-384, 5 ans), intermédiaire
  **ECDSA P-384** (SHA-384, 1 an), feuilles internes (Caddy `*.home.lab`,
  services, PostgreSQL, sidecars) **ECDSA P-256** (SHA-256, 90 jours) —
  comme ISRG Root X2 / intermédiaires ECDSA P-384 / feuilles LE ECDSA
  P-256. Certificats publics Let's Encrypt : ECDSA P-256 (inchangé).
  Clés privées PEM PKCS#8 permissions 600, chaîne complète `fullchain`,
  SHA-1/MD5/courbes faibles interdits. TLS interne : TLS 1.3 privilégié,
  TLS 1.2 minimum, échange de clés hybride ML-KEM (`X25519MLKEM768` ou
  `SecP256r1MLKEM768`) activé quand les deux pairs le supportent.
  **Bascule post-quantique planifiée** : dès que Let's Encrypt proposera
  des certificats PQ/hybrides, on alignera la PKI interne sur le même
  profil (ML-DSA-87 / hybride selon ce que LE retiendra) via la config
  step-ca/Caddy et la rotation automatique, sans changement
  d'architecture ni rotation manuelle. **SSH** : reste en hybride
  post-quantique dès maintenant (indépendant de Let's Encrypt) :
  OpenSSH >= 10.6 avec **KEX `mlkem768x25519-sha256`** et signatures/clés
  hôtes, utilisateurs et CA **`ssh-mldsa44-ed25519`** (bascule vers
  `ssh-mldsa87-p384` quand disponible en release stable ; certificats SSH
  step-ca ML-DSA dès support step-cli). Durées de vie : feuilles internes
  90 jours (renouvellement auto < 1/3 ou < 30 jours), intermédiaires
  1 an (rotation auto), racine 5 ans (rotation auto avec chevauchement),
  Let's Encrypt 90 jours (renouvellement auto Caddy).
- **Confiance dans la CA interne dans tous les composants** : chaque
  conteneur/composant de la plateforme reçoit la racine step-ca dans un
  bundle de confiance partagé et monté en lecture seule (par ex.
  `/etc/arp-homelab/ca/step-ca-root.crt`), avec la configuration
  appropriée au runtime (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`,
  `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT`, trust store système, etc.).
  Aucun composant ne doit faire de `verify=false` ou ignorer la CA.
- **Rotation automatique de tous les certificats (interne et externe, y
  compris racine/intermédiaires)** : aucune rotation manuelle. Caddy
  renouvelle automatiquement ses certificats Let's Encrypt (domaines
  publics) et ses certificats `*.home.lab` via ACME step-ca
  (renouvellement intégré à Caddy). Pour les certificats internes des
  services/sidecars TLS, PostgreSQL et autres composants, un mécanisme
  dédié versionné (`cert-renewer` + timer systemd utilisateur) vérifie
  régulièrement l'expiration, renouvelle via step-ca avant le seuil (par
  ex. quand < 1/3 de la durée de vie restante ou < 30 jours), écrit
  cert/clé de façon atomique (`chmod 600`) et recharge/redémarre uniquement
  le service concerné. La rotation des certificats intermédiaires et de la
  racine step-ca est automatisée avec chevauchement (nouvelle et ancienne
  racine acceptées pendant la transition) et mise à jour automatique du
  bundle de confiance partagé des composants ; les certificats existants
  valides restent utilisables jusqu'au succès du remplacement. Les échecs
  sont loggés (sans secret) et notifiés via Gotify si disponible ; un
  certificat valide existant n'est jamais supprimé avant le succès du
  renouvellement.
- **Secrets applicatifs** : Vaultwarden + vaultwarden-secrets-api (API keys
  avec scope par collection) pour l'injection côté applications ; les
  secrets de bootstrap (PostgreSQL, JWT Authelia, secrets OIDC, etc.) sont
  générés localement et stockés en Podman secrets / fichiers `chmod 600`
  hors dépôt.

## 5. Approches considérées

### A. Quadlet pur + Makefile/bootstrap (retenue)

Le dépôt contient les unités Quadlet, templates de configs, `.env.example`
et scripts `Makefile`/shell idempotents. Le bootstrap installe les unités
sous `~/.config/containers/systemd/`, rend les configs dans
`~/.config/arp-homelab/`, crée réseau/secrets, recharge systemd et active
les services par couche.

- Avantages : simple, auditable, sans runtime supplémentaire, colle aux
  décisions du chat (Quadlet manuel pour les couches plateforme,
  quadletman pour les applications externes), facile à tester en dry-run.
- Inconvénients : moins de gestion de dérive qu'un outil IaC ; à compenser
  par des cibles `make check`/`make validate` et des scripts idempotents.

### B. OpenTofu

Toute la config (fichiers, unités, règles firewalld) en HCL + `tofu apply`.

- Avantages : très reproductible, état déclaratif.
- Inconvénients : providers/state à gérer, bootstrap circulaire (la
  fondation doit exister avant l'outil), complexité pour un seul N100.
  Rejetée pour le premier jet ; pourra être ajoutée plus tard pour
  firewalld/Cockpit si le besoin apparaît.

### C. Ansible

Playbooks pour déployer fichiers, Quadlet, secrets et vérifier l'hôte.

- Avantages : adapté au multi-hôtes et à la configuration système.
- Inconvénients : surdimensionné pour un seul hôte, doublon avec Quadlet
  et quadletman, introduit un langage/outillage de plus. Rejetée.

**Décision** : approche A.

## 6. Architecture cible

### 6.1 Composants par couche

| Couche | Composant | Rôle | Mode de déploiement |
|---|---|---|---|
| Hôte | firewalld + Cockpit | Pare-feu et administration système | Natif Fedora (réglages dans `host/`) |
| 0 | Technitium DNS | Résolution `*.home.lab`, UI admin, OIDC v15+ | Quadlet manuel |
| 0 | Caddy | Reverse proxy, TLS (LE + ACME interne), `forward_auth`, bouncer CrowdSec | Quadlet manuel |
| 1 | LLDAP | Annuaire utilisateurs + UI admin | Quadlet manuel |
| 1 | Authelia | Fournisseur OIDC unifié, SSO, MFA, `forward_auth` | Quadlet manuel |
| 2 | PostgreSQL 18 | Base partagée (Authelia, Forgejo, Vaultwarden, Sync-in, etc.) | Quadlet manuel |
| 2 | ActiveMQ Artemis 2.44+ | Broker MQTT + WebSocket, OIDC, `load_definitions` | Quadlet manuel |
| 3 | quadletman | UI/outil de gestion des applications externes en compartiments | Service hôte (exception hors rootless utilisateur) ou Quadlet selon faisabilité ; voir §6.5 |
| 3 | Forgejo | Forge Git | Quadlet manuel |
| 3 | Forgejo Runner | CI/CD limité (`MemoryMax=512M`, `CPUQuota=100%`, capacité 1) | Quadlet manuel |
| 3 | Vaultwarden | Gestionnaire de mots de passe | Quadlet manuel |
| 3 | vaultwarden-secrets-api | API de secrets avec clés à scope (projet upstream) | Quadlet manuel |
| 3 | wg-easy | VPN WireGuard (UI web, OIDC si disponible) | Quadlet manuel (capacités réseau minimales, validation rootless requise) |
| 3 | Sync-in | Synchronisation de fichiers | Quadlet manuel |
| 3 | Gotify | Notifications push, OIDC | Quadlet manuel |
| 3 | Site statique Nginx | Fichiers statiques | Quadlet manuel |
| 4 (Sécurité) | step-ca | CA interne, ACME pour Caddy et les services | Quadlet manuel |
| 4 (Sécurité) | CrowdSec | Détection d'intrusion et blocage IP, lit les logs Caddy | Quadlet manuel |

Les briques écartées (Keycloak, UCM, ntfy, ActiveMQ Artemis, OPNsense,
BunkerWeb, SafeLine, pgAdmin, n8n, Portainer ainsi que OpenBao/SPIRE)
ne figurent pas dans la plateforme.

### 6.2 Flux et dépendances

- Utilisateur/Internet → firewalld → Caddy (443) → service cible en HTTPS
  interne (certificat signé step-ca, vérifié par Caddy).
- Caddy → step-ca (ACME interne) pour `*.home.lab` ; Caddy → Let's Encrypt
  pour les domaines publics.
- step-ca → émission de certificats internes pour les services
  (`<service>.<INTERNAL_DOMAIN>`) ; Caddy charge la racine step-ca comme
  pool de confiance pour tous ses upstreams.
- Caddy → Authelia (`forward_auth`) pour les services sans OIDC natif.
- Applications → Authelia (OIDC) ; Authelia → LLDAP (LDAP/LDAPS) ;
  Authelia → PostgreSQL (sessions).
- Services → Technitium DNS pour la résolution interne.
- Services → PostgreSQL (bases dédiées utilisateurs dédiés).
- Services → ActiveMQ Artemis (MQTT/WS) et Gotify (notifications).
- Applications → Vaultwarden / vaultwarden-secrets-api pour les secrets
  applicatifs (clé API à scope par application).
- Caddy → logs → CrowdSec (détection) → bouncer Caddy (décisions).

### 6.3 Chemins proposés sur l'hôte

- Dépôt : `/home/app/github/arp-homelab` (ou autre emplacement Git).
- Unités Quadlet installées : `~/.config/containers/systemd/`
  (depuis `quadlet/`).
- Configs rendues : `~/.config/arp-homelab/` (depuis `config/` + variables).
- Données persistantes : `~/.local/share/arp-homelab/<service>/` (ou
  répertoire configurable `HOMELAB_DATA_DIR`).
- Secrets locaux générés : `~/.config/arp-homelab/secrets/` (`chmod 600`)
  + Podman secrets ; jamais dans le dépôt.
- Contenu statique : `~/.local/share/arp-homelab/static/`.

Ces chemins sont des valeurs par défaut modifiables par variables.

### 6.4 Images et versions

- Toutes les images tierces sont référencées dans les Quadlets avec
  versions épinglées (tag précis ou digest) et documentées.
- L'image Caddy est construite ou tirée avec le plugin bouncer CrowdSec
  requis (Containerfile dédié dans le dépôt si build local nécessaire).
- Les images des applications métier ne sont pas dans ce dépôt ; le
  contrat d'application externe accepte une image locale
  (`localhost/...`) ou un registre distant.

### 6.5 quadletman et applications externes

quadletman est un composant tiers prévu par l'architecture cible et est
donc **inclus dans le déploiement**. Il est en beta et fonctionne avec des
compartiments (utilisateurs système `qm-*` et fichiers Quadlet séparés) ;
il ne doit pas gérer les couches 0/1/2/4.

Décision de conception :

- Les composants de la plateforme (couches 0 à 4 listées ci-dessus) sont
  des Quadlets versionnés dans ce dépôt et déployés par le bootstrap.
- quadletman est déployé comme service hôte (unité systemd système ou
  installation paquet/versionnée) derrière Caddy + Authelia, pour gérer les
  **applications externes** (y compris les applications métier à venir)
  dans ses compartiments. Le dépôt fournit l'unité/configuration/rendu
  d'installation et documente l'accès protégé ; les définitions
  d'applications métier ne sont pas incluses pour l'instant.
- Contrat d'application externe (à documenter dans `docs/external-apps.md`
  et matérialiser dans `apps/` plus tard) : nom, image Podman locale ou
  distante, config réseau OIDC/forward_auth, ports internes (pas de
  publication directe sauf exception), volumes de données, variables
  d'environnement (noms uniquement), secrets référencés, limites
  mémoire/CPU, dépendances de démarrage.

Si l'installation system de quadletman s'avère incompatible avec les
contraintes de l'hôte, le plan d'implémentation pourra la dégrader en
service documenté/optionnel sans remettre en cause le reste de la
plateforme.

### 6.6 Sécurité et secrets

- TLS interne : aucun upstream Caddy en clair. Chaque service interne a un
  certificat signé par step-ca pour son nom interne ; Caddy vérifie la
  chaîne et le nom. Les options `tls_insecure_skip_verify` et les
  `reverse_proxy http://...` sont interdites et bloquées par `make check`.
  La génération/renouvellement des certificats (ACME step-ca ou commande
  `step ca certificate` avec provisioner dédié) fait partie du déploiement
  et est **entièrement automatique** : Caddy gère le renouvellement
  Let's Encrypt et ACME interne ; `cert-renewer` + timer systemd gère les
  certificats des services internes ; aucun cron manuel ni intervention
  humaine n'est requis pour les certificats feuilles.
- `scripts/secrets-init.sh` génère les secrets de bootstrap aléatoires
  localement (hors dépôt, permissions 600), crée les Podman secrets et
  n'affiche jamais leur valeur.
- Les configs sont rendues à partir de templates avec des références de
  variables/fichiers ; aucun secret réel dans un fichier versionné.
- Scan anti-secrets dans `make check` (motifs de clés, mots de passe,
  jetons, clés privées, chemins `.ssh` interdits).
- Accès admin : Caddy + Authelia ; les UIs (Technitium, LLDAP, Cockpit,
  Forgejo, Vaultwarden, quadletman, etc.) sont sur des sous-domaines
  internes/publics protégés. Aucun port d'application publié sur l'hôte
  sauf DNS/VPN nécessaires.
- Zone LAN configurable (`LAN_CIDR`) : DNS (53) et Cockpit sont limités à
  la zone/firewalld LAN ou à l'interface de confiance ; l'accès public se
  fait par Caddy. La confiance dans la racine step-ca pour `*.home.lab` est
  distribuée aux clients hors dépôt et documentée dans `docs/operations.md`
  (import manuel de la racine ou configuration système).
- Aucune lecture/écriture de `.ssh` par l'outillage ou l'agent.

## 7. Structure du dépôt

```text
arp-homelab/
├── README.md
├── Makefile
├── .env.example
├── .gitignore
├── docs/
│   ├── architecture.md
│   ├── operations.md
│   ├── external-apps.md
│   └── superpowers/specs/2026-12-17-arp-homelab-platform-design.md
├── host/
│   ├── firewalld/
│   ├── sysctl/99-arp-homelab.conf
│   ├── cockpit/README.md
│   └── quadletman/            # unité/installation hôte + config exemple
├── quadlet/
│   ├── homelab.network
│   ├── 00-dns/
│   │   └── technitium.container
│   ├── 01-security-pki/
│   │   └── step-ca.container
│   ├── 02-ingress/
│   │   └── caddy.container
│   ├── 03-security-detection/
│   │   └── crowdsec.container
│   ├── 04-data/
│   │   └── postgres.container
│   ├── 05-identity/
│   │   ├── lldap.container
│   │   └── authelia.container
│   ├── 06-messaging/
│   │   └── artemis.container
│   └── 07-applications/
│       ├── forgejo.container
│       ├── forgejo-runner.container
│       ├── vaultwarden.container
│       ├── vaultwarden-secrets-api.container
│       ├── wg-easy.container
│       ├── sync-in.container
│       ├── gotify.container
│       └── static-site.container
├── config/
│   ├── caddy/
│   ├── authelia/
│   ├── lldap/
│   ├── technitium/
│   ├── step-ca/
│   ├── postgres/
│   ├── artemis/
│   ├── forgejo/
│   ├── forgejo-runner/
│   ├── vaultwarden/
│   ├── vaultwarden-secrets-api/
│   ├── wg-easy/
│   ├── sync-in/
│   ├── gotify/
│   ├── static/
│   └── crowdsec/
├── apps/
│   └── README.md              # contrat applications externes, vide pour l'instant
├── scripts/
│   ├── bootstrap.sh
│   ├── secrets-init.sh
│   ├── render-configs.sh
│   ├── install-quadlets.sh
│   ├── validate.sh
│   └── scan-secrets.sh
└── tests/
    └── ...                    # tests de rendu/validation (sans secrets)
```

Les noms exacts des fichiers et sous-dossiers peuvent être ajustés par le
plan d'implémentation tant que la séparation par couches, le fait que
`apps/` ne contient pas d'app métier et l'absence de secrets en clair sont
respectés.

## 8. Flux de déploiement (Makefile/bootstrap)

Cibles principales proposées :

- `make check` : lint shell/YAML, validation des templates, scan
  anti-secrets, vérification qu'aucun secret réel n'est suivi par Git,
  rendu à blanc et contrôle syntaxique Quadlet/systemd.
- `make secrets-init` : génère les secrets locaux manquants (sans print),
  crée les Podman secrets, permissions 600. Idempotent.
- `make render` : rend les configs de `config/` vers
  `~/.config/arp-homelab/` avec les variables non sensibles ; refuse
  d'écraser des secrets.
- `make install` / `make deploy` : installe les unités Quadlet, recharge
  systemd utilisateur, active/démarre par ordre de couche. Supporte un
  mode `--dry-run`. Ne touche pas aux conteneurs de l'ancienne stack.
- `make status` / `make logs SERVICE=...` : état et logs sans exposer de
  secrets.

Le bootstrap est idempotent et vérifie les prérequis (Podman/Quadlet,
systemd, linger, SELinux, ports libres, version de schéma). Il n'écrit
jamais de secret dans le dépôt ni dans les logs.

## 9. Critères d'acceptation

- `make check` passe sur un dépôt neuf sans secret réel détecté.
- Le dépôt peut être cloné sur l'hôte et déployé en from scratch sans
  copier aucun fichier de `~/src` ni des scripts cron existants.
- Toutes les couches 0 à 4 démarrent dans le bon ordre via systemd/Quadlet
  après reboot (linger activé), sans watchdog cron.
- Technitium résout `*.home.lab`, step-ca émet les certificats internes
  utilisés par Caddy, Caddy sert HTTPS public (Let's Encrypt) et interne.
- Tous les upstreams Caddy vers les composants internes sont en HTTPS
  avec un certificat valide signé par la CA interne step-ca ; Caddy refuse
  un certificat invalide ou non signé par cette CA, et aucun `http://` ni
  `tls_insecure_skip_verify` n'existe dans la configuration.
- La rotation de tous les certificats est automatique : Let's Encrypt et
  ACME interne renouvelés par Caddy, certificats des services internes
  (y compris PostgreSQL) et racine/intermédiaires renouvelés par
  `cert-renewer` + timer systemd avec mise à jour automatique du bundle de
  confiance ; un test de renouvellement forcé (ou certificat proche
  expiration) prouve que le nouveau certificat est pris en compte sans
  action manuelle.
- Toutes les connexions PostgreSQL échouent si `sslmode` n'est pas
  `verify-full` ou si le certificat serveur n'est pas signé par step-ca ;
  aucun composant n'a de configuration TLS désactivée.
- Tous les composants montent le bundle de confiance step-ca et valident
  les certificats internes contre cette racine.
- Authelia fournit OIDC et/ou `forward_auth` aux applications ;
  Forgejo/Vaultwarden/Gotify/ActiveMQ Artemis/etc. sont configurés en OIDC ou
  `forward_auth` selon leurs capacités.
- PostgreSQL et ActiveMQ Artemis sont opérationnels avec des bases/identifiants
  dédiés par service ; le runner Forgejo est limité en mémoire/CPU.
- CrowdSec lit les logs Caddy et le bouncer Caddy est actif.
- Vaultwarden + vaultwarden-secrets-api sont déployés et documentés pour
  l'injection de secrets applicatifs.
- wg-easy est déployé et fonctionnel en VPN WireGuard.
- quadletman est déployé et accessible derrière Caddy/Authelia pour les
  futures applications externes.
- Aucun secret réel dans le dépôt, aucun `.ssh` consulté.
- L'ancienne stack n'est pas modifiée par le déploiement tant que la
  bascule n'est pas décidée explicitement.

## 9bis. Décisions complémentaires (détail dans `docs/architecture.md`)

- **NAT / ports publics** : le NAT actuel de la box (`80→8000`,
  `443→4430`) est conservé par défaut ; Caddy publie ses ports hôtes via
  `CADDY_HTTP_PORT` / `CADDY_HTTPS_PORT` (8000/4430, ou 80/443 si le NAT
  est mis à jour). Les deux modes sont supportés par variables et des
  règles firewalld générées en conséquence.
- **Noms publics par défaut** : `ar-philipot.fr`, `auth`, `vault`,
  `forgejo`, `gotify`, `sync`, `vpn` sur `ar-philipot.fr`. Les UIs
  d'administration (Technitium, LLDAP, Authelia, ActiveMQ Artemis, quadletman,
  Cockpit) restent en LAN/VPN ou derrière Authelia.
- **Déploiement** : préparation et installation sans arrêter l'ancienne
  stack ; changements hôte autorisés (sysctl, firewalld, Cockpit,
  quadletman). La bascule finale de l'ancienne stack reste une décision
  explicite ultérieure.
- **quadletman** : inclus comme service hôte pour les futures applications
  externes ; les composants de la plateforme restent des Quadlets du
  dépôt.
- Tous les schémas Mermaid (vue d'ensemble, couches, réseau, OIDC,
  `forward_auth`, TLS interne, CrowdSec, secrets, déploiement, applications
  externes) sont dans `docs/architecture.md`.

## 10. Ce qui reste à décider par le builder / au plan

- Choisir les tags/digests exacts des images tierces compatibles avec les
  fonctions requises (notamment ActiveMQ Artemis >= 2.9, Gotify >= 3.0, Authelia,
  Caddy avec plugin CrowdSec, PostgreSQL 18, Technitium v15+).
- Détailler le contenu exact des templates de configuration par service
  (variables, fichiers de secrets, ports internes, healthchecks,
  dépendances systemd).
- Choisir la stratégie de build de l'image Caddy avec plugin CrowdSec
  (Containerfile local vs image tierce épinglée).
- Détail de l'installation hôte de quadletman (paquet/version, service
  systemd, configuration `/etc/quadletman`, accès Caddy/Authelia) et son
  mode de coexistence avec les Quadlets plateforme.
- Découper le déploiement en étapes testables (fondation → identité →
  données → applications → sécurité) et définir les tests associés.
- Décider si `make deploy` s'exécute réellement sur l'hôte dès le premier
  jet ou reste en dry-run tant que l'ancienne stack occupe encore la
  machine.

## 11. Notes d'implémentation (ajoutées après revue)

- **Génération des secrets** : 64 octets CSPRNG (`secrets.token_urlsafe(64)`,
  ~86 caractères / 512 bits), créés une seule fois si absents, mode `0600`,
  jamais affichés ni dans Git.
- **Génération des configs** : les templates sont re-rendus à chaque
  installation pour propager les mises à jour ; les fichiers `.env` locaux
  sont générés à partir des `*.env.example` avec secrets locaux (hors Git,
  mode `0600`). Seuls les secrets, `install.env` et les données sont créés
  uniquement s'ils n'existent pas.
- **Zone de données** : possédée par `app:app` (`0700`) ; install refusée en
  root/sudo ; contrôle post-install bloquant ; `UserNS=keep-id` pour les images
  non-root, mapping rootless par défaut pour les images root.
- **Réseau/logs** : firewalld restreint DNS/Cockpit au `LAN_CIDR` ;
  `LogDriver=journald` sur tous les conteneurs ; Caddy garde son log JSON pour
  CrowdSec.
- **Limites restantes** : voir `docs/operations.md` (step-ca init/certs,
  sidecars TLS, source OIDC Forgejo, healthchecks, sauvegardes, test réel).
