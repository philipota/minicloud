# MiniCloud sur k3s multi-nœuds — brouillon exploratoire

!!! warning "Statut : brouillon — non implémenté, non supporté"
    Ce document conserve les réflexions, analyses et pistes d'architecture
    autour d'un futur mode k3s multi-nœuds. **Aucune partie n'est implémentée
    dans le code actif**, aucun calendrier n'est engagé et aucune compatibilité
    n'est garantie. Le mode supporté aujourd'hui est uniquement
    `local-systemd-podman` (systemd + Podman).

## 1. Pourquoi ce document existe

Le dépôt a contenu un début de backend k3s, retiré du code actif lors du
recentrage sur le mode local mono-nœud. Ce retrait ne signifie pas que les
travaux sont perdus :

- l'ancienne implémentation et ses tests restent consultables dans l'historique
  Git, au commit `aff6b98` (`internal/runtime/k3s/`, `internal/runtime/backends/`) ;
- les specs et plans historiques restent dans `docs/superpowers/` ;
- les anciens noms de binaires cités dans ce brouillon (`cloudd`, `cloudctl`,
  `minicloud-msi-agent`, `minicloud-tls-proxy`) sont historiques ; la
  nomenclature actuelle est `minicloudd`, `minicloudctl` et `minicloud-sidecar` ;
- ce brouillon consolide l'audit de l'ancien POC, les décisions prises pendant
  la réflexion et les pistes validées ou rejetées.

## 2. Décisions actées pendant la réflexion

| Sujet | Décision de brouillon | Raison |
| --- | --- | --- |
| Priorité produit | `local-systemd-podman` reste le mode supporté et soigné | Pas de release officielle, mode mono-hôte maîtrisé |
| Statut k3s | Futur / R&D, non supporté, aucun engagement | Éviter une promesse de HA prématurée |
| Binaire | Un seul binaire `minicloud` avec sous-commandes (`server`, `sidecar`, `system`, `cluster`) ; pas d'alias | Simplifie image, packaging et CLI |
| Compatibilité | Aucune compatibilité pré-release à préserver | Projet jamais déployé en production |
| Workload k3s | `StatefulSet` par défaut pour les ressources (mono-réplica ou réplicas selon profil HA) ; `Deployment` possible pour le control plane stateless | Identité stable, PVC par pod, sémantique proche du pod systemd |
| Control plane | Plusieurs réplicas API/portail sans état local + contrôleur sous bail de leader ; base PostgreSQL/MariaDB/TiDB externe | HA réelle uniquement avec état partagé |
| Réseau k3s | **Aucun VIP** : uniquement les composants livrés avec k3s | Traefik + ServiceLB + CoreDNS + NetworkPolicy |
| Ingress k3s | CRD Traefik `IngressRoute`, `IngressRouteTCP`, `IngressRouteUDP`, `Middleware`, `ServersTransport` | Contrat natif de la stack k3s |
| LoadBalancer | ServiceLB (Klipper) par défaut ; pas de MetalLB/kube-vip | Pas de VIP à administrer ; DNS multi-A / ServiceLB |
| Certificats | Contrôleur MiniCloud écrivant des Secrets TLS consommés par Traefik ; pas de cert-manager par défaut | Préserver CA interne + DNS-01/ACME existants sans composant supplémentaire |
| DNS cluster | CoreDNS livré avec k3s ; forward éventuel de `home.lab` vers le DNS MiniCloud | Rester dans les composants k3s |
| Stockage | Ceph externe (Proxmox ou dédié) via ceph-csi : RBD pour les volumes de données, CephFS pour RWX uniquement | Ne pas confondre stockage bloc/fichier/objet ; éviter CephFS pour les bases |
| S3 MiniCloud | Fork open source **Silo (`pgsty/silo`)**, pas MinIO upstream ; mode distribué 4 pods visé en k3s | Décision historique du dépôt (`44ac397`) à réintégrer proprement |
| S3 / volumes | S3/RGW n'est jamais un volume POSIX ; uniquement sauvegardes/objets | Sémantique POSIX, performance, dépendance circulaire |
| Bases HA | PostgreSQL/MariaDB/Valkey HA via opérateurs dédiés (CloudNativePG, Galera, Sentinel) ; pas de réplication générique dans le runtime | Le runtime reste générique ; la HA moteur relève des opérateurs |
| Artemis | 2 nœuds primary/backup avec réplication native, PVC RBD par pod, failover/failback testés | Niveau B cible ; vérifier split-brain/partition réseau |
| Namespace | Namespace `minicloud` unique dans le brouillon initial ; piste `minicloud-system` séparé pour le control plane | À trancher avant implémentation |

