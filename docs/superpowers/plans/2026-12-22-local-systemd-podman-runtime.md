# Runtime local-systemd-podman Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remplacer le runtime OCI/crun par un backend `local-systemd-podman` qui génère des unités systemd lançant directement `podman run` avec Podman secrets, tout en gardant les contrats `internal/runtime` neutres pour un futur backend `k3s`.

**Architecture:** `internal/runtime` porte les contrats et la validation commune ; `internal/runtime/local` rend et pilote les unités systemd + secrets Podman + volumes ; `internal/runtime/backends` est la seule fabrique qui connaît les noms `local-systemd-podman` et `k3s`. `database`, `bootstrap`, `lifecycle` et `backup` reçoivent le runtime par injection (`database.RuntimeOptions.Runtime`) ou via `backends.Open`.

**Tech Stack:** Go, systemd, Podman 6.2.1 (`podman secret`, `podman run`), tests Go avec runners factices, test d'intégration env-gated Podman réel.

**Spec:** `docs/superpowers/specs/2026-12-22-local-systemd-podman-runtime-design.md`

## Global Constraints

- Aucun SQL brut applicatif nouveau ; la persistance reste Ent (`cloud/internal/store`).
- Aucun nom de fournisseur cloud commercial dans le code, les réponses ou les docs utilisateur.
- Aucun secret persistant avec expiration imposée ; télémétrie/tokens existants conservés.
- Ancienne plateforme racine conservée ; `cloudctl` reste un alias de compatibilité.
- **Pas de dépendance Quadlet ni `podman kube play`** : unité `.service` systemd classique + `ExecStart=podman run` en avant-plan + `ExecStop`/`ExecStopPost`.
- **Podman secrets uniquement** pour `SecretEnv` et `FileMount{Secret:true}` ; aucune valeur secrète dans l'unité, les arguments, les logs ou le fichier `env`.
- Seules deux plateformes d'exécution : `local-systemd-podman` (implémentée) et `k3s` (future, doit échouer proprement « non implémenté »).
- Bases externes `*-external` : simple DSN, jamais de conteneur démarré/observé/supprimé/sauvegardé par le runtime. Base de travail locale managée : gérée par le backend sélectionné.
- Ownership des volumes/fichiers/secrets temporaires/backups : compte `app` configurable (`--app-user`/`--app-group`, `MINICLOUD_APP_USER/GROUP`), UID/GID processus par défaut = owner.
- Les modifications non commitées actuelles de `cloud/internal/runtime/unix/*` et des docs sont l'essai intermédiaire Podman/`run.sh` ; elles sont remplacées par ce plan (le dossier `runtime/unix` est supprimé en Task 7). Ne jamais toucher aux données existantes (`/var/lib/minicloud`, volumes `resources/<uid>/data`, conteneur Podman `postgres` de test) hors des UID de test temporaires.

## Review Focus

Ces modes d'échec sont implicites dans la spec et doivent être couverts par les tests indiqués :

1. **Contenu de fichier secret avec retours à la ligne, guillemets, `%` et `$`** : doit être stocké octet pour octet dans le secret Podman via le fichier temporaire, sans jamais apparaître dans l'unité ni être interprété par systemd (test Task 3).
2. **Arguments `Command`/`Args` avec espaces, guillemets, `%n` et `$HOME`** : doivent rester un seul argument et être échappés (`%%`, `$$`, guillemets) pour ne pas subir l'expansion systemd (test Task 2).
3. **Échec de `podman secret create`** : le fichier temporaire secret `0600` doit être supprimé dans tous les cas et aucun secret partiel ne doit rester utilisable/silencieux (test Task 3).
4. **Secrets orphelins d'un `Ensure` interrompu ou d'anciennes métadonnées** : `Ensure` et `Delete` suppriment les secrets labellisés `minicloud.resource=<uid>` obsolètes sans supprimer les secrets courants (test Task 3).
5. **Migration legacy** : `Observe` d'une ancienne ressource retourne `Running=false`, `Ensure` arrête l'ancienne unité, supprime `bundle/rootfs/run.sh` et anciens secrets, mais préserve intégralement `resources/<uid>/data` (test Task 4).
6. **Bases externes** : `EnsureManaged`/`ObserveManaged`/`RemoveManaged` refusent les modes `*-external` et `sqlite` sans appeler le runtime (test Task 7).
7. **Secret Podman dont le nom descriptif dépasse 200 caractères ou contient un caractère interdit** : repli haché stable et borné, sans collision entre deux clés longues (test Task 2).

---

## File Structure

- `cloud/internal/runtime/runtime.go` — contrats backend-neutres (`ServiceSpec`, `ObservedState` sans `RootFS`, `Runtime`, `BackupManager`).
- `cloud/internal/runtime/validate.go` — validation commune (`ValidateServiceSpec`).
- `cloud/internal/runtime/local/naming.go` — validation locale, noms de secrets avec repli haché, plan de secrets, noms d'unité/conteneur, parsing user.
- `cloud/internal/runtime/local/unit.go` — rendu pur de l'unité systemd + arguments `podman run` + échappement systemd.
- `cloud/internal/runtime/local/secrets.go` — création/rotation/prune/suppression des secrets Podman via fichiers temporaires.
- `cloud/internal/runtime/local/driver.go` — `Ensure`/`Observe`/`Delete`/`Logs` + migration legacy.
- `cloud/internal/runtime/local/backup.go`, `ports.go` — backup/restore et allocateur de ports (repris de `runtime/unix`, package renommé).
- `cloud/internal/runtime/backends/backends.go` — `local-systemd-podman` / `k3s`, `ValidateName`, `ResolveName`, `Resolve`, `Open`.
- `cloud/internal/database/managed.go` — `RuntimeOptions.Runtime` injecté, plus de dépendance concrète au driver.
- `cloud/internal/bootstrap/bootstrap.go` — `RuntimeBackend` config/options, `backends.Open`, injection runtime.
- `cloud/internal/lifecycle/{install.go,update.go,types.go}` — `RuntimeBackend` persisté/résolu, runtime injecté pour bases managées.
- `cloud/internal/backup/backup.go` — backend résolu pour `EnsureManaged` après restauration.
- `cloud/internal/cli/system_lifecycle.go`, `system.go` — flag `--runtime-backend`.
- Suppression en Task 7 : `cloud/internal/runtime/unix/*`, `go-containerregistry` de `cloud/go.mod`/`go.sum`.
- `cloud/internal/runtime/local/*_test.go`, `backends_test.go`, tests database/bootstrap/lifecycle mis à jour.
- Docs en Task 9 : `docs/minicloud/{administration,homelab,README,usage}.md`, `cloud/README.md`, spec HA, captures CLI si nécessaire.

---

### Task 1: Contrats runtime et validation commune

**Files:**
- Modify: `cloud/internal/runtime/runtime.go`
- Create: `cloud/internal/runtime/validate.go`
- Create: `cloud/internal/runtime/validate_test.go`
- Modify: `cloud/internal/runtime/unix/driver.go` (retirer uniquement `RootFS: ""` de la valeur `ObservedState` si le champ disparaît)

**Interfaces:**
- Consumes: rien.
- Produces: `func ValidateServiceSpec(spec ServiceSpec) error`; `ObservedState` sans champ `RootFS`.

- [ ] **Step 1: Write the failing tests** dans `validate_test.go`

