# Runtime conteneur local-systemd-podman et secrets Podman

Date : 2026-12-22

## Intention

MiniCloud doit démarrer tous ses conteneurs de la même façon : workloads
(`container-app`, services applicatifs) et bases managées locales
(`postgresql`, `mariadb`). Le runtime actuel repose sur des bundles OCI et
`crun`; une version intermédiaire non livrée utilisait un script `run.sh` et
`podman run` avec un fichier `--env-file` contenant aussi les secrets.

L'objectif est une intégration Podman déclarative, dans une logique proche de
Kubernetes (spec de workload, secrets, volumes, limites, réseau), mais **sans
dépendance à Quadlet** :

- une ressource = une unité systemd classique `minicloud-<uid>.service`
  écrite par MiniCloud, dont le `ExecStart` lance directement
  `podman run` en avant-plan, avec `ExecStop`/`ExecStopPost` de nettoyage ;
- les secrets passent par **Podman secrets** (`podman secret`), pas par
  l'unité, la ligne de commande ou un fichier d'environnement en clair ;
- systemd reste le garant de la continuité mono-nœud (`Restart=always`,
  démarrage au boot, ordre avec `minicloud.service`).

Le code doit rester modulaire : deux plateformes d'exécution sont prévues, et
seulement deux :

- `local-systemd-podman` : backend mono-nœud systemd + Podman + secrets
  Podman (implémenté dans cette livraison) ;
- `k3s` : backend cluster k3s (prévu pour plus tard, non implémenté ici).

Les deux implémentent les mêmes contrats `internal/runtime`, sans réécrire les
providers, les bases managées ni le modèle de ressources. Cette livraison
implémente `local-systemd-podman` et prépare l'injection, la sélection et les
frontières de packages permettant d'ajouter `k3s` sans refonte.

### Base de travail du control plane

La base de travail locale du control plane fait partie du périmètre de la
plateforme d'exécution :

- en mode `local-systemd-podman`, les modes locaux managés (`postgresql`,
  `mariadb`) sont démarrés/mis à jour/sauvegardés par le backend local comme
  n'importe quel workload (specs `BuildManagedSpec`, unités
  `minicloud-control-plane-db-*`) ; le mode `sqlite` reste un fichier local du
  control plane, sans conteneur ;
- le futur backend `k3s` devra de la même façon gérer cette base de travail
  locale dans k3s (workload Kubernetes avec volume persistant, par exemple
  StatefulSet mono-réplica, via le même contrat `runtime.Runtime`) ;
- les bases **externes** (`mariadb-external`, `postgresql-external`,
  `tidb-external`) ne sont **pas** sous notre gestion : MiniCloud reçoit
  seulement un DSN, ne démarre/observe/supprime/sauvegarde aucun conteneur de
  base et ne les migre pas lors d'un changement de backend.

Podman n'est pas un orchestrateur : `podman kube play` ne supporte pas
`StatefulSet`, ne réconcilie pas les `Deployment` et ne fournit pas de PVC
par réplica. Pour des ressources mono-conteneur / mono-réplica, une unité
systemd dédiée + volume persistant fournit la sémantique utile d'un
`StatefulSet` (identité stable, données stables, redémarrage automatique). Le
multi-réplica ordonné reste hors scope.

## Approches étudiées

1. **Unité systemd générée par MiniCloud + `podman run` direct + Podman
   secrets (retenue).** Aucune dépendance Quadlet ni wrapper shell : l'unité
   contient directement l'`ExecStart` Podman, les secrets sont des noms de
   secrets Podman, et le cycle de vie utilise les opérations systemd standards
   (`daemon-reload`, `enable --now`, `restart`, `disable --now`). Caveats
   acceptés : MiniCloud maîtrise le rendu/échappement systemd et les commandes
   Podman, et doit tester les évolutions de flags Podman.
2. **Quadlet `.container`.** Rejetée : dépendance à Quadlet et à son générateur
   non souhaitée, unités transitoires non `enable`-ables et cycle de vie
   spécifique.