## 3. Audit de l'ancien POC k3s retiré

L'ancien backend (`internal/runtime/k3s/driver.go` au commit `aff6b98`) créait
un `Deployment`, un `Service` ClusterIP, un PVC, un Secret, une NetworkPolicy et
des sidecars via `kubectl apply`. Il n'était pas multi-nœuds :

- **`hostPath` omniprésent** pour fichiers de configuration, secrets, trust
  bundle CA, certificats MSI/TLS, config TLS et binaires sidecars : ces chemins
  n'existent que sur le nœud où tourne `cloudd`.
- **`hostPort` + `ports.json` local** et support de `hostNetwork` : allocation
  incompatible avec plusieurs nœuds ou plusieurs réplicas du control plane.
- **Hypothèses `127.0.0.1`** dans les sorties providers, l'admin SQL, les
  crédentials, DB Studio, les sondes Container App et l'ingress Go : un pod
  situé sur un autre nœud n'est pas joignable.
- **Aucun objet Ingress Kubernetes** : l'ingress Go embarqué restait un proxy
  local, avec un contournement `hostAliases` vers le ClusterIP.
- **NetworkPolicy** trop large dans un namespace (pods autorisés entre eux) et
  blocage egress des plages privées incluant les ClusterIP k3s.
- **PVC** `ReadWriteOnce` 1 Gi codé en dur, sans StorageClass, et **supprimé au
  `Delete`** — contraire à la politique de préservation des volumes.
- **Backups k3s absents** (`BackupManager`/`BackupArtifactManager` non
  implémentés) : `backup`/`restore` échouaient explicitement.
- **`Exec`** passait les valeurs d'environnement dans les arguments de
  `kubectl`, contrairement au contrat « aucun secret en argv ».
- **Observe** transformait toute erreur `kubectl` en ressource arrêtée.
- **Control plane non déployable dans k3s** : pas d'image OCI, pas de manifestes
  ou Helm, pas de ServiceAccount/RBAC, pas de `client-go`, état local
  `bootstrap.json`/`secrets.key`/PKI/certmagic/snapshots KeyVault/setup token,
  rôles API/contrôleur/DNS/ingress/ACME mélangés dans un seul processus.

Ces constats sont la raison du retrait : garder ce backend actif aurait donné
une fausse impression de support k3s.

## 4. Architecture future explorée

### 4.1 Binaire unique et CLI

Cible actuelle retenue : trois binaires MiniCloud, sans alias de compatibilité :

- `minicloudd` : daemon / control plane (API, portail, contrôleur, edge optionnel) ;
- `minicloudctl` : CLI utilisateur et administration locale (`system`, `cluster`, API) ;
- `minicloud-sidecar msi|tls` : sidecars locaux ;
- provider OpenTofu séparé : `terraform-provider-minicloud`.

Historique : un binaire unique `minicloud` avec sous-commandes avait d'abord été
envisagé ; il a été remplacé par la séparation daemon/CLI/sidecar ci-dessus.
Les anciens noms `cloudd`, `cloudctl`, `minicloud-msi-agent`,
`minicloud-tls-proxy` et les variables `MINICLOUD_MSI_AGENT_BIN`/
`MINICLOUD_TLS_PROXY_BIN` sont supprimés. Même image OCI pour le control plane
et les sidecars.

### 4.2 Runtime k3s futur

