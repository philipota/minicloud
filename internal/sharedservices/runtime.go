package sharedservices

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
)

// ErrServiceNotConfigured is returned when a shared-service lifecycle
// operation targets a service whose adapter was not configured in the runtime.
var ErrServiceNotConfigured = errors.New("service partagé non configuré")

// RuntimeConfig wires the shared-service adapters. Backend URLs may be left
// empty for services that are not deployed; prebuilt adapters in Adapters take
// precedence over the matching config block and are intended for tests or for
// callers that own their HTTP clients/secret sources.
type RuntimeConfig struct {
	Chat     ChatConfig
	Drive    DriveConfig
	Meet     MeetConfig
	VPN      VPNConfig
	Git      GitConfig
	Gotify   GotifyConfig
	Ntfy     NtfyConfig
	Broker   BrokerConfig
	Adapters map[string]Adapter
}

// Runtime connects persisted SharedServiceAccount lifecycle records to the
// Chat, Drive, Meet and VPN adapters. It holds no secret material and never
// renders accounts, tokens or keys in errors.
type Runtime struct {
	adapters map[string]Adapter

	// PlatformRedeploy re-deploys an embedded platform pod and refreshes its
	// adapter after the pod's secret://platform/* secrets are rotated. It is
	// wired by the bootstrap layer and nil when no platform is embedded here.
	PlatformRedeploy func(ctx context.Context, serviceID string) error
}

// NewRuntime builds the configured adapters. A service is instantiated when
// its config carries a backend URL (or, for Meet/VPN, any transport identity
// is partially supplied so misconfiguration fails fast). Services with an
// empty config block stay unconfigured and return ErrServiceNotConfigured on
// use.
func NewRuntime(cfg RuntimeConfig) (*Runtime, error) {
	r := &Runtime{adapters: make(map[string]Adapter, 4)}
	for rawID, adapter := range cfg.Adapters {
		id := strings.TrimSpace(rawID)
		if adapter == nil {
			return nil, fmt.Errorf("sharedservices: adaptateur %q nul", id)
		}
		serviceID := strings.TrimSpace(adapter.ServiceID())
		if serviceID == "" {
			return nil, errors.New("sharedservices: identifiant de service d'adaptateur manquant")
		}
		if id == "" {
			id = serviceID
		}
		if id != serviceID {
			return nil, fmt.Errorf("sharedservices: adaptateur %q déclaré pour le service %q", serviceID, id)
		}
		r.adapters[id] = adapter
	}
	if _, ok := r.adapters[ServiceChat]; !ok && strings.TrimSpace(cfg.Chat.HTTP.BaseURL) != "" {
		adapter, err := NewChatAdapter(cfg.Chat)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceChat] = adapter
	}
	if _, ok := r.adapters[ServiceDrive]; !ok && strings.TrimSpace(cfg.Drive.HTTP.BaseURL) != "" {
		adapter, err := NewDriveAdapter(cfg.Drive)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceDrive] = adapter
	}
	if _, ok := r.adapters[ServiceMeet]; !ok && meetConfigured(cfg.Meet) {
		adapter, err := NewMeetAdapter(cfg.Meet)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceMeet] = adapter
	}
	if _, ok := r.adapters[ServiceVPN]; !ok && vpnConfigured(cfg.VPN) {
		adapter, err := NewVPNAdapter(cfg.VPN)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceVPN] = adapter
	}
	if _, ok := r.adapters[ServiceGit]; !ok && strings.TrimSpace(cfg.Git.HTTP.BaseURL) != "" {
		adapter, err := NewGitAdapter(cfg.Git)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceGit] = adapter
	}
	if _, ok := r.adapters[ServiceGotify]; !ok && gotifyConfigured(cfg.Gotify) {
		adapter, err := NewGotifyAdapter(cfg.Gotify)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceGotify] = adapter
	}
	if _, ok := r.adapters[ServiceNtfy]; !ok && ntfyConfigured(cfg.Ntfy) {
		adapter, err := NewNtfyAdapter(cfg.Ntfy)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceNtfy] = adapter
	}
	if _, ok := r.adapters[ServiceBroker]; !ok && brokerConfigured(cfg.Broker) {
		adapter, err := NewBrokerAdapter(cfg.Broker)
		if err != nil {
			return nil, err
		}
		r.adapters[ServiceBroker] = adapter
	}
	return r, nil
}

