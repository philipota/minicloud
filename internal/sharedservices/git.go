package sharedservices

import (
	"context"
)

// GitConfig configures the MiniCloud Git SaaS adapter (Forgejo HTTP bridge).
type GitConfig struct {
	HTTP HTTPOptions
}

// GitAdapter provisions Git SaaS accounts through the standard shared-service
// HTTP contract.
//
//	PUT    /accounts/{externalID}          ensure/update account, groups, roles
//	POST   /accounts/{externalID}/disable  block account immediately
//	DELETE /accounts/{externalID}          remove account/access (404 idempotent)
//	GET    /health                         reconcile/health probe
type GitAdapter struct {
	svc *httpService
}

func NewGitAdapter(cfg GitConfig) (*GitAdapter, error) {
	svc, err := newHTTPService(ServiceGit, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	return &GitAdapter{svc: svc}, nil
}

func (a *GitAdapter) ServiceID() string { return ServiceGit }

func (a *GitAdapter) payload(account Account, disabled bool) accountPayload {
	return baseAccountPayload(ServiceGit, account, disabled)
}

func (a *GitAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceGit, account); err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, account.ExternalID, a.payload(account, accountIsDisabled(account)))
}

func (a *GitAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceGit, account); err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, account.ExternalID, a.payload(account, accountIsDisabled(account)))
}

func (a *GitAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceGit, account); err != nil {
		return err
	}
	return a.svc.disableAccount(ctx, account.ExternalID)
}

func (a *GitAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceGit, account); err != nil {
		return err
	}
	return a.svc.deleteAccount(ctx, account.ExternalID)
}

func (a *GitAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}
