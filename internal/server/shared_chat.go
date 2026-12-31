package server

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// SharedChatConfig injects the Chat adapter and web target for one Server.
type SharedChatConfig struct {
	Adapter *sharedservices.ChatAdapter
}

type sharedChatState struct {
	mu       sync.Mutex
	adapter  *sharedservices.ChatAdapter
	proxies  map[string]*httputil.ReverseProxy
	proxyErr map[string]error
}

var sharedChatStates sync.Map // map[*Server]*sharedChatState

func (s *Server) sharedChatState() *sharedChatState {
	if existing, ok := sharedChatStates.Load(s); ok {
		return existing.(*sharedChatState)
	}
	state := &sharedChatState{proxies: map[string]*httputil.ReverseProxy{}, proxyErr: map[string]error{}}
	actual, _ := sharedChatStates.LoadOrStore(s, state)
	return actual.(*sharedChatState)
}

// ConfigureSharedChat injects (or clears) the Chat adapter for this server.
func (s *Server) ConfigureSharedChat(cfg SharedChatConfig) {
	state := s.sharedChatState()
	state.mu.Lock()
	state.adapter = cfg.Adapter
	state.mu.Unlock()
}

// SetSharedChatAdapter is a convenience wrapper around ConfigureSharedChat.
func (s *Server) SetSharedChatAdapter(adapter *sharedservices.ChatAdapter) {
	s.ConfigureSharedChat(SharedChatConfig{Adapter: adapter})
}

func (s *Server) resolveChatAdapter() (*sharedservices.ChatAdapter, bool, error) {
	state := s.sharedChatState()
	state.mu.Lock()
	injected := state.adapter
	state.mu.Unlock()
	if injected != nil {
		return injected, true, nil
	}
	cfg := sharedservices.RuntimeConfigFromEnv().Chat
	if strings.TrimSpace(cfg.HTTP.BaseURL) == "" {
		return nil, false, nil
	}
	adapter, err := sharedservices.NewChatAdapter(cfg)
	if err != nil {
		return nil, true, err
	}
	return adapter, true, nil
}

// SharedChatWebTarget returns the pod-local HTTPS web target for the configured
// Chat adapter, or an empty string when Chat is not configured with a web pod.
func (s *Server) SharedChatWebTarget() string {
	adapter, configured, err := s.resolveChatAdapter()
	if err != nil || !configured || adapter == nil {
		return ""
	}
	return adapter.WebTarget()
}

func sharedChatUpstreamError(w http.ResponseWriter, err error) {
	var upstream *sharedservices.UpstreamError
	if errors.As(err, &upstream) {
		switch upstream.StatusCode {
		case http.StatusNotFound:
			writeErr(w, http.StatusNotFound, "not_found", "compte Chat introuvable", nil)
			return
		case http.StatusForbidden:
			writeErr(w, http.StatusForbidden, "forbidden", "compte Chat désactivé", nil)
			return
		default:
			writeErr(w, http.StatusBadGateway, "upstream_error", "service Chat momentanément indisponible", nil)
			return
		}
	}
	writeErr(w, http.StatusBadGateway, "upstream_error", "service Chat momentanément indisponible", nil)
}

// handleSharedChatMe returns the caller's own non-secret Chat account metadata
// (status, JID, domain/server and connection URLs) without issuing or rotating
// an application password. Only the authenticated user's account is ever
// returned; no principal path/query selector exists.
func (s *Server) handleSharedChatMe(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent consulter leur accès Chat", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSharedChatUse, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	adapter, configured, cfgErr := s.resolveChatAdapter()
	if cfgErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "configuration Chat invalide", nil)
		return
	}
	if !configured || adapter == nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service Chat non configuré", nil)
		return
	}
	findAccount := func() (domain.SharedServiceAccount, bool, error) {
		accounts, listErr := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, sharedservices.ServiceChat)
		if listErr != nil {
			return domain.SharedServiceAccount{}, false, listErr
		}
		for _, account := range accounts {
			if account.PrincipalUID == p.UID {
				return account, true, nil
			}
		}
		return domain.SharedServiceAccount{}, false, nil
	}
	account, found, listErr := findAccount()
	if listErr != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
		return
	}
	if !found {
		if _, backfillErr := s.deps.Store.BackfillSharedServiceAccountsFor(r.Context(), ten.UID, sharedservices.ServiceChat); backfillErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "initialisation du compte Chat impossible", nil)
			return
		}
		account, found, listErr = findAccount()
		if listErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
			return
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "compte Chat introuvable", nil)
		return
	}
	meta, err := adapter.Metadata(sharedservices.AccountFromDomain(account))
	if err != nil {
		sharedChatUpstreamError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"serviceId":    "chat",
		"tenantUid":    ten.UID,
		"principalUid": account.PrincipalUID,
		"status":       account.Status,
		"jid":          meta.JID,
		"username":     meta.Username,
		"localpart":    meta.Localpart,
		"domain":       meta.Domain,
		"server":       meta.Server,
		"clientPort":   meta.ClientPort,
		"directTls":    meta.DirectTLS,
		"portalUrl":    meta.PortalURL,
		"webUrl":       meta.WebURL,
		"websocketUrl": meta.WebSocketURL,
		"boshUrl":      meta.BOSHURL,
	})
}