- Accès Kubernetes par `client-go` (kubeconfig ou in-cluster ServiceAccount),
  plus par `kubectl` en sous-processus.
- Pour chaque ressource : `StatefulSet` (`replicas` selon profil HA,
  `serviceName` vers un Service headless dédié), Service ClusterIP, PVC via
  `volumeClaimTemplates` (StorageClass configurable, taille du plan), Secret par
  ressource, ConfigMap/Secret CA, Secret MSI/TLS, NetworkPolicy, probes, PDB,
  anti-affinité/topology spread.
- Suppression de tous les `hostPath`, `hostPort`, `hostNetwork`, `ports.json`,
  `hostAliases` et `127.0.0.1` dans le chemin k3s.
- Endpoints fournis par le runtime : local = loopback + port hôte, k3s = DNS de
  Service + port logique ; providers, admin SQL, DB Studio et sondes consomment
  ces endpoints abstraits.
- Sidecars exécutés depuis l'image `minicloud` (`minicloud-sidecar msi|tls`).
- `BackupManager`/`BackupArtifactManager` via VolumeSnapshot CSI ou Job/exec ;
  PVC conservés par défaut (`Retain`), purge explicite seulement.
- `Observe` exige `ReadyReplicas == DesiredReplicas` ; erreurs transitoires
  distinctes de « ressource absente ».

### 4.3 Stockage Ceph/Proxmox

- **Ceph externe** (souvent intégré à Proxmox VE ou cluster Ceph dédié) ;
  jamais géré comme ressource MiniCloud.
- **RBD** (`ceph-rbd`, RWO, `WaitForFirstConsumer`) pour bases, caches
  persistants, Silo, Artemis et état des services niveau C.
- **CephFS** (`cephfs`, RWX) uniquement pour les fichiers partagés multi-pods
  (Web static) ; jamais pour `PGDATA`/`datadir`/SQLite.
- **RGW/S3** option externe pour sauvegardes/objets, jamais comme volume POSIX.
- `local-path` autorisé uniquement comme profil dev explicitement non-HA.
- ceph-csi + snapshot-controller/CRDs + VolumeSnapshotClass ; snapshots CSI
  cohérents au crash, sauvegardes logiques/opérateurs pour les bases.
- Recette Proxmox : ≥3 nœuds Ceph (mon/mgr/OSD, OSD NVMe/SSD, réseau dédié),
  VMs k3s (pas LXC pour ceph-csi), 3 serveurs k3s embedded etcd + au moins un
  worker pour les charges distribuées.

### 4.4 Modèle HA envisagé

| Niveau | Sémantique | Exemples |
| --- | --- | --- |
| **A** | Actif/actif sans état exclusif (`replicas >= 2`, anti-affinité, PDB) | Web static, Memcached, DB Studio, Container App sans RWO |
| **B** | Cluster/opérateur ou HA native (quorum, réplication, bascule) | PostgreSQL (CloudNativePG), MariaDB/Galera, Valkey Sentinel, Silo distribué, Artemis primary/backup |
| **C** | Actif/passif avec stockage RBD redondant et reprise automatique, pas de zéro-downtime | Forgejo, Drive, wg-easy, services monolithiques sans réplication native |

Matrice de travail :

