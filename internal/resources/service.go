package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/directorysync"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

var ErrReplacementRequired = errors.New("replacement required")
var ErrLocked = errors.New("resource locked")
var ErrPreconditionFailed = errors.New("precondition failed")
var ErrPermissionDenied = errors.New("permission denied")
var ErrHostConflict = errors.New("host already in use")

// Reserved rotation metadata keys returned by a provider's rotate-secret action
// in its outputs map. They carry only non-secret metadata (a bool, a name and a
// version string), are consumed by the action layer to drive the rotation
// scheduler, and are removed before outputs are persisted so they never leak
// into resource outputs.
const (
	// RotationRestartKey is a bool: true when the rotation requires a single
	// container restart.
	RotationRestartKey = "rotationRestart"
	// RotationSecretKey is the rotated secret name (non-secret).
	RotationSecretKey = "rotationSecret"
)

// ConfirmRotationFunc confirms a secret rotation and issues the single container
// restart. It is supplied by the control plane (the server rotation scheduler);
// nil in tests and in control planes that do not enable restart coordination.
type ConfirmRotationFunc func(ctx context.Context, resourceUID, secretName, version string) error

var resourceHostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func normalizeResourceHost(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if host == "" {
		return "", nil
	}
	if strings.ContainsAny(host, " \t\r\n/\\@:") || len(host) > 253 || !resourceHostRE.MatchString(host) {
		return "", fmt.Errorf("nom d'hôte invalide: %q", raw)
	}
	return host, nil
}

func (s *Service) validateResourceHost(ctx context.Context, desired domain.Resource) error {
	var spec struct {
		Exposure    string          `json:"exposure"`
		Host        string          `json:"host"`
		ConsoleHost string          `json:"consoleHost"`
		Domain      string          `json:"domain"`
		Edge        json.RawMessage `json:"edge"`
	}
	if len(desired.Spec) > 0 {
		if err := json.Unmarshal(desired.Spec, &spec); err != nil {
			return fmt.Errorf("spec invalide: %w", err)
		}
	}
	host, err := normalizeResourceHost(spec.Host)
	if err != nil {
		return err
	}
	consoleHost, err := normalizeResourceHost(spec.ConsoleHost)
	if err != nil {
		return fmt.Errorf("consoleHost invalide: %w", err)
	}
	public := strings.EqualFold(strings.TrimSpace(spec.Exposure), "public")
	if consoleHost != "" {
		isBroker := strings.EqualFold(strings.TrimSpace(desired.Provider), "messaging") &&
			(strings.EqualFold(strings.TrimSpace(desired.Type), "broker") ||
				strings.EqualFold(strings.TrimSpace(desired.Type), "eventbroker") ||
				strings.EqualFold(strings.TrimSpace(desired.Type), "artemis"))
		if !isBroker {
			return errors.New("consoleHost réservé aux ressources messaging/broker")
		}
		if !public {
			return errors.New("consoleHost requiert exposure public")
		}
		if consoleHost == host {
			return errors.New("consoleHost doit être distinct de host")
		}
	}
	s.edgePolicyMu.RLock()
	edgeEnabled := s.edgePolicyEnabled
	platformHost := s.edgePlatformHost
	internalDomain := s.edgeInternalDomain
	allowPlatformOverlap := s.edgeAllowPlatformDomainOverlap
	s.edgePolicyMu.RUnlock()
	if edgeEnabled && public && host == "" {
		return errors.New("hôte requis pour une ressource publique")
	}
	if s.store == nil {
		return nil
	}
	items, err := s.store.ListResources(ctx, "", "", "")
	if err != nil {
		return err
	}
	desiredHosts := make([]string, 0, 2)
	if host != "" {
		desiredHosts = append(desiredHosts, host)
	}
	if consoleHost != "" {
		desiredHosts = append(desiredHosts, consoleHost)
	}
	if len(desiredHosts) > 0 {
		for _, item := range items {
			if item.UID == desired.UID || len(item.Spec) == 0 {
				continue
			}
			var other struct {
				Host        string `json:"host"`
				ConsoleHost string `json:"consoleHost"`
			}
			_ = json.Unmarshal(item.Spec, &other)
			otherHost, hostErr := normalizeResourceHost(other.Host)
			otherConsole, consoleErr := normalizeResourceHost(other.ConsoleHost)
			for _, candidate := range desiredHosts {
				if (hostErr == nil && otherHost == candidate) || (consoleErr == nil && otherConsole == candidate) {
					return fmt.Errorf("%w: %s", ErrHostConflict, candidate)
				}
			}
		}
	}
	if !edgeEnabled {
		return nil
	}
	if public {
		if err := edge.ValidateEdgeOverride(spec.Edge); err != nil {
			return fmt.Errorf("spec edge invalide: %w", err)
		}
		for _, publicHost := range desiredHosts {
			if edge.IsReservedEdgeDomain(publicHost, platformHost, internalDomain) {
				return fmt.Errorf("hôte réservé à la plateforme: %s", publicHost)
			}
			owned := false
			otherTenant := false
			for _, item := range items {
				if item.Provider != "network" || item.Type != "dns-zone" {
					continue
				}
				domain := dnsZoneDomain(item)
				if domain == "" || !resourceHostWithin(publicHost, domain) {
					continue
				}
				if item.TenantUID == desired.TenantUID {
					owned = true
				} else {
					otherTenant = true
				}
			}
			if otherTenant {
				return fmt.Errorf("domaine revendiqué par plusieurs tenants: %s", publicHost)
			}
			if !owned {
				return fmt.Errorf("domaine non possédé par le tenant %s: %s", desired.TenantUID, publicHost)
			}
		}
	}
	if desired.Provider == "network" && desired.Type == "dns-zone" {
		domain, derr := normalizeResourceHost(spec.Domain)
		if derr != nil {
			return derr
		}
		if domain == "" {
			return errors.New("domaine DNS requis")
		}
		if (!allowPlatformOverlap && edge.OverlapsDomain(domain, platformHost)) || edge.OverlapsDomain(domain, internalDomain) {
			return fmt.Errorf("domaine réservé à la plateforme: %s", domain)
		}
		for _, item := range items {
			if item.UID == desired.UID || item.Provider != "network" || item.Type != "dns-zone" || item.TenantUID == desired.TenantUID {
				continue
			}
			other := dnsZoneDomain(item)
			if other == "" {
				continue
			}
			if resourceHostWithin(domain, other) || resourceHostWithin(other, domain) {
				return fmt.Errorf("domaine déjà revendiqué par un autre tenant: %s", domain)
			}
		}
	}
	return nil
}