func brokerConfigured(cfg BrokerConfig) bool {
	return cfg.Backend != nil && cfg.Password != nil
}

func gotifyConfigured(cfg GotifyConfig) bool {
	return strings.TrimSpace(cfg.HTTP.BaseURL) != "" || strings.TrimSpace(cfg.AdminUser) != "" ||
		strings.TrimSpace(cfg.AdminPassword) != "" || strings.TrimSpace(cfg.AdminPasswordSecret) != "" ||
		strings.TrimSpace(cfg.PublicURL) != ""
}

func ntfyConfigured(cfg NtfyConfig) bool {
	return strings.TrimSpace(cfg.HTTP.BaseURL) != "" || strings.TrimSpace(cfg.AdminUser) != "" ||
		strings.TrimSpace(cfg.AdminPassword) != "" || strings.TrimSpace(cfg.AdminPasswordSecret) != "" ||
		strings.TrimSpace(cfg.PublicURL) != ""
}

func meetConfigured(cfg MeetConfig) bool {
	return strings.TrimSpace(cfg.HTTP.BaseURL) != "" || strings.TrimSpace(cfg.JWTSecret) != "" ||
		strings.TrimSpace(cfg.Domain) != "" || strings.TrimSpace(cfg.PublicURL) != ""
}

func vpnConfigured(cfg VPNConfig) bool {
	return strings.TrimSpace(cfg.HTTP.BaseURL) != "" || strings.TrimSpace(cfg.Endpoint) != "" ||
		strings.TrimSpace(cfg.ServerPublicKey) != "" || len(cfg.DNS) > 0 || len(cfg.AllowedIPs) > 0
}

// ServiceIDs returns the configured shared-service identifiers in stable order.
func (r *Runtime) ServiceIDs() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.adapters))
	for id := range r.adapters {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Adapter returns the adapter configured for serviceID.
func (r *Runtime) Adapter(serviceID string) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	adapter, ok := r.adapters[strings.TrimSpace(serviceID)]
	return adapter, ok
}

// Configured reports whether an adapter is configured for serviceID.
func (r *Runtime) Configured(serviceID string) bool {
	_, ok := r.Adapter(serviceID)
	return ok
}

// SetAdapter replaces the adapter for serviceID. It is used to refresh an
// embedded platform adapter after its secrets are rotated and the pod
// redeployed. A nil adapter or a service ID that does not match the adapter's
// own ServiceID is ignored.
func (r *Runtime) SetAdapter(serviceID string, adapter Adapter) {
	if r == nil || adapter == nil {
		return
	}
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" || strings.TrimSpace(adapter.ServiceID()) != serviceID {
		return
	}
	r.adapters[serviceID] = adapter
}

// RedeployPlatform redeploys the embedded platform pod for serviceID and
// refreshes its adapter so freshly rotated secrets are picked up. It fails
// closed with a clear error when no redeploy capability is wired for the
// service (no embedded platform).
func (r *Runtime) RedeployPlatform(ctx context.Context, serviceID string) error {
	serviceID = strings.TrimSpace(serviceID)
	if r == nil || r.PlatformRedeploy == nil {
		return fmt.Errorf("plateforme %q non embarquée", serviceID)
	}
	return r.PlatformRedeploy(ctx, serviceID)
}

func (r *Runtime) adapterFor(account domain.SharedServiceAccount) (Adapter, error) {
	serviceID := strings.TrimSpace(account.ServiceID)
	if serviceID == "" {
		return nil, errors.New("sharedservices: service du compte requis")
	}
	adapter, ok := r.Adapter(serviceID)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrServiceNotConfigured, serviceID)
	}
	return adapter, nil
}

func accountForAdapter(account domain.SharedServiceAccount) Account {
	converted := AccountFromDomain(account)
	converted.ServiceID = strings.TrimSpace(converted.ServiceID)
	return converted
}

