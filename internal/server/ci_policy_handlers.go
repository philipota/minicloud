package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pipelines"
	"github.com/philipota/minicloud/internal/registry"
	"github.com/philipota/minicloud/internal/releases"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// PipelinesClaimVerifier verifies a Forgejo Actions OIDC token and returns its
// MiniCloud Pipelines claims. It is injectable for tests; production uses the
// OIDC issuer configured through MINICLOUD_PIPELINES_OIDC_ISSUER.
type PipelinesClaimVerifier interface {
	VerifyPipelinesClaims(ctx context.Context, raw string) (pipelines.OIDCClaims, error)
}

type forgejoPipelinesOIDCVerifier struct {
	Issuer   string
	Audience string
	HTTP     *http.Client
}

func (v *forgejoPipelinesOIDCVerifier) VerifyPipelinesClaims(ctx context.Context, raw string) (pipelines.OIDCClaims, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pipelines.OIDCClaims{}, errors.New("jeton OIDC absent")
	}
	issuer := strings.TrimSpace(v.Issuer)
	if issuer == "" {
		return pipelines.OIDCClaims{}, errors.New("issuer OIDC Pipelines non configuré")
	}
	audience := strings.TrimSpace(v.Audience)
	if audience == "" {
		audience = "minicloud-pipelines"
	}
	client := v.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(oidc.ClientContext(pctx, client), issuer)
	if err != nil {
		return pipelines.OIDCClaims{}, errors.New("découverte OIDC Pipelines impossible")
	}
	verified, err := provider.Verifier(&oidc.Config{ClientID: audience}).Verify(oidc.ClientContext(ctx, client), raw)
	if err != nil {
		return pipelines.OIDCClaims{}, errors.New("jeton OIDC Pipelines invalide")
	}
	var all map[string]any
	_ = verified.Claims(&all)
	claimString := func(key string) string {
		value, _ := all[key].(string)
		return strings.TrimSpace(value)
	}
	claimBool := func(key string) bool {
		switch typed := all[key].(type) {
		case bool:
			return typed
		case string:
			parsed, _ := strconv.ParseBool(strings.TrimSpace(typed))
			return parsed
		}
		return false
	}
	issuedAt := time.Time{}
	if n, ok := all["iat"].(float64); ok && n > 0 {
		issuedAt = time.Unix(int64(n), 0).UTC()
	}
	return pipelines.OIDCClaims{
		Issuer: claimString("iss"), Subject: claimString("sub"), Repository: claimString("repository"),
		Ref: claimString("ref"), SHA: claimString("sha"), WorkflowRef: claimString("workflow_ref"),
		RefProtected: claimBool("ref_protected"), ExpiresAt: verified.Expiry.UTC(), IssuedAt: issuedAt,
		RunnerName: claimString("runner_name"), WorkflowActor: claimString("actor"),
	}, nil
}

func (s *Server) pipelinesClaimVerifier() PipelinesClaimVerifier {
	if s.deps.PipelinesClaims != nil {
		return s.deps.PipelinesClaims
	}
	issuer := strings.TrimSpace(os.Getenv("MINICLOUD_PIPELINES_OIDC_ISSUER"))
	if issuer == "" {
		return nil
	}
	caFile := strings.TrimSpace(s.cfg.CAFile)
	if caFile == "" && strings.TrimSpace(s.cfg.StateDir) != "" {
		caFile = filepath.Join(s.cfg.StateDir, "pki", "trust-bundle.pem")
	}
	client, err := sharedservices.NewHTTPClient(sharedservices.HTTPOptions{CAFile: caFile, Timeout: 15 * time.Second})
	if err != nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &forgejoPipelinesOIDCVerifier{
		Issuer: issuer, Audience: strings.TrimSpace(os.Getenv("MINICLOUD_PIPELINES_OIDC_AUDIENCE")), HTTP: client,
	}
}

