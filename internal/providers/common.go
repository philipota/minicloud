package providers

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/certreload"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/projection"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/serviceendpoint"
	"github.com/philipota/minicloud/internal/store"
)

type simpleCommonSpec struct {
	Image             string                 `json:"image"`
	Version           *string                `json:"version"`
	Vault             string                 `json:"vault"`
	Secrets           []containerSecretSpec  `json:"secrets"`
	Files             json.RawMessage        `json:"files"`
	ServiceConnectors []serviceConnectorSpec `json:"serviceConnectors,omitempty"`
	ImagePullSecret   string                 `json:"imagePullSecret,omitempty"`
	Release           *workloadReleaseSpec   `json:"release,omitempty"`
}

// secretFileDecl describes a generated secret delivered as a file projection
// binding instead of a Podman `type=env` secret. Env is the image variable that
// points at the projected file (for example POSTGRES_PASSWORD_FILE); Path is
// the file name beneath the projection root; Restart marks a startup-only read
// that still requires a container restart on rotation (ReloadContainerRestart).
type secretFileDecl struct {
	Env     string
	Path    string
	Restart bool
}

type simpleProvider struct {
	rt             cloudruntime.Runtime
	sec            *secrets.Service
	st             *store.Store
	stateDir       string
	typ            catalog.ResourceType
	image          string
	command        []string
	args           []string
	port           cloudruntime.Port
	volume         cloudruntime.Volume
	volumes        []cloudruntime.Volume
	user           string
	env            func(r domain.Resource) map[string]string
	extra          func(r domain.Resource) map[string]any
	secretEnvNames map[string]string
	// secretFileNames maps a generated secret name to its projected file
	// binding. Generated secrets declared here are delivered through the
	// secret-sync projection sidecar (SecretBinding), never as an env secret.
	secretFileNames map[string]secretFileDecl
	plans           []catalog.Plan
	imageFn         func(r domain.Resource) string
	commandFn       func(r domain.Resource) []string
	argsFn          func(r domain.Resource) []string
	portFn          func(r domain.Resource) cloudruntime.Port
	portsFn         func(r domain.Resource) []cloudruntime.Port
	portOutputFn    func(r domain.Resource, ports map[string]int) map[string]any
	hostNetwork     bool
	hostLoopback    bool
	capabilities    []string
	// validate lets a specialized provider reject invalid specs before secrets
	// are resolved or the runtime is touched.
	validate func(r domain.Resource) error
	// prepare lets a specialized provider add env/files/secrets/outputs while
	// reusing simpleProvider's runtime/TLS/file lifecycle.
	prepare func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, bindings *[]cloudruntime.SecretBinding, refs map[string]string) (map[string]any, error)
	// sidecars lets a provider attach auxiliary containers to the same pod
	// (for example an embedded MariaDB for Sync-in).
	sidecars func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, refs map[string]string) ([]cloudruntime.Sidecar, error)
	// bridges lets a provider attach pod-local L4 bridges that terminate TLS
	// toward internal services reachable only through the rootless host
	// loopback alias.
	bridges func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, refs map[string]string) ([]cloudruntime.TCPTLSBridge, error)
}

func password() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

const (
	// credentialModeStatic keeps a long-lived generated password in a secret
	// ref. It is the default and preserves existing behavior.
	credentialModeStatic = "static"
	// credentialModeLease issues a short-lived credential through the
	// credentials broker (or an MSI token gateway) instead of a long-lived app
	// password. It is supported only where a provider can reconcile it.
	credentialModeLease = "lease"
)

// normalizeCredentialMode validates a spec credentialMode policy and returns
// its canonical form. The empty value and "static" default to static behavior.
func normalizeCredentialMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", credentialModeStatic:
		return credentialModeStatic, nil
	case credentialModeLease:
		return credentialModeLease, nil
	default:
		return "", fmt.Errorf("credentialMode invalide: %q", mode)
	}
}

// validateStaticCredentialMode accepts the default (empty/"static") credential
// mode and rejects "lease" for providers that cannot reconcile a short-lived
// credential directly (they use the MSI token gateway instead).
func validateStaticCredentialMode(mode string) error {
	normalized, err := normalizeCredentialMode(mode)
	if err != nil {
		return err
	}
	if normalized == credentialModeLease {
		return errors.New("credentialMode \"lease\" n'est pas réconciliable par ce provider : utilisez la passerelle de jetons MSI")
	}
	return nil
}

func (p *simpleProvider) plan(name string) (catalog.Plan, bool) {
	for _, pl := range p.plans {
		if pl.Name == name {
			return pl, true
		}
	}
	return catalog.Plan{}, false
}

// permanentError marks a deterministic failure that must not be retried by
// retryTransient (for example invalid SQL credentials).
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// execInResource runs a typed internal admin command inside the resource
// container when the runtime exposes the optional Exec capability.
func retryTransient(ctx context.Context, fn func() error) error {
	var err error
	delay := 200 * time.Millisecond
	for attempt := 0; attempt < 45; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		var permanent permanentError
		if errors.As(err, &permanent) {
			return permanent.err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		if delay < 500*time.Millisecond {
			delay += 100 * time.Millisecond
		}
	}
	return err
}