3. **`podman kube play` / Quadlet `.kube` + manifestes YAML.** Rejetée : pas
   de `StatefulSet`, sémantique `Deployment`/`Job` limitée sans contrôleur,
   conteneur infra par pod, `secretKeyRef` attend un secret Podman contenant un
   objet `Secret` Kubernetes, volumes `secret` non supportés par `kube play`,
   `hostPath` sans relabel SELinux `:Z`.

## Objectifs

- Tous les conteneurs (workloads et bases managées locales) sont générés par le
  même moteur systemd + Podman et démarrés de la même façon, sans Quadlet ni
  script wrapper.
- Aucun secret n'apparaît dans les unités, les arguments de processus, les
  journaux ou un fichier env persistant.
- Les fichiers générés par les conteneurs restent possédés par le compte
  configurable `app` (`--app-user`/`--app-group`, `MINICLOUD_APP_USER/GROUP`).
- Les données des ressources existantes (`resources/<uid>/data`) sont
  préservées lors de la migration depuis l'ancien runtime OCI/`crun`.
- Les sauvegardes/restaurations de volumes continuent de fonctionner sans
  changement de format.
- La base de travail locale du control plane est gérée par le backend
  d'exécution sélectionné ; les bases externes restent hors gestion.
- Les providers, `database` et `bootstrap` ne dépendent que du contrat
  `internal/runtime` (`Runtime`, `BackupManager`, `ServiceSpec`), jamais d'un
  type Podman concret ; un backend `k3s` pourra implémenter les mêmes
  interfaces sans les modifier.
- La plateforme d'exécution est sélectionnée explicitement et limitée à
  `local-systemd-podman` (défaut) et `k3s` (futur), avec un refus clair des
  backends non implémentés.
- Les tests Go, `go vet`, les tests d'intégration Podman réels et les
  validations du dépôt passent.

## Non-objectifs

- Dépendance à Quadlet ou à `podman kube play`.
- Orchestration multi-réplicas, `StatefulSet`, rolling update Kubernetes,
  k3s/Kubernetes dans cette livraison.
- Implémenter le backend `k3s` ici : seule la frontière et la sélection sont
  posées.
- Gestion des bases externes (`*-external`) par le runtime : elles restent de
  simples DSN hors gestion MiniCloud.
- Pilotes de secrets Podman autres que le pilote fichier par défaut (`file`).
- Mise à jour automatique des images, sondes de santé Kubernetes, réseaux
  Podman dédiés par ressource.
- Installation automatique de `loginctl enable-linger` en mode rootless.

## Architecture retenue

### Découpage modulaire des backends d'exécution

```
cloud/internal/runtime/              contrats backend-neutres
  runtime.go                         ServiceSpec, Port, Volume, FileMount,
                                     ObservedState, Runtime, BackupManager
  validate.go                        validation commune des ServiceSpec
cloud/internal/runtime/local/        backend local-systemd-podman (implémenté ici)
  driver.go                          Ensure/Observe/Delete/Logs + migration legacy
  unit.go                            rendu pur des unités systemd + échappement
  secrets.go                         secrets Podman (create/replace/rm/list)
  backup.go                          BackupManager (archives data dirs, format inchangé)
cloud/internal/runtime/backends/     sélection/factory des plateformes
  backends.go                        Open(Options) -> runtime.Runtime
                                     (nomme local-systemd-podman et k3s)
cloud/internal/runtime/k3s/          réservé au futur backend k3s (hors scope
                                     actuel, aucune dépendance ni stub ajouté)
```

Règles de dépendance :

- `internal/runtime` n'importe ni Podman ni systemd ni k3s ; il ne contient que
  les contrats et le modèle de workload.
- `providers/*` dépend de `internal/runtime` uniquement (déjà le cas). Le
  `ServiceSpec` reste le modèle déclaratif commun : image, commande/args, env,
  secrets env, fichiers/configs/secrets montés, volumes persistants nommés,
  ports, limites CPU/mémoire, user, working dir, réseau hôte, capacités. Le
  backend `k3s` mapperait ces champs vers des objets Kubernetes (StatefulSet ou
  Deployment mono-réplica, Services/Ports, ConfigMap/Secret,
  PVC/StorageClass, `securityContext`, limites/requests) ; le backend
  `local-systemd-podman` les mappe vers les arguments `podman run` d'une unité
  systemd classique et des répertoires hôtes.
  `ObservedState.Unit` est un identifiant de référence opaque du backend
  (chemin de l'unité `.service` pour `local-systemd-podman`, nom de
  workload/Pod pour `k3s`). Le champ obsolète `RootFS` est retiré du contrat.
