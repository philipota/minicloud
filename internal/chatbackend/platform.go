package chatbackend

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/providers"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/version"
)

const (
	// PlatformBackendContainerPort is the pod-local plaintext Chat API port.
	PlatformBackendContainerPort = 18091
	// PlatformBackendHostPort is the loopback TLS port consumed by MiniCloud.
	PlatformBackendHostPort = 18094
	// PlatformWebContainerPort is the Snikket web proxy HTTP listener port.
	PlatformWebContainerPort = 8080
	// PlatformWebHostPort is the loopback TLS port routed by MiniCloud ingress.
	PlatformWebHostPort = 18092
	// PlatformC2SContainerPort is the native Snikket/Prosody direct-TLS c2s
	// port using the internal CA certificate. It is published on host loopback
	// (NoTLS, the container already speaks TLS) and reached by the Corvus
	// same-pod TLS re-origination bridge; never exposed publicly in clear.
	PlatformC2SContainerPort = 5223
	// PlatformC2SHostPort is the host loopback port consumed by Corvus.
	PlatformC2SHostPort = 18093
	// PlatformClientTLSPort is the public direct-TLS XMPP port (XEP-0368).
	PlatformClientTLSPort = 5223
	// PlatformTURNPlainHostPort is the loopback TCP port of the Snikket TURN
	// plaintext listener. Corvus terminates public TURN TLS on port 5349 with
	// the public ACME certificate and forwards plaintext TURN/TCP here.
	PlatformTURNPlainHostPort = 18095
	// PlatformTURNContainerPort is the coturn listening port inside the pod.
	PlatformTURNContainerPort = 3478
	// PlatformTURNTLSContainerPort is the public TURN-over-TLS port advertised
	// to Snikket clients by Prosody XEP-0215 (terminated by Corvus).
	PlatformTURNTLSContainerPort = 5349
	// PlatformTURNRelayMinPort/PlatformTURNRelayMaxPort bound the UDP relay
	// range used for Snikket audio/video calls. The range is published to the
	// host and must be forwarded by the router NAT with identical ports.
	PlatformTURNRelayMinPort = 49200
	PlatformTURNRelayMaxPort = 49209
	// PlatformTURNExternalModulePath overrides the built-in Snikket Prosody
	// module so XEP-0215 advertises only TURN over TLS (turns:chat.<domain>:5349)
	// and never exposes plaintext TURN/STUN on port 3478 publicly.
	PlatformTURNExternalModulePath = "/usr/lib/prosody/modules/mod_turn_external.lua"
	// PlatformSidecarBinaryPath is the shared minicloud-sidecar mount point.
	PlatformSidecarBinaryPath = "/usr/local/bin/minicloud-sidecar"
	// PlatformSecretRef stores the control-plane backend bearer token.
	PlatformSecretRef = "secret://platform/chat/backend-token"
	// PlatformPortalSecretRef stores the Snikket web portal session secret.
	PlatformPortalSecretRef = "secret://platform/chat/portal-secret-key"
	// PlatformAdminSecretRef stores the internal Snikket service admin password.
	PlatformAdminSecretRef = "secret://platform/chat/snikket-admin-password"
	// PlatformSSOSecretRef protects the loopback Prosody portal-SSO endpoint.
	PlatformSSOSecretRef = "secret://platform/chat/sso-token"
	// PlatformPortalSSOModulePath and PlatformPortalSSOConfigPath mount the
	// MiniCloud Identity -> Snikket web portal login bridge.
	PlatformPortalSSOModulePath = "/etc/prosody/modules/mod_minicloud_portal_sso.lua"
	PlatformPortalSSOConfigPath = "/snikket/prosody/zz-minicloud-sso.cfg.lua"
	// PlatformAdminLoginPath is the same-origin nginx bridge that redeems a
	// one-time Snikket portal login link and then lands on /admin/.
	PlatformAdminLoginPath = "/minicloud-admin"
	platformAdminLoginFile = "/etc/nginx/minicloud-admin.html"

	platformPortalInternalPort = 5765
)

// PlatformEmbeddedEnabled reports whether minicloudd should deploy and own the
// shared Chat backend pod itself instead of using an external backend URL.
func PlatformEmbeddedEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_EMBEDDED")))
	return raw == "1" || raw == "true" || raw == "yes" || raw == "on"
}

var platformUIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// PlatformSecretStore is the subset of the control-plane secret service used
// for the embedded Chat backend secrets.
type PlatformSecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
	Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

// PlatformConfig configures the standardized platform Chat pod.
type PlatformConfig struct {
	Runtime        cloudruntime.Runtime
	Secrets        PlatformSecretStore
	StateDir       string
	ResourceUID    string
	Domain         string
	PublicURL      string
	AdminEmail     string
	Image          string
	PortalImage    string
	ProxyImage     string
	CertificatePEM []byte
	PrivateKeyPEM  []byte
	// TURNInternalIP optionally pins the pod-local IP coturn maps to the
	// public address for TURN relay candidates behind NAT.
	TURNInternalIP string
}