func (p *simpleProvider) execInResource(ctx context.Context, r domain.Resource, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	ex, ok := p.rt.(cloudruntime.Execer)
	if !ok {
		return nil, fmt.Errorf("exec non supporté par le runtime pour %s/%s", p.typ.Provider, p.typ.Kind)
	}
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return nil, errors.New("commande requise")
	}
	var out []byte
	if err := retryTransient(ctx, func() error {
		var err error
		out, err = ex.Exec(ctx, r.UID, command, env, stdin)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func revealVaultNamedSecret(ctx context.Context, sec *secrets.Service, r domain.Resource, vault domain.Resource, name string) (string, error) {
	if !vaultSecretNameRE.MatchString(name) {
		return "", fmt.Errorf("nom de secret invalide: %s", name)
	}
	ref := vault.SecretRefs[name]
	if ref == "" {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q", name, vault.Name)
	}
	plain, err := sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return "", fmt.Errorf("secret %q introuvable dans le KeyVault %q: %w", name, vault.Name, err)
	}
	return string(plain), nil
}

func storeGeneratedSecret(ctx context.Context, sec *secrets.Service, r domain.Resource, refs map[string]string, key string, value []byte) (string, error) {
	if ref := refs[key]; ref != "" {
		if _, err := sec.Rotate(ctx, r.TenantUID, ref, value); err == nil {
			return ref, nil
		}
	}
	ref := "secret://" + r.UID + "/" + key
	if _, err := sec.Put(ctx, r.TenantUID, r.UID, ref, value); err != nil {
		if plain, rerr := sec.Reveal(ctx, r.TenantUID, ref); rerr == nil {
			_ = plain
			if _, err2 := sec.Rotate(ctx, r.TenantUID, ref, value); err2 == nil {
				refs[key] = ref
				return ref, nil
			}
		}
		return "", err
	}
	refs[key] = ref
	return ref, nil
}

func (p *simpleProvider) findVaultResource(ctx context.Context, r domain.Resource, name string) (domain.Resource, error) {
	if p.st == nil {
		return domain.Resource{}, errors.New("store indisponible")
	}
	list, err := p.st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return domain.Resource{}, err
	}
	var matches []domain.Resource
	for _, x := range list {
		if x.Provider == "security" && x.Type == "keyvault" {
			if name == "" || x.Name == name {
				matches = append(matches, x)
			}
		}
	}
	if len(matches) == 0 {
		return domain.Resource{}, fmt.Errorf("KeyVault introuvable: %s", name)
	}
	if name == "" && len(matches) > 1 {
		return domain.Resource{}, errors.New("plusieurs KeyVault dans le projet : préciser spec.vault")
	}
	return matches[0], nil
}

func (p *simpleProvider) resolveSecret(ctx context.Context, r domain.Resource, name string) (ref, value string, err error) {
	if existing := r.SecretRefs[name]; existing != "" {
		plain, err := p.sec.Reveal(ctx, r.TenantUID, existing)
		if err != nil {
			return "", "", err
		}
		return existing, string(plain), nil
	}
	ref = "secret://" + r.UID + "/" + name
	val, err := password()
	if err != nil {
		return "", "", err
	}
	if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(val)); err != nil {
		if err == nil {
			return ref, val, nil
		}
		// concurrent create: reveal existing
		if plain, rerr := p.sec.Reveal(ctx, r.TenantUID, ref); rerr == nil {
			return ref, string(plain), nil
		}
		return "", "", err
	}
	return ref, val, nil
}

func (p *simpleProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	var cur, des map[string]any
	_ = json.Unmarshal(current.Spec, &cur)
	_ = json.Unmarshal(desired.Spec, &des)
	if jsonDiff(cur["storageGb"], des["storageGb"]) {
		return resources.UpdateDecision{Replace: true, Reason: "storage change"}, nil
	}
	// An explicit version change keeps the historical replacement contract,
	// but migrating a legacy pinned image to spec.release (which omits
	// version) is an in-place rollout with healthcheck/rollback.
	if cur["version"] != nil && des["version"] != nil && jsonDiff(cur["version"], des["version"]) {
		return resources.UpdateDecision{Replace: true, Reason: "version change"}, nil
	}
	if jsonDiff(cur["release"], des["release"]) || jsonDiff(cur["image"], des["image"]) {
		return resources.UpdateDecision{InPlace: true, Restart: true, Reason: "release or image change"}, nil
	}
	if current.Plan != desired.Plan {
		return resources.UpdateDecision{InPlace: true, Restart: true, Reason: "plan change"}, nil
	}
	return resources.UpdateDecision{InPlace: true}, nil
}
func jsonDiff(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) != string(y)
}

// Deprovision removes the runtime workload of the resource. Native providers
// with no runtime are a no-op. Data volumes are preserved by the runtime.
func (p *simpleProvider) Deprovision(ctx context.Context, r domain.Resource) error {
	if p.rt == nil {
		return nil
	}
	return p.rt.Delete(ctx, r.UID)
}

func (p *simpleProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return p.apply(ctx, op, r, false)
}

// applyNoRestart re-applies a resource during a secret rotation without
// restarting its unit, so the rotation scheduler can issue the single restart
// after the rotation is confirmed.
func (p *simpleProvider) applyNoRestart(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return p.apply(ctx, op, r, true)
}