```go
func TestValidateServiceSpecAcceptsValidSpec(t *testing.T) {
	spec := ServiceSpec{
		ResourceUID: "orders-1", Name: "orders", Image: "docker.io/library/postgres:17",
		Env: map[string]string{"POSTGRES_DB": "orders"},
		SecretEnv: map[string]string{"POSTGRES_PASSWORD": "s3cret"},
		Files: []FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o600, Secret: true}},
		Volumes: []Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	if err := ValidateServiceSpec(spec); err != nil { t.Fatal(err) }
}

func TestValidateServiceSpecRejectsDuplicateEnvAndSecretKey(t *testing.T) {
	_, err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img",
		Env: map[string]string{"TOKEN": "a"}, SecretEnv: map[string]string{"TOKEN": "b"}})
	if err == nil || !strings.Contains(err.Error(), "TOKEN") { t.Fatalf("err=%v", err) }
}

func TestValidateServiceSpecRejectsInvalidEnvKeyAndValue(t *testing.T) {
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img", Env: map[string]string{"BAD-KEY": "x"}}); err == nil { t.Fatal("bad key accepted") }
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img", SecretEnv: map[string]string{"OK": "line1\nline2"}}); err == nil { t.Fatal("newline accepted") }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd cloud && go test ./internal/runtime -run TestValidateServiceSpec -v`
Expected: FAIL car `ValidateServiceSpec` n'existe pas.

- [ ] **Step 3: Implement**

Dans `validate.go`, `ValidateServiceSpec` vérifie : `ResourceUID` non vide et `Image` non vide ; pour `Env` et `SecretEnv` : clé conforme `^[A-Za-z_][A-Za-z0-9_]*$`, valeur sans `\n`, `\r`, `\x00` ; rejet si une clé est dans les deux maps avec l'erreur `variable %q présente à la fois dans Env et SecretEnv`. Dans `runtime.go`, retirer `RootFS string` de `ObservedState` et retirer l'affectation `RootFS: ""` de l'ancien `runtime/unix/driver.go` (le champ `resourceMeta.RootFS` de l'ancien driver peut rester).

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime ./internal/runtime/unix`
Expected: PASS (l'ancien package `unix` compile toujours).

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/runtime.go cloud/internal/runtime/validate.go cloud/internal/runtime/validate_test.go cloud/internal/runtime/unix/driver.go
git commit -m "feat(runtime): add backend-neutral service spec validation"
```

---

### Task 2: Backend local — validation, nommage des secrets, rendu d'unité

**Files:**
- Create: `cloud/internal/runtime/local/naming.go`
- Create: `cloud/internal/runtime/local/unit.go`
- Create: `cloud/internal/runtime/local/naming_test.go`
- Create: `cloud/internal/runtime/local/unit_test.go`

**Interfaces:**
- Consumes: `cloudruntime.ServiceSpec`, `cloudruntime.Port`, `cloudruntime.FileMount`, `cloudruntime.Volume`, `ValidateServiceSpec`.
- Produces (package `local`) :
  - `const runtimeBackendName = "local-systemd-podman"`
  - `func containerName(uid string) string` → `"minicloud-" + uid`
  - `func unitServiceName(uid string) string` → `"minicloud-" + uid + ".service"`
  - `func parseUserSpec(spec string, defaultUID, defaultGID int) (int, int)`
  - `func secretName(uid, kind, id string) string`
  - `func buildSecretPlan(uid string, spec cloudruntime.ServiceSpec) []plannedSecret`
  - `func validateLocalSpec(spec cloudruntime.ServiceSpec) error`
  - `type plannedSecret struct { Name, Kind, ID, Value, Target string; Mode os.FileMode }`
  - `type unitConfig struct { PodmanBin string; Spec cloudruntime.ServiceSpec; Rootless bool; SELinux bool; UID, GID int; HostPorts map[string]int; EnvFile, FilesDir, DataDir string; Secrets []plannedSecret }`
  - `func renderUnit(cfg unitConfig) (string, error)`
  - `func systemdArg(value string) (string, error)`

- [ ] **Step 1: Write the failing tests**

`naming_test.go` :
```go
func TestSecretNameUsesDescriptiveFormAndHashedFallback(t *testing.T) {
	if got := secretName("uid-1", "env", "POSTGRES_PASSWORD"); got != "minicloud-uid-1-env-POSTGRES_PASSWORD" { t.Fatalf("got=%q", got) }
	long := strings.Repeat("A", 300)
	a := secretName("uid-1", "env", long)
	b := secretName("uid-1", "env", long)
	c := secretName("uid-1", "env", long+"B")
	if a != b || a == c || len(a) > 200 || !regexp.MustCompile(`^minicloud-[0-9a-f]{16}$`).MatchString(a) { t.Fatalf("a=%q c=%q", a, c) }
}

func TestBuildSecretPlanIsDeterministicAndTargetsSecrets(t *testing.T) {
	spec := cloudruntime.ServiceSpec{SecretEnv: map[string]string{"B": "2", "A": "1"}, Files: []cloudruntime.FileMount{
		{Path: "/etc/app.conf", Content: "public"},
		{Path: "/run/secrets/token", Content: "top-secret", Secret: true},
		{Path: "/run/secrets/key", Content: "pem", Mode: 0o400, Secret: true},
	}}
	plan := buildSecretPlan("uid-1", spec)
	if len(plan) != 3 || plan[0].Target != "A" || plan[1].Target != "B" || plan[2].Target != "/run/secrets/token" { t.Fatalf("plan=%+v", plan) }
	if plan[0].Kind != "env" || plan[2].Kind != "file" || plan[2].Mode != 0o600 || plan[2].Name != "minicloud-uid-1-file-1" { t.Fatalf("plan=%+v", plan) }
}

func TestValidateLocalSpecRejectsUnsafePathsAndVolumeNames(t *testing.T) {
	base := cloudruntime.ServiceSpec{ResourceUID: "r", Image: "img"}
	cases := []cloudruntime.ServiceSpec{
		{ResourceUID: "r", Image: "img", Files: []cloudruntime.FileMount{{Path: "relative", Content: "x"}}},
		{ResourceUID: "r", Image: "img", Files: []cloudruntime.FileMount{{Path: "/etc/x:y", Content: "x"}}},
		{ResourceUID: "r", Image: "img", Volumes: []cloudruntime.Volume{{Name: "../escape", ContainerPath: "/data"}}},
		{ResourceUID: "r", Image: "img", Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data,bad"}}},
	}
	for i, spec := range cases { if err := validateLocalSpec(spec); err == nil { t.Fatalf("case %d accepted", i) } }
	if err := validateLocalSpec(base); err != nil { t.Fatal(err) }
}
```