func (s *Server) handleSharedChatCredential(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent obtenir un accès Chat", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSharedChatUse, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	adapter, configured, cfgErr := s.resolveChatAdapter()
	if cfgErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "configuration Chat invalide", nil)
		return
	}
	if !configured || adapter == nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service Chat non configuré", nil)
		return
	}
	findAccount := func() (domain.SharedServiceAccount, bool, error) {
		accounts, listErr := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, sharedservices.ServiceChat)
		if listErr != nil {
			return domain.SharedServiceAccount{}, false, listErr
		}
		for _, account := range accounts {
			if account.PrincipalUID == p.UID {
				return account, true, nil
			}
		}
		return domain.SharedServiceAccount{}, false, nil
	}
	account, found, listErr := findAccount()
	if listErr != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
		return
	}
	if !found {
		if _, backfillErr := s.deps.Store.BackfillSharedServiceAccountsFor(r.Context(), ten.UID, sharedservices.ServiceChat); backfillErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "initialisation du compte Chat impossible", nil)
			return
		}
		account, found, listErr = findAccount()
		if listErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
			return
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "compte Chat introuvable", nil)
		return
	}
	if strings.EqualFold(strings.TrimSpace(account.Status), "Disabled") {
		writeErr(w, http.StatusForbidden, "forbidden", "compte Chat désactivé", nil)
		return
	}
	acc := sharedservices.AccountFromDomain(account)
	acc.Status = "Active"
	acc.Disabled = false
	if err := adapter.Ensure(r.Context(), acc); err != nil {
		s.record(r, p, ten.UID, "", "shared.chat.credential.issue", account.UID, "shared_service_account", "Failed", map[string]any{
			"accountUid": account.UID, "principalUid": p.UID, "serviceId": "chat",
		})
		sharedChatUpstreamError(w, err)
		return
	}
	credential, err := adapter.IssueCredential(r.Context(), acc)
	if err != nil {
		s.record(r, p, ten.UID, "", "shared.chat.credential.issue", account.UID, "shared_service_account", "Failed", map[string]any{
			"accountUid": account.UID, "principalUid": p.UID, "serviceId": "chat",
		})
		sharedChatUpstreamError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "shared.chat.credential.issue", account.UID, "shared_service_account", "Succeeded", map[string]any{
		"accountUid": account.UID, "principalUid": p.UID, "jid": credential.JID, "serviceId": "chat",
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	clientPort := credential.ClientPort
	if clientPort == 0 {
		clientPort = 5223
	}
	server := credential.Server
	if strings.TrimSpace(server) == "" {
		server = credential.Domain
	}
	localpart := credential.Localpart
	if strings.TrimSpace(localpart) == "" {
		localpart, _, _ = strings.Cut(credential.JID, "@")
	}
	portalURL := credential.PortalURL
	if strings.TrimSpace(portalURL) == "" {
		portalURL = credential.WebURL
	}
	if strings.TrimSpace(portalURL) == "" {
		portalURL = "https://" + credential.Domain + "/"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"serviceId":    "chat",
		"instance":     portalURL,
		"jid":          credential.JID,
		"username":     credential.Username,
		"localpart":    localpart,
		"domain":       credential.Domain,
		"server":       server,
		"clientPort":   clientPort,
		"directTls":    true,
		"password":     credential.Password,
		"portalUrl":    portalURL,
		"websocketUrl": credential.WebSocketURL,
		"boshUrl":      credential.BOSHURL,
		"webUrl":       credential.WebURL,
		"issuedAt":     time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleSharedChatSSO(w http.ResponseWriter, r *http.Request) {
	s.handleSharedChatPortalLogin(w, r, false)
}

// handleSharedChatAdmin is the admin-only Snikket portal entry point. It is
// authorized server-side from the Chat application admin role (or equivalent
// platform admin permissions) and never returns the Snikket service admin
// secret; it only issues the same short-lived portal login link.
func (s *Server) handleSharedChatAdmin(w http.ResponseWriter, r *http.Request) {
	s.handleSharedChatPortalLogin(w, r, true)
}

func (s *Server) handleSharedChatPortalLogin(w http.ResponseWriter, r *http.Request, adminOnly bool) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		if adminOnly {
			writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent administrer le service Chat", nil)
		} else {
			writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs peuvent utiliser le SSO Chat", nil)
		}
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return
	}
	if adminOnly {
		if !s.isChatAdmin(r.Context(), ten.UID, p) {
			writeErr(w, http.StatusForbidden, "forbidden", "administration Chat requise", nil)
			return
		}
	} else if s.forbid(w, p, rbac.ActionSharedChatUse, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	adapter, configured, cfgErr := s.resolveChatAdapter()
	if cfgErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "configuration Chat invalide", nil)
		return
	}
	if !configured || adapter == nil {
		writeErr(w, http.StatusServiceUnavailable, "shared_service_unavailable", "service Chat non configuré", nil)
		return
	}
	findAccount := func() (domain.SharedServiceAccount, bool, error) {
		accounts, listErr := s.deps.Store.ListSharedServiceAccounts(r.Context(), ten.UID, sharedservices.ServiceChat)
		if listErr != nil {
			return domain.SharedServiceAccount{}, false, listErr
		}
		for _, account := range accounts {
			if account.PrincipalUID == p.UID {
				return account, true, nil
			}
		}
		return domain.SharedServiceAccount{}, false, nil
	}
	account, found, listErr := findAccount()
	if listErr != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
		return
	}
	if !found {
		if _, backfillErr := s.deps.Store.BackfillSharedServiceAccountsFor(r.Context(), ten.UID, sharedservices.ServiceChat); backfillErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "initialisation du compte Chat impossible", nil)
			return
		}
		account, found, listErr = findAccount()
		if listErr != nil {
			writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du compte Chat impossible", nil)
			return
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "compte Chat introuvable", nil)
		return
	}
	if strings.EqualFold(strings.TrimSpace(account.Status), "Disabled") {
		writeErr(w, http.StatusForbidden, "forbidden", "compte Chat désactivé", nil)
		return
	}
	acc := sharedservices.AccountFromDomain(account)
	acc.Status = "Active"
	acc.Disabled = false
	if err := adapter.Ensure(r.Context(), acc); err != nil {
		sharedChatUpstreamError(w, err)
		return
	}
	var link string
	if adminOnly {
		link, err = adapter.PortalAdminLoginURL(r.Context(), acc)
	} else {
		link, err = adapter.PortalLoginURL(r.Context(), acc)
	}
	if err != nil {
		sharedChatUpstreamError(w, err)
		return
	}
	action := "shared.chat.sso"
	if adminOnly {
		action = "shared.chat.admin"
	}
	s.record(r, p, ten.UID, "", action, account.UID, "shared_service_account", "Succeeded", map[string]any{
		"accountUid": account.UID, "principalUid": p.UID, "serviceId": "chat",
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, link, http.StatusFound)
}