func (p *simpleProvider) apply(ctx context.Context, op domain.Operation, r domain.Resource, noRestart bool) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	plan, ok := p.plan(r.Plan)
	if !ok {
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("plan inconnu: %s", r.Plan)
	}
	if p.validate != nil {
		if err := p.validate(r); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
	}
	if err := resources.RejectLiteralSecretValues(r.Spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	var common simpleCommonSpec
	if len(r.Spec) > 0 {
		if err := json.Unmarshal(r.Spec, &common); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("spec invalide: %w", err)
		}
	}
	if common.Version != nil && strings.TrimSpace(*common.Version) == "" {
		return domain.ResourceStatus{}, nil, nil, errors.New("version ne peut pas être vide")
	}
	releaseMeta := map[string]any{}
	if common.Release != nil {
		if strings.TrimSpace(common.Image) != "" {
			return domain.ResourceStatus{}, nil, nil, errors.New("spec.image et spec.release sont mutuellement exclusifs")
		}
		if p.typ.Provider != "web" || p.typ.Kind != "static" {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("release non supporté pour %s/%s", p.typ.Provider, p.typ.Kind)
		}
		rel, err := resolveWorkloadRelease(ctx, p.st, p.sec, p.stateDir, r, common.Release)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		common.Image = rel.ImageRef()
		releaseMeta = releaseOutputs(rel)
	}
	secretEnv := map[string]string{}
	// generatedEnv tracks the env-only secrets the provider itself injects
	// (generated credentials plus prepare() additions). It is validated against
	// the allowlist exactly once, before the runtime spec is built. User-declared
	// vault-referenced env secrets (spec.secrets[].env) are not part of this
	// policy: their names are the caller's choice, not a provider injection.
	generatedEnv := map[string]string{}
	refs := map[string]string{}
	for secretName, envName := range p.secretEnvNames {
		ref, val, err := p.resolveSecret(ctx, r, secretName)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs[secretName] = ref
		secretEnv[envName] = val
		generatedEnv[envName] = val
	}
	var files []cloudruntime.FileMount
	var secretBindings []cloudruntime.SecretBinding
	// Generated file-projected secrets become a SecretBinding (never a Podman
	// env secret). The image entrypoint reads the projected file through the
	// <NAME>_FILE variable; the binding carries the reference only, never the
	// value. reloadMode is file-reload by default; startup-only readers mark
	// Restart to keep a container restart on rotation.
	for secretName, decl := range p.secretFileNames {
		ref, _, err := p.resolveSecret(ctx, r, secretName)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		refs[secretName] = ref
		reloadMode := cloudruntime.ReloadFileReload
		if decl.Restart {
			reloadMode = cloudruntime.ReloadContainerRestart
		}
		secretBindings = append(secretBindings, cloudruntime.SecretBinding{
			Name: secretName, Ref: ref, Mode: 0o600, Path: decl.Path, ReloadMode: reloadMode,
		})
	}
	if len(common.Secrets) > 0 {
		vault, err := p.findVaultResource(ctx, r, common.Vault)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		for _, s := range common.Secrets {
			if !vaultSecretNameRE.MatchString(s.Name) {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de secret invalide: %s", s.Name)
			}
			ref := vault.SecretRefs[s.Name]
			if ref == "" {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %q introuvable dans le KeyVault %q", s.Name, vault.Name)
			}
			if s.Env != "" {
				plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
				secretEnv[s.Env] = string(plain)
			}
			if s.Path != "" {
				if !strings.HasPrefix(s.Path, "/") || strings.Contains(s.Path, "..") {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("chemin de secret invalide: %s", s.Path)
				}
				mode := s.Mode
				if mode == 0 {
					mode = 0o600
				}
				// File secrets are projected by the per-pod secret-sync
				// sidecar; the provider only emits the binding reference, never
				// the secret value. Projected files live under the read-only
				// /run/minicloud/secrets/<relative path> mount (the spec `path`
				// absolute prefix is normalized beneath that root).
				secretBindings = append(secretBindings, cloudruntime.SecretBinding{
					Name: s.Name, Ref: ref, Mode: mode,
					Path:       strings.TrimPrefix(s.Path, "/"),
					ReloadMode: "file-reload",
				})
			}
			if s.Env == "" && s.Path == "" {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %s: env ou path requis", s.Name)
			}
		}
	}
	if len(common.Files) > 0 && p.typ.Provider == "web" && p.typ.Kind == "static" {
		webFiles, err := parseWebFiles(common.Files)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		files = append(files, webFiles...)
	}
	if len(common.ServiceConnectors) > 0 {
		raw, err := resolveServiceConnectors(ctx, p.st, r, common.ServiceConnectors)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		files = append(files, cloudruntime.FileMount{Path: "/run/minicloud/service-connectors.json", Content: string(raw), Mode: 0o644})
	}
	imagePullAuth := ""
	if strings.TrimSpace(common.ImagePullSecret) != "" {
		auth, err := resolveImagePullSecret(ctx, p.st, p.sec, r, common.Vault, common.ImagePullSecret)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		imagePullAuth = auth
	}
	env := map[string]string{}
	if p.env != nil {
		for k, v := range p.env(r) {
			env[k] = v
		}
	}
	tenantRef := r.Tenant
	if tenantRef == "" {
		tenantRef = r.TenantUID
	}
	projectRef := r.Project
	if projectRef == "" {
		projectRef = r.ProjectUID
	}
	internalDomain := providerInternalDomain(p.stateDir)
	if strings.TrimSpace(env["MINICLOUD_INTERNAL_HOST"]) == "" {
		epHost := serviceendpoint.Build(tenantRef, projectRef, r.Name, internalDomain, 0, 0, "127.0.0.1")
		env["MINICLOUD_INTERNAL_HOST"] = epHost.InternalHost
	}
	// Point each generated file-projected secret at its projected file under the
	// read-only projection mount. This is a path, never a secret value.
	for _, decl := range p.secretFileNames {
		env[decl.Env] = cloudruntime.SecretProjectionMount + "/" + decl.Path
	}
	var preparedOutputs map[string]any
	if p.prepare != nil {
		priorEnv := make(map[string]struct{}, len(secretEnv))
		for k := range secretEnv {
			priorEnv[k] = struct{}{}
		}
		var prepErr error
		preparedOutputs, prepErr = p.prepare(ctx, r, env, secretEnv, &files, &secretBindings, refs)
		if prepErr != nil {
			return domain.ResourceStatus{}, nil, nil, prepErr
		}
		// Any env secret added by prepare() is a provider-injected secret and
		// therefore part of the allowlist surface.
		for k, v := range secretEnv {
			if _, ok := priorEnv[k]; !ok {
				generatedEnv[k] = v
			}
		}
	}
	image := common.Image
	if image == "" && p.imageFn != nil {
		image = p.imageFn(r)
	}
	if image == "" {
		image = p.image
	}
	if err := cloudruntime.ValidateImageRef(image); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	image, imagePullAuth = workloadRegistryAuth(p.stateDir, r, image, imagePullAuth)
	command, args := p.command, p.args
	if p.commandFn != nil {
		command = p.commandFn(r)
	}
	if p.argsFn != nil {
		args = p.argsFn(r)
	}
	portSpec := p.port
	if p.portFn != nil {
		portSpec = p.portFn(r)
	}
	if image == "" {
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("image requise dans la spec")
	}
	if portSpec.Name == "" {
		portSpec.Name = "service"
	}
	portSpecs := []cloudruntime.Port{portSpec}
	if p.portsFn != nil {
		portSpecs = p.portsFn(r)
		if len(portSpecs) == 0 {
			return domain.ResourceStatus{}, nil, nil, errors.New("au moins un port est requis")
		}
		for i := range portSpecs {
			if portSpecs[i].Name == "" {
				portSpecs[i].Name = fmt.Sprintf("port%d", i+1)
			}
		}
	}
	nativeTLS := false
	if p.stateDir != "" && (p.typ.Kind == "postgresql" || p.typ.Kind == "mysql" || p.typ.Kind == "mariadb") {
		var tlsMounts []cloudruntime.FileMount
		var tlsArgs []string
		var tlsErr error
		if p.typ.Kind == "postgresql" {
			tlsMounts, tlsArgs, tlsErr = postgresProviderTLS(p.stateDir, r.UID, env["MINICLOUD_INTERNAL_HOST"])
		} else {
			tlsMounts, tlsArgs, tlsErr = mysqlProviderTLS(p.stateDir, r.UID, env["MINICLOUD_INTERNAL_HOST"])
		}
		if tlsErr != nil {
			return domain.ResourceStatus{}, nil, nil, tlsErr
		}
		files = append(files, tlsMounts...)
		args = append(args, tlsArgs...)
		nativeTLS = true
	}
	var sidecars []cloudruntime.Sidecar
	if p.sidecars != nil {
		var scErr error
		sidecars, scErr = p.sidecars(ctx, r, env, secretEnv, refs)
		if scErr != nil {
			return domain.ResourceStatus{}, nil, nil, scErr
		}
	}
	var bridges []cloudruntime.TCPTLSBridge
	if p.bridges != nil {
		var brErr error
		bridges, brErr = p.bridges(ctx, r, env, secretEnv, refs)
		if brErr != nil {
			return domain.ResourceStatus{}, nil, nil, brErr
		}
	}
	volumes := append([]cloudruntime.Volume(nil), p.volumes...)
	if len(volumes) == 0 {
		volumes = []cloudruntime.Volume{p.volume}
	}
	// Enforce the env-only allowlist on the secrets the provider injects before
	// the runtime spec is built. This runs once per apply and never inspects
	// secret values.
	if err := ValidateSecretEnvPolicy(p.typ.Provider, p.typ.Kind, generatedEnv); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	// Sidecar SecretEnv is a distinct injection surface (the main-container
	// policy above does not cover it); enforce its own allowlist so a new
	// provider sidecar env secret cannot slip through unnoticed.
	for _, sc := range sidecars {
		if err := ValidateSidecarSecretEnvPolicy(p.typ.Provider, p.typ.Kind, sc.Name, sc.SecretEnv); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
	}
	// Populate the secret-sync projection identity and endpoints whenever the
	// resource declares projected file bindings (top-level or sidecar). The
	// projection carries only endpoints, an identity reference and cert paths,
	// never a secret value.
	var secretProjection *cloudruntime.SecretProjection
	if len(secretBindings) > 0 || hasSidecarBindings(sidecars) {
		proj, err := ensureProjectionIdentity(ctx, p.st, p.stateDir, r, bindingRefs(secretBindings, sidecars))
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		secretProjection = &proj
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: r.UID, Name: r.Name,
		Tenant: r.Tenant, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ServiceType: "paas", Service: r.Type, Instance: r.Name,
		Image: image, Command: command, Args: args, Env: env, SecretEnv: secretEnv, Files: files, SecretBindings: secretBindings,
		ImagePullAuth: imagePullAuth, SecretProjection: secretProjection,
		User: p.user, Ports: portSpecs, Volumes: volumes, Sidecars: sidecars, TCPTLSBridges: bridges,
		Capabilities: append([]string(nil), p.capabilities...), CPUMillicores: plan.CPUMillicores,
		MemoryMB: plan.MemoryMB, NativeTLS: nativeTLS, HostNetwork: p.hostNetwork, HostLoopback: p.hostLoopback || secretProjection != nil,
		NoRestart: noRestart,
	}
	obs, err := p.rt.Ensure(ctx, spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	hostPort := obs.HostPorts[portSpec.Name]
	if common.Release != nil {
		if probeErr := probeWorkloadHTTP(p.stateDir, hostPort, "/"); probeErr != nil {
			prev := previousHealthyImage(r, image)
			if prev != "" {
				oldSpec := spec
				oldSpec.Image = prev
				if restoreObs, restoreErr := p.rt.Ensure(ctx, oldSpec); restoreErr == nil {
					_ = probeWorkloadHTTP(p.stateDir, restoreObs.HostPorts[portSpec.Name], "/")
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("rollout healthcheck %s: %w; rolled back to %s", image, probeErr, prev)
				}
			}
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("rollout healthcheck %s: %w", image, probeErr)
		}
	}
	outputs := map[string]any{"host": "127.0.0.1", "port": hostPort}
	ep := serviceendpoint.Build(tenantRef, projectRef, r.Name, internalDomain, hostPort, hostPort, "127.0.0.1")
	outputs["internalHost"] = ep.InternalHost
	outputs["internalPort"] = ep.InternalPort
	outputs["internalUrl"] = ep.InternalURL
	if p.extra != nil {
		for k, v := range p.extra(r) {
			outputs[k] = v
		}
	}
	for k, v := range preparedOutputs {
		outputs[k] = v
	}
	for k, v := range releaseMeta {
		outputs[k] = v
	}
	if previous, _ := r.Outputs["lastHealthyImage"].(string); strings.TrimSpace(previous) != "" && previous != image {
		outputs["previousImage"] = previous
	}
	outputs["lastHealthyImage"] = image
	if p.portOutputFn != nil {
		for k, v := range p.portOutputFn(r, obs.HostPorts) {
			outputs[k] = v
		}
	}
	if nativeTLS && p.typ.Provider != "sql" {
		startNativeTLSReload(p.stateDir, r, p.sec, p.typ.Kind, outputs, refs, nil)
	}
	status := domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy", Usage: map[string]float64{"cpuMillicores": float64(plan.CPUMillicores), "memoryMb": float64(plan.MemoryMB), "storageGb": float64(plan.StorageGB)}}
	return status, outputs, refs, nil
}