- `database` ne construit plus de driver concret : `database.RuntimeOptions`
  reçoit un `cloudruntime.Runtime` injecté via son appelant (`bootstrap`,
  `lifecycle`, `backup`, tests). Les specs de bases managées
  (`BuildManagedSpec`) restent des `ServiceSpec` neutres.
- `bootstrap.OpenServer/OpenController`, `lifecycle` et `backup` obtiennent le
  runtime via `backends.Open(...)` à partir de la configuration
  `RuntimeBackend` (défaut `local-systemd-podman`) ; ils ne connaissent pas
  les détails Podman/systemd/Kubernetes.
- `backends.Open` n'accepte que `local-systemd-podman` (implémenté) et `k3s`
  (futur). Ici `local-systemd-podman` est enregistré ; `k3s` et tout nom
  inconnu échouent explicitement avec un message « backend d'exécution non
  implémenté » sans paniquer. Ajouter `k3s` consiste à implémenter
  `runtime.Runtime` (+ éventuellement `runtime.BackupManager`) dans
  `internal/runtime/k3s` et à l'enregistrer dans `backends`, sans toucher aux
  providers ni aux ressources.
- `BackupManager` reste une capacité optionnelle : les actions de sauvegarde
  ne l'exigent que si le backend la fournit ; le backend local conserve
  l'implémentation actuelle des archives `resources/<uid>/data` et son format.
  Le futur backend `k3s` pourra implémenter cette capacité autrement
  (sauvegarde/restauration de volumes persistants, exécution d'outils dans le
  pod, etc.).
- `ServiceSpec` ne doit pas exposer de chemins propres au backend local (pas de
  `bundle`, `rootfs`, chemins de volumes internes, etc., ni de kubeconfig) ;
  les chemins de volumes internes (`resources/<uid>/data`) sont un détail du
  backend `local-systemd-podman`.
- Règle commune de validation (`internal/runtime/validate.go`, appelée par
  tous les backends) : une clé présente à la fois dans `Env` et dans
  `SecretEnv` est **rejetée** (erreur explicite), jamais résolue par un ordre
  de priorité implicite. Les clés d'environnement sont validées
  (`[A-Za-z_][A-Za-z0-9_]*`), les valeurs sans `\n`/`\r`/`\0`. Les backends ne
  doivent pas redéfinir ces règles.

### Configuration du backend

- Champ `runtimeBackend` (JSON `runtimeBackend,omitempty`) dans
  `bootstrap.Config`, `bootstrap.Options`, `lifecycle.InstallConfig` et
  `lifecycle.InstallOptions`, alimenté par `MINICLOUD_RUNTIME_BACKEND` et le
  flag d'installation `--runtime-backend` (valeurs admises :
  `local-systemd-podman` par défaut, ou `k3s`). La valeur est validée par
  `backends.Open` au démarrage et lors de l'installation.
- **Résolution et persistance (source de vérité) :**
  1. `--runtime-backend` explicite s'il est non vide ;
  2. sinon `MINICLOUD_RUNTIME_BACKEND` ;
  3. sinon la valeur `runtimeBackend` déjà persistée dans `install.json`
     (ou, à défaut, dans `bootstrap.json`) ;
  4. sinon le défaut `local-systemd-podman`.
  Pendant `Install`/`Update`, la valeur résolue est validée puis écrite dans
  `install.json` **et** dans `bootstrap.json` via
  `bootstrap.Options.RuntimeBackend`. Au démarrage, `OpenServer` et
  `OpenController` lisent la valeur persistée dans `bootstrap.Config` (la
  variable d'environnement n'est utilisée qu'en repli si le champ persisté est
  absent, pour les anciens états) ; le service installé ne dépend donc pas
  d'une variable d'environnement ambiante. Changer `runtimeBackend` sur une
  installation existante (valeur résolue différente de la valeur persistée)
  est refusé comme pour le mode de base, afin d'éviter un split-brain entre
  plateforme installée et plateforme démarrée ; une migration de plateforme
  fera l'objet d'un travail dédié. Les commandes CLI autonomes (`backup`)
  utilisent la même résolution (config persistée, repli env, défaut), tandis
  que les actions exécutées dans le serveur reçoivent le runtime injecté par
  `bootstrap`.