// PlatformResult describes the deployed platform Chat pod to the control plane.
type PlatformResult struct {
	ResourceUID    string
	PodName        string
	BackendURL     string
	CAFile         string
	BearerToken    string `json:"-"`
	Domain         string
	PublicURL      string
	PortalURL      string
	WebTarget      string
	C2STargetPort  int
	TURNTargetPort int
	WebSocketURL   string
	BOSHURL        string
	WebURL         string
	Deployed       bool
	Skipped        bool
	Running        bool
}

type platformState struct {
	ResourceUID string `json:"resourceUid"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PlatformManager ensures the shared Chat backend runs as a standard MiniCloud
// pod with the official Snikket server, web portal and web proxy sidecars.
type PlatformManager struct {
	cfg PlatformConfig
	mu  sync.Mutex
}

func normalizePlatformConfig(cfg PlatformConfig) (PlatformConfig, error) {
	domain := strings.TrimSpace(cfg.Domain)
	if domain == "" {
		domain = chatjid.DefaultDomain
	}
	normalizedDomain, err := chatjid.NormalizeDomain(domain)
	if err != nil {
		return PlatformConfig{}, err
	}
	publicURL := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if publicURL == "" {
		publicURL = "https://" + normalizedDomain
	}
	if !strings.HasPrefix(publicURL, "https://") && !strings.HasPrefix(publicURL, "http://") {
		return PlatformConfig{}, errors.New("chatbackend: URL publique invalide")
	}
	if !safeLine(publicURL, 512) {
		return PlatformConfig{}, errors.New("chatbackend: URL publique invalide")
	}
	cfg.Domain = normalizedDomain
	cfg.PublicURL = publicURL
	adminEmail := strings.TrimSpace(cfg.AdminEmail)
	if adminEmail == "" {
		adminEmail = "admin@" + normalizedDomain
	}
	if !safeLine(adminEmail, 254) || !strings.Contains(adminEmail, "@") {
		return PlatformConfig{}, errors.New("chatbackend: email admin Snikket invalide")
	}
	cfg.AdminEmail = adminEmail
	if ip := strings.TrimSpace(cfg.TURNInternalIP); ip != "" {
		if net.ParseIP(ip) == nil {
			return PlatformConfig{}, errors.New("chatbackend: IP interne TURN invalide")
		}
		cfg.TURNInternalIP = ip
	}
	if strings.TrimSpace(cfg.Image) == "" {
		cfg.Image = images.SnikketServerStable
	}
	if strings.TrimSpace(cfg.PortalImage) == "" {
		cfg.PortalImage = images.SnikketWebPortalStable
	}
	if strings.TrimSpace(cfg.ProxyImage) == "" {
		cfg.ProxyImage = images.SnikketWebProxyStable
	}
	for _, image := range []string{cfg.Image, cfg.PortalImage, cfg.ProxyImage} {
		if err := cloudruntime.ValidateImageRef(image); err != nil {
			return PlatformConfig{}, fmt.Errorf("chatbackend: %w", err)
		}
	}
	return cfg, nil
}

func NewPlatformManager(cfg PlatformConfig) (*PlatformManager, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("chatbackend: runtime requis")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("chatbackend: secret store requis")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("chatbackend: state dir requis")
	}
	if cfg.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(strings.TrimSpace(cfg.ResourceUID))) {
		return nil, errors.New("chatbackend: identifiant de ressource Chat invalide")
	}
	normalized, err := normalizePlatformConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &PlatformManager{cfg: normalized}, nil
}

func (m *PlatformManager) statePath() string {
	return filepath.Join(m.cfg.StateDir, "platform-chat.json")
}

func (m *PlatformManager) loadState() (platformState, bool, error) {
	raw, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return platformState{}, false, nil
	}
	if err != nil {
		return platformState{}, false, err
	}
	var state platformState
	if err := json.Unmarshal(raw, &state); err != nil {
		return platformState{}, false, errors.New("chatbackend: état plateforme invalide")
	}
	if state.ResourceUID != "" && !platformUIDRE.MatchString(strings.ToLower(state.ResourceUID)) {
		return platformState{}, false, errors.New("chatbackend: identifiant de ressource Chat persisté invalide")
	}
	return state, true, nil
}

func (m *PlatformManager) saveState(state platformState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return errors.New("chatbackend: sérialisation état plateforme impossible")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(m.cfg.StateDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.cfg.StateDir, ".platform-chat-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, m.statePath()); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func ensurePlatformSecret(ctx context.Context, secrets PlatformSecretStore, ref string, nBytes int) (string, error) {
	raw, err := secrets.Reveal(ctx, "", ref)
	if err == nil && len(raw) > 0 {
		return string(raw), nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("chatbackend: génération du secret backend impossible")
	}
	value := hex.EncodeToString(buf)
	if _, err := secrets.Put(ctx, "", "platform/chat", ref, []byte(value)); err != nil {
		if errors.Is(err, store.ErrConflict) {
			raw, rerr := secrets.Reveal(ctx, "", ref)
			if rerr != nil {
				return "", rerr
			}
			return string(raw), nil
		}
		return "", err
	}
	return value, nil
}

func publicURLs(domain, publicURL string) (portalURL, webSocketURL, boshURL string) {
	publicURL = strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if publicURL == "" {
		publicURL = "https://" + domain
	}
	wsBase := publicURL
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	return publicURL, wsBase + "/xmpp-websocket", publicURL + "/http-bind"
}

func ensurePlatformCertificate(cfg PlatformConfig, uid string) ([]byte, []byte, error) {
	if len(cfg.CertificatePEM) > 0 && len(cfg.PrivateKeyPEM) > 0 {
		return cfg.CertificatePEM, cfg.PrivateKeyPEM, nil
	}
	mgr, err := pki.NewManager(cfg.StateDir)
	if err != nil {
		return nil, nil, err
	}
	if err := mgr.Ensure(); err != nil {
		return nil, nil, err
	}
	short := uid
	if len(short) > 8 {
		short = short[:8]
	}
	req := pki.CertificateRequest{
		CommonName: cfg.Domain,
		DNSNames:   []string{cfg.Domain, "groups." + cfg.Domain, "share." + cfg.Domain},
		ServerAuth: true,
	}
	issued, _, _, err := mgr.EnsureLeaf("chat-prosody-"+short, req, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	certPEM := append([]byte(nil), issued.CertificatePEM...)
	certPEM = append(certPEM, issued.ChainPEM...)
	if len(certPEM) == 0 {
		certPEM = issued.FullChainPEM
	}
	return certPEM, issued.PrivateKeyPEM, nil
}

func fallbackCertificate(domain string) ([]byte, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{domain, "groups." + domain, "share." + domain},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}

// SnikketProxyStartupConfig replicates the official snikket-web-proxy routing
// (portal, Prosody BOSH/WebSocket/admin/invites/upload) while listening in
// plaintext on the pod loopback behind MiniCloud's internal-CA TLS sidecar.
const SnikketProxyStartupConfig = `server {
    listen ${SNIKKET_TWEAK_HTTP_PORT};
    server_name ${SNIKKET_DOMAIN_ASCII};

    root /var/www/html;

    location = /minicloud-admin {
        root /etc/nginx;
        try_files /minicloud-admin.html =404;
        default_type text/html;
        add_header Cache-Control "no-store" always;
        add_header Referrer-Policy "no-referrer" always;
    }
    location / {
        try_files $uri /static/$uri @portal;
    }
    location /admin_api {
        try_files none @prosody;
    }
    location /invites_api {
        try_files none @prosody;
    }
    location /invites_bootstrap {
        try_files none @prosody;
    }
    location /share {
        alias /usr/share/javascript;
    }
    location /upload {
        client_max_body_size 104857616;
        proxy_request_buffering off;
        proxy_http_version 1.1;
        try_files none @prosody;
    }
    location /http-bind {
        try_files none @prosodyws;
    }
    location /xmpp-websocket {
        try_files none @prosodyws;
    }
    location = /.well-known/host-meta {
        try_files none @prosody;
    }
    location = /.well-known/host-meta.json {
        try_files none @prosody;
    }
    location @portal {
        proxy_pass http://${SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT};
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
    location @prosody {
        proxy_request_buffering off;
        proxy_http_version 1.1;
        proxy_pass http://${SNIKKET_TWEAK_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_INTERNAL_HTTP_PORT};
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
    location @prosodyws {
        proxy_pass http://${SNIKKET_TWEAK_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_INTERNAL_HTTP_PORT};
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header Connection $http_connection;
        proxy_set_header Upgrade $http_upgrade;
        proxy_read_timeout 900s;
    }
    location /_health/portal {
        proxy_pass http://${SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT}/_health;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
    location /_health/xmpp {
        proxy_pass http://${SNIKKET_TWEAK_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_INTERNAL_HTTP_PORT}/host_status_check;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}

server {
    listen ${SNIKKET_TWEAK_HTTP_PORT};
    server_name groups.${SNIKKET_DOMAIN_ASCII};
    return 301 https://${SNIKKET_DOMAIN}/;
}

server {
    listen ${SNIKKET_TWEAK_HTTP_PORT};
    server_name share.${SNIKKET_DOMAIN_ASCII};
    location / {
        return 301 https://${SNIKKET_DOMAIN}/;
    }
    location /upload/ {
        client_max_body_size 104857616;
        proxy_request_buffering off;
        proxy_http_version 1.1;
        proxy_pass http://${SNIKKET_TWEAK_INTERNAL_HTTP_HOST}:${SNIKKET_TWEAK_INTERNAL_HTTP_PORT};
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}
`

// platformTURNExternalModule replaces Snikket's mod_turn_external so clients
// only receive the TURN-over-TLS service (XEP-0215 turns/tcp on 5349). MiniCloud
// deliberately does not publish plaintext TURN/STUN on 3478; Corvus terminates
// TLS on 5349 and forwards plaintext TURN/TCP to the pod's loopback listener.
const platformTURNExternalModule = `local secret = module:get_option_string("turn_external_secret");
local host = module:get_option_string("turn_external_host", module.host);
local tls_port = module:get_option_integer("turn_external_tls_port", nil, 1, 65535);
local user = module:get_option_string("turn_external_user");
local ttl = module:get_option_period("turn_external_ttl", "1 day");

if not secret then
	module:log_status("error", "Failed to initialize: turn_external_secret is not set");
	return;
end
if not tls_port then
	module:log_status("error", "MiniCloud Snikket requires TURN over TLS; turn_external_tls_port is not set");
	return;
end

module:depends "external_services";
-- Only advertise TURN over TLS. Plain STUN/TURN endpoints are intentionally
-- omitted because MiniCloud never exposes port 3478 publicly.
module:add_item("external_service", {
	type = "turns";
	transport = "tcp";
	host = host;
	port = tls_port;
	username = user;
	secret = secret;
	ttl = ttl;
});
`

const platformPortalSSOModule = `local json = require "prosody.util.json";
local oauth2 = module:depends("http_oauth2");

local sso_token = module:get_option_string("minicloud_sso_guard", os.getenv("MINICLOUD_SSO_TOKEN") or "");
local link_ttl = module:get_option_period("minicloud_sso_ttl", 120);
local client_store = module:open_store("portal_login_client");
local client_version = 1;

local function new_client_metadata()
	return {
		client_name = "Snikket web portal";
		client_uri = "https://"..module.host;
		redirect_uris = { "https://"..module.host.."/login_result" };
		application_type = "web";
		grant_types = { "password"; "authorization_code" };
		response_types = { "code" };
		token_endpoint_auth_method = "client_secret_basic";
		scope = "prosody:restricted prosody:registered prosody:admin";
		software_id = "22aa246e-4373-51cb-bcaa-9f73bb235b84";
	};
end

local portal_client;
local function get_portal_client()
	if portal_client then return portal_client; end
	local stored = client_store:get(nil);
	if stored and stored.version == client_version and oauth2.check_client(stored.client_id) then
		portal_client = stored;
		return portal_client;
	end
	local client, err = oauth2.create_client(new_client_metadata());
	if not client then return nil, err; end
	local new_client = { version = client_version; client_id = client.client_id; };
	new_client["client_secret"] = client.client_secret;
	local ok, store_err = client_store:set(nil, new_client);
	if not ok then return nil, store_err; end
	portal_client = new_client;
	return portal_client;
end

local function authorized(request)
	if not sso_token or sso_token == "" then return false; end
	local value = (request.headers.authorization or ""):match("^Bearer%s+(.+)$");
	return value ~= nil and value == sso_token;
end

local function reply(status, body)
	return {
		status_code = status;
		headers = { content_type = "application/json"; cache_control = "no-store" };
		body = json.encode(body);
	};
end

module:provides("http", {
	default_path = "/minicloud_sso";
	route = {
		["POST /login"] = function(event)
			local request = event.request;
			if not authorized(request) then
				return reply(401, { error = "unauthorized" });
			end
			if not request.body or request.body == "" then
				return reply(422, { error = "invalid_request" });
			end
			local ok, body = pcall(json.decode, request.body);
			if not ok or type(body) ~= "table" or type(body.jid) ~= "string" then
				return reply(422, { error = "invalid_request" });
			end
			local username, host = body.jid:match("^([%w%._%-]+)@([%w%._%-]+)$");
			if not username or host ~= module.host then
				return reply(422, { error = "invalid_jid" });
			end
			local role = body.role == "prosody:admin" and "prosody:admin" or "prosody:registered";
			local client, err = get_portal_client();
			if not client then
				module:log("warn", "Unable to prepare portal OAuth2 client: %s", tostring(err));
				return reply(500, { error = "client_unavailable" });
			end
			local link = oauth2.create_authorization_code(client.client_id, body.jid, role, {
				code_ttl = link_ttl;
				require_role = true;
			});
			if not link then
				module:log("warn", "Unable to create SSO portal login link");
				return reply(500, { error = "link_unavailable" });
			end
			return reply(200, { url = link });
		end;
	};
});
`

const platformPortalSSOConfig = `VirtualHost (ENV_SNIKKET_DOMAIN)
modules_enabled:append { "minicloud_portal_sso" };
-- Corvus terminates public TLS and re-originates a separate TLS leg to
-- Prosody, so SCRAM channel binding (tls-exporter) can never match the
-- client's outer TLS session. Do not advertise *-PLUS mechanisms; XMPP
-- clients fall back to SCRAM-SHA-1 over their verified TLS stream.
disable_sasl_mechanisms = { "PLAIN", "OAUTHBEARER", "SCRAM-SHA-1-PLUS" };
`

// platformChatAdminLoginPage redeems a one-time Snikket portal login link with
// same-origin credential cookies, then opens the Snikket admin panel directly.
// The authorization code is bound to the admin OAuth2 role by Prosody SSO.
const platformChatAdminLoginPage = `<!doctype html>
<html lang="fr">
  <head>
    <meta charset="utf-8">
    <meta name="referrer" content="no-referrer">
    <title>Administration Snikket</title>
  </head>
  <body>
    <p>Connexion à l'administration Snikket en cours…</p>
    <script>
      (async function () {
        var params = new URLSearchParams(window.location.search);
        var code = params.get("code") || "";
        window.history.replaceState(null, "", "/minicloud-admin");
        if (!code) {
          document.body.textContent = "Lien de connexion Administration Snikket invalide ou expiré. Rouvrez le service depuis le portail MiniCloud.";
          return;
        }
        try {
          var page = await fetch("/login_result?code=" + encodeURIComponent(code), {
            method: "GET",
            credentials: "same-origin",
            cache: "no-store"
          });
          if (!page.ok) throw new Error("login_result");
          var html = await page.text();
          var doc = new DOMParser().parseFromString(html, "text/html");
          var form = doc.querySelector("#login-link-form") || doc.querySelector("form[action='/login_result']");
          if (!form) throw new Error("form");
          var body = new URLSearchParams();
          for (var i = 0; i < form.elements.length; i++) {
            var el = form.elements[i];
            if (el.name) body.append(el.name, el.value || "");
          }
          var posted = await fetch("/login_result", {
            method: "POST",
            credentials: "same-origin",
            cache: "no-store",
            headers: { "Content-Type": "application/x-www-form-urlencoded" },
            body: body.toString()
          });
          if (!posted.ok) throw new Error("login");
          window.location.replace("/admin/");
        } catch (err) {
          document.body.textContent = "Connexion à l'administration Snikket impossible. Rouvrez le service depuis le portail MiniCloud.";
        }
      })();
    </script>
  </body>
</html>
`

// PlatformContainerSpec returns the hardened standard pod spec for the shared
// Chat backend: minicloud-sidecar chat-backend (app), the official Snikket
// server, the official Snikket web portal and the official Snikket web proxy.
func PlatformContainerSpec(uid, backendToken, adminPassword, portalSecretKey, ssoToken string, cfg PlatformConfig) cloudruntime.ServiceSpec {
	normalized, err := normalizePlatformConfig(cfg)
	if err == nil {
		cfg = normalized
	} else {
		cfg.Domain = chatjid.DefaultDomain
		cfg.PublicURL = "https://" + chatjid.DefaultDomain
		cfg.AdminEmail = "admin@" + chatjid.DefaultDomain
		cfg.Image = images.SnikketServerStable
		cfg.PortalImage = images.SnikketWebPortalStable
		cfg.ProxyImage = images.SnikketWebProxyStable
	}
	portalURL, wsURL, boshURL := publicURLs(cfg.Domain, cfg.PublicURL)
	certPEM, keyPEM := cfg.CertificatePEM, cfg.PrivateKeyPEM
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		certPEM, keyPEM = fallbackCertificate(cfg.Domain)
	}
	certDir := "/snikket/letsencrypt/live/" + cfg.Domain
	return cloudruntime.ServiceSpec{
		ResourceUID:        uid,
		Name:               "MiniCloud Chat backend",
		Tenant:             "global",
		ServiceType:        "saas",
		Service:            "chat",
		Instance:           "backend",
		Image:              cfg.Image,
		Command:            []string{PlatformSidecarBinaryPath, "chat-backend"},
		MountSidecarBinary: PlatformSidecarBinaryPath,
		// The embedded Chat pod is env-only (bearer token / Snikket secrets)
		// and carries neither a managed identity nor file projection, so the
		// pod-local MSI sidecar would be dormant; disable it.
		DisableIdentitySidecar: true,
		Env: map[string]string{
			"CHAT_BACKEND_LISTEN":                  fmt.Sprintf("127.0.0.1:%d", PlatformBackendContainerPort),
			"CHAT_DATA_DIR":                        "/snikket/minicloud",
			"CHAT_DOMAIN":                          cfg.Domain,
			"CHAT_PUBLIC_URL":                      cfg.PublicURL,
			"CHAT_PORTAL_URL":                      portalURL,
			"CHAT_WEBSOCKET_URL":                   wsURL,
			"CHAT_BOSH_URL":                        boshURL,
			"CHAT_CLIENT_PORT":                     fmt.Sprintf("%d", PlatformClientTLSPort),
			"CHAT_PROSODY_URL":                     "http://127.0.0.1:5280",
			"CHAT_ADMIN_USERNAME":                  defaultAdminUser,
			"CHAT_PROSODYCTL":                      "prosodyctl",
			"SNIKKET_DOMAIN":                       cfg.Domain,
			"SNIKKET_ADMIN_EMAIL":                  cfg.AdminEmail,
			"SNIKKET_SITE_NAME":                    "MiniCloud Chat",
			"SNIKKET_UPDATE_CHECK":                 "0",
			"SNIKKET_TWEAK_TURNSERVER":             "1",
			"SNIKKET_TWEAK_TURNSERVER_PORT":        fmt.Sprintf("%d", PlatformTURNContainerPort),
			"SNIKKET_TWEAK_TURNSERVER_MIN_PORT":    fmt.Sprintf("%d", PlatformTURNRelayMinPort),
			"SNIKKET_TWEAK_TURNSERVER_MAX_PORT":    fmt.Sprintf("%d", PlatformTURNRelayMaxPort),
			"SNIKKET_TWEAK_TURNSERVER_INTERNAL_IP": strings.TrimSpace(cfg.TURNInternalIP),
			"SNIKKET_TWEAK_IPV6":                   "0",
		},
		SecretEnv: map[string]string{
			"CHAT_BACKEND_TOKEN":  backendToken,
			"CHAT_ADMIN_PASSWORD": adminPassword,
			"CHAT_SSO_TOKEN":      ssoToken,
		},
		Ports: []cloudruntime.Port{
			{
				Name: "api", ContainerPort: PlatformBackendContainerPort,
				HostPort: PlatformBackendHostPort, Protocol: "tcp", BindAddress: "127.0.0.1",
			},
			{
				Name: "web", ContainerPort: PlatformWebContainerPort,
				HostPort: PlatformWebHostPort, Protocol: "tcp", BindAddress: "127.0.0.1",
			},
			{
				Name: "c2s", ContainerPort: PlatformC2SContainerPort,
				HostPort: PlatformC2SHostPort, Protocol: "tcp", BindAddress: "127.0.0.1", NoTLS: true,
			},
			{
				Name: "turn", ContainerPort: PlatformTURNContainerPort,
				HostPort: PlatformTURNPlainHostPort, Protocol: "tcp", BindAddress: "127.0.0.1", NoTLS: true,
			},
			{
				Name: "turn-relay", ContainerPort: PlatformTURNRelayMinPort, HostPort: PlatformTURNRelayMinPort,
				ContainerPortEnd: PlatformTURNRelayMaxPort, HostPortEnd: PlatformTURNRelayMaxPort,
				Protocol: "udp", BindAddress: "0.0.0.0", NoTLS: true,
			},
		},
		Volumes: []cloudruntime.Volume{
			{Name: "data", ContainerPath: "/snikket"},
			{Name: "certs", ContainerPath: "/etc/prosody/certs"},
		},
		Sidecars: []cloudruntime.Sidecar{
			{
				Name:  "snikket",
				Image: cfg.Image,
				User:  "0:0",
				Capabilities: []string{
					"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_KILL",
					"CAP_SETGID", "CAP_SETUID", "CAP_NET_BIND_SERVICE",
				},
				Env: map[string]string{
					"SNIKKET_DOMAIN":                        cfg.Domain,
					"SNIKKET_ADMIN_EMAIL":                   cfg.AdminEmail,
					"SNIKKET_SITE_NAME":                     "MiniCloud Chat",
					"SNIKKET_UPDATE_CHECK":                  "0",
					"SNIKKET_TWEAK_TURNSERVER":              "1",
					"SNIKKET_TWEAK_TURNSERVER_PORT":         fmt.Sprintf("%d", PlatformTURNContainerPort),
					"SNIKKET_TWEAK_TURNSERVER_MIN_PORT":     fmt.Sprintf("%d", PlatformTURNRelayMinPort),
					"SNIKKET_TWEAK_TURNSERVER_MAX_PORT":     fmt.Sprintf("%d", PlatformTURNRelayMaxPort),
					"SNIKKET_TWEAK_TURNSERVER_INTERNAL_IP":  strings.TrimSpace(cfg.TURNInternalIP),
					"SNIKKET_TWEAK_IPV6":                    "0",
					"SNIKKET_TWEAK_INTERNAL_HTTP_INTERFACE": "127.0.0.1",
					"SNIKKET_TWEAK_INTERNAL_HTTP_PORT":      "5280",
				},
				SecretEnv: map[string]string{"MINICLOUD_SSO_TOKEN": ssoToken},
				Files: []cloudruntime.FileMount{
					{Path: certDir + "/fullchain.pem", Content: string(certPEM), Mode: 0o644},
					{Path: certDir + "/privkey.pem", Content: string(keyPEM), Mode: 0o644},
					{Path: PlatformTURNExternalModulePath, Content: platformTURNExternalModule, Mode: 0o644},
					{Path: PlatformPortalSSOModulePath, Content: platformPortalSSOModule, Mode: 0o644},
					{Path: PlatformPortalSSOConfigPath, Content: platformPortalSSOConfig, Mode: 0o644},
				},
				Volumes: []cloudruntime.Volume{
					{Name: "data", ContainerPath: "/snikket"},
					{Name: "certs", ContainerPath: "/etc/prosody/certs"},
				},
				CPUMillicores: 500,
				MemoryMB:      512,
			},
			{
				Name:  "portal",
				Image: cfg.PortalImage,
				Env: map[string]string{
					"SNIKKET_DOMAIN":                               cfg.Domain,
					"SNIKKET_SITE_NAME":                            "MiniCloud Chat",
					"SNIKKET_WEB_PROSODY_ENDPOINT":                 "http://127.0.0.1:5280/",
					"SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_INTERFACE": "127.0.0.1",
					"SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT":      fmt.Sprintf("%d", platformPortalInternalPort),
					"HOME":                    "/tmp",
					"PYTHONDONTWRITEBYTECODE": "1",
				},
				SecretEnv:     map[string]string{"SNIKKET_WEB_SECRET_KEY": portalSecretKey},
				CPUMillicores: 150,
				MemoryMB:      256,
			},
			{
				Name:  "proxy",
				Image: cfg.ProxyImage,
				User:  "0:0",
				Capabilities: []string{
					"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_SETGID", "CAP_SETUID",
				},
				Env: map[string]string{
					"SNIKKET_DOMAIN":                          cfg.Domain,
					"SNIKKET_TWEAK_HTTP_PORT":                 fmt.Sprintf("%d", PlatformWebContainerPort),
					"SNIKKET_TWEAK_HTTPS_PORT":                "8443",
					"SNIKKET_TWEAK_INTERNAL_HTTP_HOST":        "127.0.0.1",
					"SNIKKET_TWEAK_INTERNAL_HTTP_PORT":        "5280",
					"SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_HOST": "127.0.0.1",
					"SNIKKET_TWEAK_PORTAL_INTERNAL_HTTP_PORT": fmt.Sprintf("%d", platformPortalInternalPort),
					"SNIKKET_TWEAK_WEB_PROXY_PROTOS":          "http",
					"SNIKKET_TWEAK_IPV6":                      "0",
					"SNIKKET_TLS_PROFILE":                     "modern",
					"SNIKKET_TLS_PROFILE_VERSION":             "5.8",
				},
				Files: []cloudruntime.FileMount{
					{Path: "/etc/nginx/templates/startup", Content: SnikketProxyStartupConfig, Mode: 0o644},
					{Path: platformAdminLoginFile, Content: platformChatAdminLoginPage, Mode: 0o644},
				},
				CPUMillicores: 100,
				MemoryMB:      128,
			},
		},
		CPUMillicores: 250,
		MemoryMB:      256,
	}
}

func platformFingerprint(spec cloudruntime.ServiceSpec, backendToken, adminPassword, portalSecret, ssoToken string, certPEM, keyPEM []byte) string {
	raw, _ := json.Marshal(spec)
	h := sha256.New()
	_, _ = h.Write([]byte("\x00runtime-version\x00" + version.Version))
	_, _ = h.Write(raw)
	writeFiles := func(label string, files []cloudruntime.FileMount) {
		for _, file := range files {
			_, _ = h.Write([]byte("\x00" + label + "\x00" + file.Path + "\x00"))
			_, _ = h.Write([]byte(fmt.Sprintf("%d\x00%t\x00", file.Mode, file.Secret)))
			sum := sha256.Sum256([]byte(file.Content))
			_, _ = h.Write(sum[:])
		}
	}
	// FileMount.Content is excluded from JSON to keep secrets out of serialized
	// specs, so hash every file (main and sidecars) explicitly to ensure config
	// and proxy template changes trigger a redeploy.
	writeFiles("main", spec.Files)
	for _, sidecar := range spec.Sidecars {
		writeFiles("sidecar:"+sidecar.Name, sidecar.Files)
	}
	_, _ = h.Write([]byte("\x00" + backendToken + "\x00" + adminPassword + "\x00" + portalSecret + "\x00" + ssoToken + "\x00"))
	_, _ = h.Write(certPEM)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(keyPEM)
	return hex.EncodeToString(h.Sum(nil))
}

// Ensure deploys the standard Chat pod when missing or when its desired spec
// changed. An unchanged running pod is left untouched.
func (m *PlatformManager) Ensure(ctx context.Context) (PlatformResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	state, _, err := m.loadState()
	if err != nil {
		return PlatformResult{}, err
	}
	uid := strings.ToLower(strings.TrimSpace(m.cfg.ResourceUID))
	if uid == "" {
		uid = strings.ToLower(strings.TrimSpace(state.ResourceUID))
	}
	if uid == "" {
		generated, err := domain.NewUID()
		if err != nil {
			return PlatformResult{}, errors.New("chatbackend: génération identifiant ressource impossible")
		}
		uid = strings.ToLower(generated)
	}
	if !platformUIDRE.MatchString(uid) {
		return PlatformResult{}, errors.New("chatbackend: identifiant de ressource Chat invalide")
	}
	if previous := strings.ToLower(strings.TrimSpace(state.ResourceUID)); previous != "" && previous != uid {
		if err := m.cfg.Runtime.Delete(ctx, previous); err != nil {
			return PlatformResult{}, fmt.Errorf("chatbackend: suppression ancien pod Chat: %w", err)
		}
		state.Fingerprint = ""
	}
	state.ResourceUID = uid
	if err := m.saveState(state); err != nil {
		return PlatformResult{}, err
	}

	backendToken, err := ensurePlatformSecret(ctx, m.cfg.Secrets, PlatformSecretRef, 32)
	if err != nil {
		return PlatformResult{}, err
	}
	portalSecret, err := ensurePlatformSecret(ctx, m.cfg.Secrets, PlatformPortalSecretRef, 32)
	if err != nil {
		return PlatformResult{}, err
	}
	adminPassword, err := ensurePlatformSecret(ctx, m.cfg.Secrets, PlatformAdminSecretRef, 32)
	if err != nil {
		return PlatformResult{}, err
	}
	ssoToken, err := ensurePlatformSecret(ctx, m.cfg.Secrets, PlatformSSOSecretRef, 32)
	if err != nil {
		return PlatformResult{}, err
	}
	certPEM, keyPEM, err := ensurePlatformCertificate(m.cfg, uid)
	if err != nil {
		return PlatformResult{}, fmt.Errorf("chatbackend: certificat interne Prosody: %w", err)
	}
	spec := PlatformContainerSpec(uid, backendToken, adminPassword, portalSecret, ssoToken, PlatformConfig{
		Runtime: m.cfg.Runtime, Secrets: m.cfg.Secrets, StateDir: m.cfg.StateDir,
		ResourceUID: uid, Domain: m.cfg.Domain, PublicURL: m.cfg.PublicURL, AdminEmail: m.cfg.AdminEmail,
		Image: m.cfg.Image, PortalImage: m.cfg.PortalImage, ProxyImage: m.cfg.ProxyImage,
		CertificatePEM: certPEM, PrivateKeyPEM: keyPEM, TURNInternalIP: m.cfg.TURNInternalIP,
	})
	if err := providers.ValidatePlatformSecretEnv("chat", platformSecretEnv(spec)); err != nil {
		return PlatformResult{}, err
	}
	fingerprint := platformFingerprint(spec, backendToken, adminPassword, portalSecret, ssoToken, certPEM, keyPEM)
	shortID := strings.ToLower(uid)
	if len(shortID) >= 8 {
		shortID = shortID[:8]
	}
	portalURL, wsURL, boshURL := publicURLs(m.cfg.Domain, m.cfg.PublicURL)
	result := PlatformResult{
		ResourceUID:    uid,
		PodName:        "minicloud-saas-global-chat-backend-" + shortID + "-pod",
		BackendURL:     fmt.Sprintf("https://127.0.0.1:%d", PlatformBackendHostPort),
		CAFile:         filepath.Join(m.cfg.StateDir, "pki", "trust-bundle.pem"),
		BearerToken:    backendToken,
		Domain:         m.cfg.Domain,
		PublicURL:      m.cfg.PublicURL,
		PortalURL:      portalURL,
		WebTarget:      fmt.Sprintf("https://127.0.0.1:%d", PlatformWebHostPort),
		C2STargetPort:  PlatformC2SHostPort,
		TURNTargetPort: PlatformTURNPlainHostPort,
		WebSocketURL:   wsURL,
		BOSHURL:        boshURL,
		WebURL:         portalURL + "/",
	}
	if state.Fingerprint == fingerprint {
		obs, observeErr := m.cfg.Runtime.Observe(ctx, uid)
		if observeErr == nil && obs.Running {
			result.Running = true
			result.Skipped = true
			return result, nil
		}
	}
	obs, err := m.cfg.Runtime.Ensure(ctx, spec)
	if err != nil {
		return PlatformResult{}, fmt.Errorf("chatbackend: déploiement pod Chat: %w", err)
	}
	state.Fingerprint = fingerprint
	if err := m.saveState(state); err != nil {
		return PlatformResult{}, err
	}
	result.Deployed = true
	result.Running = obs.Running
	return result, nil
}

// PlatformResourceUID returns the persisted UUID, or an empty string when the
// platform manager has not deployed yet.
func (m *PlatformManager) PlatformResourceUID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok, err := m.loadState()
	if err != nil || !ok {
		return ""
	}
	return state.ResourceUID
}

// platformSecretEnv gathers the union of env-only secret names across the main
// container and every sidecar, so the platform allowlist can be enforced
// without holding secret values.
func platformSecretEnv(spec cloudruntime.ServiceSpec) map[string]string {
	env := make(map[string]string)
	for k := range spec.SecretEnv {
		env[k] = ""
	}
	for _, sc := range spec.Sidecars {
		for k := range sc.SecretEnv {
			env[k] = ""
		}
	}
	return env
}
