package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	euroOfficeJWTSecretEnv = "JWT_SECRET"
	// euroOfficeStartupGrace covers Euro-Office's one-time font/theme/cache
	// generation (GENERATE_FONTS=true) which can delay /healthcheck beyond the
	// control-plane reconcile interval. Without grace the auto-healer restarts
	// the pod before startup completes, causing a restart loop.
	euroOfficeStartupGrace = 5 * time.Minute
)

type officeSpec struct {
	Vault   string                `json:"vault"`
	Secrets []containerSecretSpec `json:"secrets"`
}

type officeProvider struct {
	*simpleProvider
	mu       sync.Mutex
	starting map[string]time.Time
	nowFn    func() time.Time
}

func (p *officeProvider) allowStartupFailure(r domain.Resource, now time.Time) bool {
	if p.typ.Kind != "eurooffice" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.starting == nil {
		p.starting = map[string]time.Time{}
	}
	started, ok := p.starting[r.UID]
	if !ok {
		p.starting[r.UID] = now
		return true
	}
	if now.Sub(started) < euroOfficeStartupGrace {
		return true
	}
	delete(p.starting, r.UID)
	return false
}

func (p *officeProvider) clearStartup(uid string) {
	p.mu.Lock()
	delete(p.starting, uid)
	p.mu.Unlock()
}

func parseOfficeSpec(raw json.RawMessage) (officeSpec, error) {
	var spec officeSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec office/eurooffice invalide: %w", err)
		}
	}
	jwtConfigured := false
	for _, secret := range spec.Secrets {
		if strings.TrimSpace(secret.Env) != euroOfficeJWTSecretEnv {
			continue
		}
		if strings.TrimSpace(secret.Name) == "" {
			return spec, errors.New("spec.secrets: nom du secret JWT Euro-Office requis")
		}
		jwtConfigured = true
	}
	if !jwtConfigured {
		return spec, fmt.Errorf("spec.secrets doit fournir le secret JWT Euro-Office (env %s)", euroOfficeJWTSecretEnv)
	}
	return spec, nil
}

func configureEuroOfficeRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	// Euro-Office Document Server runs privileged services (nginx, postgres,
	// rabbitmq, supervisord) and chowns its persistent directories at startup.
	// Keep the root user and explicit capabilities confined to this provider;
	// container-app workloads remain non-root without extra capabilities.
	sp.user = "0:0"
	sp.capabilities = []string{
		"CAP_CHOWN",
		"CAP_SETUID",
		"CAP_SETGID",
		"CAP_DAC_OVERRIDE",
		"CAP_FOWNER",
		"CAP_KILL",
		"CAP_NET_BIND_SERVICE",
	}
	// Euro-Office only gets an empty Data volume. The image ships populated
	// cache and log subdirectories (App_Data, adminpanel, converter, ...);
	// mounting empty host dirs over lib/log breaks supervisord. PostgreSQL
	// must also remain on the image filesystem: an empty host bind mount at
	// /var/lib/postgresql would hide the bundled database and prevent start.
	// Edits are saved back to Drive.
	sp.volumes = []cloudruntime.Volume{
		{Name: "data", ContainerPath: "/var/www/euro-office/Data"},
	}
	sp.validate = func(r domain.Resource) error {
		_, err := parseOfficeSpec(r.Spec)
		return err
	}
	sp.prepare = func(_ context.Context, _ domain.Resource, _ map[string]string, secretEnv map[string]string, _ *[]cloudruntime.FileMount, _ *[]cloudruntime.SecretBinding, _ map[string]string) (map[string]any, error) {
		if strings.TrimSpace(secretEnv[euroOfficeJWTSecretEnv]) == "" {
			return nil, fmt.Errorf("secret JWT Euro-Office manquant (env %s)", euroOfficeJWTSecretEnv)
		}
		return nil, nil
	}
	sp.env = func(r domain.Resource) map[string]string {
		return map[string]string{
			"JWT_ENABLED":              "true",
			"JWT_HEADER":               "Authorization",
			"JWT_IN_BODY":              "false",
			"EXAMPLE_ENABLED":          "false",
			"ALLOW_PRIVATE_IP_ADDRESS": "false",
			// The MiniCloud runtime trust bundle does not include public CAs;
			// Euro-Office downloads its conversion assets from the public internet.
			"USE_UNAUTHORIZED_STORAGE": "true",
		}
	}
	sp.extra = func(r domain.Resource) map[string]any {
		return map[string]any{
			"engine":     "eurooffice",
			"docsUrl":    "/",
			"healthPath": "/healthcheck",
		}
	}
}

func (p *officeProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	port := sqlPort(r.Outputs["port"])
	if port <= 0 {
		port = sqlPort(r.Outputs["internalPort"])
	}
	if port <= 0 {
		return status, nil
	}
	scheme := "http"
	if p.stateDir != "" {
		scheme = "https"
	}
	probeURL, err := containerProbeURL(scheme, port, "/healthcheck")
	if err != nil {
		status.Health = "Degraded"
		return status, nil
	}
	now := time.Now()
	if p.nowFn != nil {
		now = p.nowFn()
	}
	client := providerHTTPClient(p.stateDir, 2*time.Second)
	resp, err := client.Get(probeURL.String())
	if err != nil {
		if p.allowStartupFailure(r, now) {
			return status, nil
		}
		status.Health = "Degraded"
		return status, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		if p.allowStartupFailure(r, now) {
			return status, nil
		}
		status.Health = "Degraded"
		return status, nil
	}
	p.clearStartup(r.UID)
	return status, nil
}