func schema(props map[string]any) json.RawMessage {
	if props == nil {
		props = map[string]any{}
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "properties": props})
	return raw
}

func (p *simpleProvider) Action(ctx context.Context, op domain.Operation, r domain.Resource, action string) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return p.ActionWithParams(ctx, op, r, action, nil)
}

func (p *simpleProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "check-release") {
		var common simpleCommonSpec
		if len(r.Spec) > 0 {
			if err := json.Unmarshal(r.Spec, &common); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("spec invalide: %w", err)
			}
		}
		if common.Release == nil {
			return domain.ResourceStatus{}, nil, nil, errors.New("check-release requiert spec.release")
		}
		rel, err := resolveWorkloadRelease(ctx, p.st, p.sec, p.stateDir, r, common.Release)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if current, _ := r.Outputs["lastHealthyImage"].(string); current == normalizeInternalRegistryImage(p.stateDir, rel.ImageRef()) {
			outputs := map[string]any{}
			for k, v := range r.Outputs {
				outputs[k] = v
			}
			for k, v := range releaseOutputs(rel) {
				outputs[k] = v
			}
			return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
		}
		return p.Apply(ctx, op, r)
	}
	switch strings.ToLower(action) {
	case "restart":
		return p.Apply(ctx, op, r)
	case "rotate-secret":
		name, _ := params["name"].(string)
		// Classify the restart decision from the secret(s) actually rotated,
		// not the provider's static secret maps: rotating a file-reload secret
		// must not force a restart just because the provider also carries an
		// env-only secret elsewhere. The reconcile path (no name) classifies
		// the full set.
		envOnly := false
		var projected []cloudruntime.SecretBinding
		var common simpleCommonSpec
		if len(r.Spec) > 0 {
			if err := json.Unmarshal(r.Spec, &common); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("spec invalide: %w", err)
			}
		}
		if name != "" {
			// Named rotation: classify only the requested generated secret.
			if _, isEnv := p.secretEnvNames[name]; isEnv {
				envOnly = true
			} else if decl, isFile := p.secretFileNames[name]; isFile {
				mode := cloudruntime.ReloadFileReload
				if decl.Restart {
					mode = cloudruntime.ReloadContainerRestart
				}
				projected = append(projected, cloudruntime.SecretBinding{Name: name, Path: decl.Path, ReloadMode: mode})
			}
		} else {
			envOnly = len(p.secretEnvNames) > 0
			for _, s := range common.Secrets {
				if s.Env != "" {
					envOnly = true
				}
				if s.Path != "" {
					projected = append(projected, cloudruntime.SecretBinding{Name: s.Name, ReloadMode: cloudruntime.ReloadFileReload})
				}
			}
			// Generated file-projected secrets contribute their own reload mode
			// to the restart decision (file-reload by default, container-restart
			// for startup-only readers).
			for secretName, decl := range p.secretFileNames {
				mode := cloudruntime.ReloadFileReload
				if decl.Restart {
					mode = cloudruntime.ReloadContainerRestart
				}
				projected = append(projected, cloudruntime.SecretBinding{Name: secretName, Path: decl.Path, ReloadMode: mode})
			}
		}
		restartRequired := cloudruntime.RestartRequired(projected, envOnly)
		// Rotate the requested generated secret (or every generated secret when
		// no name is supplied, the reconcile path). Vault-referenced secrets are
		// rotated by the KeyVault action itself; here we only regenerate the
		// resource's own generated secrets and re-read vault values on apply.
		var rotatedName string
		rotate := func(secretName string) error {
			val, err := password()
			if err != nil {
				return err
			}
			ref := r.SecretRefs[secretName]
			if ref == "" {
				ref = "secret://" + r.UID + "/" + secretName
				if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(val)); err != nil {
					return err
				}
			} else if _, err := p.sec.Rotate(ctx, r.TenantUID, ref, []byte(val)); err != nil {
				return err
			}
			rotatedName = secretName
			return nil
		}
		if name != "" {
			if _, envSecret := p.secretEnvNames[name]; !envSecret {
				if _, fileSecret := p.secretFileNames[name]; !fileSecret {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret de rotation inconnu: %s", name)
				}
			}
			if err := rotate(name); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		} else {
			for secretName := range p.secretEnvNames {
				if err := rotate(secretName); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
			for secretName := range p.secretFileNames {
				if err := rotate(secretName); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
		}
		// Re-apply with the restart decision. Env-only rotations write the new
		// Podman secret without restarting; the control plane issues the single
		// restart after the rotation is confirmed. file-reload-only resources
		// are picked up by the sidecar and never re-applied/restarted.
		//
		// For container-restart *file* bindings the restart is issued here
		// before the new version is confirmed projected; correctness relies on
		// the restart re-running the blocking `secret-sync --once` ExecStartPre,
		// which re-syncs the projected files before the application restarts.
		if restartRequired {
			status, outputs, refs, err := p.applyNoRestart(ctx, op, r)
			if err != nil {
				return status, outputs, refs, err
			}
			outputs[resources.RotationRestartKey] = true
			outputs[resources.RotationSecretKey] = rotatedName
			return status, outputs, refs, nil
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "backup":
		bm, ok := p.rt.(cloudruntime.BackupManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("backup non supporté par le runtime")
		}
		path, err := bm.Backup(ctx, r.UID)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		outputs["lastBackup"] = path
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "restore":
		bm, ok := p.rt.(cloudruntime.BackupManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("restore non supporté par le runtime")
		}
		if backupPath, _ := params["backupPath"].(string); backupPath != "" {
			bam, ok := p.rt.(cloudruntime.BackupArtifactManager)
			if !ok {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("restore par chemin non supporté par le runtime")
			}
			if err := bam.RestoreBackup(ctx, r.UID, backupPath); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		} else if err := bm.Restore(ctx, r.UID); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		status, outputs, refs, err := p.Apply(ctx, op, r)
		if err != nil {
			return status, outputs, refs, err
		}
		if path, ok := r.Outputs["lastBackup"]; ok {
			outputs["lastBackup"] = path
		}
		return status, outputs, refs, nil
	case "delete-backup":
		bam, ok := p.rt.(cloudruntime.BackupArtifactManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("delete-backup non supporté par le runtime")
		}
		backupPath, _ := params["backupPath"].(string)
		if backupPath == "" {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("backupPath requis pour delete-backup")
		}
		if err := bam.DeleteBackup(ctx, r.UID, backupPath); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour %s/%s: %s", p.typ.Provider, p.typ.Kind, action)
	}
}

func (p *simpleProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	obs, err := p.rt.Observe(ctx, r.UID)
	if err != nil {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, err
	}
	if !obs.Running {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, nil
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: r.Generation, Health: "Healthy"}, nil
}

func providerInternalDomain(stateDir string) string {
	domain := strings.TrimSpace(os.Getenv("MINICLOUD_INTERNAL_DOMAIN"))
	if raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json")); err == nil {
		var cfg struct {
			InternalDomain string `json:"internalDomain"`
		}
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.InternalDomain) != "" {
			domain = strings.TrimSpace(cfg.InternalDomain)
		}
	}
	if domain == "" {
		domain = "home.lab"
	}
	return domain
}

