package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/store"
)

// MessagingArtemisConfig configures the Artemis-backed messaging adapter
// attached to a Server.
type MessagingArtemisConfig struct {
	// Now optionally overrides the adapter clock.
	Now func() time.Time
	// LockDuration optionally overrides the receive lock lease.
	LockDuration time.Duration
	// AllowMemoryFallback explicitly opts into the process-local development
	// fallback when no messaging/broker provider is registered. It must not be
	// enabled in production: messages and subscription metadata are then not
	// backed by ActiveMQ Artemis and are lost on restart.
	AllowMemoryFallback bool
}

func messagingBrokerArtemisUnavailable() error {
	return fmt.Errorf("%w: %w", cloudcompat.ErrMessagingAdminUnavailable, providers.ErrMessagingArtemisUnavailable)
}

// AttachMessagingArtemis wires the messaging handler to the
// existing MiniCloud messaging/broker (ActiveMQ Artemis) provider. Call it
// from server.New once providers are registered (typically next to
// AttachSharedServicesRuntime).
//
// The default path refuses to attach when the messaging/broker provider or
// store is missing. Namespaces are resolved lazily to messaging/broker
// resources whose name, UID or outputs["namespace"] matches the Cloud
// namespace, then queue/topic administration is delegated to the provider's
// typed messaging-admin adapter. Subscriptions and runtime message mailboxes
// currently use the process-local fallback documented on
// providers.MessagingArtemisBackend.
func (s *Server) AttachMessagingArtemis() error {
	return s.AttachMessagingArtemisConfig(MessagingArtemisConfig{})
}

// AttachMessagingArtemisConfig is the configurable form of
// AttachMessagingArtemis.
func (s *Server) AttachMessagingArtemisConfig(cfg MessagingArtemisConfig) error {
	if s == nil {
		return messagingBrokerArtemisUnavailable()
	}
	backendCfg := providers.MessagingArtemisConfig{
		Now:                 cfg.Now,
		LockDuration:        cfg.LockDuration,
		AllowMemoryFallback: cfg.AllowMemoryFallback,
	}
	if !cfg.AllowMemoryFallback {
		if s.deps.Resources == nil || s.deps.Store == nil {
			return messagingBrokerArtemisUnavailable()
		}
		providerRaw, ok := s.deps.Resources.Provider("messaging", "broker")
		if !ok {
			return messagingBrokerArtemisUnavailable()
		}
		source, ok := providerRaw.(providers.MessagingArtemisAdminSource)
		if !ok {
			return messagingBrokerArtemisUnavailable()
		}
		st := s.deps.Store
		backendCfg.AdminProvider = func(ctx context.Context, namespace string) (providers.MessagingArtemisAdmin, error) {
			resource, err := resolveMessagingArtemisResource(ctx, st, namespace)
			if err != nil {
				return nil, err
			}
			return source.OpenMessagingArtemisAdmin(ctx, resource)
		}
	}
	backend, err := providers.NewMessagingArtemisBackend(backendCfg)
	if err != nil {
		return err
	}
	s.SetMessagingBackend(backend, backend)
	return nil
}

func normalizeMessagingNamespaceMatch(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimSuffix(value, ".servicebus.windows.net")
	value = strings.TrimSuffix(value, ".eventhubs.net")
	return value
}

func messagingBrokerResourceMatchesNamespace(resource domain.Resource, namespace string) bool {
	want := normalizeMessagingNamespaceMatch(namespace)
	if want == "" {
		return false
	}
	if normalizeMessagingNamespaceMatch(resource.Name) == want {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(resource.UID), strings.TrimSpace(namespace)) {
		return true
	}
	if outputs := resource.Outputs; outputs != nil {
		if raw, ok := outputs["namespace"].(string); ok && normalizeMessagingNamespaceMatch(raw) == want {
			return true
		}
	}
	var spec struct {
		Namespace string `json:"namespace"`
	}
	if len(resource.Spec) > 0 && json.Unmarshal(resource.Spec, &spec) == nil {
		if normalizeMessagingNamespaceMatch(spec.Namespace) == want {
			return true
		}
	}
	return false
}

// resolveMessagingArtemisResource maps an Cloud namespace to one
// messaging/broker resource. Ambiguous or missing namespaces are refused
// rather than guessing across tenants or resource groups.
func resolveMessagingArtemisResource(ctx context.Context, st *store.Store, namespace string) (domain.Resource, error) {
	namespace = strings.TrimSpace(namespace)
	tenantUID := strings.TrimSpace(providers.MessagingTenantFromContext(ctx))
	if namespace == "" || tenantUID == "" {
		return domain.Resource{}, providers.ErrMessagingArtemisUnavailable
	}
	var matches []domain.Resource
	for _, kind := range []string{"broker", "eventbroker", "artemis"} {
		resources, err := st.ListResourcesByProviderType(ctx, "messaging", kind)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return domain.Resource{}, providers.ErrMessagingArtemisUnavailable
		}
		for _, resource := range resources {
			if strings.TrimSpace(resource.TenantUID) != tenantUID {
				continue
			}
			if messagingBrokerResourceMatchesNamespace(resource, namespace) {
				matches = append(matches, resource)
			}
		}
	}
	if len(matches) != 1 {
		return domain.Resource{}, providers.ErrMessagingArtemisUnavailable
	}
	return matches[0], nil
}