func (s *Server) chatProxy(target string) (*httputil.ReverseProxy, error) {
	state := s.sharedChatState()
	state.mu.Lock()
	if proxy := state.proxies[target]; proxy != nil {
		state.mu.Unlock()
		return proxy, nil
	}
	if cachedErr := state.proxyErr[target]; cachedErr != nil {
		state.mu.Unlock()
		return nil, cachedErr
	}
	state.mu.Unlock()

	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("cible web Chat invalide")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if u.Scheme == "https" {
		pool := x509.NewCertPool()
		added := false
		if s.pki != nil {
			if raw, terr := s.pki.TrustBundlePEM(); terr == nil {
				added = pool.AppendCertsFromPEM(raw) || added
			}
		}
		if raw := strings.TrimSpace(s.cfg.CAFile); raw != "" {
			if caRaw, cerr := readCAFile(raw); cerr == nil {
				added = pool.AppendCertsFromPEM(caRaw) || added
			}
		}
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if added {
			tlsCfg.RootCAs = pool
		}
		transport.TLSClientConfig = tlsCfg
	}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.Out.Host = pr.In.Host
			if pr.In.Header.Get("X-Forwarded-Host") == "" {
				pr.Out.Header.Set("X-Forwarded-Host", pr.In.Host)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeErr(w, http.StatusBadGateway, "upstream_error", "service Chat momentanément indisponible", nil)
		},
	}
	state.mu.Lock()
	if existing := state.proxies[target]; existing != nil {
		state.mu.Unlock()
		return existing, nil
	}
	state.proxies[target] = proxy
	state.mu.Unlock()
	return proxy, nil
}

func readCAFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