// providerPublicURL returns the control-plane public URL recorded in
// bootstrap.json, used by providers to build the token and projection read
// endpoints for the secret-sync sidecar. It falls back to a local placeholder
// when the state directory is absent (unit tests).
func providerPublicURL(stateDir string) string {
	if raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json")); err == nil {
		var cfg struct {
			PublicURL string `json:"publicUrl"`
		}
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.PublicURL) != "" {
			return strings.TrimSpace(cfg.PublicURL)
		}
	}
	return "https://localhost"
}

// ensureProjectionIdentity populates the secret-sync projection identity and
// endpoints for a resource with file bindings.
func ensureProjectionIdentity(ctx context.Context, st *store.Store, stateDir string, r domain.Resource, refs []string) (cloudruntime.SecretProjection, error) {
	return projection.EnsureIdentity(ctx, projection.Config{
		Store:        st,
		StateDir:     stateDir,
		PublicURL:    providerPublicURL(stateDir),
		TenantUID:    r.TenantUID,
		ResourceUID:  r.UID,
		ResourceName: r.Name,
		AllowedRefs:  refs,
	})
}

// hasSidecarBindings reports whether any sidecar declares a projected secret
// binding.
func hasSidecarBindings(sidecars []cloudruntime.Sidecar) bool {
	for _, sc := range sidecars {
		if len(sc.SecretBindings) > 0 {
			return true
		}
	}
	return false
}