- Les options internes du backend local (`SystemdDir`, `RuntimeBin`, `Runner`
  pour les tests) restent dans `local.Config` et ne fuient pas dans les
  contrats communs. `MINICLOUD_SYSTEMD_DIR` surcharge `SystemdDir` pour les
  tests/environnements particuliers ; le défaut rootful/rootless est géré par
  le backend local.
- Aucun flag CLI spécifique au backend local n'est ajouté hormis le choix
  générique `--runtime-backend`. Les captures existantes restent valables si
  cette aide CLI n'est pas dans les captures ; sinon elles seront rafraîchies.
- Un futur backend `k3s` sera configuré par ses propres options dans
  `internal/runtime/k3s.Config` (accès kubeconfig, namespace, StorageClass,
  etc.), sans modifier `local.Config` ni les packages appelants.

### Unités systemd et cycle de vie (backend local)

- Mode rootful (production, `minicloud.service` lancé par systemd en root) :
  - fichier d'unité `/etc/systemd/system/minicloud-<uid>.service` ;
  - commandes `systemctl daemon-reload`, `systemctl is-active|start|restart|stop`,
    `systemctl enable`/`disable` ;
  - `[Install] WantedBy=multi-user.target`.
- Mode rootless (POC/développement, processus MiniCloud non root) :
  - répertoire d'unités `$XDG_CONFIG_HOME/systemd/user`
    (ou `~/.config/systemd/user`) ;
  - commandes `systemctl --user ...` ;
  - `[Install] WantedBy=default.target` ;
  - `loginctl enable-linger` requis pour un démarrage au boot (documenté,
    non automatisé) ;
  - le compte owner doit correspondre à l'UID courant, comme aujourd'hui.
- `local.Config.SystemdDir` surcharge le répertoire (tests). Le nom du fichier
  reste `minicloud-<uid>.service` ; pour les bases managées, il correspond
  exactement à `ManagedUnitForMode` (`minicloud-control-plane-db-<moteur>.service`),
  ce qui conserve les dépendances `Requires/After=` de `minicloud.service`.
- L'unité générée contient :

```ini
[Unit]
Description=MiniCloud container <nom assaini> (<uid>)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=<podman absolu> run --rm --replace --name minicloud-<uid> ... <image> [args...]
ExecStop=-<podman absolu> stop --time 10 minicloud-<uid>
ExecStopPost=-<podman absolu> rm -f minicloud-<uid>
Restart=always
RestartSec=2s
KillMode=mixed
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target   # ou default.target en rootless
```

- `podman run` est exécuté **en avant-plan** (sans `-d`) : systemd supervise
  le processus, `ExecStop` arrête proprement le conteneur, `ExecStopPost`
  nettoie, et `Restart=always` relance la ressource en cas de sortie.
- `RuntimeBin` (défaut `podman`) est résolu en chemin absolu via
  `exec.LookPath` car `ExecStart` systemd exige un chemin absolu ; absence de
  Podman = erreur claire au démarrage du backend. Le même binaire est utilisé
  pour les commandes `podman secret`, `podman logs`, `podman stop`, `podman rm`.
- Cycle de vie :
  - `Ensure` valide la spec, prépare répertoires/fichiers/secrets, écrit
    l'unité `.service`, appelle `daemon-reload`, puis `restart` si le service
    est actif, sinon `enable --now` (systemd crée le lien de boot).
  - `Observe` lit les métadonnées puis `systemctl is-active`.
  - `Delete` arrête et désactive l'unité (`disable --now`), supprime le fichier
    `.service`, `daemon-reload`, supprime le conteneur Podman
    (`podman rm -f`), les secrets Podman associés, libère les ports et supprime
    `resources/<uid>`.
  - `Logs` exécute `podman logs --tail <n> minicloud-<uid>`.

