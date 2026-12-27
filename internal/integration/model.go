package integration

import (
	"errors"
	"fmt"
	"strings"
)

// Kind identifies the integration level of a service instance.
type Kind string

const (
	KindSaaS   Kind = "saas"
	KindPaaS   Kind = "paas"
	KindNative Kind = "native"
)

// Capability names an optional contract an integration can expose.
type Capability string

const (
	CapabilityOIDC          Capability = "oidc"
	CapabilityDirectorySync Capability = "directory-sync"
	CapabilityRoles         Capability = "roles"
	CapabilityCredentials   Capability = "credentials"
	CapabilityPolicy        Capability = "policy"
	CapabilityProbe         Capability = "probe"
	CapabilityBackup        Capability = "backup"
	CapabilityReconcile     Capability = "reconcile"
	CapabilityBreakGlass    Capability = "break-glass"
)

// ServiceIntegration describes one integrated service instance, whether
// shared SaaS, deployed PaaS or native control-plane service. SecretRefs only
// carry references to secrets and never secret values.
type ServiceIntegration struct {
	ServiceID    string
	InstanceID   string
	TenantUID    string
	Kind         Kind
	Capabilities []Capability
	Endpoints    []string
	Config       map[string]any
	SecretRefs   map[string]string
}

// Has reports whether the integration declares the given capability.
func (i ServiceIntegration) Has(c Capability) bool {
	for _, capability := range i.Capabilities {
		if capability == c {
			return true
		}
	}
	return false
}

// Validate checks the required descriptor fields and rejects duplicate
// capability declarations. SecretRefs values are intentionally not inspected.
func (i ServiceIntegration) Validate() error {
	if strings.TrimSpace(i.ServiceID) == "" {
		return errors.New("integration: serviceId is required")
	}
	if strings.TrimSpace(i.InstanceID) == "" {
		return errors.New("integration: instanceId is required")
	}
	switch i.Kind {
	case KindSaaS, KindPaaS, KindNative:
	default:
		return fmt.Errorf("integration: unknown kind %q", i.Kind)
	}
	seen := make(map[Capability]struct{}, len(i.Capabilities))
	for _, capability := range i.Capabilities {
		if _, ok := seen[capability]; ok {
			return fmt.Errorf("integration: duplicate capability %q", capability)
		}
		seen[capability] = struct{}{}
	}
	return nil
}