// bindingRefs returns the versionless secret refs of a resource's top-level and
// sidecar projected bindings, in a stable order, for the projection allowlist.
func bindingRefs(bindings []cloudruntime.SecretBinding, sidecars []cloudruntime.Sidecar) []string {
	seen := map[string]bool{}
	var refs []string
	add := func(ref string) {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			return
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	for _, b := range bindings {
		add(b.Ref)
	}
	for _, sc := range sidecars {
		for _, b := range sc.SecretBindings {
			add(b.Ref)
		}
	}
	return refs
}

func providerTLSMaterial(stateDir, resourceUID string, extraHosts ...string) (issued pki.IssuedCertificate, caRaw []byte, trustPath string, err error) {
	m, err := pki.NewManager(stateDir)
	if err != nil {
		return issued, nil, "", err
	}
	if err := m.Ensure(); err != nil {
		return issued, nil, "", err
	}
	req := pki.ServerLeafRequest(resourceUID, providerInternalDomain(stateDir))
	for _, raw := range extraHosts {
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if host == "" {
			continue
		}
		seen := false
		for _, existing := range req.DNSNames {
			if strings.EqualFold(existing, host) {
				seen = true
				break
			}
		}
		if !seen {
			req.DNSNames = append(req.DNSNames, host)
		}
	}
	issued, _, _, err = m.EnsureLeaf("tls-"+resourceUID, req, time.Time{})
	if err != nil {
		return issued, nil, "", err
	}
	caRaw, err = m.TrustBundlePEM()
	if err != nil {
		return issued, nil, "", err
	}
	return issued, caRaw, m.TrustBundlePath(), nil
}

func providerForgejoHTTPClient(stateDir string, outputs map[string]any, timeout time.Duration) *http.Client {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if strings.TrimSpace(stateDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(stateDir, "pki", "trust-bundle.pem")); err == nil {
			_ = pool.AppendCertsFromPEM(raw)
		}
	}
	serverName, _ := outputs["internalHost"].(string)
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: strings.TrimSpace(serverName),
		}},
	}
}