### Mapping `ServiceSpec` → arguments Podman

| Spécification | Génération |
|---|---|
| `Image` | image positionnelle ; `--pull=missing` |
| nom de conteneur | `--name minicloud-<uid>`, label `minicloud.resource=<uid>`, `--rm --replace` |
| `Command` / `Args` | `Command` non vide : `--entrypoint <Command[0]>`, puis arguments du conteneur = `Command[1:]` + `Args`. Sinon `Args` = arguments du conteneur (entrypoint de l'image conservé, logique Kubernetes). Arguments échappés pour la syntaxe de ligne de commande systemd. |
| `User` | `--user <uid>:<gid>`, UID/GID par défaut = compte owner. En rootless : `--userns=keep-id:uid=<uid>,gid=<gid>`. |
| `Capabilities` | `--cap-drop=ALL` toujours, puis `--cap-add <CAP>` pour chaque capacité demandée. |
| `MemoryMB` / `CPUMillicores` | `--memory <n>m` ; `--cpus <millicores/1000>` si > 0. |
| `HostNetwork` | `--network host` ; sinon pas de flag réseau. |
| `Ports` | Si réseau non hôte : `--publish 127.0.0.1:<portHôte>:<portConteneur>/<proto>`. Les ports restent alloués de façon stable par `ports.json`. En `HostNetwork`, aucun `--publish`, mais `ObservedState.HostPorts` est conservé. |
| `Env` (non secret) | Fichier `resources/<uid>/env` `0600` (lignes `CLE=valeur` triées), référencé par `--env-file=<chemin>`. Aucune valeur secrète ici. |
| `SecretEnv` | Un secret Podman par clé : `--secret <nom>,type=env,target=<CLE>`. |
| `Files` non secrets | Fichiers `resources/<uid>/files/<index>` (mode demandé, `0644` par défaut), montés en lecture seule via `--volume <source>:<chemin>:ro` (+ `,Z` si SELinux actif). |
| `Files` secrets | Un secret Podman par fichier : `--secret <nom>,type=mount,target=<chemin>,uid=<uid>,gid=<gid>,mode=<mode>` (mode `0600` par défaut). Aucun fichier clair persistant dans `resources/<uid>`. |
| `WorkingDir` | `--workdir <chemin>`. |
| `Volumes` | Répertoire hôte `resources/<uid>/data/<nom>` créé et possédé par le compte owner ; `--volume <source>:<chemin>:rw` (+ `,Z` si SELinux actif). |

Les montages et cibles de secrets sont validés : chemin absolu, sans `..`, sans
caractère de contrôle, sans séparateur d'option (`:`, `,`) pour les valeurs
concernées. Les valeurs de l'unité (Description, Entrypoint, Exec, chemins,
noms de secrets) sont échappées : guillemets/backslashes systemd, `%` en `%%`,
`$` en `$$`, et rejet des retours à la ligne/caractères de contrôle. Les noms de
fichiers secrets et les valeurs ne sont jamais interpolés dans une commande
shell.

### Secrets Podman

- Chaque secret est nommé de façon déterministe :
  - env : `minicloud-<uid>-env-<CLE>` ;
  - fichier : `minicloud-<uid>-file-<index>`.
  Podman accepte les noms `[A-Za-z0-9][A-Za-z0-9_.-]*` jusqu'à 253
  caractères (vérifié sur Podman 6.2.1). Si le nom descriptif dépasse 200
  caractères ou ne respecte pas ce format (UID ou clé d'environnement
  anormalement longs), le backend utilise un nom borné et stable
  `minicloud-<sha256(identifiant complet) tronqué à 16 hex>` ; ni rejet d'une
  spec valide par ailleurs, ni troncature ambiguë. Les noms effectifs sont
  enregistrés dans `resource.json` (`secretNames`) et les secrets portent le
  label `minicloud.resource=<uid>`.