`unit_test.go` : construire une spec complète (postgres, env non secret, secrets env + fichier secret + fichier normal, volume, port, cpu/mémoire, caps, user, workingdir) et asserter sur `renderUnit` :
- `ExecStart=` contient, dans cet ordre : `/usr/bin/podman`, `run`, `--rm`, `--replace`, `--name`, `minicloud-<uid>`, `--label`, `minicloud.resource=<uid>`, `--pull=missing`, `--cap-drop=ALL`, `--cap-add CHOWN`, `--user`, `1001:1001`, `--memory`, `256m`, `--cpus`, `0.250`, `--publish`, `127.0.0.1:15000:5432/tcp`, `--env-file`, `<state>/env`, `--secret`, `minicloud-<uid>-env-POSTGRES_PASSWORD,type=env,target=POSTGRES_PASSWORD`, `--secret`, `minicloud-<uid>-file-1,type=mount,target=/run/secrets/token,uid=1001,gid=1001,mode=0600`, `--workdir`, `/app`, `--volume`, `<state>/files/0:/etc/app.conf:ro`, `--volume`, `<state>/data/data:/var/lib/postgresql/data:rw`, `--entrypoint`, `/bin/sh`, l'image, puis les args.
- `[Unit]` contient `After=network-online.target`, `Wants=network-online.target` ; `[Service]` contient `Type=simple`, `ExecStop=-/usr/bin/podman stop --time 10 minicloud-<uid>`, `ExecStopPost=-/usr/bin/podman rm -f minicloud-<uid>`, `Restart=always`, `RestartSec=2s`, `KillMode=mixed`, `TimeoutStopSec=30` ; `[Install]` contient `WantedBy=multi-user.target` en rootful et `WantedBy=default.target` + `--userns=keep-id:uid=1001,gid=1001` en rootless.
- Spec `HostNetwork: true` → `--network host`, aucun `--publish`.
- Aucune valeur secrète (`s3cret`, `top-secret`) dans le rendu.
- Échappement : `Command: []string{"/bin/sh"}`, `Args: []string{"-c", `echo "100%" $HOME`}` ; le rendu doit contenir `"echo \"100%%\" $$HOME"` (ou l'équivalent échappé exact défini par `systemdArg`) et un argument avec espace reste un seul token ; `systemdArg("100% $HOME")` retourne `"100%% $$HOME"` ; un retour à la ligne dans un arg ou `Name` est refusé ou assaini sans casser la ligne `Description=` (tester absence de `\n` dans la Description).
- La ligne `Description=` ne contient pas de saut de ligne même si `Name` en contient (nom assaini/espaces).

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd cloud && go test ./internal/runtime/local -v`
Expected: FAIL car le package n'existe pas.

- [ ] **Step 3: Implement**

`naming.go` :
- `uidRE = ^[A-Za-z0-9-]+$`, `volumeNameRE = ^[A-Za-z0-9][A-Za-z0-9._-]*$`, `secretNameRE = ^[A-Za-z0-9][A-Za-z0-9_.-]*$`, `maxSecretNameLen = 200`.
- `secretName` : candidat `minicloud-<uid>-<kind>-<id>` si conforme et ≤ 200 ; sinon `minicloud-` + 16 premiers hex de `sha256(uid+"\x00"+kind+"\x00"+id)`.
- `validateLocalSpec` : `ValidateServiceSpec` ; UID via `uidRE` ; chemins `Files`/`WorkingDir` absolus, sans `..`, sans `\r\n\x00`, sans `:`, `,` pour les chemins montés/cibles ; noms de volumes via `volumeNameRE` ; chemins conteneur de volumes absolus sans `..`, `\r\n\x00`, `:`, `,` ; `ContainerPort > 0` si ports présents ; protocole vide = `tcp`.
- `buildSecretPlan` : itère les clés de `SecretEnv` triées (`Kind:"env"`, `Target:key`, nom `secretName(uid,"env",key)`), puis les fichiers `Secret` par index croissant (`Kind:"file"`, `Target:f.Path`, `Mode` = `f.Mode` si non nul sinon `0o600`, nom `secretName(uid,"file",strconv.Itoa(i))`).
- `parseUserSpec` reprend la logique numérique actuelle (`uid[:gid]`, défaut owner).
- `unit.go` : `systemdArg` refuse `\r\n\x00`, échappe `\`→`\\` et `"`→`\"`, `%`→`%%`, `$`→`$$`, entoure de guillemets doubles seulement si la chaîne contient espace, tab, guillemet ou backslash, sinon renvoie l'argument échappé nu. `renderUnit` valide `validateLocalSpec`, construit `ExecStart` dans l'ordre exact spécifié ci-dessus, `Commands` comme défini dans la spec (Command non vide → `--entrypoint Command[0]` puis args = `Command[1:]+Args` après l'image ; sinon `Args` après l'image), ajoute `--userns=keep-id:uid=<uid>,gid=<gid>` si `Rootless`, `,Z` aux options de volume si `SELinux` (`--volume src:dest:rw,Z` / `:ro,Z`), et applique le template d'unité de la spec (Description assainie : caractères de contrôle → espace, `%` → `%%`). Retourner une erreur si une option/valeur ne peut pas être échappée.

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime/local -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/local/naming.go cloud/internal/runtime/local/unit.go cloud/internal/runtime/local/naming_test.go cloud/internal/runtime/local/unit_test.go
git commit -m "feat(runtime): render local systemd units for podman run"
```

---

### Task 3: Driver local, secrets Podman, backup/restore

**Files:**
- Create: `cloud/internal/runtime/local/driver.go`
- Create: `cloud/internal/runtime/local/secrets.go`
- Create: `cloud/internal/runtime/local/ports.go` (copier `runtime/unix/ports.go`, package `local`)
- Create: `cloud/internal/runtime/local/backup.go` (copier `runtime/unix/backup.go`, package `local`)
- Create: `cloud/internal/runtime/local/driver_test.go`

**Interfaces:**
- Consumes: Task 1 (`ValidateServiceSpec`), Task 2 (`validateLocalSpec`, `buildSecretPlan`, `renderUnit`, `secretName`, `unitServiceName`, `containerName`, `parseUserSpec`, `plannedSecret`).
- Produces:
  - `type Runner interface { Run(ctx context.Context, name string, args ...string) ([]byte, error) }`
  - `type OSRunner struct{}` ; `type Config struct { StateDir, SystemdDir, RuntimeBin, OwnerUser, OwnerGroup string; Runner Runner }`
  - `type Driver struct { ... }` ; `func New(cfg Config) (*Driver, error)`
  - `func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error)`
  - `func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error)`
  - `func (d *Driver) Delete(ctx context.Context, resourceUID string) error`
  - `func (d *Driver) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error)`
  - `func (d *Driver) Backup(ctx context.Context, resourceUID string) (string, error)` ; `func (d *Driver) Restore(ctx context.Context, resourceUID string) error`
  - `type resourceMeta struct { UID, Name, Image, Unit, ContainerName, Runtime string; Ports map[string]int; SecretNames []string }` avec `Runtime: "local-systemd-podman"`.

- [ ] **Step 1: Write the failing tests** dans `driver_test.go`

Créer un `fakeRunner` avec :
```go
type fakeRunner struct {
	calls   []string
	active  bool
	secrets map[string]string // nom -> contenu lu dans le dernier fichier de `podman secret create`
	failSecretCreate bool
}
```
`Run` enregistre `name + " " + strings.Join(args, " ")`. Réponses :
- `systemctl ... is-active ...` → `"active\n"` si `active` sinon `"inactive\n"` ;
- `podman secret create ...` → si `failSecretCreate` retourner une erreur ; sinon lire `args[len(args)-1]` (fichier temporaire) et stocker le contenu sous le nom `args[len(args)-2]` (commande : `podman secret create --replace --label minicloud.resource=<uid> <nom> <tmp>`) ;
- `podman secret ls --filter label=minicloud.resource=<uid> --format {{.Name}}` → noms de `secrets` triés, un par ligne ;
- `podman secret rm ...` → supprimer de `secrets`.

Utiliser `RuntimeBin: "/usr/bin/podman"` dans les tests pour ne pas dépendre de `LookPath` avec le runner factice.

Tests :
- `TestDriverEnsureObserveDeleteIsolation` : spec postgres avec `Env: {"POSTGRES_DB":"orders"}`, `SecretEnv: {"POSTGRES_PASSWORD":"s3cret"}`, port `postgres` 5432, volume `data` `/var/lib/postgresql/data`, cpu 250, memory 256, command/args. `Ensure` retourne `Running=true`, `HostPorts["postgres"] >= 15000`, `Unit = filepath.Join(systemdDir, "minicloud-<uid>.service")`. Vérifier :
  - l'unité existe, contient `Type=simple`, `ExecStart=/usr/bin/podman run`, `ExecStop=-/usr/bin/podman stop --time 10 minicloud-<uid>`, `ExecStopPost=-/usr/bin/podman rm -f minicloud-<uid>`, `Restart=always`, `--secret minicloud-<uid>-env-POSTGRES_PASSWORD,type=env,target=POSTGRES_PASSWORD`, `--memory 256m`, `--cpus 0.250`, `--publish 127.0.0.1:<port>:5432/tcp` ; ne contient pas `s3cret`.
  - `runner.secrets["minicloud-<uid>-env-POSTGRES_PASSWORD"] == "s3cret"` ; le fichier temporaire passé à `podman secret create` n'existe plus après `Ensure` ; aucun fichier `resources/<uid>/secrets/<...>` permanent contenant `s3cret`.
  - le fichier `env` existe mode `0600`, contient `POSTGRES_DB=orders` et ne contient pas `POSTGRES_PASSWORD`/`s3cret`.
  - runner calls contiennent `daemon-reload`, `is-active`, `enable --now` (et le préfixe `--user` si `os.Geteuid() != 0`). Mettre `runner.active = true`, refaire `Ensure` → call `restart`.
  - `Observe` retourne `Running=true`.
  - `Delete` appelle `disable --now`, `podman rm -f minicloud-<uid>`, `podman secret rm minicloud-<uid>-env-POSTGRES_PASSWORD`, supprime l'unité et `resources/<uid>`, libère le port ; deuxième `Delete` retourne nil.
- `TestDriverPortStabilityAndDistinctResources` : réutiliser le test existant adapté ; ports distincts et stables après recréation du driver.
- `TestDriverMountsFilesAndSecretFiles` : `FileMount{Path:"/etc/app/config.txt", Content:"mode=prod", Mode:0o644}` et `{Path:"/run/secrets/token", Content:"top-secret", Secret:true}` + `WorkingDir`, `User "1000:2000"` ; l'unité contient `--user 1000:2000`, `--workdir /app`, `--volume <files>/0:/etc/app/config.txt:ro`, `--secret minicloud-<uid>-file-1,type=mount,target=/run/secrets/token,uid=1000,gid=2000,mode=0600` ; ne contient pas `top-secret` ; le fichier non secret existe mode `0644`, possédé par owner ; le secret n'existe pas dans `files/1` ; le secret capturé vaut `top-secret`.
- `TestDriverSecretFilePreservesContentVerbatim` : fichier secret avec contenu `"line1\nline2\n%n $HOME \"quoted\""` ; `runner.secrets[name]` vaut exactement ce contenu ; l'unité ne le contient pas.
- `TestEnsureReplacesAndPrunesSecrets` : premier `Ensure` avec secrets A/B ; deuxième `Ensure` avec A (nouvelle valeur) et C ; vérifier create/replace pour A et C, `podman secret rm` pour l'ancien B/noms obsolètes, `resource.json` `secretNames` = noms courants A+C, aucun temporaire.
- `TestEnsureSecretCreateFailureRemovesTempFile` : `runner.failSecretCreate = true` ; `Ensure` retourne une erreur et aucun fichier `.tmp`/temporaire ne reste dans `resources/<uid>/secrets`, aucun fichier contient `s3cret` hors rien.
- `TestDeleteCleansLabelOrphans` : préparer un runner avec secret orphelin listé par `podman secret ls` en plus de `meta.SecretNames` ; `Delete` appelle `podman secret rm` pour tous.
- `TestDriverHostNetworkCapabilitiesConfig` : `HostNetwork: true`, caps `CAP_CHOWN`, `CAP_SETUID`, `CAP_SETGID`, port host 25433 ; unité contient `--network host`, `--cap-add CHOWN`, `SETUID`, `SETGID`, pas `--publish`.
- `TestDriverDefaultsContainerProcessAndFilesToOwner` : owner `account.Current()`, volume + fichier ; l'unité contient `--user <uid>:<gid>` ; `resDir`, `data/data`, `data/data/<sub?>`, `files`, fichier non secret sont `account.Owns` ; utiliser `account.Current()` et `OwnerUser: cur.User, OwnerGroup: cur.Group`.
- `TestDriverBackupRestoreDataDir` : repris du test existant (archive `.tar.gz`, restore `before`).
- Assertions de compilation : `var _ cloudruntime.Runtime = (*Driver)(nil)` et `var _ cloudruntime.BackupManager = (*Driver)(nil)`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd cloud && go test ./internal/runtime/local -v`
Expected: FAIL car `New`/`Driver`/etc. n'existent pas encore.