func bearerOIDCToken(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(raw) > 7 && strings.EqualFold(raw[:7], "Bearer ") {
		return strings.TrimSpace(raw[7:])
	}
	if value := strings.TrimSpace(r.Header.Get("X-Minicloud-OIDC-Token")); value != "" {
		return value
	}
	return ""
}

func (s *Server) resolveCIProject(w http.ResponseWriter, r *http.Request, ten domain.Tenant, ref string) (*domain.Project, bool) {
	projects, err := s.deps.Store.ListProjects(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "erreur interne", nil)
		return nil, false
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		writeErr(w, 422, "validation_error", "projet requis", nil)
		return nil, false
	}
	for i := range projects {
		if projects[i].Name == ref || projects[i].UID == ref {
			return &projects[i], true
		}
	}
	writeErr(w, 404, "not_found", "projet introuvable", nil)
	return nil, false
}

func (s *Server) resolveCIGitAccess(ctx context.Context, ten domain.Tenant, proj domain.Project, forgeRef string) (baseURL, serverName, username, password string, err error) {
	if s.deps.Store == nil || s.deps.Secrets == nil {
		return "", "", "", "", errors.New("store ou secrets indisponible")
	}
	list, err := s.deps.Store.ListResources(ctx, ten.UID, proj.UID, "")
	if err != nil {
		return "", "", "", "", err
	}
	var git *domain.Resource
	for i := range list {
		x := &list[i]
		if x.TenantUID != ten.UID || x.ProjectUID != proj.UID || x.Provider != "dev" || x.Type != "git" {
			continue
		}
		if forgeRef == "" || x.UID == forgeRef || x.Name == forgeRef || x.ID == forgeRef || fmt.Sprintf("%s/%s/%s", x.Provider, x.Type, x.Name) == forgeRef {
			git = x
			break
		}
	}
	if git == nil {
		return "", "", "", "", errors.New("ressource dev/git introuvable dans le projet")
	}
	var gitSpec struct {
		Vault string `json:"vault"`
		Admin *struct {
			Username       string `json:"username"`
			PasswordSecret string `json:"passwordSecret"`
		} `json:"admin"`
	}
	if err := json.Unmarshal(git.Spec, &gitSpec); err != nil {
		return "", "", "", "", errors.New("spec dev/git invalide")
	}
	if gitSpec.Admin == nil || strings.TrimSpace(gitSpec.Admin.Username) == "" || strings.TrimSpace(gitSpec.Admin.PasswordSecret) == "" {
		return "", "", "", "", errors.New("compte admin Forgejo requis sur dev/git")
	}
	var vault *domain.Resource
	for i := range list {
		x := &list[i]
		if x.TenantUID != ten.UID || x.ProjectUID != proj.UID || x.Provider != "security" || x.Type != "keyvault" {
			continue
		}
		if gitSpec.Vault == "" || x.Name == gitSpec.Vault {
			if vault != nil && gitSpec.Vault == "" {
				return "", "", "", "", errors.New("plusieurs KeyVault dans le projet: préciser spec.vault sur dev/git")
			}
			vault = x
		}
	}
	if vault == nil {
		return "", "", "", "", errors.New("KeyVault introuvable")
	}
	ref := vault.SecretRefs[strings.TrimSpace(gitSpec.Admin.PasswordSecret)]
	if ref == "" {
		return "", "", "", "", errors.New("secret admin Forgejo introuvable")
	}
	plain, err := s.deps.Secrets.Reveal(ctx, ten.UID, ref)
	if err != nil {
		return "", "", "", "", errors.New("secret admin Forgejo illisible")
	}
	base := ""
	if port := ciOutputPort(git.Outputs["port"]); port > 0 {
		host, _ := git.Outputs["host"].(string)
		if strings.TrimSpace(host) == "" {
			host = "127.0.0.1"
		}
		scheme := "http"
		if strings.TrimSpace(s.cfg.StateDir) != "" {
			scheme = "https"
		}
		base = scheme + "://" + net.JoinHostPort(strings.TrimSpace(host), fmt.Sprintf("%d", port))
	}
	if base == "" {
		if raw, _ := git.Outputs["internalUrl"].(string); strings.TrimSpace(raw) != "" {
			if parsed, perr := url.Parse(strings.TrimSpace(raw)); perr == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") {
				base = strings.TrimRight(strings.TrimSpace(raw), "/")
			}
		}
	}
	if base == "" {
		return "", "", "", "", errors.New("URL API Forgejo introuvable")
	}
	serverName, _ = git.Outputs["internalHost"].(string)
	return base, strings.TrimSpace(serverName), strings.TrimSpace(gitSpec.Admin.Username), string(plain), nil
}