- Création/rotation : le contenu est écrit dans un fichier temporaire `0600`
  sous `resources/<uid>/secrets/`, puis
  `podman secret create --replace --label minicloud.resource=<uid> <nom> <tmp>`,
  puis le fichier temporaire est supprimé dans tous les cas. Podman stocke le
  secret dans son magasin local (`file`), séparé du magasin chiffré MiniCloud.
- À chaque `Ensure` :
  1. création/remplacement des secrets courants ;
  2. suppression des secrets de l'ancienne métadonnée devenus obsolètes ;
  3. écriture de l'unité (qui ne contient que les noms de secrets) et
     redémarrage du service : le conteneur est recréé (`--replace --rm`) et
     reçoit les nouvelles valeurs.
- `Delete` supprime les secrets listés dans la métadonnée et, par sécurité,
  ceux portant le label de la ressource (absence ignorée).
- Les secrets Podman ne sont pas inclus dans les sauvegardes de volumes
  MiniCloud ; ils sont recréés depuis la configuration/le magasin chiffré lors
  du prochain `Ensure` (restauration, redémarrage).

### Métadonnées et flux

`resources/<uid>/resource.json` contient :

- `uid`, `name`, `image` ;
- `unit` : chemin du fichier `.service` (exposé par `ObservedState.Unit`) ;
- `containerName` : `minicloud-<uid>` ;
- `ports` : mapping nom → port hôte ;
- `secretNames` : liste des secrets Podman associés ;
- `runtime` : `"local-systemd-podman"` pour distinguer les anciennes
  métadonnées OCI.

`Backup`/`Restore` conservent le format d'archive des répertoires
`resources/<uid>/data` (inchangé) et l'ownership owner.

### Configuration et intégration

- `internal/runtime/local.Config` : `StateDir`, `SystemdDir`, `RuntimeBin`
  (défaut `podman`, résolu en chemin absolu), `OwnerUser`, `OwnerGroup`,
  `Runner`. Suppression de l'ancien `Preparer` et du package `runtime/unix`
  (renommé `runtime/local` pour incarner la plateforme
  `local-systemd-podman`).
- Suppression du package de préparation d'images OCI (`image.go`,
  `UnpackTar`/`RegistryPreparer`) et de la dépendance
  `go-containerregistry` devenue inutile : Podman tire les images.
- `database.RuntimeOptions` : reçoit `Runtime cloudruntime.Runtime` injecté ;
  suppression de `SystemdDir`/`Preparer`/`RuntimeBin`/`Runner` des options de
  base managée (les tests passent un fake ou le backend local configuré dans
  un répertoire temporaire).
- `bootstrap.OpenServer`/`OpenController`, `backup` et le cycle de vie
  construisent le runtime via `backends.Open` à partir de `RuntimeBackend` et
  transmettent le runtime injecté à `database` ; les options de base managée ne
  contiennent plus de détails de backend.
- Le cycle de vie garde `SystemdDir` pour `minicloud.service` et sa dépendance
  `Requires/After=minicloud-control-plane-db-<moteur>.service` : l'unité
  générée pour la base managée porte exactement le même nom.
- `MINICLOUD_SYSTEMD_DIR` reste la variable de surcharge du répertoire
  d'unités du runtime ; `--runtime-backend` est le choix générique de
  plateforme. `MINICLOUD_QUADLET_DIR` n'existe pas.

### Comportement futur attendu du backend `k3s` (hors scope de livraison)

Le contrat `runtime.Runtime` doit suffire au futur backend `k3s` :

- `Ensure` applique les objets Kubernetes correspondant au `ServiceSpec`
  (workload mono-réplica de préférence StatefulSet pour les volumes
  persistants/identité stable, Service/ports, ConfigMap/Secret pour fichiers et
  secrets, PVC/StorageClass pour les volumes, `securityContext` pour
  user/capabilities, resources pour CPU/mémoire, `hostNetwork` si demandé) et
  attend la disponibilité du workload. La base de travail locale du control
  plane est gérée de la même façon dans k3s.