- [ ] **Step 3: Implement**

`driver.go` :
- `New` valide `StateDir`, résout `RuntimeBin` : si vide `podman` ; si non absolu et runner est `OSRunner` (ou nil) → `exec.LookPath` et erreur claire si absent ; si runner de test injecté et chemin non absolu, conserver tel quel ; si `SystemdDir` vide : rootful `/etc/systemd/system`, rootless `filepath.Join(userConfigDir, "systemd", "user")` (via `os.UserConfigDir()`); `rootless := os.Geteuid() != 0` ; si rootless et `owner.UID != os.Geteuid()` → erreur ; créer `resources` 0700.
- `systemctl` préfixe `--user` si rootless.
- `Ensure` :
  1. `cloudruntime.ValidateServiceSpec(spec)`, `validateLocalSpec(spec)` ; `resDir` via `resourceDir` (`uidRE`).
  2. Charger `meta` précédente si existe (pour migration ; voir Task 4) et préparer dossiers `resDir`, `secrets`, `data`, `files` (0700, chown owner sur resDir/secrets/data/files ; `files` recréé vide).
  3. Écrire `env` avec seulement `spec.Env` trié (`KEY=value\n`), 0600, chown owner ; si vide supprimer le fichier.
  4. `plan := buildSecretPlan(spec.ResourceUID, spec)` ; `applySecrets(ctx, resDir, spec.ResourceUID, plan, oldSecretNames)` crée/remplace chaque secret via fichier temp `os.CreateTemp(secretDir, ".secret-*")` 0600, chown owner, write value, `podman secret create --replace --label minicloud.resource=<uid> <nom> <path>`, puis supprime le temp dans tous les cas ; lit les secrets labellisés (`podman secret ls --filter label=minicloud.resource=<uid> --format {{.Name}}`) et supprime (via `podman secret rm`) les noms obsolètes (ancienne méta + liste label − noms courants), en ignorant les erreurs de rm des absents. Retourner les noms courants.
  5. Écrire les fichiers non secrets dans `files/<index>` avec `mode` demandé ou `0644`, 0600 interdit ? non : mode explicite ; chown owner.
  6. Créer chaque `data/<volume.Name>` 0700 et `account.EnsureOwned`.
  7. Allouer `hostPorts` (comme l'ancien driver), `parseUserSpec`, `renderUnit(unitConfig{... SELinux: selinuxEnabled(), Rootless: d.rootless ...})` ; écrire unité `writeFileMode(unitPath, []byte(content), 0o644)` dans `SystemdDir` (MkdirAll 0755).
  8. Écrire `resource.json` (`runtime: "local-systemd-podman"`, `unit: unitPath`, `containerName`, `ports`, `secretNames`) mode 0600.
  9. `systemctl daemon-reload` ; `is-active` (ignorer erreur, trim output) ; si `active` → `restart`, sinon → `enable --now` (erreurs wrappées avec sortie).
  10. Retourner `ObservedState{Running:true, HostPorts:hostPorts, Unit:unitPath}`.
- `Observe` : `loadMeta` ; absent → `{Running:false}` ; legacy (Task 4) → `{Running:false}` ; sinon `is-active`, `Running = err == nil && trimmed == "active"`, `HostPorts`, `Unit`.
- `Delete` : `loadMeta` ; si absent et `resDir` inexistant → nil ; sinon utiliser meta ou valeurs dérivées ; `systemctl disable --now <unitBase>` ignoré ; si unité existe et basename = `unitServiceName(uid)` la supprimer ; `daemon-reload` ignoré ; `podman rm -f <container>` ; supprimer secrets meta + label (`podman secret rm`, ignorer absent) ; `ports.Release` ; `os.RemoveAll(resDir)`.
- `Logs` : `d.cfg.RuntimeBin logs --tail <n> <containerName>` ; `lines <= 0 → 100` ; split.
- `secrets.go` : `applySecrets`, `removeSecrets`, `listLabeledSecrets`, `parseSecretNames`.
- `ports.go`/`backup.go` : copier depuis `runtime/unix` en changeant uniquement `package unix` → `package local` (backup utilise `d.loadMeta`, `d.owner`, `d.cfg.StateDir`).

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime/local -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/local
git commit -m "feat(runtime): drive local containers with systemd and Podman secrets"
```

---

### Task 4: Migration depuis l'ancien runtime OCI

**Files:**
- Modify: `cloud/internal/runtime/local/driver.go`
- Create: `cloud/internal/runtime/local/migration_test.go`

**Interfaces:**
- Consumes: `resourceMeta`, `unitServiceName`, `containerName`, `loadMeta`.
- Produces: détection `meta.Runtime != runtimeBackendName` ; comportement legacy de `Observe`/`Ensure`/`Delete`.

- [ ] **Step 1: Write the failing tests** dans `migration_test.go`

```go
func TestObserveTreatsLegacyResourceAsStopped(t *testing.T) {
	// écrire resources/<uid>/resource.json sans champ runtime, avec unit = vieux chemin
	// fakeRunner active = true ; Observe doit retourner Running=false
}

func TestEnsureMigratesLegacyWithoutTouchingData(t *testing.T) {
	// créer oldUnitPath (fichier .service), bundle/config.json, rootfs/bin, run.sh,
	// secrets/OLD_SECRET et data/data/orders.txt = "keep" ; meta legacy avec unit=oldUnitPath.
	// runner.active = true ; Ensure(nouvelle spec) doit :
	// - appeler disable --now minicloud-<uid>.service ;
	// - supprimer oldUnitPath, bundle/, rootfs/, run.sh et l'ancien fichier secrets/OLD_SECRET ;
	// - conserver resources/<uid>/data/data/orders.txt == "keep" ;
	// - écrire la nouvelle unité .service avec ExecStart=/usr/bin/podman run ;
	// - écrire resource.json avec runtime == "local-systemd-podman" ;
	// - créer le secret Podman courant et appeler enable --now.
}

func TestDeleteRemovesLegacyArtifacts(t *testing.T) {
	// meta legacy + oldUnitPath + bundle/rootfs/run.sh ; Delete supprime l'unité,
	// appelle podman rm -f, supprime resources/<uid> et libère le port.
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd cloud && go test ./internal/runtime/local -run 'Legacy' -v`
Expected: FAIL (Observe retourne true ou Ensure ne nettoie pas).

- [ ] **Step 3: Implement**

Dans `driver.go` :
- `isLegacyMeta(meta) bool { return meta.Runtime != runtimeBackendName }`.
- `Observe` : si legacy → `ObservedState{Running:false}` (garder `Unit`/`HostPorts` optionnels ou vides ; test seulement Running).
- `Ensure` : après avoir chargé l'éventuelle méta legacy et avant de recréer les dossiers :
  - `d.systemctl(ctx, "disable", "--now", unitServiceName(uid))` (ignorer erreur) ;
  - si `meta.Unit != "" && meta.Unit != unitPath && filepath.Base(meta.Unit) == unitServiceName(uid)` → `os.Remove(meta.Unit)` (ignorer `IsNotExist`) ;
  - `os.RemoveAll(filepath.Join(resDir, "bundle"))`, `rootfs`, `run.sh` ; vider/réécréer `secrets` (supprimer `resDir/secrets` avant de la recréer) ; ne jamais supprimer `data/` ;
  - continuer le flux normal d'`Ensure`.
- `Delete` : utilise déjà `meta.Unit` s'il existe et supprime `resDir` ; s'assurer que la suppression du chemin d'unité vérifie seulement le basename `unitServiceName(uid)` (pas de suppression de chemin arbitraire) et nettoie aussi `bundle`/`rootfs`/`run.sh` (inclus dans `resDir`).

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime/local -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/local/driver.go cloud/internal/runtime/local/migration_test.go
git commit -m "feat(runtime): migrate legacy OCI resources to local Podman units"
```

---

### Task 5: Package `backends` (local-systemd-podman / k3s)

**Files:**
- Create: `cloud/internal/runtime/backends/backends.go`
- Create: `cloud/internal/runtime/backends/backends_test.go`

**Interfaces:**
- Consumes: `local.New`, `local.Config`, `local.Runner`, `cloudruntime.Runtime`, `cloudruntime.BackupManager`.
- Produces:
  ```go
  const (
      LocalSystemdPodman = "local-systemd-podman"
      K3s                = "k3s"
      DefaultName        = LocalSystemdPodman
  )
  type Options struct {
      Name       string
      StateDir   string
      AppUser    string
      AppGroup   string
      SystemdDir string
      RuntimeBin string
      Runner     local.Runner
  }
  func ResolveName(explicit, persisted string) string
  func ValidateName(name string) (string, error)
  func Resolve(explicit, persisted string) (string, error)
  func Open(opts Options) (cloudruntime.Runtime, error)
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestResolveNamePrecedence(t *testing.T) {
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if got := ResolveName("", ""); got != LocalSystemdPodman { t.Fatalf("got=%q", got) }
	if got := ResolveName("local-systemd-podman", "k3s"); got != LocalSystemdPodman { t.Fatalf("explicit=%q", got) }
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "k3s")
	if got := ResolveName("", "local-systemd-podman"); got != K3s { t.Fatalf("env=%q", got) }
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if got := ResolveName("", "local-systemd-podman"); got != "local-systemd-podman" { t.Fatalf("persisted=%q", got) }
}

func TestValidateNameRejectsK3sAndUnknown(t *testing.T) {
	if _, err := ValidateName("k3s"); err == nil || !strings.Contains(err.Error(), "non implémenté") { t.Fatalf("err=%v", err) }
	if _, err := ValidateName("kubernetes"); err == nil || !strings.Contains(err.Error(), "inconnu") { t.Fatalf("err=%v", err) }
	if got, err := ValidateName(""); err != nil || got != LocalSystemdPodman { t.Fatalf("got=%q err=%v", got, err) }
}

func TestResolveRejectsPlatformChange(t *testing.T) {
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	_, err := Resolve("k3s", "local-systemd-podman")
	if err == nil || !strings.Contains(err.Error(), "changement") { t.Fatalf("err=%v", err) }
}

func TestOpenDefaultReturnsBackupCapableRuntime(t *testing.T) {
	dir := t.TempDir()
	rt, err := Open(Options{StateDir: dir, RuntimeBin: "/usr/bin/podman", Runner: &nopRunner{}})
	if err != nil { t.Fatal(err) }
	if _, ok := rt.(cloudruntime.BackupManager); !ok { t.Fatal("default backend must expose BackupManager") }
	if _, err := Open(Options{StateDir: dir, Name: "k3s"}); err == nil || !strings.Contains(err.Error(), "non implémenté") { t.Fatalf("err=%v", err) }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd cloud && go test ./internal/runtime/backends -v`
Expected: FAIL car le package n'existe pas.

- [ ] **Step 3: Implement**

`ResolveName` : trim puis premier non vide parmi `explicit`, `os.Getenv("MINICLOUD_RUNTIME_BACKEND")`, `persisted`, `DefaultName`. `ValidateName` : trim, vide → `DefaultName` ; `LocalSystemdPodman` → ok ; `K3s` → erreur `backend d'exécution k3s non implémenté` ; autre → `backend d'exécution inconnu: %q (valeurs admises: local-systemd-podman, k3s)`. `Resolve` : `name := ResolveName(explicit, persisted)` ; si `strings.TrimSpace(persisted)` non vide et `name != strings.TrimSpace(persisted)` → erreur `changement de backend d'exécution non supporté: %s -> %s` ; sinon `ValidateName(name)`. `Open` : `name, err := ValidateName(opts.Name)` ; `local.New(local.Config{StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin, OwnerUser: opts.AppUser, OwnerGroup: opts.AppGroup, Runner: opts.Runner})` ; retourner le `*local.Driver` comme `cloudruntime.Runtime`.

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime/backends -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/backends
git commit -m "feat(runtime): add explicit execution backend registry"
```

---

### Task 6: Configuration `runtimeBackend`, persistance et flag CLI

**Files:**
- Modify: `cloud/internal/runtime/backends/backends.go` (si `Resolve` pas encore ajouté en Task 5, il l'est ici ; sinon rien)
- Modify: `cloud/internal/bootstrap/bootstrap.go`
- Modify: `cloud/internal/lifecycle/types.go`
- Modify: `cloud/internal/lifecycle/install.go`
- Modify: `cloud/internal/lifecycle/update.go`
- Modify: `cloud/internal/cli/system_lifecycle.go`
- Modify: `cloud/internal/cli/system.go`
- Modify: `cloud/internal/database/state.go`
- Modify/Create tests: `cloud/internal/bootstrap/bootstrap_test.go`, `cloud/internal/lifecycle/lifecycle_test.go`, `cloud/internal/database/managed_test.go` (ou `state_test.go`)

**Interfaces:**
- Consumes: `backends.Resolve`, `backends.ResolveName`, `backends.ValidateName`.
- Produces:
  - `bootstrap.Options.RuntimeBackend string`, `bootstrap.Config.RuntimeBackend string` (`json:"runtimeBackend,omitempty"`).
  - `lifecycle.InstallOptions.RuntimeBackend string`, `lifecycle.InstallConfig.RuntimeBackend string` (`json:"runtimeBackend,omitempty"`).
  - `func database.StateRuntimeBackend(stateDir string) string`.
  - Flag CLI `--runtime-backend` (défaut vide → résolution).
  - `LoadConfig` : si `runtimeBackend` persisté non vide, le conserver même si l'env diffère ; s'il est vide, `backends.ResolveName("", "")` (env puis défaut).

- [ ] **Step 1: Write the failing tests**

`bootstrap_test.go` :
```go
func TestBootstrapPersistsRuntimeBackendAndLoadDoesNotOverrideFromEnv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil { t.Fatal(err) }
	cfg, err := LoadConfig(dir)
	if err != nil || cfg.RuntimeBackend != "local-systemd-podman" { t.Fatalf("cfg=%+v err=%v", cfg, err) }
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "k3s")
	cfg, err = LoadConfig(dir)
	if err != nil || cfg.RuntimeBackend != "local-systemd-podman" { t.Fatalf("persisted overridden: %+v err=%v", cfg, err) }
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err == nil || !strings.Contains(err.Error(), "changement") { t.Fatalf("change accepted: %v", err) }
	dir2 := filepath.Join(t.TempDir(), "state2")
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir2, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example", RuntimeBackend: "k3s"}); err == nil || !strings.Contains(err.Error(), "non implémenté") { t.Fatalf("k3s accepted: %v", err) }
}
```
`lifecycle_test.go` :
```go
func TestInstallPersistsRuntimeBackendAndRejectsChange(t *testing.T) {
	// archive 1.0.0 ; Install avec NoStart true + SystemdDir temp
	// -> st.Config.RuntimeBackend == "local-systemd-podman"
	// -> install.json et state/bootstrap.json contiennent "runtimeBackend": "local-systemd-podman"
	// -> Install avec RuntimeBackend "k3s" -> erreur "non implémenté" (nouveau prefix/state)
	// -> installer un nouveau prefix avec opts.RuntimeBackend "k3s" -> erreur
	// -> sur l'install existante, Update/Install avec RuntimeBackend "k3s" -> erreur "changement"
}
```
`managed_test.go` (ou `state_test.go`) :
```go
func TestStateRuntimeBackend(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(`{"runtimeBackend":"local-systemd-podman"}`), 0o600)
	if got := StateRuntimeBackend(dir); got != "local-systemd-podman" { t.Fatalf("got=%q", got) }
}
```
- [ ] **Step 2: Run tests to verify they fail**

Run: `cd cloud && go test ./internal/bootstrap ./internal/lifecycle ./internal/database -run 'RuntimeBackend' -v`
Expected: FAIL (champs absents / fonction absente).

- [ ] **Step 3: Implement**

- `bootstrap.go` : ajouter champs `RuntimeBackend` dans `Options` et `Config`. Ajouter `loadPersistedRuntimeBackend(stateDir)` lisant `bootstrap.json` sans env (retourne `""` si absent/invalide). Dans `LoadConfig`, conserver `cfg.RuntimeBackend` persisté sinon `backends.ResolveName("", "")`. Dans `Bootstrap`, après validation DB (ou avant), `persisted := loadPersistedRuntimeBackend(opts.StateDir)` ; `backendName, err := backends.Resolve(opts.RuntimeBackend, persisted)` ; erreur → `Result{}, err` ; inclure `RuntimeBackend: backendName` dans le `Config` écrit dans `bootstrap.json`.
- `lifecycle/types.go` : ajouter `RuntimeBackend string json:"runtimeBackend,omitempty"` dans `InstallConfig`.
- `lifecycle/install.go` : ajouter `RuntimeBackend string` dans `InstallOptions`. Dans `Install`, après `cfg := opts.configFrom(existing)` : `backendName, err := backends.Resolve(opts.RuntimeBackend, cfg.RuntimeBackend)` → erreur ; `cfg.RuntimeBackend = backendName`. Valider `database.Parse` ensuite. Dans `bootstrapState`, passer `RuntimeBackend: cfg.RuntimeBackend` à `bootstrap.Options`.
- `lifecycle/update.go` : dans `Update` et `Rollback`, après chargement de `cfg`, résoudre `backendName, err := backends.Resolve(opts.RuntimeBackend, cfg.RuntimeBackend)` → erreur ; `cfg.RuntimeBackend = backendName` (et respecter ainsi le refus de changement).
- `cli/system_lifecycle.go` : dans `lifecycleFlags`, `fs.StringVar(&opts.RuntimeBackend, "runtime-backend", "", "execution platform: local-systemd-podman|k3s")`. Dans `cli/system.go`, ajouter le même flag `--runtime-backend` au sous-commande `system bootstrap` et passer `RuntimeBackend: *runtimeBackend` à `bootstrap.Options`. Mettre à jour `systemUsage` dans `cli/system.go` si utile (mention `--runtime-backend`).
- `database/state.go` : ajouter `RuntimeBackend string json:"runtimeBackend"` dans `stateBootstrapConfig` ; `func StateRuntimeBackend(stateDir string) string` lit `bootstrap.json` et retourne `strings.TrimSpace(cfg.RuntimeBackend)`.
- Ne pas encore changer `OpenServer`/`database` pour utiliser le nouveau runtime (Task 7).

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./internal/runtime/backends ./internal/bootstrap ./internal/lifecycle ./internal/database ./internal/cli`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/runtime/backends cloud/internal/bootstrap/bootstrap.go cloud/internal/lifecycle/install.go cloud/internal/lifecycle/update.go cloud/internal/lifecycle/types.go cloud/internal/cli/system_lifecycle.go cloud/internal/cli/system.go cloud/internal/database/state.go cloud/internal/bootstrap/bootstrap_test.go cloud/internal/lifecycle/lifecycle_test.go cloud/internal/database/managed_test.go
git commit -m "feat(runtime): persist and resolve execution backend configuration"
```

---

### Task 7: Injection du runtime dans `database` et bascule des appelants

**Files:**
- Modify: `cloud/internal/database/managed.go`
- Modify: `cloud/internal/database/managed_test.go`
- Modify: `cloud/internal/bootstrap/bootstrap.go`
- Modify: `cloud/internal/lifecycle/install.go`, `cloud/internal/lifecycle/update.go`
- Modify: `cloud/internal/backup/backup.go`
- Delete: `cloud/internal/runtime/unix/driver.go`, `backup.go`, `image.go`, `ports.go`, `driver_test.go`, `tar_test.go` (dossier `runtime/unix` retiré)
- Modify: `cloud/go.mod`, `cloud/go.sum` (retirer `github.com/google/go-containerregistry`)

**Interfaces:**
- Consumes: Task 3/4/5/6 (`local`, `backends.Open`, `backends.Resolve`, `database.StateRuntimeBackend`, `bootstrap.Config.RuntimeBackend`).
- Produces:
  ```go
  type RuntimeOptions struct {
      StateDir    string
      Runtime     cloudruntime.Runtime
      WaitTimeout time.Duration
      SkipWait    bool
  }
  ```
  `EnsureManaged` exige `opts.Runtime != nil` ; `RemoveManaged`/`ObserveManaged` utilisent `opts.Runtime`.
  `bootstrap.OpenServer/OpenController` construisent le runtime via `backends.Open` avec `Name: cfg.RuntimeBackend`, `StateDir`, `AppUser`, `AppGroup`, `SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR")`.

