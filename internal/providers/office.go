package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const onlyOfficeJWTSecretPath = "/run/secrets/onlyoffice_jwt"

type officeSpec struct {
	Vault   string                `json:"vault"`
	Secrets []containerSecretSpec `json:"secrets"`
}

type officeProvider struct {
	*simpleProvider
}

func parseOfficeSpec(raw json.RawMessage) (officeSpec, error) {
	var spec officeSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec office/documentserver invalide: %w", err)
		}
	}
	jwtMounted := false
	for _, secret := range spec.Secrets {
		if strings.TrimSpace(secret.Path) != onlyOfficeJWTSecretPath {
			continue
		}
		if strings.TrimSpace(secret.Name) == "" {
			return spec, errors.New("spec.secrets: nom du secret JWT OnlyOffice requis")
		}
		jwtMounted = true
	}
	if !jwtMounted {
		return spec, fmt.Errorf("spec.secrets doit monter le secret JWT OnlyOffice sur %s", onlyOfficeJWTSecretPath)
	}
	return spec, nil
}

func configureOnlyOfficeRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	// OnlyOffice Document Server runs privileged services (nginx, postgres,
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
	sp.volumes = []cloudruntime.Volume{
		{Name: "data", ContainerPath: "/var/www/onlyoffice/Data"},
		{Name: "lib", ContainerPath: "/var/lib/onlyoffice"},
		{Name: "log", ContainerPath: "/var/log/onlyoffice"},
	}
	sp.validate = func(r domain.Resource) error {
		_, err := parseOfficeSpec(r.Spec)
		return err
	}
	sp.env = func(r domain.Resource) map[string]string {
		return map[string]string{
			"JWT_ENABLED":              "true",
			"JWT_SECRET_FILE":          onlyOfficeJWTSecretPath,
			"JWT_HEADER":               "Authorization",
			"JWT_IN_BODY":              "false",
			"EXAMPLE_ENABLED":          "false",
			"ALLOW_PRIVATE_IP_ADDRESS": "false",
			// The MiniCloud runtime trust bundle does not include public CAs;
			// OnlyOffice downloads its conversion assets from the public internet.
			"USE_UNAUTHORIZED_STORAGE": "true",
		}
	}
	sp.extra = func(r domain.Resource) map[string]any {
		return map[string]any{
			"engine":     "onlyoffice",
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
	client := providerHTTPClient(p.stateDir, 2*time.Second)
	resp, err := client.Get(probeURL.String())
	if err != nil {
		status.Health = "Degraded"
		return status, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		status.Health = "Degraded"
	}
	return status, nil
}
