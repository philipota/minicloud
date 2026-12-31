package sharedservices

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/chatjid"
)

// ChatConfig configures the MiniCloud Chat adapter (internal Snikket/Prosody
// backend). Domain is the canonical XMPP domain; the opaque control-plane
// external ID is never reused as a JID. PublicURL and WebTarget describe the
// public chat front and the pod-local web target routed by the ingress.
type ChatConfig struct {
	HTTP           HTTPOptions
	Domain         string
	PublicURL      string
	PortalURL      string
	WebTarget      string
	C2STargetPort  int
	TURNTargetPort int
}

// ChatAdapter provisioning contract:
//
//	PUT    /accounts/{externalID}          ensure/update account and groups
//	POST   /accounts/{externalID}/disable  block account immediately
//	DELETE /accounts/{externalID}          remove account (404 is idempotent)
//	POST   /accounts/{externalID}/credential issue/rotate application credential
//	GET    /health                         reconcile/health probe
type ChatAdapter struct {
	svc            *httpService
	domain         string
	publicURL      string
	portalURL      string
	webTarget      string
	c2sTargetPort  int
	turnTargetPort int
}

func NewChatAdapter(cfg ChatConfig) (*ChatAdapter, error) {
	svc, err := newHTTPService(ServiceChat, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	domain := cfg.Domain
	if strings.TrimSpace(domain) == "" {
		domain = chatjid.DefaultDomain
	}
	normalizedDomain, err := chatjid.NormalizeDomain(domain)
	if err != nil {
		return nil, errors.New("chat: domaine XMPP invalide")
	}
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL == "" {
		publicURL = "https://" + normalizedDomain
	}
	u, err := url.Parse(publicURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("chat: URL publique invalide")
	}
	portalURL := strings.TrimRight(strings.TrimSpace(cfg.PortalURL), "/")
	if portalURL == "" {
		portalURL = publicURL
	}
	portalParsed, err := url.Parse(portalURL)
	if err != nil || portalParsed.Host == "" || (portalParsed.Scheme != "http" && portalParsed.Scheme != "https") || portalParsed.User != nil || portalParsed.RawQuery != "" || portalParsed.Fragment != "" {
		return nil, errors.New("chat: URL portail invalide")
	}
	webTarget := strings.TrimSpace(cfg.WebTarget)
	if webTarget != "" {
		tu, terr := url.Parse(webTarget)
		if terr != nil || tu.Host == "" || (tu.Scheme != "http" && tu.Scheme != "https") || tu.User != nil || tu.RawQuery != "" || tu.Fragment != "" {
			return nil, errors.New("chat: cible web invalide")
		}
	}
	if cfg.C2STargetPort < 0 || cfg.C2STargetPort > 65535 {
		return nil, errors.New("chat: port c2s cible invalide")
	}
	if cfg.TURNTargetPort < 0 || cfg.TURNTargetPort > 65535 {
		return nil, errors.New("chat: port TURN cible invalide")
	}
	return &ChatAdapter{svc: svc, domain: normalizedDomain, publicURL: publicURL, portalURL: portalURL, webTarget: webTarget, c2sTargetPort: cfg.C2STargetPort, turnTargetPort: cfg.TURNTargetPort}, nil
}

func (a *ChatAdapter) ServiceID() string { return ServiceChat }

func (a *ChatAdapter) Domain() string { return a.domain }

func (a *ChatAdapter) PublicURL() string { return a.publicURL }

func (a *ChatAdapter) PortalURL() string { return a.portalURL }

func (a *ChatAdapter) WebTarget() string { return a.webTarget }

// C2STargetPort returns the pod-local loopback host port of the native Snikket
// direct-TLS c2s listener used by the Corvus TLS re-origination bridge, or zero
// when not tracked.
func (a *ChatAdapter) C2STargetPort() int { return a.c2sTargetPort }

// TURNTargetPort returns the pod-local loopback plaintext TURN/TCP port used
// by the Corvus public TURN-over-TLS termination stream, or zero when absent.
func (a *ChatAdapter) TURNTargetPort() int { return a.turnTargetPort }

func (a *ChatAdapter) jid(account Account) (string, error) {
	return chatjid.CanonicalJID(account.ExternalID, a.domain)
}

type chatAccountPayload struct {
	accountPayload
	JID string `json:"jid"`
}

func (a *ChatAdapter) payload(account Account, disabled bool) (chatAccountPayload, error) {
	jid, err := a.jid(account)
	if err != nil {
		return chatAccountPayload{}, errors.New("chat: JID canonique invalide")
	}
	return chatAccountPayload{
		accountPayload: baseAccountPayload(ServiceChat, account, disabled),
		JID:            jid,
	}, nil
}

// Ensure idempotently creates or restores the XMPP account and its groups/MUC
// membership mapping.
func (a *ChatAdapter) Ensure(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	payload, err := a.payload(account, accountIsDisabled(account))
	if err != nil {
		return err
	}
	return a.svc.ensureAccount(ctx, strings.TrimSpace(account.ExternalID), payload)
}

// Update idempotently synchronises profile fields and group memberships.
func (a *ChatAdapter) Update(ctx context.Context, account Account) error {
	if err := validateAccount(ServiceChat, account); err != nil {
		return err
	}
	payload, err := a.payload(account, accountIsDisabled(account))
	if err != nil {
		return err
	}
	return a.svc.updateAccount(ctx, strings.TrimSpace(account.ExternalID), payload)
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

// ChatMetadata is the non-secret account/connection metadata for a Chat
// account. It can be returned without issuing or rotating an application
// password.
type ChatMetadata struct {
	JID          string
	Username     string
	Localpart    string
	Domain       string
	Server       string
	ClientPort   int
	DirectTLS    bool
	PortalURL    string
	WebURL       string
	WebSocketURL string
	BOSHURL      string
}

// Metadata derives the canonical JID and connection URLs for an account from
// adapter configuration only; it never calls the credential endpoint and never
// exposes a password.
func (a *ChatAdapter) Metadata(account Account) (ChatMetadata, error) {
	jid, err := a.jid(account)
	if err != nil {
		return ChatMetadata{}, errors.New("chat: JID canonique invalide")
	}
	localpart, _, _ := strings.Cut(jid, "@")
	wsBase := a.publicURL
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	portalURL := a.portalURL + "/"
	return ChatMetadata{
		JID:          jid,
		Username:     localpart,
		Localpart:    localpart,
		Domain:       a.domain,
		Server:       a.domain,
		ClientPort:   5223,
		DirectTLS:    true,
		PortalURL:    portalURL,
		WebURL:       portalURL,
		WebSocketURL: wsBase + "/xmpp-websocket",
		BOSHURL:      a.publicURL + "/http-bind",
	}, nil
}

// ChatCredential is the one-time application credential returned by the Chat
// backend. It must only be delivered in an authorized TLS response.
type ChatCredential struct {
	JID          string `json:"jid"`
	Username     string `json:"username,omitempty"`
	Localpart    string `json:"localpart,omitempty"`
	Domain       string `json:"domain,omitempty"`
	Server       string `json:"server,omitempty"`
	ClientPort   int    `json:"clientPort,omitempty"`
	DirectTLS    bool   `json:"directTls"`
	Password     string `json:"password"`
	PortalURL    string `json:"portalUrl,omitempty"`
	WebSocketURL string `json:"websocketUrl"`
	BOSHURL      string `json:"boshUrl,omitempty"`
	WebURL       string `json:"webUrl,omitempty"`
}

// IssueCredential asks the backend to generate (or rotate) the application
// password for an existing account and returns the one-time secret. Error
// values never include the credential or response body.
func (a *ChatAdapter) IssueCredential(ctx context.Context, account Account) (ChatCredential, error) {
	if err := validateAccount(ServiceChat, account); err != nil {
		return ChatCredential{}, err
	}
	expectedJID, err := a.jid(account)
	if err != nil {
		return ChatCredential{}, errors.New("chat: JID canonique invalide")
	}
	var out ChatCredential
	if err := a.svc.doJSON(ctx, http.MethodPost, a.svc.accountPath(strings.TrimSpace(account.ExternalID))+"/credential", nil, &out); err != nil {
		return ChatCredential{}, err
	}
	if strings.TrimSpace(out.Password) == "" {
		return ChatCredential{}, errors.New("chat: réponse de credential invalide")
	}
	out.JID = strings.TrimSpace(out.JID)
	if out.JID == "" {
		out.JID = expectedJID
	}
	if !strings.EqualFold(out.JID, expectedJID) {
		return ChatCredential{}, errors.New("chat: JID de credential incohérent")
	}
	if strings.TrimSpace(out.Domain) == "" {
		out.Domain = a.domain
	}
	localpart, _, _ := strings.Cut(expectedJID, "@")
	if strings.TrimSpace(out.Username) == "" {
		out.Username = localpart
	}
	if strings.TrimSpace(out.Localpart) == "" {
		out.Localpart = localpart
	}
	if strings.TrimSpace(out.Server) == "" {
		out.Server = out.Domain
	}
	if out.ClientPort == 0 {
		out.ClientPort = 5223
	}
	out.DirectTLS = true
	domain := a.domain
	wsBase := a.publicURL
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	if strings.TrimSpace(out.WebSocketURL) == "" {
		out.WebSocketURL = wsBase + "/xmpp-websocket"
	}
	if strings.TrimSpace(out.BOSHURL) == "" {
		out.BOSHURL = a.publicURL + "/http-bind"
	}
	if strings.TrimSpace(out.PortalURL) == "" {
		out.PortalURL = a.portalURL + "/"
	}
	if strings.TrimSpace(out.WebURL) == "" {
		out.WebURL = a.portalURL + "/"
	}
	if strings.TrimSpace(out.Domain) == "" {
		out.Domain = domain
	}
	return out, nil
}

// PortalLoginURL asks the Chat backend for a short-lived one-time login link
// to the Snikket web portal for an existing account. The URL contains a
// single-use authorization code and must only be used in a no-store redirect.
func (a *ChatAdapter) PortalLoginURL(ctx context.Context, account Account) (string, error) {
	return a.portalLoginURL(ctx, account, false)
}

// PortalAdminLoginURL asks the Chat backend for a short-lived admin login link
// that lands on the Snikket administration panel instead of the account home.
// The MiniCloud server authorizes the admin role before requesting it.
func (a *ChatAdapter) PortalAdminLoginURL(ctx context.Context, account Account) (string, error) {
	return a.portalLoginURL(ctx, account, true)
}

func (a *ChatAdapter) portalLoginURL(ctx context.Context, account Account, admin bool) (string, error) {
	if err := validateAccount(ServiceChat, account); err != nil {
		return "", err
	}
	expectedJID, err := a.jid(account)
	if err != nil {
		return "", errors.New("chat: JID canonique invalide")
	}
	_ = expectedJID
	var out struct {
		URL string `json:"url"`
	}
	var payload any
	if admin {
		payload = map[string]any{"admin": true}
	}
	if err := a.svc.doJSON(ctx, http.MethodPost, a.svc.accountPath(strings.TrimSpace(account.ExternalID))+"/portal-login", payload, &out); err != nil {
		return "", err
	}
	link := strings.TrimSpace(out.URL)
	expectedPath := "/login_result"
	if admin {
		expectedPath = "/minicloud-admin"
	}
	parsed, perr := url.Parse(link)
	if perr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.Fragment != "" || parsed.Path != expectedPath ||
		strings.TrimSpace(parsed.Query().Get("code")) == "" {
		return "", errors.New("chat: lien SSO portail invalide")
	}
	allowedHost := ""
	if base, err := url.Parse(a.portalURL); err == nil {
		allowedHost = strings.ToLower(base.Host)
	}
	if allowedHost == "" {
		if base, err := url.Parse(a.publicURL); err == nil {
			allowedHost = strings.ToLower(base.Host)
		}
	}
	if allowedHost != "" && !strings.EqualFold(parsed.Host, allowedHost) {
		return "", errors.New("chat: hôte SSO portail incohérent")
	}
	return link, nil
}

// Reconcile probes the backend health and triggers its own registry
// reconciliation through the shared health endpoint.
func (a *ChatAdapter) Reconcile(ctx context.Context) error {
	return a.svc.reconcile(ctx)
}