- [ ] **Step 1: Write the failing tests**

`database/managed_test.go` :
- Remplacer l'usage de `fakeRunner`/`fakePreparer`/champs supprimés par un `fakeRuntime` (déjà présent dans le fichier, étendre avec `deleted []string`, `observed []string`).
- `TestEnsureManagedUsesManagedStateAndCredentials` : créer `rt := &fakeRuntime{}` ; appeler `EnsureManaged(..., RuntimeOptions{StateDir: dir, Runtime: rt, SkipWait: true}, "postgresql")` ; vérifier DSN, état, `len(rt.ensured)==1`, `rt.ensured[0].ResourceUID == ManagedUID("postgresql")`, `rt.ensured[0].SecretEnv["POSTGRES_PASSWORD"] != ""` ; deuxième appel → même DSN, 2 specs ; changement mariadb → erreur ; `RemoveManaged` avec même `rt` → `rt.deleted` contient UID et `database.json` supprimé ; `ObserveManaged` avec `rt` → true.
- `TestEnsureManagedRequiresRuntimeAndRejectsExternalModes` : `EnsureManaged` sans Runtime → erreur ; `"postgresql-external"`, `"mariadb-external"`, `"tidb-external"`, `"sqlite"` → erreur contenant `non managé localement` et aucun appel runtime ; `RemoveManaged`/`ObserveManaged` sur external ne doivent pas toucher `rt` (retourner nil/false ; vérifier via un `rt` qui panique/erreur si appelé).

