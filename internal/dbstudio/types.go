package dbstudio

import "time"

// ConnectionSpec is a safe LibreDB connection definition derived from a
// MiniCloud SQL resource. Definition must contain only contract-allowed keys
// and never credentials.
type ConnectionSpec struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Engine        string         `json:"engine"`
	Group         string         `json:"group"`
	Environment   string         `json:"environment"`
	Definition    map[string]any `json:"definition"`
	ResourceUID   string         `json:"resourceUid"`
	ResourceName  string         `json:"resourceName"`
	Project       string         `json:"project"`
	ResourceGroup string         `json:"resourceGroup"`
	Database      string         `json:"database"`
}

// GrantSpec is a read-only connection grant for one MiniCloud subject.
type GrantSpec struct {
	Subject      string     `json:"subject"`
	ConnectionID string     `json:"connectionId"`
	Level        string     `json:"level"`
	GrantedAt    time.Time  `json:"grantedAt"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
}

// ProjectionSkip records why a SQL resource could not be projected. It must
// never contain credentials, envelopes or other secret material.
type ProjectionSkip struct {
	ResourceUID    string `json:"resourceUid"`
	ConnectionName string `json:"connectionName"`
	Reason         string `json:"reason"`
}

// Projection is the pure, secret-free view of SQL connections and grants for
// a tenant.
type Projection struct {
	Connections []ConnectionSpec `json:"connections"`
	Grants      []GrantSpec      `json:"grants"`
	Skipped     []ProjectionSkip `json:"skipped,omitempty"`
}

// ProjectionOptions controls projection metadata and time values.
type ProjectionOptions struct {
	Now                func() time.Time
	InternalDomain     string
	DefaultEnvironment string
	// HostLoopback is the address Studio must use to reach SQL resources
	// published on the host loopback (for example the rootless pasta alias
	// 169.254.1.2). Empty keeps the previous internalHost behaviour.
	HostLoopback string
}
