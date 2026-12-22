package providers

import "github.com/philipota/arp-homelab/cloud/internal/resources"

// Backend contracts are the stable internal seams behind MiniCloud services.
// Multiple implementations can satisfy the same contract; conformance tests
// exercise each implementation through these interfaces.
type VaultBackend interface {
	resources.Provider
	resources.ParamActioner
}

type DNSBackend interface {
	resources.Provider
	resources.ParamActioner
}

type NotifyBackend interface {
	resources.Provider
	resources.ParamActioner
}

type SQLBackend interface{ resources.Provider }
type ObjectStoreBackend interface{ resources.Provider }
type BrokerBackend interface{ resources.Provider }
type DriveBackend interface{ resources.Provider }
type GitBackend interface{ resources.Provider }

var (
	_ VaultBackend       = (*keyVaultProvider)(nil)
	_ DNSBackend         = (*dnsZoneProvider)(nil)
	_ NotifyBackend      = (*notifyProvider)(nil)
	_ SQLBackend         = (*simpleProvider)(nil)
	_ ObjectStoreBackend = (*simpleProvider)(nil)
	_ BrokerBackend      = (*simpleProvider)(nil)
	_ DriveBackend       = (*simpleProvider)(nil)
	_ GitBackend         = (*simpleProvider)(nil)
)