| Service | Niveau cible | Notes |
| --- | --- | --- |
| `sql/postgresql` | B | CloudNativePG 3 instances ou PostgreSQL externe HA |
| `sql/mariadb` | B | Opérateur MariaDB/Galera ou base externe HA |
| `cache/valkey` | B | Sentinel/opérateur validé |
| `cache/memcached` | A | 2–3 replicas éphémères, sans PVC |
| `storage/object` (S3 + Blob REST) | B | Silo distribué 4 pods/PVC RBD, anti-affinité, 4 nœuds schedulables ; ou topologie HA officiellement supportée par Silo |
| `messaging/broker` (Artemis) | B | 2 nœuds primary/backup, PVC RBD par pod, Service actif/failover |
| `web/static` | A | Reps nginx + CephFS RWX ou objet |
| `dbstudio/studio` | A | 2 replicas + PostgreSQL de gouvernance HA |
| `compute/container-app` | A ou C | A si sans volume RWO, C sinon |
| `dev/git` (Forgejo) | C puis A/B | Actif/passif v1 ; cible PostgreSQL HA + Silo/CephFS + replicas |
| `storage/drive` | C puis A/B | Actif/passif v1 ; spike stockage partagé/multi-instances |
| `network/vpn` (wg-easy) | C | Actif/passif RBD + IP flottante/LB ; pas d'actif/actif amont |
| Natifs (KeyVault, DNS, Notify, Identity, Vault/Transit/PQ) | Control plane HA | Replicas API + base HA + Secrets partagés |
| Services partagés externes (Chat/Meet/Drive/VPN) | Dépendance externe HA | Leur HA est hors MiniCloud |

### 4.5 Silo (S3) et Artemis

- **Silo `pgsty/silo`** : décision historique du dépôt (`44ac397`) ; le code
  actif était resté sur `minio/minio` et `MINICLOUD_MINIO_*`. En k3s, cible
  Silo distribué 4 pods/PVC RBD/4 nœuds ; avant implémentation, vérifier sur
  l'image épinglée le mode distribué/erasure, les healthchecks, l'admin
  buckets/versioning/policies, la console OIDC et la compatibilité Blob REST.
- **Artemis 2 nœuds** : StatefulSet `replicas: 2`, PVC RBD par pod, config par
  ordinal primary/backup, `ha-policy` replication, acceptors HA, Service
  headless de découverte + Service actif, reprise clients AMQP/MQTT/JMS,
  failback contrôlé. À tester aussi en cas de partition réseau (split-brain,
  fencing) et pas seulement sur arrêt du primary.

### 4.6 Réseau k3s sans VIP

- **Traefik** livré par k3s : le contrôleur MiniCloud produit des
  `IngressRoute`/`IngressRouteTCP`/`IngressRouteUDP` + TLS Secrets ; les
  certificats sont émis par le contrôleur MiniCloud (CA interne + ACME/DNS-01)
  ou, alternative à réévaluer, par cert-manager (non retenu dans le choix
  « composants k3s uniquement »).
- **ServiceLB (Klipper)** : `LoadBalancer` fonctionne sans cloud ; DaemonSet
  `svclb-*` avec `hostPort` sur les nœuds et IP des nœuds dans
  `status.loadBalancer.ingress`. Pas de VIP unique ni de bascule transparente :
  DNS multi-A/AAAA ou DNS/DDNS MiniCloud publiant les IP des nœuds.
- **API k3s sans VIP** : nom DNS multi-A pointant vers les 3 serveurs k3s
  (`--tls-san`), avec retry côté clients. k3s ne fournit pas de load balancer
  d'API par défaut ; un vrai endpoint API HA exigerait un LB externe ou un VIP
  (kube-vip), explicitement hors périmètre de ce brouillon.
- **CoreDNS** livré par k3s ; forward optionnel de `home.lab` vers le Service
  DNS MiniCloud. Les noms internes des workloads utilisent les Services/DNS
  Kubernetes.
- **Ports partagés** : ServiceLB réutilise les mêmes ports sur tous les nœuds ;
  Traefik occupe 80/443. Les autres flux L4 passent par Traefik TCP/UDP/SNI ou
  des pools de nœuds/ports dédiés.
- Composants explicitement non retenus pour l'instant : kube-vip, MetalLB,
  VIP, cert-manager, external-dns, HAProxy/Keepalived.

### 4.7 Control plane HA futur

- `minicloudd` en Deployment 2–3 replicas (`--role=api,controller`),
  PDB, anti-affinité, probes readiness/liveness ; contrôleur/PKI/auto-backup
  sérialisés par bail leader en base.
- Base PostgreSQL/MariaDB/TiDB externe ou opérateur HA ; jamais SQLite en
  multi-réplica.
