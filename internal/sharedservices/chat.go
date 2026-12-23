package sharedservices

import (
	"context"
	"errors"
	"strings"
)

const defaultChatDomain = "chat.minicloud"

// ChatConfig configures the MiniCloud Chat adapter (internal Snikket/Prosody
// backend). Domain is the XMPP domain appended to external IDs that are not
// already a full JID.
type ChatConfig struct {
	HTTP   HTTPOptions
	Domain string
}

// ChatAdapter provisioning contract:
//
//	PUT    /accounts/{externalID}          ensure/update account and groups
//	POST   /accounts/{externalID}/disable  block account immediately
//	DELETE /accounts/{externalID}          remove account (404 is idempotent)
//	GET    /health                         reconcile/health probe
type ChatAdapter struct {
	svc    *httpService
	domain string
}

func NewChatAdapter(cfg ChatConfig) (*ChatAdapter, error) {
	svc, err := newHTTPService(ServiceChat, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	domain := strings.ToLower(strings.TrimSpace(cfg.Domain))
	if domain == "" {
		domain = defaultChatDomain
	}
	if !safeLine(domain, 253) {
		return nil, errors.New("chat: domaine XMPP invalide")
	}
	return &ChatAdapter{svc: svc, domain: domain}, nil
}

func (a *ChatAdapter) ServiceID() string { return ServiceChat }

func (a *ChatAdapter) jid(account Account) string {
	ext := strings.TrimSpace(account.ExternalID)
	if strings.Contains(ext, "@") {
		return ext
	}
	return ext + "@" + a.domain
}

type chatAccountPayload struct {
	accountPayload
	JID string `json:"jid"`
}

func (a *ChatAdapter) payload(account Account, disabled bool) chatAccountPayload {
	return chatAccountPayload{
		accountPayload: baseAccountPayload(ServiceChat, account, disabled),
		JID:            a.jid(account),
	}
}

// Ensure idempotently creates or restores the XMPP account and its groups/MUC
// membership mapping.
func (a *ChatAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

// Update idempotently synchronises profile fields and group memberships.
func (a *ChatAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, strings.TrimSpace(account.ExternalID), a.payload(account, accountIsDisabled(account)))
}

// Disable blocks the XMPP account immediately.
func (a *ChatAdapter) Disable(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	return a.svc.disableAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Delete removes the XMPP account.
func (a *ChatAdapter) Delete(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	return a.svc.deleteAccount(ctx, strings.TrimSpace(account.ExternalID))
}

// Reconcile probes the backend health and triggers its own registry
// reconciliation through the shared health endpoint.
func (a *ChatAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}