// EnableEdgePolicy activates admission checks for public hosts, tenant domain
// ownership, platform host reservation and cross-tenant DNS zone claims.
func (s *Service) EnableEdgePolicy(platformHost, internalDomain string) {
	if s == nil {
		return
	}
	s.edgePolicyMu.Lock()
	s.edgePolicyEnabled = true
	s.edgePlatformHost = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(platformHost)), ".")
	s.edgeInternalDomain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(internalDomain)), ".")
	s.edgePolicyMu.Unlock()
}

// AllowPlatformDomainOverlap lets an administrator explicitly declare a DNS
// zone that is a parent/child of the platform hostname (for example the
// homelab domain ar-philipot.fr containing minicloud.ar-philipot.fr). The
// platform hostname and its subdomains remain reserved for public resources.
func (s *Service) AllowPlatformDomainOverlap(allow bool) {
	if s == nil {
		return
	}
	s.edgePolicyMu.Lock()
	s.edgeAllowPlatformDomainOverlap = allow
	s.edgePolicyMu.Unlock()
}

func dnsZoneDomain(item domain.Resource) string {
	var spec struct {
		Domain string `json:"domain"`
	}
	_ = json.Unmarshal(item.Spec, &spec)
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(spec.Domain)), ".")
}

func resourceHostWithin(host, domain string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

type UpdateDecision struct {
	InPlace, Restart, Replace bool
	Reason                    string
}
type Provider interface {
	PlanUpdate(current, desired domain.Resource) (UpdateDecision, error)
	Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error)
}

type Actioner interface {
	Action(ctx context.Context, op domain.Operation, r domain.Resource, action string) (domain.ResourceStatus, map[string]any, map[string]string, error)
}

type ParamActioner interface {
	ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error)
}

type Observer interface {
	Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error)
}

// Deprovisioner removes the runtime workload associated with a resource before
// its control-plane record is deleted. It must preserve persistent data volumes.
type Deprovisioner interface {
	Deprovision(ctx context.Context, r domain.Resource) error
}

// DirectorySyncProvider is implemented by PaaS providers that can reconcile
// MiniCloud directory accounts into a dedicated resource instance.
type DirectorySyncProvider interface {
	SyncDirectory(ctx context.Context, r domain.Resource, desired directorysync.DesiredState) (directorysync.ApplyResult, error)
}