// EnsureAccount idempotently provisions an adapter account.
func (r *Runtime) EnsureAccount(ctx context.Context, account Account) error {
	adapter, err := r.adapterFor(domain.SharedServiceAccount{ServiceID: account.ServiceID})
	if err != nil {
		return err
	}
	return adapter.Ensure(ctx, account)
}

// UpdateAccount synchronises an adapter account.
func (r *Runtime) UpdateAccount(ctx context.Context, account Account) error {
	adapter, err := r.adapterFor(domain.SharedServiceAccount{ServiceID: account.ServiceID})
	if err != nil {
		return err
	}
	return adapter.Update(ctx, account)
}

// DisableAccount disables an adapter account.
func (r *Runtime) DisableAccount(ctx context.Context, account Account) error {
	adapter, err := r.adapterFor(domain.SharedServiceAccount{ServiceID: account.ServiceID})
	if err != nil {
		return err
	}
	return adapter.Disable(ctx, account)
}

// DeleteAccount deletes an adapter account.
func (r *Runtime) DeleteAccount(ctx context.Context, account Account) error {
	adapter, err := r.adapterFor(domain.SharedServiceAccount{ServiceID: account.ServiceID})
	if err != nil {
		return err
	}
	return adapter.Delete(ctx, account)
}

// Ensure idempotently provisions the external service account corresponding to
// a persisted SharedServiceAccount.
func (r *Runtime) Ensure(ctx context.Context, account domain.SharedServiceAccount) error {
	adapter, err := r.adapterFor(account)
	if err != nil {
		return err
	}
	return adapter.Ensure(ctx, accountForAdapter(account))
}

// Update synchronises profile, groups and quota metadata.
func (r *Runtime) Update(ctx context.Context, account domain.SharedServiceAccount) error {
	adapter, err := r.adapterFor(account)
	if err != nil {
		return err
	}
	return adapter.Update(ctx, accountForAdapter(account))
}

// Disable blocks the external service account immediately.
func (r *Runtime) Disable(ctx context.Context, account domain.SharedServiceAccount) error {
	adapter, err := r.adapterFor(account)
	if err != nil {
		return err
	}
	return adapter.Disable(ctx, accountForAdapter(account))
}

// Delete removes the external service account (and VPN peers/quota state).
func (r *Runtime) Delete(ctx context.Context, account domain.SharedServiceAccount) error {
	adapter, err := r.adapterFor(account)
	if err != nil {
		return err
	}
	return adapter.Delete(ctx, accountForAdapter(account))
}

// Sync applies the lifecycle implied by the persisted account status: Disabled
// accounts are disabled, Deleted accounts are deleted, everything else is
// idempotently ensured.
func (r *Runtime) Sync(ctx context.Context, account domain.SharedServiceAccount) error {
	switch strings.ToLower(strings.TrimSpace(account.Status)) {
	case "disabled":
		return r.Disable(ctx, account)
	case "deleted":
		return r.Delete(ctx, account)
	default:
		return r.Ensure(ctx, account)
	}
}

// EnsureAll applies Ensure to every account and returns the joined errors
// without aborting on the first failure.
func (r *Runtime) EnsureAll(ctx context.Context, accounts []domain.SharedServiceAccount) error {
	var errs []error
	for _, account := range accounts {
		if err := r.Ensure(ctx, account); err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", account.TenantUID, account.ServiceID, err))
		}
	}
	return errors.Join(errs...)
}

// Reconcile probes the requested service backends (or every configured backend
// when no service IDs are supplied).
func (r *Runtime) Reconcile(ctx context.Context, serviceIDs ...string) error {
	if r == nil {
		return nil
	}
	targets := serviceIDs
	if len(targets) == 0 {
		targets = r.ServiceIDs()
	}
	var errs []error
	for _, serviceID := range targets {
		if err := r.ReconcileService(ctx, serviceID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ReconcileService probes one configured backend.
func (r *Runtime) ReconcileService(ctx context.Context, serviceID string) error {
	adapter, ok := r.Adapter(serviceID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrServiceNotConfigured, strings.TrimSpace(serviceID))
	}
	if err := adapter.Reconcile(ctx); err != nil {
		return fmt.Errorf("%s: %w", adapter.ServiceID(), err)
	}
	return nil
}