- Clé maître, DSN, setup token dans des Secrets Kubernetes ; PKI partagée via
  Secret/`pki.Store` ; migration des états en mémoire (`loginAttempts`, flux,
  etc.) vers le store ; migrations DB sérialisées/Job.
- Edge Go/DNS/ACME embarqué réservé au local ou à un déploiement k3s de dev
  mono-réplica ; en HA k3s, l'exposition passe par Traefik/ServiceLB.

### 4.8 Déploiement / packaging futur

- Image OCI multi-arch unique `minicloud` contenant `minicloudd`, `minicloudctl`
  et `minicloud-sidecar` + portail embarqué ; archive
  `minicloud-<version>-linux-<arch>.tar.gz` avec ces binaires et
  `terraform-provider-minicloud`.
- Manifestes embarqués rendus/appliqués via `client-go` :
  `minicloudctl cluster deploy|upgrade|rollback|status|bootstrap|migrate|manifest|kubeconfig|storage check|operators check`.
- `minicloudctl cluster init|join` (installation/join k3s) à séparer du simple
  déploiement dans un cluster existant ; à trancher avant implémentation.

## 5. Questions ouvertes / gates avant toute implémentation future

1. **Silo distribué** : l'image `pgsty/silo` épinglée supporte-t-elle réellement
   le mode distribué/erasure, les healthchecks et l'admin S3 attendus ? Gate
   bloquant avant de promettre la HA S3.
2. **Artemis 2 nœuds** : comportement en partition réseau, fencing/split-brain,
   reprise des files durables et clients AMQP/MQTT/JMS.
3. **TLS** : contrôleur de certificats MiniCloud écrivant des Secrets (choix
   actuel du brouillon) vs cert-manager (standard Kubernetes mais composant
   supplémentaire et DNS-01 en double).
4. **Périmètre CLI cluster** : `init/join` k3s inclus ou seulement déploiement
   dans un cluster existant ?
5. **Namespaces** : un namespace `minicloud` ou `minicloud-system` séparé du
   namespace workloads.
6. **Opérateurs DB** : versions/backups/exploitation des opérateurs
   CloudNativePG/Galera/Valkey ; décision sur `local-path` non-HA.
7. **MinIO/Silo** : aucune régression silencieuse vers MinIO upstream ; tests
   réels avec l'image Silo épinglée.

## 6. Feuille de route exploratoire (non planifiée)

1. Nettoyage pré-release (alias legacy, anciens binaires, fallbacks, docs).
2. Binaires `minicloudd`/`minicloudctl`/`minicloud-sidecar` + contrat runtime enrichi + client-go.
3. Runtime k3s v2 : StatefulSet/Deployment, Services/DNS, Secrets/ConfigMaps,
   PVC Ceph RBD, sidecars dans l'image, sans hostPath/hostPort/127.0.0.1.
4. Stockage Ceph RBD/CephFS + snapshots/sauvegardes + socle Proxmox.
5. Control plane HA : Secrets/PKI partagés, base externe HA, migrations
   sérialisées, rôles, Ingress/Traefik.
6. Providers/services HA : Silo distribué, Artemis 2 nœuds, opérateurs
   PostgreSQL/MariaDB/Valkey, profils A/C.
7. CI multi-nœuds (kind/k3d ou VMs), observabilité, docs et recette
   Proxmox/Ceph.

## 7. Archives et références

- Code k3s retiré et tests POC : commit `aff6b98`, chemins
  `internal/runtime/k3s/` et `internal/runtime/backends/`.
- Spec historique du runtime local/futur k3s :
  [local-systemd-podman-runtime-design](../superpowers/specs/2026-12-22-local-systemd-podman-runtime-design.md).
- Spec PKI/TLS/DNS/MSI :
  [minicloud-pki-tls-dns-msi](../superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md).
- Plans historiques du dépôt : `docs/superpowers/plans/`.
- Comparatif Silo/MinIO historique : commit `44ac397` ; Artemis 2 nœuds :
  commit `7f60768`.