type DeletionHook func(context.Context, domain.Resource)

type Service struct {
	store         *store.Store
	catalog       *catalog.Registry
	ops           *operations.Manager
	audit         *audit.Logger
	quota         *quota.Service
	providers     map[string]Provider
	owner         string
	leaseTTL      time.Duration
	cleanupMu     sync.Mutex
	deletionHooks []DeletionHook
	actionLocks   sync.Map

	// sec enables the one-time legacy literal-secret migration before provider
	// Apply. It is nil in tests and control planes that never enable it; the
	// migration is skipped when nil.
	sec *secrets.Service

	// rotationConfirm coordinates the single container restart after a
	// rotate-secret action. It is set by the control plane and nil in tests.
	rotationConfirm ConfirmRotationFunc

	edgePolicyMu                   sync.RWMutex
	edgePolicyEnabled              bool
	edgePlatformHost               string
	edgeInternalDomain             string
	edgeAllowPlatformDomainOverlap bool
}

// SetSecretsService enables the legacy literal-secret migration by wiring the
// canonical secret service. It is nil-safe and idempotent.
func (s *Service) SetSecretsService(sec *secrets.Service) {
	if s == nil {
		return
	}
	s.sec = sec
}

// SetRotationConfirm wires the rotation confirmation callback used to issue the
// single container restart after a rotate-secret action. It is nil-safe.
func (s *Service) SetRotationConfirm(fn ConfirmRotationFunc) {
	if s == nil {
		return
	}
	s.rotationConfirm = fn
}

// AddDeletionHook registers a best-effort cleanup callback invoked after a
// resource control-plane record is deleted (for example to erase Key Vault
// snapshots and dependent secrets).
func (s *Service) AddDeletionHook(hook DeletionHook) {
	if s == nil || hook == nil {
		return
	}
	s.cleanupMu.Lock()
	s.deletionHooks = append(s.deletionHooks, hook)
	s.cleanupMu.Unlock()
}

func (s *Service) runDeletionHooks(ctx context.Context, r domain.Resource) {
	s.cleanupMu.Lock()
	hooks := append([]DeletionHook(nil), s.deletionHooks...)
	s.cleanupMu.Unlock()
	for _, hook := range hooks {
		hook(ctx, r)
	}
}

func NewService(st *store.Store, cat *catalog.Registry, ops *operations.Manager, al *audit.Logger, q *quota.Service) *Service {
	id, _ := domain.NewUID()
	return &Service{store: st, catalog: cat, ops: ops, audit: al, quota: q, providers: map[string]Provider{}, owner: "resources-" + id, leaseTTL: 15 * time.Minute}
}

func (s *Service) leaseDuration() time.Duration {
	if s.leaseTTL <= 0 {
		return 15 * time.Minute
	}
	return s.leaseTTL
}