func providerHTTPClient(stateDir string, timeout time.Duration) *http.Client {
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	if strings.TrimSpace(stateDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(stateDir, "pki", "trust-bundle.pem")); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(raw) {
				transport.TLSClientConfig.RootCAs = pool
			}
		}
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

func postgresProviderTLS(stateDir, resourceUID string, extraHosts ...string) ([]cloudruntime.FileMount, []string, error) {
	issued, caRaw, _, err := providerTLSMaterial(stateDir, resourceUID, extraHosts...)
	if err != nil {
		return nil, nil, err
	}
	hba := "# MiniCloud PostgreSQL: TLS-only TCP connections.\n" +
		"local all all trust\n" +
		"hostssl all all 127.0.0.1/32 scram-sha-256\n" +
		"hostssl all all ::1/128 scram-sha-256\n" +
		// Rootless Podman pasta forwarding can present the host LAN address
		// as the source even though the published listener is loopback-only.
		"hostssl all all all scram-sha-256\n" +
		"hostnossl all all all reject\n"
	mounts := []cloudruntime.FileMount{
		{Path: "/etc/minicloud/pg/tls/fullchain.pem", Content: string(issued.FullChainPEM), Mode: 0o644},
		{Path: "/etc/minicloud/pg/tls/key.pem", Content: string(issued.PrivateKeyPEM), Mode: 0o600},
		{Path: "/etc/minicloud/pg/tls/ca.crt", Content: string(caRaw), Mode: 0o644},
		{Path: "/etc/minicloud/pg/pg_hba.conf", Content: hba, Mode: 0o644},
	}
	args := []string{
		"-c", "ssl=on",
		"-c", "ssl_cert_file=/etc/minicloud/pg/tls/fullchain.pem",
		"-c", "ssl_key_file=/etc/minicloud/pg/tls/key.pem",
		"-c", "ssl_ca_file=/etc/minicloud/pg/tls/ca.crt",
		"-c", "hba_file=/etc/minicloud/pg/pg_hba.conf",
	}
	return mounts, args, nil
}