`bootstrap_test.go` : ajouter cas `runtimeBackend: "k3s"` dans bootstrap.json → `OpenServer` retourne une erreur contenant `non implémenté` (ou `Bootstrap` avec `RuntimeBackend: "k3s"` déjà refusé en Task 6 ; ce test vérifie la lecture d'une config existante).

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd cloud && go test ./internal/database ./internal/bootstrap -v`
Expected: FAIL (compile sur `RuntimeOptions`/`fakePreparer`).

- [ ] **Step 3: Implement**

- `database/managed.go` : changer `RuntimeOptions` ; supprimer import `runtime/unix` ; dans `EnsureManaged`, `if opts.Runtime == nil { return "", errors.New("runtime requis pour la base managée") }` ; appeler `opts.Runtime.Ensure(ctx, spec)` ; `RemoveManaged`/`ObserveManaged` vérifier `opts.Runtime != nil` et appeler `Delete`/`Observe`. Les modes externes/sqlite restent rejetés par le contrôle existant `!parsed.Info.Managed || driver == "sqlite"`.
- `bootstrap.go` : remplacer import `runtime/unix` par `runtime` (pour rien) et `runtime/backends` ; dans `OpenServer` et `OpenController`, `rtDriver, err := backends.Open(backends.Options{Name: cfg.RuntimeBackend, StateDir: stateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup, SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR")})` ; wrap erreur `runtime <backend>: %w`.
- `lifecycle/install.go` : remplacer `managedRuntimeOptions(cfg) database.RuntimeOptions` par une méthode `func (m *Manager) runtimeFor(cfg InstallConfig) (cloudruntime.Runtime, error)` qui appelle `backends.Open(backends.Options{Name: cfg.RuntimeBackend, StateDir: cfg.StateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup, SystemdDir: cfg.SystemdDir, Runner: m.runner()})` ; ajouter helper `func (m *Manager) managedDatabase(ctx context.Context, cfg InstallConfig, rawMode string) (string, error)` ou adapter chaque appel `database.EnsureManaged(ctx, database.RuntimeOptions{StateDir: cfg.StateDir, Runtime: rt}, ...)` ; adapter `RemoveManaged`/`ObserveManaged` de la même façon ; propager les erreurs. Note : ne mettre `Runner: m.runner()` que si le type satisfait `local.Runner` (interface `Run(context.Context,string,...string)([]byte,error)` identique). Adapter `update.go` aux nouvelles signatures.
- `backup/backup.go` : `ensureRestoredDatabaseReady` : lire `backendName, err := backends.Resolve("", database.StateRuntimeBackend(stateDir))` ; `rt, err := backends.Open(backends.Options{Name: backendName, StateDir: stateDir, AppUser: ownerUser, AppGroup: ownerGroup, SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR")})` ; `database.EnsureManaged(ctx, database.RuntimeOptions{StateDir: stateDir, Runtime: rt}, parsed.Requested)`.
- Supprimer `cloud/internal/runtime/unix/` et vérifier `rg -n "runtime/unix|google/go-containerregistry|UnpackTar|ImagePreparer" cloud` ne renvoie plus rien (hors d'éventuels docs historiques) ; retirer la dépendance de `go.mod` et lancer `cd cloud && go mod tidy`.
- Mettre à jour les docs qui importent/mentionnent `runtime/unix` si nécessaire seulement pour compiler (docs en Task 9).

- [ ] **Step 4: Run tests**

Run: `cd cloud && go test ./...`
Expected: PASS (tous les packages Go, y compris `internal/runtime/local`, `backends`, `database`, `bootstrap`, `lifecycle`, `backup`).

Run: `cd cloud && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal cloud/go.mod cloud/go.sum
git commit -m "refactor(runtime): inject backend runtime and remove legacy OCI driver"
```

---

### Task 8: Test d'intégration Podman réel pour bases managées

**Files:**
- Modify: `cloud/internal/database/managed_integration_test.go`

**Interfaces:**
- Consumes: `BuildManagedSpec`, `ManagedDSN`, `account.Current`.
- Produces: test env-gated `TestManagedDatabaseContainersWithPodman` utilisant Podman secrets.

- [ ] **Step 1: Write the failing test changes**

Dans `managed_integration_test.go` (env `MINICLOUD_TEST_MANAGED_CONTAINERS=1`), pour chaque mode `postgresql`/`mariadb` :
- créer les secrets Podman avec `podman secret create --replace --label minicloud.test=<name> <secretName> <tmp>` pour chaque entrée de `spec.SecretEnv`, fichier temporaire `0600` supprimé après création ; noms déterministes `minicloud-it-<mode>-env-<KEY>` ;
- construire `podman run --rm -d --name <name> --network host --pull=missing --cap-drop=ALL [--cap-add ...] [--userns=keep-id:uid=<owner.UID>,gid=<owner.GID> uniquement si os.Geteuid() != 0] --user <uid>:<gid> [--env KEY=val pour spec.Env seulement] --secret <nom>,type=env,target=<KEY> [--volume dataDir:containerPath:Z] --entrypoint ... image args` ;
- asserter que la valeur secrète n'est jamais dans `args` ; vérifier les fichiers du volume non vides et `account.Owns` owner ; cleanup `podman secret rm <nom>` et `podman rm -f <name>`.
- Commiter le test.

- [ ] **Step 2: Run test to verify it fails initially (or validate env-gated)**

Run: `cd cloud && MINICLOUD_TEST_MANAGED_CONTAINERS=1 go test ./internal/database -run TestManagedDatabaseContainersWithPodman -v`
Expected: PASS sur l'environnement avec Podman + images locales (sinon SKIP si env non défini ; en développement lancer avec l'env). Vérifier que le test échoue bien si on remplace `--secret` par `-e` avec une valeur vide (contrôle manuel non commité) ou asserter que `args` ne contient pas la valeur secrète.

- [ ] **Step 3: Validation réelle systemd utilisateur**

Lancer un smoke test manuel hors dépôt (ou `go test` temporaire) avec le driver `local` réel en mode rootless et systemd utilisateur, sur un UID de test unique `minicloud-smoke-<timestamp>` : `Ensure` d'une spec postgres/mariadb avec secrets Podman, vérifier `Observe.Running`, l'existence du service `systemctl --user is-active minicloud-smoke-...service`, l'absence de secret dans l'unité/argv, l'ownership du volume, puis `Delete` et vérifier la disparition du service, des secrets et du conteneur. Ne pas toucher au conteneur Podman `postgres` existant.

- [ ] **Step 4: Commit**

```bash
git add cloud/internal/database/managed_integration_test.go
git commit -m "test(database): use Podman secrets in managed database integration test"
```

---

### Task 9: Documentation, captures et vérification finale

**Files:**
- Modify: `docs/minicloud/administration.md`
- Modify: `docs/minicloud/homelab.md`
- Modify: `docs/minicloud/README.md`
- Modify: `docs/minicloud/usage.md` (si flags/CLI mentionnés)
- Modify: `cloud/README.md`
- Modify: `docs/superpowers/specs/2026-12-22-minicloud-multi-database-ha-design.md`
- Refresh si nécessaire: `docs/screenshots/minicloud-cli-system-help.png`, `docs/screenshots/minicloud-cli-install-dry-run.png` (le flag `--runtime-backend` modifie l'aide ; vérifier visuellement la capture)
- Generated: `graphify-out/*` via `graphify update .`

**Interfaces:**
- Consumes: tout le code Tasks 1–8 ; aucun code nouveau.
- Produces: docs alignées, graphe à jour, vérification complète.

- [ ] **Step 1: Update documentation**

Dans les docs listées, remplacer toute mention `crun`/bundles OCI/`run.sh`/Quadlet par : unités systemd classiques générées par MiniCloud, `ExecStart` = `podman run` en avant-plan, `ExecStop`/`ExecStopPost`, Podman secrets (`--secret`), fichier env non secret séparé, volumes `resources/<uid>/data` possédés par `app` (rootless `--userns=keep-id`, rootful `--user`). Ajouter :
- prérequis Linux systemd + Podman (sans Quadlet ; version testée 6.2.1) ; mode rootless POC avec `loginctl enable-linger` documenté, production rootful ;
- sélection de plateforme `--runtime-backend`/`MINICLOUD_RUNTIME_BACKEND` : `local-systemd-podman` implémenté, `k3s` prévu (non implémenté, erreur claire) ; valeur persistée dans `install.json`/`bootstrap.json` ; changement de plateforme refusé ;
- responsabilité des bases : base de travail locale managée gérée par le backend (`postgresql`/`mariadb`), `sqlite` fichier local, bases `*-external` simples DSN hors gestion ; limite mono-nœud, pas de `StatefulSet` ;
- variable `MINICLOUD_SYSTEMD_DIR` et secrets Podman (non inclus dans les sauvegardes de volumes ; recréés au prochain `Ensure`).
- Vérifier absence de noms de fournisseurs cloud commerciaux ajoutés.

- [ ] **Step 2: Refresh CLI captures if needed**

Comparer le rendu de `go run ./cmd/minicloud system --help` et `go run ./cmd/minicloud system install --dry-run ...` avec les captures ; si `--runtime-backend` ou `runtimeBackend` change l'image, régénérer `docs/screenshots/minicloud-cli-system-help.png` et `docs/screenshots/minicloud-cli-install-dry-run.png` avec l'outillage disponible (sinon noter dans la doc la capture à jour). Vérifier visuellement les images (pas de texte tronqué).

- [ ] **Step 3: Full verification**

Run:
```bash
cd /home/app/github/arp-homelab/cloud && gofmt -w internal cmd && go test ./... && go vet ./...
cd /home/app/github/arp-homelab/cloud/provider-opentofu && go test ./... && go vet ./...
cd /home/app/github/arp-homelab && ./scripts/scan-secrets.sh .
cd /home/app/github/arp-homelab && python3 scripts/validate.py
cd /home/app/github/arp-homelab && graphify update .
```
Expected: toutes les commandes réussissent ; `git status --short` ne contient aucun fichier temporaire/secret ni artefact indésirable.

- [ ] **Step 4: Verify contract/backend constraints**

Run:
```bash
cd /home/app/github/arp-homelab && rg -n "runtime/unix|google/go-containerregistry|Quadlet|quadlet|podman kube play" cloud/internal cloud/go.mod cloud/go.sum || true
cd /home/app/github/arp-homelab && rg -n "local-systemd-podman|k3s" cloud/internal/runtime/backends cloud/internal/bootstrap cloud/internal/lifecycle
```
Expected: aucune dépendance/import Quadlet ou ancien runtime dans le code ; seuls `local-systemd-podman` et `k3s` sont connus dans `backends` ; `k3s` échoue proprement « non implémenté ».

- [ ] **Step 5: Commit**

```bash
git add cloud docs/minicloud cloud/README.md docs/superpowers/specs/2026-12-22-minicloud-multi-database-ha-design.md docs/superpowers/specs/2026-12-22-local-systemd-podman-runtime-design.md docs/superpowers/plans/2026-12-22-local-systemd-podman-runtime.md docs/screenshots graphify-out
git commit -m "docs(runtime): document local-systemd-podman backend and Podman secrets"
```
