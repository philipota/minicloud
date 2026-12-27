package integration

import "context"

// DirectoryAccount is the desired or observed representation of one account
// in a service integration directory.
type DirectoryAccount struct {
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

// DirectoryDesiredState is the complete desired directory for an integration.
type DirectoryDesiredState struct {
	Integration ServiceIntegration
	Accounts    []DirectoryAccount
}

// DirectoryObservedState is the backend directory snapshot when observable.
type DirectoryObservedState struct {
	Observed bool
	Accounts []DirectoryAccount
}

// DirectoryApplyResult summarizes one directory apply run.
type DirectoryApplyResult struct {
	Processed int
	Succeeded int
	Failed    int
	Skipped   int
}

// DirectoryApplier applies a complete desired directory state idempotently.
type DirectoryApplier interface {
	ApplyDirectory(ctx context.Context, desired DirectoryDesiredState) (DirectoryApplyResult, error)
}

// DirectoryObserver reads the current backend directory state.
type DirectoryObserver interface {
	ObserveDirectory(ctx context.Context, integration ServiceIntegration) (DirectoryObservedState, error)
}

// ProbeResult is the outcome of a service health probe.
type ProbeResult struct {
	Healthy bool
	Message string
}

// ProbeAdapter checks the health of an integrated service instance.
type ProbeAdapter interface {
	Probe(ctx context.Context, integration ServiceIntegration) (ProbeResult, error)
}
