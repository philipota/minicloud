package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/store"
)

// AzureServiceBusArtemisConfig configures the Artemis-backed Service Bus /
// Event Hubs adapter attached to a Server.
type AzureServiceBusArtemisConfig struct {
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

func azureServiceBusArtemisUnavailable() error {
	return fmt.Errorf("%w: %w", azurecompat.ErrServiceBusAdminUnavailable, providers.ErrServiceBusArtemisUnavailable)
}

// AttachAzureServiceBusArtemis wires the Service Bus/Event Hubs handler to the
// existing MiniCloud messaging/broker (ActiveMQ Artemis) provider. Call it
// from server.New once providers are registered (typically next to
// AttachSharedServicesRuntime).
//
// The default path refuses to attach when the messaging/broker provider or
// store is missing. Namespaces are resolved lazily to messaging/broker
// resources whose name, UID or outputs["namespace"] matches the Azure
// namespace, then queue/topic administration is delegated to the provider's
// typed messaging-admin adapter. Subscriptions and runtime message mailboxes
// currently use the process-local fallback documented on
// providers.ServiceBusArtemisBackend.
func (s *Server) AttachAzureServiceBusArtemis() error {
	return s.AttachAzureServiceBusArtemisConfig(AzureServiceBusArtemisConfig{})
}

// AttachAzureServiceBusArtemisConfig is the configurable form of
// AttachAzureServiceBusArtemis.
func (s *Server) AttachAzureServiceBusArtemisConfig(cfg AzureServiceBusArtemisConfig) error {
	if s == nil {
		return azureServiceBusArtemisUnavailable()
	}
	backendCfg := providers.ServiceBusArtemisConfig{
		Now:                 cfg.Now,
		LockDuration:        cfg.LockDuration,
		AllowMemoryFallback: cfg.AllowMemoryFallback,
	}
	if !cfg.AllowMemoryFallback {
		if s.deps.Resources == nil || s.deps.Store == nil {
			return azureServiceBusArtemisUnavailable()
		}
		providerRaw, ok := s.deps.Resources.Provider("messaging", "broker")
		if !ok {
			return azureServiceBusArtemisUnavailable()
		}
		source, ok := providerRaw.(providers.ServiceBusArtemisAdminSource)
		if !ok {
			return azureServiceBusArtemisUnavailable()
		}
		st := s.deps.Store
		backendCfg.AdminProvider = func(ctx context.Context, namespace string) (providers.ServiceBusArtemisAdmin, error) {
			resource, err := resolveAzureServiceBusArtemisResource(ctx, st, namespace)
			if err != nil {
				return nil, err
			}
			return source.OpenServiceBusArtemisAdmin(ctx, resource)
		}
	}
	backend, err := providers.NewServiceBusArtemisBackend(backendCfg)
	if err != nil {
		return err
	}
	s.SetAzureServiceBusBackend(backend, backend)
	return nil
}

func normalizeAzureServiceBusNamespaceMatch(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimSuffix(value, ".servicebus.windows.net")
	value = strings.TrimSuffix(value, ".eventhubs.net")
	return value
}

func azureServiceBusResourceMatchesNamespace(resource domain.Resource, namespace string) bool {
	want := normalizeAzureServiceBusNamespaceMatch(namespace)
	if want == "" {
		return false
	}
	if normalizeAzureServiceBusNamespaceMatch(resource.Name) == want {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(resource.UID), strings.TrimSpace(namespace)) {
		return true
	}
	if outputs := resource.Outputs; outputs != nil {
		if raw, ok := outputs["namespace"].(string); ok && normalizeAzureServiceBusNamespaceMatch(raw) == want {
			return true
		}
	}
	var spec struct {
		Namespace string `json:"namespace"`
	}
	if len(resource.Spec) > 0 && json.Unmarshal(resource.Spec, &spec) == nil {
		if normalizeAzureServiceBusNamespaceMatch(spec.Namespace) == want {
			return true
		}
	}
	return false
}

// resolveAzureServiceBusArtemisResource maps an Azure namespace to one
// messaging/broker resource. Ambiguous or missing namespaces are refused
// rather than guessing across tenants or resource groups.
func resolveAzureServiceBusArtemisResource(ctx context.Context, st *store.Store, namespace string) (domain.Resource, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return domain.Resource{}, providers.ErrServiceBusArtemisUnavailable
	}
	var matches []domain.Resource
	for _, kind := range []string{"broker", "eventbroker", "artemis"} {
		resources, err := st.ListResourcesByProviderType(ctx, "messaging", kind)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return domain.Resource{}, providers.ErrServiceBusArtemisUnavailable
		}
		for _, resource := range resources {
			if azureServiceBusResourceMatchesNamespace(resource, namespace) {
				matches = append(matches, resource)
			}
		}
	}
	if len(matches) != 1 {
		return domain.Resource{}, providers.ErrServiceBusArtemisUnavailable
	}
	return matches[0], nil
}