func (s *Service) leaseContext(parent context.Context, opUID string) (context.Context, func()) {
	ttl := s.leaseDuration()
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		interval := ttl / 3
		if interval < time.Second {
			interval = time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ok, err := s.store.RenewOperationLease(context.Background(), opUID, s.owner, ttl, time.Time{})
				if err != nil || !ok {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() {
		cancel()
		<-done
	}
}
func (s *Service) RegisterProvider(provider, kind string, p Provider) {
	s.providers[provider+"/"+kind] = p
}

func (s *Service) Provider(provider, kind string) (Provider, bool) {
	p, ok := s.providers[provider+"/"+kind]
	return p, ok
}

// SyncDirectory invokes a provider's optional directory sync capability.
func (s *Service) SyncDirectory(ctx context.Context, r domain.Resource, desired directorysync.DesiredState) (directorysync.ApplyResult, error) {
	p, ok := s.Provider(r.Provider, r.Type)
	if !ok {
		return directorysync.ApplyResult{}, errors.New("provider introuvable")
	}
	syncer, ok := p.(DirectorySyncProvider)
	if !ok {
		return directorysync.ApplyResult{}, fmt.Errorf("provider %s/%s ne supporte pas la synchronisation annuaire", r.Provider, r.Type)
	}
	return syncer.SyncDirectory(ctx, r, desired)
}

// SupportsDirectorySync reports whether a provider/type exposes directory sync.
func (s *Service) SupportsDirectorySync(provider, kind string) bool {
	p, ok := s.Provider(provider, kind)
	if !ok {
		return false
	}
	_, ok = p.(DirectorySyncProvider)
	return ok
}

func (s *Service) checkLocks(ctx context.Context, r domain.Resource, write bool) error {
	for _, scope := range [][2]string{{string(domain.ScopeResource), r.UID}, {string(domain.ScopeResourceGroup), r.GroupUID}} {
		locks, err := s.store.ListLocksFor(ctx, scope[0], scope[1])
		if err != nil {
			return err
		}
		for _, l := range locks {
			if l.Kind == "CanNotDelete" || (write && l.Kind == "ReadOnly") {
				return ErrLocked
			}
		}
	}
	return nil
}

func (s *Service) Create(ctx context.Context, actor, tenant, project, group string, desired domain.Resource, idempotencyKey string) (domain.Resource, domain.Operation, error) {
	rt, err := s.catalog.Get(desired.Provider, desired.Type)
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if err := ValidateSpec(rt, desired.Spec); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if err := s.validateResourceHost(ctx, desired); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if desired.Plan == "" {
		desired.Plan = "small"
	}
	if _, ok := rt.Plan(desired.Plan); !ok {
		return domain.Resource{}, domain.Operation{}, errors.New("unknown plan")
	}
	if s.quota != nil {
		if err := s.quota.CheckResource(ctx, desired.ProjectUID, desired.Provider, desired.Type, desired.Plan, rt); err != nil {
			return domain.Resource{}, domain.Operation{}, err
		}
	}
	if desired.UID == "" {
		uid, err := domain.NewUID()
		if err != nil {
			return domain.Resource{}, domain.Operation{}, err
		}
		desired.UID = uid
	}
	if desired.ID == "" {
		tenantRef := strings.TrimSpace(desired.TenantUID)
		if tenantRef == "" {
			tenantRef = tenant
		}
		desired.ID = domain.CanonicalResourceID(tenantRef, project, group, desired.Provider, desired.Type, desired.Name)
	}
	desired.Tenant, desired.Project, desired.ResourceGroup = tenant, project, group
	if desired.SubscriptionUID == "" && s.store != nil {
		if proj, err := s.store.GetProject(ctx, desired.TenantUID, desired.ProjectUID); err == nil {
			desired.SubscriptionUID = proj.SubscriptionUID
			desired.Subscription = proj.Subscription
		}
	}
	desired.Generation = 1
	desired.ETag = "1"
	desired.APIVersion = "v1"
	if desired.Location == "" {
		desired.Location = "local"
	}
	if desired.Status.ProvisioningState == "" {
		desired.Status = domain.ResourceStatus{ProvisioningState: domain.ProvisioningCreating}
	}
	if err := s.store.CreateResource(ctx, desired); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	op, _, err := s.ops.Create(ctx, domain.Operation{TargetUID: desired.UID, TargetKind: "resource", TargetID: desired.ID, ProjectUID: desired.ProjectUID, Kind: "Create", Status: domain.OpPending, TargetGeneration: desired.Generation, Actor: actor, IdempotencyKey: idempotencyKey})
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	_ = s.audit.Record(ctx, domain.AuditEvent{TenantUID: desired.TenantUID, ProjectUID: desired.ProjectUID, ActorUID: actor, Action: "resources.create", TargetUID: desired.UID, TargetKind: "resource", Result: "Accepted"})
	return desired, op, nil
}

func (s *Service) Plan(ctx context.Context, current, desired domain.Resource) (UpdateDecision, error) {
	rt, err := s.catalog.Get(desired.Provider, desired.Type)
	if err != nil {
		return UpdateDecision{}, err
	}
	if p, ok := s.providers[desired.Provider+"/"+desired.Type]; ok {
		return p.PlanUpdate(current, desired)
	}
	policy := rt.UpdatePolicy
	if policy == nil {
		policy = map[string]string{}
	}
	for field, pol := range policy {
		_ = field
		if pol == "replace" {
			return UpdateDecision{Replace: true, Reason: "policy requires replacement"}, nil
		}
		if pol == "restart" {
			return UpdateDecision{InPlace: true, Restart: true}, nil
		}
	}
	if current.Plan != desired.Plan {
		return UpdateDecision{InPlace: true}, nil
	}
	return UpdateDecision{InPlace: true}, nil
}

func (s *Service) Update(ctx context.Context, actor string, current, desired domain.Resource, replace bool, idempotencyKey string) (domain.Resource, domain.Operation, error) {
	if err := s.checkLocks(ctx, current, true); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if desired.Provider == "" {
		desired.Provider = current.Provider
	}
	if desired.Type == "" {
		desired.Type = current.Type
	}
	if desired.Plan == "" {
		desired.Plan = current.Plan
	}
	rt, err := s.catalog.Get(desired.Provider, desired.Type)
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if err := ValidateSpec(rt, desired.Spec); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if err := s.validateResourceHost(ctx, desired); err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	decision, err := s.Plan(ctx, current, desired)
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	if decision.Replace && !replace {
		return domain.Resource{}, domain.Operation{}, ErrReplacementRequired
	}
	updated, err := s.store.UpdateResourceDesired(ctx, current.UID, desired.Spec, desired.Plan, desired.Tags, current.Generation)
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	op, _, err := s.ops.Create(ctx, domain.Operation{TargetUID: updated.UID, TargetKind: "resource", TargetID: updated.ID, ProjectUID: updated.ProjectUID, Kind: "Update", Status: domain.OpPending, TargetGeneration: updated.Generation, Actor: actor, IdempotencyKey: idempotencyKey})
	if err != nil {
		return domain.Resource{}, domain.Operation{}, err
	}
	_ = s.audit.Record(ctx, domain.AuditEvent{TenantUID: updated.TenantUID, ProjectUID: updated.ProjectUID, ActorUID: actor, Action: "resources.update", TargetUID: updated.UID, TargetKind: "resource", Result: "Accepted"})
	return updated, op, nil
}

func (s *Service) Delete(ctx context.Context, actor string, r domain.Resource, idempotencyKey string) (domain.Operation, error) {
	if err := s.checkLocks(ctx, r, false); err != nil {
		return domain.Operation{}, err
	}
	op, _, err := s.ops.Create(ctx, domain.Operation{TargetUID: r.UID, TargetKind: "resource", TargetID: r.ID, ProjectUID: r.ProjectUID, Kind: "Delete", Status: domain.OpPending, TargetGeneration: r.Generation, Actor: actor, IdempotencyKey: idempotencyKey})
	if err != nil {
		return domain.Operation{}, err
	}
	_ = s.audit.Record(ctx, domain.AuditEvent{TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ActorUID: actor, Action: "resources.delete", TargetUID: r.UID, TargetKind: "resource", Result: "Accepted"})
	return op, nil
}

func (s *Service) RunOperation(ctx context.Context, opUID string) error {
	op, err := s.ops.Get(ctx, opUID)
	if err != nil {
		return err
	}
	claimed, err := s.store.ClaimOperation(ctx, opUID, s.owner, s.leaseDuration(), time.Time{})
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	leaseCtx, stopLease := s.leaseContext(ctx, opUID)
	defer stopLease()
	fail := func(progress int, cause error) error {
		failCtx, cancelFail := context.WithTimeout(context.WithoutCancel(leaseCtx), 10*time.Second)
		_ = s.ops.TransitionOwned(failCtx, opUID, s.owner, domain.OpFailed, progress, cause.Error())
		cancelFail()
		return cause
	}
	if err := s.ops.TransitionOwned(leaseCtx, opUID, s.owner, domain.OpRunning, 10, ""); err != nil {
		return fail(0, err)
	}
	r, err := s.store.GetResource(leaseCtx, op.TargetUID)
	if errors.Is(err, store.ErrNotFound) && op.Kind == "Delete" {
		return s.ops.TransitionOwned(leaseCtx, opUID, s.owner, domain.OpSucceeded, 100, "")
	}
	if err != nil {
		return fail(10, err)
	}
	if strings.HasPrefix(op.Kind, "Action:") {
		return fail(10, errors.New("action interrupted before completion"))
	}
	if op.Kind == "Delete" {
		if err := s.checkLocks(leaseCtx, r, false); err != nil {
			return fail(10, err)
		}
		p, ok := s.providers[r.Provider+"/"+r.Type]
		if !ok {
			return fail(10, errors.New("provider not registered"))
		}
		if d, ok := p.(Deprovisioner); ok {
			if err := d.Deprovision(leaseCtx, r); err != nil {
				return fail(20, err)
			}
		}
		if err := s.store.DeleteResource(leaseCtx, r.UID); err != nil {
			return fail(20, err)
		}
		_ = s.store.DeleteManagedIdentityByResource(leaseCtx, r.UID)
		s.runDeletionHooks(leaseCtx, r)
		return s.ops.TransitionOwned(leaseCtx, opUID, s.owner, domain.OpSucceeded, 100, "")
	}
	if op.TargetGeneration != r.Generation {
		return s.ops.TransitionOwned(leaseCtx, opUID, s.owner, domain.OpCanceled, 0, "stale generation")
	}
	// One-time legacy literal-secret migration: persisted provider specs that
	// still embed a literal secret value are imported into the canonical
	// KeyVault and scrubbed before the provider Apply runs.
	if s.sec != nil {
		updated, migrated, migErr := s.migrateLiteralSecrets(leaseCtx, r)
		if migErr != nil {
			return fail(15, migErr)
		}
		if migrated {
			r = updated
		}
	}
	p, ok := s.providers[r.Provider+"/"+r.Type]
	if !ok {
		return fail(10, errors.New("provider not registered"))
	}
	status, outputs, refs, err := p.Apply(leaseCtx, op, r)
	if err != nil {
		// Preserve previously observed outputs and secret refs on a failed
		// update so a retry can reconcile against existing credentials and
		// admin identity instead of losing them.
		_, _ = s.store.UpdateResourceObserved(leaseCtx, r.UID, r.Generation, domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded", Conditions: []domain.Condition{{Type: "Ready", Status: "False", Message: err.Error(), LastTransition: time.Now().UTC()}}}, r.Outputs, r.SecretRefs)
		return fail(20, err)
	}
	status.ObservedGeneration = r.Generation
	if status.ProvisioningState == "" {
		status.ProvisioningState = domain.ProvisioningSucceeded
	}
	if status.Health == "" {
		status.Health = "Healthy"
	}
	if _, err := s.store.UpdateResourceObserved(leaseCtx, r.UID, r.Generation, status, outputs, refs); err != nil {
		return fail(20, err)
	}
	_ = s.audit.Record(leaseCtx, domain.AuditEvent{TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ActorUID: op.Actor, Action: "resources.reconcile", TargetUID: r.UID, TargetKind: "resource", Result: "Succeeded"})
	return s.ops.TransitionOwned(leaseCtx, opUID, s.owner, domain.OpSucceeded, 100, "")
}

func (s *Service) Action(ctx context.Context, actor string, r domain.Resource, action, idempotencyKey string) (domain.Operation, error) {
	return s.ActionWithParams(ctx, actor, r, action, nil, idempotencyKey)
}

func (s *Service) lockResourceAction(uid string) func() {
	if strings.TrimSpace(uid) == "" {
		return func() {}
	}
	value, _ := s.actionLocks.LoadOrStore(uid, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *Service) ActionWithParams(ctx context.Context, actor string, r domain.Resource, action string, params map[string]any, idempotencyKey string) (domain.Operation, error) {
	// Serialize actions on the same resource. In particular, concurrent
	// KeyVault put-secret actions must not overwrite each other's SecretRefs.
	unlock := s.lockResourceAction(r.UID)
	defer unlock()
	if current, err := s.store.GetResource(ctx, r.UID); err == nil {
		r = current
	}
	if err := s.checkLocks(ctx, r, true); err != nil {
		return domain.Operation{}, err
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action == "" {
		return domain.Operation{}, errors.New("action required")
	}
	now, err := s.store.DatabaseNow(ctx)
	if err != nil {
		return domain.Operation{}, err
	}
	expires := now.Add(s.leaseDuration())
	op, created, err := s.ops.Create(ctx, domain.Operation{
		TargetUID: r.UID, TargetKind: "resource", TargetID: r.ID, ProjectUID: r.ProjectUID,
		Kind: "Action:" + action, Status: domain.OpRunning, TargetGeneration: r.Generation,
		Actor: actor, IdempotencyKey: idempotencyKey, StartedAt: &now,
		LeaseOwner: s.owner, LeaseExpiresAt: &expires,
	})
	if err != nil {
		return domain.Operation{}, err
	}
	if !created {
		return op, nil
	}
	leaseCtx, stopLease := s.leaseContext(ctx, op.UID)
	defer stopLease()
	if err := s.ops.TransitionOwned(leaseCtx, op.UID, s.owner, domain.OpRunning, 10, ""); err != nil {
		return op, err
	}
	fail := func(progress int, cause error) (domain.Operation, error) {
		_ = s.ops.TransitionOwned(leaseCtx, op.UID, s.owner, domain.OpFailed, progress, cause.Error())
		return op, cause
	}
	p, ok := s.providers[r.Provider+"/"+r.Type]
	if !ok {
		return fail(10, errors.New("provider not registered"))
	}
	var status domain.ResourceStatus
	var outputs map[string]any
	var refs map[string]string
	var actionErr error
	if pa, ok := p.(ParamActioner); ok {
		status, outputs, refs, actionErr = pa.ActionWithParams(leaseCtx, op, r, action, params)
	} else if actorProv, ok := p.(Actioner); ok {
		status, outputs, refs, actionErr = actorProv.Action(leaseCtx, op, r, action)
	} else {
		return fail(10, errors.New("action non supportée"))
	}
	if actionErr != nil {
		return fail(20, actionErr)
	}
	// Rotation coordination: a rotate-secret action may request a single
	// container restart (env-only or container-restart bindings) once the
	// rotation is confirmed. The metadata keys are consumed here and never
	// persisted into resource outputs. The operation UID acts as the unique
	// per-rotation token that dedupes the restart.
	if action == "rotate-secret" && s.rotationConfirm != nil {
		if restart, _ := outputs[RotationRestartKey].(bool); restart {
			name, _ := outputs[RotationSecretKey].(string)
			if err := s.rotationConfirm(leaseCtx, r.UID, name, op.UID); err != nil {
				return fail(20, err)
			}
		}
		delete(outputs, RotationRestartKey)
		delete(outputs, RotationSecretKey)
	}
	status.ObservedGeneration = r.Generation
	if status.ProvisioningState == "" {
		status.ProvisioningState = domain.ProvisioningSucceeded
	}
	if status.Health == "" {
		status.Health = "Healthy"
	}
	if _, err := s.store.UpdateResourceObserved(leaseCtx, r.UID, r.Generation, status, outputs, refs); err != nil {
		return fail(20, err)
	}
	// A successful backup action produces a durable, addressable backup object.
	if strings.ToLower(action) == "backup" {
		if lp, ok := outputs["lastBackup"].(string); ok && lp != "" {
			size := int64(0)
			if fi, statErr := os.Stat(lp); statErr == nil {
				size = fi.Size()
			}
			bUID, uidErr := domain.NewUID()
			if uidErr != nil {
				return fail(20, uidErr)
			}
			if err := s.store.CreateResourceBackup(leaseCtx, domain.ResourceBackup{
				UID: bUID, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ResourceUID: r.UID,
				OperationUID: op.UID, Path: lp, SizeBytes: size, CreatedAt: now,
			}); err != nil {
				return fail(20, err)
			}
		}
	}
	_ = s.audit.Record(leaseCtx, domain.AuditEvent{TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ActorUID: actor, Action: "resources.action." + action, TargetUID: r.UID, TargetKind: "resource", Result: "Succeeded"})
	if err := s.ops.TransitionOwned(leaseCtx, op.UID, s.owner, domain.OpSucceeded, 100, ""); err != nil {
		return op, err
	}
	if r.Provider == "security" && r.Type == "keyvault" && (action == "put-secret" || action == "rotate-secret") {
		secretName, _ := params["name"].(string)
		s.reconcileVaultDependents(ctx, r, secretName)
	}
	got, _ := s.ops.Get(ctx, op.UID)
	return got, nil
}

// CreateBackup runs the backup action and returns the durable backup object
// it produced (keyed by operation UID) together with the operation.
func (s *Service) CreateBackup(ctx context.Context, actor string, r domain.Resource, idempotencyKey string) (domain.ResourceBackup, domain.Operation, error) {
	op, err := s.ActionWithParams(ctx, actor, r, "backup", nil, idempotencyKey)
	if err != nil {
		return domain.ResourceBackup{}, domain.Operation{}, err
	}
	backup, err := s.store.GetResourceBackupByOperation(ctx, op.UID)
	if err != nil {
		return domain.ResourceBackup{}, domain.Operation{}, err
	}
	return backup, op, nil
}

// DeleteBackup removes the backup artifact via the resource provider (runtime
// DeleteBackup) and then deletes the durable row. A missing backup returns
// store.ErrNotFound.
func (s *Service) DeleteBackup(ctx context.Context, actor string, r domain.Resource, backupUID string) error {
	backup, err := s.store.GetResourceBackup(ctx, backupUID)
	if err != nil {
		return err
	}
	if backup.ResourceUID != r.UID {
		return store.ErrNotFound
	}
	if _, err := s.ActionWithParams(ctx, actor, r, "delete-backup", map[string]any{"backupPath": backup.Path}, ""); err != nil {
		return err
	}
	return s.store.DeleteResourceBackup(ctx, backupUID)
}

func specReferencesSecret(raw json.RawMessage, secretName string) bool {
	if len(raw) == 0 {
		return false
	}
	var spec any
	if err := json.Unmarshal(raw, &spec); err != nil {
		return false
	}
	return valueReferencesSecret(spec, secretName)
}

func valueReferencesSecret(v any, secretName string) bool {
	switch node := v.(type) {
	case map[string]any:
		for key, val := range node {
			if key == "secrets" {
				if list, ok := val.([]any); ok {
					for _, item := range list {
						if ref, ok := item.(map[string]any); ok {
							if name, ok := ref["name"].(string); ok && (secretName == "" || name == secretName) {
								return true
							}
						}
					}
				}
			}
			if strings.HasSuffix(key, "Secret") || key == "passwordSecret" || key == "clientSecretSecret" {
				if ref, ok := val.(string); ok && (secretName == "" || ref == secretName) {
					return true
				}
			}
			if valueReferencesSecret(val, secretName) {
				return true
			}
		}
	case []any:
		for _, item := range node {
			if valueReferencesSecret(item, secretName) {
				return true
			}
		}
	}
	return false
}

// reconcileVaultDependents re-applies any resource whose spec references a
// KeyVault secret after the vault value changes, so dependent services pick up
// the new value.
func (s *Service) reconcileVaultDependents(ctx context.Context, vault domain.Resource, secretName string) {
	list, err := s.store.ListResources(ctx, vault.TenantUID, vault.ProjectUID, "")
	if err != nil {
		return
	}
	for _, app := range list {
		if app.UID == vault.UID {
			continue
		}
		var vaultRef struct {
			Vault string `json:"vault"`
		}
		_ = json.Unmarshal(app.Spec, &vaultRef)
		if vaultRef.Vault != "" && vaultRef.Vault != vault.Name {
			continue
		}
		if !specReferencesSecret(app.Spec, secretName) {
			continue
		}
		if _, err := s.ActionWithParams(ctx, "system", app, "rotate-secret", nil, ""); err != nil {
			_ = s.audit.Record(ctx, domain.AuditEvent{TenantUID: app.TenantUID, ProjectUID: app.ProjectUID, ActorUID: "system", Action: "vault.sync_failed", TargetUID: app.UID, TargetKind: "resource", Result: "Failed", Details: map[string]any{"error": err.Error(), "secret": secretName}})
		}
	}
}

type ReconcileReport struct {
	Checked int `json:"checked"`
	Healed  int `json:"healed"`
	Errors  int `json:"errors"`
}

// ReconcileAll detects unhealthy or out-of-date resources and re-applies them.
func (s *Service) ReconcileAll(ctx context.Context) (ReconcileReport, error) {
	resourcesList, err := s.store.ListResources(ctx, "", "", "")
	if err != nil {
		return ReconcileReport{}, err
	}
	report := ReconcileReport{}
	for _, r := range resourcesList {
		report.Checked++
		needs := r.Status.ObservedGeneration < r.Generation || r.Status.ProvisioningState == domain.ProvisioningFailed || r.Status.ProvisioningState == domain.ProvisioningPending || r.Status.ProvisioningState == ""
		if p, ok := s.providers[r.Provider+"/"+r.Type]; ok {
			if obs, ok := p.(Observer); ok {
				st, err := obs.Observe(ctx, r)
				if err != nil || st.Health != "Healthy" || st.ProvisioningState != domain.ProvisioningSucceeded {
					needs = true
				}
				if st.Health == "" || st.Health != "Healthy" {
					needs = true
				}
			}
		}
		if !needs {
			continue
		}
		// Skip if a reconcile/update operation is already pending/running for this resource.
		existing, _ := s.ops.List(ctx, r.ProjectUID)
		busy := false
		for _, op := range existing {
			if op.TargetUID == r.UID && (op.Status == domain.OpPending || op.Status == domain.OpRunning) {
				busy = true
				break
			}
		}
		if busy {
			continue
		}
		op, created, err := s.ops.Create(ctx, domain.Operation{TargetUID: r.UID, TargetKind: "resource", TargetID: r.ID, ProjectUID: r.ProjectUID, Kind: "Reconcile", Status: domain.OpPending, TargetGeneration: r.Generation, Actor: "system", IdempotencyKey: "reconcile:" + r.UID + ":" + time.Now().UTC().Format("200601021504")})
		if err != nil {
			report.Errors++
			continue
		}
		if !created {
			continue
		}
		if err := s.RunOperation(ctx, op.UID); err != nil {
			report.Errors++
			continue
		}
		report.Healed++
	}
	return report, nil
}