- `Observe` lit l'état du workload/objets associés et retourne `Running`,
  `HostPorts`/références exposables et un `Unit` opaque (nom de
  workload/pod).
- `Delete` supprime les objets créés, sans supprimer les PVC sauf politique
  explicite de suppression de ressource.
- `Logs` lit les logs du pod/conteneur.
- `BackupManager` est implémenté si le backend sait sauvegarder/restaurer les
  volumes persistants ; sinon la capacité reste absente et les actions de
  sauvegarde sont indisponibles pour ce backend.
- `k3s` étant un véritable cluster Kubernetes, les secrets peuvent être des
  objets Secret Kubernetes natifs, mais le contrat `ServiceSpec` reste
  identique (`SecretEnv`, fichiers secrets) ; les détails de
  stockage/rotation restent internes au backend.

Aucune dépendance Kubernetes n'est ajoutée dans cette livraison ; seul le
package de sélection connaît les noms des deux plateformes.

### Migration depuis l'ancien runtime OCI/`crun`

- Détection : métadonnées sans `runtime: "local-systemd-podman"` (ancien
  `resource.json` avec `unit` `.service`, `rootfs`, `bundle/config.json`,
  éventuel `run.sh`).
- `Observe` d'une ressource legacy retourne `Running=false` pour que la
  réconciliation/auto-réparation déclenche un `Ensure`.
