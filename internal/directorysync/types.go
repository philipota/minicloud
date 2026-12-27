// Package directorysync defines the neutral desired-state contract used by
// PaaS providers for directory synchronization without coupling providers or
// resources to the generic integration controller types.
package directorysync

// Account is one directory-owned account projected to a service instance.
type Account struct {
	UID          string
	TenantUID    string
	PrincipalUID string
	ServiceID    string
	ExternalID   string
	Status       string
	Name         string
	Email        string
	Groups       []string
	Roles        []string
	Disabled     bool
	Quota        int64
}

// DesiredState is the complete directory state for one integration instance.
type DesiredState struct {
	ServiceID  string
	InstanceID string
	TenantUID  string
	Kind       string
	ClientID   string
	Accounts   []Account
}

// ApplyResult reports one directory application pass.
type ApplyResult struct {
	Processed int
	Succeeded int
	Failed    int
	Skipped   int
}