func mysqlProviderTLS(stateDir, resourceUID string, extraHosts ...string) ([]cloudruntime.FileMount, []string, error) {
	issued, caRaw, _, err := providerTLSMaterial(stateDir, resourceUID, extraHosts...)
	if err != nil {
		return nil, nil, err
	}
	mounts := []cloudruntime.FileMount{
		{Path: "/etc/minicloud/mysql/tls/fullchain.pem", Content: string(issued.FullChainPEM), Mode: 0o644},
		{Path: "/etc/minicloud/mysql/tls/key.pem", Content: string(issued.PrivateKeyPEM), Mode: 0o600},
		{Path: "/etc/minicloud/mysql/tls/ca.crt", Content: string(caRaw), Mode: 0o644},
	}
	args := []string{
		"--ssl-ca=/etc/minicloud/mysql/tls/ca.crt",
		"--ssl-cert=/etc/minicloud/mysql/tls/fullchain.pem",
		"--ssl-key=/etc/minicloud/mysql/tls/key.pem",
		"--require-secure-transport=ON",
	}
	return mounts, args, nil
}

var (
	nativeTLSReloadInterval = 2 * time.Second
	nativeTLSReloadMu       sync.Mutex
	nativeTLSReloadCancel   = map[string]context.CancelFunc{}
)

func nativeTLSLeafPaths(stateDir, resourceUID string) ([]string, error) {
	m, err := pki.NewManager(stateDir)
	if err != nil {
		return nil, err
	}
	dir, err := m.LeafPath("tls-" + resourceUID)
	if err != nil {
		return nil, err
	}
	paths := []string{
		filepath.Join(dir, "fullchain.pem"),
		filepath.Join(dir, "key.pem"),
		filepath.Join(dir, "ca.crt"),
	}
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err == nil {
		paths = append(paths, filepath.Join(dir, "meta.json"))
	}
	return paths, nil
}

func pollNativeTLSReload(ctx context.Context, rl *certreload.Reloader, paths []string, reload func(context.Context) error) ([]string, error) {
	changed, err := rl.Poll(ctx, paths, nil)
	if err != nil || len(changed) == 0 {
		return changed, err
	}
	if reload != nil {
		if err := reload(ctx); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

func stopNativeTLSReload(stateDir, resourceUID string) {
	key := stateDir + "\x00" + resourceUID
	nativeTLSReloadMu.Lock()
	cancel := nativeTLSReloadCancel[key]
	delete(nativeTLSReloadCancel, key)
	nativeTLSReloadMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func stopAllNativeTLSReloads() {
	nativeTLSReloadMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(nativeTLSReloadCancel))
	for k, c := range nativeTLSReloadCancel {
		delete(nativeTLSReloadCancel, k)
		cancels = append(cancels, c)
	}
	nativeTLSReloadMu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func startNativeTLSReload(stateDir string, r domain.Resource, sec *secrets.Service, engine string, outputs map[string]any, refs map[string]string, factory sqlAdminFactory) {
	if strings.TrimSpace(stateDir) == "" || sec == nil {
		return
	}
	paths, err := nativeTLSLeafPaths(stateDir, r.UID)
	if err != nil || len(paths) == 0 {
		return
	}
	hostPort := sqlPort(outputs["port"])
	adminRef := refs["password"]
	if hostPort <= 0 || adminRef == "" || r.UID == "" {
		return
	}
	adminUser, _ := outputs["username"].(string)
	if adminUser == "" {
		if engine == "mysql" || engine == "mariadb" {
			adminUser = "root"
		} else {
			adminUser = "app"
		}
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(hostPort))
	rootCert := filepath.Join(stateDir, "pki", "trust-bundle.pem")
	if factory == nil {
		root := rootCert
		factory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
			return openSQLAdminWithRoot(ctx, engine, addr, user, password, root)
		}
	}
	tenantUID := r.TenantUID
	reload := func(ctx context.Context) error {
		password, err := sec.Reveal(ctx, tenantUID, adminRef)
		if err != nil {
			return fmt.Errorf("secret administrateur SQL introuvable: %w", err)
		}
		return reloadNativeSQLTLS(ctx, factory, engine, addr, adminUser, string(password), rootCert)
	}
	key := stateDir + "\x00" + r.UID
	nativeTLSReloadMu.Lock()
	if old := nativeTLSReloadCancel[key]; old != nil {
		old()
	}
	ctx, cancel := context.WithCancel(context.Background())
	nativeTLSReloadCancel[key] = cancel
	nativeTLSReloadMu.Unlock()
	rl := certreload.New()
	_, _ = rl.Poll(ctx, paths, nil)
	go func() {
		interval := nativeTLSReloadInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				changed, err := pollNativeTLSReload(ctx, rl, paths, reload)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						return
					}
					log.Printf("certreload: %s (%s): %v", r.UID, engine, err)
				} else if len(changed) > 0 {
					log.Printf("certreload: %s (%s): certificats rechargés", r.UID, engine)
				}
			}
		}
	}()
}