- `Ensure` legacy, avant de réécrire l'unité :
  1. arrête et désactive l'ancienne unité systemd `minicloud-<uid>.service`
     (`systemctl disable --now`, erreurs ignorées) ;
  2. nettoie les artefacts obsolètes `bundle/`, `rootfs/`, `run.sh` et les
     anciens fichiers de `secrets/` ; **ne touche jamais à `data/`** ;
  3. recrée secrets Podman, fichiers et unité `.service` (qui remplace
     l'ancienne unité), puis `daemon-reload` et `enable --now` ;
- `Delete` nettoie aussi les anciens artefacts/bundles s'il en reste, et
  supprime l'unité.
- Pour les bases managées, la migration est déclenchée par le prochain
  `EnsureManaged` (installation/mise à jour/cycle de vie) ; `ObserveManaged`
  signale l'ancien état comme non actif.

### Sécurité et robustesse

- Aucune valeur secrète dans l'unité `.service`, `environment`, argv, journaux
  ou script (supprimé) ; les fichiers temporaires de secrets sont `0600` et
  supprimés.
- L'échappement des valeurs d'unité (Description, Entrypoint/Exec, chemins,
  noms de secrets) empêche l'injection de lignes systemd et les expansions
  involontaires `%`/`$`.
- Les opérations sont idempotentes : un `Ensure` interrompu peut laisser des
  secrets labellisés ou une unité, nettoyés par le prochain `Ensure` ou
  `Delete`.
- Les erreurs `daemon-reload`/`start`/`restart`/`enable` remontent avec la
  sortie de la commande, sans masquer les erreurs de secrets ni supprimer les
  données.

## Vérification prévue

- Tests unitaires du rendu systemd rootful et rootless : `[Unit]`, `[Service]`
  (`Type=simple`, `ExecStart`, `ExecStop`, `ExecStopPost`, `Restart=always`,
  `KillMode=mixed`), `[Install]`, échappement des arguments/noms (`%`, `$`,
  guillemets, espaces, rejets de retours à la ligne), `--env-file` sans
  secrets, `--secret` env et mount, `--publish`/`--network host`, caps,
  limites, user/userns.
- Tests du cycle `Ensure`/`Observe`/`Delete` avec runner factice :
  création/remplacement/suppression des secrets Podman (contenu passé par
  fichier temporaire supprimé), `daemon-reload`, `enable --now` puis
  `restart`, `systemctl --user` en rootless, nettoyage des secrets obsolètes et
  des orphelins par label, absence de secret dans l'unité et les fichiers
  générés.
- Tests de la règle commune : clé présente dans `Env` et `SecretEnv` rejetée
  sur tous les backends ; nom de secret descriptif normal et repli haché borné
  pour UID/clé longs ; external DB jamais passées à
  `Ensure`/`Observe`/`Delete` du runtime.
- Tests de résolution du backend : priorité CLI > env > config persistée >
  défaut ; valeur écrite dans `install.json` et `bootstrap.json` ; service
  démarré avec la valeur persistée ; changement de backend refusé sur une
  installation existante ; `k3s` refusé proprement tant qu'il n'est pas
  implémenté.
- Tests de modularité : `providers` et `database` avec un fake
  `runtime.Runtime` sans importer `runtime/local` ; `backends.Open` retourne
  `local-systemd-podman` par défaut, accepte `k3s` seulement comme valeur
  prévue et le refuse proprement (« non implémenté »), refuse un nom inconnu ;
  assertions de compilation `var _ runtime.Runtime = (*local.Driver)(nil)` et
  `var _ runtime.BackupManager = (*local.Driver)(nil)` ; aucun import de
  `runtime/local` hors de `backends`/bootstrap/tests du backend.
- Tests d'ownership (volume, fichiers, fichiers temporaires, env), de stabilité
  des ports, de `Backup`/`Restore`, de migration legacy (data préservée,
  bundles/ancienne unité remplacés), de validation des entrées invalides.
- Mise à jour des tests `database` (managed) et du test d'intégration réel
  Podman (`MINICLOUD_TEST_MANAGED_CONTAINERS=1`) pour créer les secrets avec
  `podman secret create --replace` et lancer PostgreSQL/MariaDB avec
  `--secret ...,type=env`, `--userns=keep-id`/`--user`, volumes `:Z` et
  vérifier l'ownership `app`.
- Validation réelle dans l'environnement de développement : cycle
  `Ensure`/`Observe`/`Delete` avec le systemd utilisateur réel (ou via exécution
  réelle des commandes) et images PostgreSQL/MariaDB, en plus des tests Go.
- Commandes de référence : `cd cloud && go test ./... && go vet ./...`,
  `cd cloud/provider-opentofu && go test ./... && go vet ./...`,
  `./scripts/scan-secrets.sh .`, `python3 scripts/validate.py`,
  `graphify update .`.

## Documentation à aligner

- `docs/minicloud/administration.md` : prérequis systemd + Podman (sans
  Quadlet ; version testée 6.2.1), mode rootful du service, mode rootless pour
  POC avec linger, section secrets Podman et propriétaire des fichiers,
  variable `MINICLOUD_SYSTEMD_DIR`, plateforme `--runtime-backend`
  (`local-systemd-podman` implémenté, `k3s` prévu), responsabilité des bases
  (base de travail locale gérée par le backend, bases externes hors gestion),
  limite mono-nœud et absence de `StatefulSet`.
- `docs/minicloud/homelab.md`, `docs/minicloud/README.md`,
  `cloud/README.md`, `docs/superpowers/specs/2026-12-22-minicloud-multi-database-ha-design.md`
  (remplacer les mentions `crun`/bundles OCI/`run.sh` par unités systemd +
  Podman + secrets Podman, documenter la sélection de plateforme
  `--runtime-backend` et la gestion des bases).
- Les captures d'écran existantes restent valables si l'aide CLI n'est pas
  dans les captures ; sinon elles seront rafraîchies.

## Ce qui reste à l'implémenteur

- Découper le rendu d'unité systemd pur (testable rootful/rootless) et
  l'orchestration Podman/systemd dans `internal/runtime/local`, et la sélection
  dans `internal/runtime/backends`.
- Choisir les noms internes des helpers, la structure exacte des métadonnées
  sérialisées et les messages d'erreur, dans le style du dépôt.
- Définir précisément la signature de `backends.Options`/`backends.Open` et
  l'injection de `runtime.Runtime` dans `database.RuntimeOptions`, sans exposer
  de type Podman ni k3s dans les packages appelants.
- Adapter les fakes et tests existants sans modifier les contrats publics des
  providers (`runtime.Runtime`, `runtime.BackupManager`).
- Vérifier `podman secret ls --filter label=...` et le comportement réel
  d'arrêt/redémarrage systemd de `podman run` en avant-plan sur la version
  Podman disponible avant de finaliser les tests.