func (s *Server) ciForgejoClient(ctx context.Context, baseURL, serverName, username, password string) (*http.Client, error) {
	_ = ctx
	caFile := strings.TrimSpace(s.cfg.CAFile)
	if caFile == "" && strings.TrimSpace(s.cfg.StateDir) != "" {
		caFile = filepath.Join(s.cfg.StateDir, "pki", "trust-bundle.pem")
	}
	if caFile != "" {
		if _, err := os.Stat(caFile); err != nil {
			caFile = ""
		}
	}
	opts := sharedservices.HTTPOptions{Timeout: 30 * time.Second, ServerName: strings.TrimSpace(serverName)}
	if caFile != "" {
		opts.CAFile = caFile
	}
	return sharedservices.NewHTTPClient(opts)
}

func (s *Server) ciApprovedRefs(ctx context.Context) []string {
	refs := []string{"v1"}
	if s.deps.Settings == nil {
		return refs
	}
	setting, err := s.deps.Settings.Get(ctx, settings.SectionPipelines)
	if err != nil {
		return refs
	}
	var cfg struct {
		DefaultRef   string   `json:"defaultRef"`
		ApprovedRefs []string `json:"approvedRefs"`
	}
	if json.Unmarshal(setting.Value, &cfg) != nil {
		return refs
	}
	out := make([]string, 0, len(cfg.ApprovedRefs)+1)
	seen := map[string]bool{}
	for _, raw := range append(cfg.ApprovedRefs, cfg.DefaultRef) {
		ref := strings.TrimSpace(raw)
		if ref != "" && !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	if len(out) == 0 {
		return refs
	}
	return out
}

type ciAuthorizeRequest struct {
	Project    string `json:"project"`
	Repository string `json:"repository,omitempty"`
	Image      string `json:"image"`
	Forge      string `json:"forge,omitempty"`
	OIDCToken  string `json:"oidcToken,omitempty"`
}

type ciAttestRequest struct {
	Project    string `json:"project"`
	Repository string `json:"repository,omitempty"`
	Image      string `json:"image"`
	Forge      string `json:"forge,omitempty"`
	OIDCToken  string `json:"oidcToken,omitempty"`
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	Digest     string `json:"digest"`
}

func (s *Server) ciPolicyContext(w http.ResponseWriter, r *http.Request, projectRef, repository, image, forgeRef, rawOIDC string) (*domain.Tenant, *domain.Project, pipelines.PolicyRequest, pipelines.OIDCClaims, bool) {
	verifier := s.pipelinesClaimVerifier()
	if verifier == nil {
		writeErr(w, 503, "unavailable", "vérification OIDC Pipelines non configurée", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	claims, err := verifier.VerifyPipelinesClaims(r.Context(), rawOIDC)
	if err != nil {
		writeErr(w, 401, "invalid_token", "jeton OIDC Pipelines invalide", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	pathTenant := strings.TrimSpace(r.PathValue("tenant"))
	tenants, err := s.deps.Store.ListTenants(r.Context())
	if err != nil {
		writeErr(w, 500, "internal_error", "erreur interne", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	var ten *domain.Tenant
	for i := range tenants {
		if tenants[i].UID == pathTenant || tenants[i].Name == pathTenant {
			ten = &tenants[i]
			break
		}
	}
	if ten == nil {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	proj, ok := s.resolveCIProject(w, r, *ten, projectRef)
	if !ok {
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	baseURL, serverName, user, pass, err := s.resolveCIGitAccess(r.Context(), *ten, *proj, forgeRef)
	if err != nil {
		writeErr(w, 503, "dependency_unavailable", "accès Git du projet indisponible", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	client, err := s.ciForgejoClient(r.Context(), baseURL, serverName, user, pass)
	if err != nil {
		writeErr(w, 503, "dependency_unavailable", "client Git indisponible", nil)
		return nil, nil, pipelines.PolicyRequest{}, pipelines.OIDCClaims{}, false
	}
	repo := strings.TrimSpace(repository)
	if repo == "" {
		repo = strings.TrimSpace(claims.Repository)
	}
	reader := &pipelines.ForgejoRepoReader{BaseURL: baseURL, Username: user, Password: pass, HTTPClient: client}
	if !claims.RefProtected {
		if protected, perr := reader.IsRefProtected(r.Context(), claims.Repository, claims.Ref); perr == nil && protected {
			claims.RefProtected = true
		}
	}
	req := pipelines.PolicyRequest{
		Tenant: ten.Name, Project: proj.Name, Repository: repo, Image: strings.TrimSpace(image),
		ApprovedRefs: s.ciApprovedRefs(r.Context()), Reader: reader, Now: time.Now().UTC(),
	}
	return ten, proj, req, claims, true
}

// validateCIRegistryImageHost enforces that CI builds and attestations only
// target the platform's canonical registry hostname (registry.<host>), never
// an arbitrary registry, loopback address or IP:port alias.
func (s *Server) validateCIRegistryImageHost(image string) error {
	image = strings.TrimSpace(image)
	parts := strings.Split(image, "/")
	if len(parts) != 4 || strings.TrimSpace(parts[0]) == "" {
		return errors.New("image invalide (namespace registry/tenant/project/app attendu)")
	}
	expected := ""
	if strings.TrimSpace(s.cfg.StateDir) != "" {
		if dep, err := registry.LoadDeployment(s.cfg.StateDir); err == nil {
			expected = dep.EndpointHost()
		}
	}
	if expected == "" && s.deps.Settings != nil {
		if setting, err := s.deps.Settings.Get(context.Background(), settings.SectionRegistry); err == nil {
			var cfg struct {
				Endpoint string `json:"endpoint"`
			}
			if json.Unmarshal(setting.Value, &cfg) == nil {
				endpoint := strings.TrimSpace(cfg.Endpoint)
				if endpoint != "" && !strings.Contains(endpoint, "://") && !strings.ContainsAny(endpoint, "/ \t\r\n") {
					expected = strings.TrimSuffix(strings.ToLower(endpoint), ".")
				}
			}
		}
	}
	if expected == "" {
		// No embedded registry deployment/settings in tests or unconfigured
		// installs: fall back to the internal service name.
		domain := strings.TrimSpace(s.cfg.InternalDomain)
		if domain == "" {
			domain = "home.lab"
		}
		expected = "registry." + strings.TrimSuffix(strings.ToLower(domain), ".")
	}
	if !strings.EqualFold(parts[0], expected) {
		return fmt.Errorf("hôte registry non autorisé: %q (attendu %q)", parts[0], expected)
	}
	return nil
}

func (s *Server) handleCIPolicyAuthorize(w http.ResponseWriter, r *http.Request) {
	var body ciAuthorizeRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	rawOIDC := bearerOIDCToken(r)
	if rawOIDC == "" {
		rawOIDC = body.OIDCToken
	}
	ten, proj, req, claims, ok := s.ciPolicyContext(w, r, body.Project, body.Repository, body.Image, body.Forge, rawOIDC)
	if !ok {
		return
	}
	if err := s.validateCIRegistryImageHost(req.Image); err != nil {
		writeErr(w, 403, "policy_denied", err.Error(), nil)
		return
	}
	buildAuth, err := pipelines.AuthorizeBuild(r.Context(), claims, req)
	if err != nil {
		writeErr(w, 403, "policy_denied", err.Error(), nil)
		return
	}
	segments := strings.Split(buildAuth.Image, "/")
	if len(segments) != 4 {
		writeErr(w, 403, "policy_denied", "image hors namespace", nil)
		return
	}
	repoPath := ten.Name + "/" + proj.Name + "/" + segments[3]
	svc, err := s.registryTokens()
	if err != nil {
		writeErr(w, 503, "unavailable", "jetons registry indisponibles", nil)
		return
	}
	shortToken, exp, err := svc.Issue("ci:"+buildAuth.Repository+"@"+buildAuth.SHA, "minicloud-registry", []registry.Access{
		{Type: "repository", Name: repoPath, Actions: []string{"push", "pull"}},
	})
	if err != nil {
		writeErr(w, 500, "internal_error", "émission impossible", nil)
		return
	}
	principal := auth.Principal{UID: "ci:" + buildAuth.Repository, Kind: "ci", TenantUID: ten.UID, Subject: claims.Subject}
	s.record(r, principal, ten.UID, proj.UID, "pipelines.ci.authorize", buildAuth.TaskRef, "pipelines", "Succeeded", map[string]any{
		"repository": buildAuth.Repository, "sha": buildAuth.SHA, "task": buildAuth.Task, "image": buildAuth.Image,
	})
	writeJSON(w, 200, map[string]any{
		"token": shortToken, "access_token": shortToken, "expires_in": int(time.Until(exp).Seconds()),
		"registry": segments[0], "repository": repoPath, "image": buildAuth.Image, "task": buildAuth.Task,
		"taskRef": buildAuth.TaskRef, "workflowRef": buildAuth.WorkflowRef, "sha": buildAuth.SHA, "ref": buildAuth.Ref, "builder": buildAuth.Builder,
	})
}

func (s *Server) handleCIPolicyAttest(w http.ResponseWriter, r *http.Request) {
	var body ciAttestRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	rawOIDC := bearerOIDCToken(r)
	if rawOIDC == "" {
		rawOIDC = body.OIDCToken
	}
	ten, proj, policyReq, claims, ok := s.ciPolicyContext(w, r, body.Project, body.Repository, body.Image, body.Forge, rawOIDC)
	if !ok {
		return
	}
	if err := s.validateCIRegistryImageHost(policyReq.Image); err != nil {
		writeErr(w, 403, "policy_denied", err.Error(), nil)
		return
	}
	if strings.TrimSpace(s.cfg.StateDir) == "" {
		writeErr(w, 503, "unavailable", "clé d'attestation indisponible", nil)
		return
	}
	key, err := releases.LoadOrCreateKey(filepath.Join(s.cfg.StateDir, "release-attestation.key"))
	if err != nil {
		writeErr(w, 500, "internal_error", "clé d'attestation indisponible", nil)
		return
	}
	rel, raw, err := pipelines.AuthorizeRelease(r.Context(), claims, pipelines.ReleaseRequest{
		PolicyRequest: policyReq, Version: body.Version, Tag: body.Tag, Digest: body.Digest,
	}, key)
	if err != nil {
		writeErr(w, 403, "policy_denied", err.Error(), nil)
		return
	}
	principal := auth.Principal{UID: "ci:" + rel.Repository, Kind: "ci", TenantUID: ten.UID, Subject: claims.Subject}
	s.record(r, principal, ten.UID, proj.UID, "pipelines.ci.attest", rel.Tag, "release", "Succeeded", map[string]any{
		"repository": rel.Repository, "sha": rel.Commit, "task": rel.Task, "digest": rel.Digest, "tag": rel.Tag,
	})
	writeJSON(w, 200, map[string]any{
		"release": rel, "releaseJson": string(raw), "attestation": rel.Attestation,
	})
}

func ciOutputPort(v any) int {
	switch typed := v.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(typed))
		return n
	}
	return 0
}
