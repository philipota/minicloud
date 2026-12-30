package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

type driveDecl struct {
	Name    string `json:"name"`
	QuotaGB int    `json:"quotaGb,omitempty"`
	QuotaMb int    `json:"quotaMb,omitempty"`
}

type driveEditorEuroOfficeSpec struct {
	ExternalServer string `json:"externalServer"`
	SecretSecret   string `json:"secretSecret"`
	VerifySSL      *bool  `json:"verifySSL,omitempty"`
}

type driveEditorDrawioSpec struct {
	ExternalServer string `json:"externalServer"`
}

type driveEditorsSpec struct {
	EuroOffice *driveEditorEuroOfficeSpec `json:"eurooffice,omitempty"`
	Drawio     *driveEditorDrawioSpec     `json:"drawio,omitempty"`
}

type driveSpec struct {
	Vault     string            `json:"vault"`
	Host      string            `json:"host"`
	Drive     *driveDecl        `json:"drive"`
	DriveName string            `json:"driveName"`
	QuotaGb   int               `json:"quotaGb"`
	QuotaMb   int               `json:"quotaMb"`
	Admin     *gitAdminSpec     `json:"admin"`
	OIDC      *gitOIDCSpec      `json:"oidc"`
	Editors   *driveEditorsSpec `json:"editors"`
}

type driveAdmin interface {
	EnsureDrive(ctx context.Context, name string, quotaGB int) error
	EnsureAdmin(ctx context.Context, admin gitAdminSpec, password string) error
	DeleteAdmin(ctx context.Context, username string) error
	EnsureOIDC(ctx context.Context, oidc gitOIDCSpec, secret string) error
	DeleteOIDC(ctx context.Context, name string) error
}

type driveAdminFactory func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error)

type driveProvider struct {
	*simpleProvider
	adminFactory driveAdminFactory
}

// syncInEnvironmentOverlay is merged by Sync-in over the SYNCIN_* environment
// configuration at startup. Arrays (unlike scalar settings) can only be
// supplied through environment.yaml.
const syncInEnvironmentOverlay = `auth:
  oidc:
    options:
      autoCreatePermissions:
        - personal_space
        - spaces_access
        - shares_access
        - personal_groups_admin
        - desktop_app_access
        - desktop_app_sync
        - webdav_access
`

func parseDriveSpec(raw json.RawMessage) (driveSpec, error) {
	var spec driveSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec drive invalide: %w", err)
		}
	}
	if spec.Drive != nil && strings.TrimSpace(spec.Drive.Name) == "" && strings.TrimSpace(spec.DriveName) == "" {
		return spec, errors.New("spec.drive.name requis")
	}
	if spec.Admin != nil {
		if strings.TrimSpace(spec.Admin.Username) == "" || strings.TrimSpace(spec.Admin.Email) == "" || strings.TrimSpace(spec.Admin.PasswordSecret) == "" {
			return spec, errors.New("spec.admin requiert username, email et passwordSecret")
		}
	}
	if spec.OIDC != nil {
		if gitOIDCManaged(spec.OIDC) {
			if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" {
				return spec, errors.New("spec.oidc requiert name et issuer")
			}
		} else if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" || strings.TrimSpace(spec.OIDC.ClientID) == "" || strings.TrimSpace(spec.OIDC.ClientSecretSecret) == "" {
			return spec, errors.New("spec.oidc requiert name, issuer, clientId et clientSecretSecret")
		}
	}
	if spec.Editors != nil {
		if editor := spec.Editors.EuroOffice; editor != nil {
			server, err := normalizeDriveEditorURL("eurooffice", editor.ExternalServer)
			if err != nil {
				return spec, err
			}
			editor.ExternalServer = server
			editor.SecretSecret = strings.TrimSpace(editor.SecretSecret)
			if editor.SecretSecret == "" || !vaultSecretNameRE.MatchString(editor.SecretSecret) {
				return spec, errors.New("spec.editors.eurooffice requiert secretSecret valide")
			}
			if editor.VerifySSL == nil {
				verify := true
				editor.VerifySSL = &verify
			}
		}
		if spec.Editors.Drawio != nil {
			editor := spec.Editors.Drawio
			server, err := normalizeDriveEditorURL("drawio", editor.ExternalServer)
			if err != nil {
				return spec, err
			}
			editor.ExternalServer = server
		}
	}
	return spec, nil
}

func normalizeDriveEditorURL(editor, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("spec.editors.%s.externalServer requis", editor)
	}
	if strings.ContainsAny(trimmed, " \t\r\n\x00") {
		return "", fmt.Errorf("spec.editors.%s.externalServer invalide", editor)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("spec.editors.%s.externalServer invalide: URL http(s) requise", editor)
	}
	return strings.TrimRight(trimmed, "/"), nil
}

func drivePublicURL(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	return strings.TrimRight(host, "/")
}

func withSyncInSecrets(r domain.Resource, spec driveSpec) (domain.Resource, error) {
	oidcSecret := ""
	editorSecret := ""
	if spec.OIDC != nil {
		oidcSecret = spec.OIDC.ClientSecretSecret
	}
	if spec.Editors != nil && spec.Editors.EuroOffice != nil {
		editorSecret = spec.Editors.EuroOffice.SecretSecret
	}
	if oidcSecret == "" && editorSecret == "" {
		return r, nil
	}
	doc := map[string]any{}
	if len(r.Spec) > 0 {
		if err := json.Unmarshal(r.Spec, &doc); err != nil {
			return r, fmt.Errorf("spec drive invalide: %w", err)
		}
	}
	var secrets []any
	if raw, ok := doc["secrets"]; ok && raw != nil {
		list, ok := raw.([]any)
		if !ok {
			return r, errors.New("spec.secrets drive invalide")
		}
		for _, entry := range list {
			if m, ok := entry.(map[string]any); ok {
				if envName, _ := m["env"].(string); envName == "SYNCIN_AUTH_OIDC_CLIENTSECRET" ||
					envName == "SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET" {
					continue
				}
			}
			secrets = append(secrets, entry)
		}
	}
	if oidcSecret != "" {
		secrets = append(secrets, map[string]any{
			"name": oidcSecret,
			"env":  "SYNCIN_AUTH_OIDC_CLIENTSECRET",
		})
	}
	if editorSecret != "" {
		secrets = append(secrets, map[string]any{
			"name": editorSecret,
			"env":  "SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET",
		})
	}
	doc["secrets"] = secrets
	raw, err := json.Marshal(doc)
	if err != nil {
		return r, err
	}
	r.Spec = raw
	return r, nil
}

func driveDesired(spec driveSpec, r domain.Resource) (name string, quotaGB int, hasDrive bool) {
	if spec.Drive != nil {
		name = spec.Drive.Name
		quotaGB = spec.Drive.QuotaGB
		if name == "" {
			name = spec.DriveName
		}
		if quotaGB == 0 {
			quotaGB = spec.QuotaGb
		}
		if quotaGB == 0 && spec.Drive.QuotaMb > 0 {
			quotaGB = (spec.Drive.QuotaMb + 1023) / 1024
		}
	} else if spec.DriveName != "" || spec.QuotaGb > 0 || spec.QuotaMb > 0 {
		name = spec.DriveName
		quotaGB = spec.QuotaGb
		if quotaGB == 0 && spec.QuotaMb > 0 {
			quotaGB = (spec.QuotaMb + 1023) / 1024
		}
	}
	if name == "" && quotaGB > 0 {
		name = r.Name
	}
	if name == "" {
		return "", 0, false
	}
	return name, quotaGB, true
}

func driveConfigHash(spec driveSpec, adminPass, oidcSecret, editorSecret string) string {
	payload := map[string]any{
		"drive": spec.Drive, "driveName": spec.DriveName, "quotaGb": spec.QuotaGb, "quotaMb": spec.QuotaMb,
		"admin": spec.Admin, "adminPasswordHash": sha256Hex(adminPass),
		"oidc": spec.OIDC, "oidcSecretHash": sha256Hex(oidcSecret),
		"editors": spec.Editors, "editorSecretHash": sha256Hex(editorSecret),
	}
	raw, _ := json.Marshal(payload)
	return sha256Hex(string(raw))
}

func configureSyncInRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	baseEnv := sp.env
	// Render OIDC settings into Sync-in's documented SYNCIN_* environment
	// contract; Sync-in supports a single OIDC provider configured at startup.
	sp.env = func(r domain.Resource) map[string]string {
		env := map[string]string{}
		if baseEnv != nil {
			for key, value := range baseEnv(r) {
				env[key] = value
			}
		}
		spec, err := parseDriveSpec(r.Spec)
		if err != nil {
			return env
		}
		if publicURL := drivePublicURL(spec.Host); publicURL != "" {
			env["SYNCIN_SERVER_PUBLICURL"] = publicURL
		}
		if spec.OIDC != nil {
			env["SYNCIN_AUTH_PROVIDER"] = "oidc"
			env["SYNCIN_AUTH_OIDC_ISSUERURL"] = spec.OIDC.Issuer
			env["SYNCIN_AUTH_OIDC_CLIENTID"] = spec.OIDC.ClientID
			host := strings.TrimSpace(spec.Host)
			if host == "" {
				host = strings.ToLower(strings.TrimSpace(r.Name)) + "." + providerInternalDomain(sp.stateDir)
			}
			if !strings.Contains(host, "://") {
				host = "https://" + host
			}
			env["SYNCIN_AUTH_OIDC_REDIRECTURI"] = strings.TrimRight(host, "/") + "/api/auth/oidc/callback"
			scopes := strings.TrimSpace(strings.Join(spec.OIDC.Scopes, " "))
			if scopes == "" {
				scopes = "openid email profile"
			}
			env["SYNCIN_AUTH_OIDC_SECURITY_SCOPE"] = scopes
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(spec.OIDC.Issuer)), "http://") {
				env["SYNCIN_AUTH_OIDC_SECURITY_ALLOWINSECUREREQUESTS"] = "true"
			}
		}
		if spec.Editors != nil {
			if editor := spec.Editors.EuroOffice; editor != nil {
				prefix := "SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_"
				env[prefix+"ENABLED"] = "true"
				env[prefix+"EXTERNALSERVER"] = editor.ExternalServer
				verifySSL := "true"
				if editor.VerifySSL != nil && !*editor.VerifySSL {
					verifySSL = "false"
				}
				env[prefix+"VERIFYSSL"] = verifySSL
			}
			if editor := spec.Editors.Drawio; editor != nil {
				env["SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_ENABLED"] = "true"
				env["SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_EXTERNALSERVER"] = editor.ExternalServer
			}
		}
		return env
	}
	// Sync-in 2.7 runs its entrypoint as root, requires a MySQL-compatible
	// database and stores files under /app/data. Run the server directly as the
	// mapped application UID with an embedded MariaDB sidecar so no host root
	// privilege or external database is required.
	sp.prepare = func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, bindings *[]cloudruntime.SecretBinding, refs map[string]string) (map[string]any, error) {
		_, password, err := ensureDBStudioSecret(ctx, sp.sec, r, refs, "databasePassword", randomStrongSecret)
		if err != nil {
			return nil, err
		}
		secretEnv["SYNCIN_MYSQL_URL"] = "mysql://root:" + password + "@127.0.0.1:3306/syncin"
		_, internalAdminPassword, err := ensureDBStudioSecret(ctx, sp.sec, r, refs, "internalAdminPassword", randomStrongSecret)
		if err != nil {
			return nil, err
		}
		secretEnv["MINICLOUD_INTERNAL_ADMIN_PASSWORD"] = internalAdminPassword
		env["SYNCIN_SERVER_HOST"] = "0.0.0.0"
		env["SYNCIN_SERVER_PORT"] = "3000"
		env["SYNCIN_APPLICATIONS_FILES_DATAPATH"] = "/app/data"
		// The SYNCIN_* environment loader cannot express array values. Mount an
		// environment.yaml overlay so OIDC auto-created users receive the
		// regular-user permissions (personal space, shares, WebDAV, desktop).
		// Existing OIDC accounts are backfilled separately.
		spec, specErr := parseDriveSpec(r.Spec)
		if specErr == nil && spec.OIDC != nil {
			*files = append(*files, cloudruntime.FileMount{
				Path:    "/app/environment/environment.yaml",
				Content: syncInEnvironmentOverlay,
				Mode:    0o644,
			})
		}
		return nil, nil
	}
	sp.sidecars = func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, refs map[string]string) ([]cloudruntime.Sidecar, error) {
		ref := strings.TrimSpace(refs["databasePassword"])
		if ref == "" {
			return nil, errors.New("drive: secret de base de données interne introuvable")
		}
		raw, err := sp.sec.Reveal(ctx, r.TenantUID, ref)
		if err != nil {
			return nil, fmt.Errorf("drive: secret de base de données interne: %w", err)
		}
		return []cloudruntime.Sidecar{{
			Name:    "db",
			Image:   images.MariaDB114,
			Command: []string{"/usr/local/bin/docker-entrypoint.sh"},
			Args: []string{
				"mariadbd", "--port=3306", "--bind-address=127.0.0.1",
				"--innodb-buffer-pool-size=64M",
			},
			Env: map[string]string{"MARIADB_DATABASE": "syncin", "MARIADB_AUTO_UPGRADE": "1"},
			SecretEnv: map[string]string{
				"MARIADB_ROOT_PASSWORD": string(raw),
			},
			Volumes:       []cloudruntime.Volume{{Name: "db", ContainerPath: "/var/lib/mysql"}},
			Capabilities:  []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID", "CAP_DAC_OVERRIDE", "CAP_FOWNER"},
			CPUMillicores: 1000, MemoryMB: 512,
		}}, nil
	}
}

func (p *driveProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parseDriveSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	var adminPass, oidcSecret, editorSecret string
	needsEditorSecret := spec.Editors != nil && spec.Editors.EuroOffice != nil
	managedRefs := map[string]string{}
	if spec.Admin != nil || spec.OIDC != nil || needsEditorSecret {
		vault, err := p.findVaultResource(ctx, r, spec.Vault)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if spec.Admin != nil {
			adminPass, err = revealVaultNamedSecret(ctx, p.sec, r, vault, spec.Admin.PasswordSecret)
			if err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
		if spec.OIDC != nil {
			if gitOIDCManaged(spec.OIDC) {
				if p.st == nil {
					return domain.ResourceStatus{}, nil, nil, errors.New("drive: store indisponible pour l'OIDC géré")
				}
				if _, err := p.st.EnsureDriveClient(ctx, r.TenantUID); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
				if strings.TrimSpace(spec.OIDC.ClientID) == "" {
					spec.OIDC.ClientID = store.DriveManagedClientID
				}
				oidcSecret, err = ensureManagedOIDCClientSecret(ctx, p.simpleProvider, r, managedRefs, "driveOIDCClientSecret", spec.OIDC.ClientID)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
				// Register the managed secret under a stable KeyVault name so the
				// Sync-in runtime secret list can consume it, then rewrite the
				// legacy clientSecretSecret field for the shared Sync-in wiring.
				if ref := managedRefs["driveOIDCClientSecret"]; ref != "" {
					newRefs := mergeRefs(vault.SecretRefs, map[string]string{"drive-oidc-client-secret": ref})
					if _, uerr := p.st.UpdateResourceObserved(ctx, vault.UID, vault.Generation, vault.Status, vault.Outputs, newRefs); uerr != nil {
						return domain.ResourceStatus{}, nil, nil, fmt.Errorf("drive: enregistrement du secret OIDC géré: %w", uerr)
					}
					spec.OIDC.ClientSecretSecret = "drive-oidc-client-secret"
				}
			} else {
				oidcSecret, err = revealVaultNamedSecret(ctx, p.sec, r, vault, spec.OIDC.ClientSecretSecret)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
		}
		if needsEditorSecret {
			editorSecret, err = revealVaultNamedSecret(ctx, p.sec, r, vault, spec.Editors.EuroOffice.SecretSecret)
			if err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
	}
	runtimeRes, err := withSyncInSecrets(r, spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, runtimeRes)
	if err != nil {
		return status, out, refs, err
	}
	outputs := copyOutputs(out)
	mergedRefs := mergeRefs(r.SecretRefs, refs)
	for k, v := range managedRefs {
		mergedRefs[k] = v
	}
	hash := driveConfigHash(spec, adminPass, oidcSecret, editorSecret)
	if spec.Admin == nil && spec.OIDC == nil && !func() bool { _, _, ok := driveDesired(spec, r); return ok }() && r.Outputs["driveConfigHash"] == nil {
		outputs["driveConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	prevAdminUser, _ := r.Outputs["driveManagedAdminUser"].(string)
	prevAdminEmail, _ := r.Outputs["driveManagedAdminEmail"].(string)
	prevAdminHash, _ := r.Outputs["driveManagedAdminPasswordHash"].(string)
	prevOIDCName, _ := r.Outputs["driveManagedOIDCName"].(string)
	prevOIDCIssuer, _ := r.Outputs["driveManagedOIDCIssuer"].(string)
	prevOIDCClient, _ := r.Outputs["driveManagedOIDCClientID"].(string)
	prevOIDCScopes, _ := r.Outputs["driveManagedOIDCScopes"].(string)
	prevOIDCHash, _ := r.Outputs["driveManagedOIDCSecretHash"].(string)
	prevDriveName, _ := r.Outputs["driveManagedName"].(string)
	prevDriveQuota := sqlPort(r.Outputs["driveManagedQuotaGB"])
	if prevHash, _ := r.Outputs["driveConfigHash"].(string); prevHash == hash && prevAdminUser == adminUserOf(spec) && prevDriveName == driveNameOf(spec, r) {
		outputs["driveConfigHash"] = hash
		copyDriveMetadata(r.Outputs, outputs)
		return status, outputs, mergedRefs, nil
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openDriveAdmin
	}
	serverRes := r
	serverRes.Outputs = outputs
	serverRes.SecretRefs = mergedRefs
	var admin driveAdmin
	if err := retryTransient(ctx, func() error {
		var openErr error
		admin, openErr = factory(ctx, p.simpleProvider, serverRes, outputs)
		return openErr
	}); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	desiredDriveName, desiredQuota, hasDrive := driveDesired(spec, r)
	adminNeedsEnsure := false
	if spec.Admin != nil {
		if prevAdminUser != "" && prevAdminUser != spec.Admin.Username {
			if err := admin.DeleteAdmin(ctx, prevAdminUser); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression admin drive %q: %w", prevAdminUser, err)
			}
		}
		newHash := sha256Hex(adminPass)
		if prevAdminUser != spec.Admin.Username || prevAdminEmail != spec.Admin.Email || prevAdminHash != newHash {
			if err := admin.EnsureAdmin(ctx, *spec.Admin, adminPass); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("admin drive %q: %w", spec.Admin.Username, err)
			}
			adminNeedsEnsure = true
		}
		outputs["driveManagedAdminUser"] = spec.Admin.Username
		outputs["driveManagedAdminEmail"] = spec.Admin.Email
		outputs["driveManagedAdminPasswordHash"] = newHash
	} else if prevAdminUser != "" {
		if err := admin.DeleteAdmin(ctx, prevAdminUser); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression admin drive %q: %w", prevAdminUser, err)
		}
		delete(outputs, "driveManagedAdminUser")
		delete(outputs, "driveManagedAdminEmail")
		delete(outputs, "driveManagedAdminPasswordHash")
	}
	if hasDrive && (prevDriveName != desiredDriveName || prevDriveQuota != desiredQuota || adminNeedsEnsure) {
		if err := admin.EnsureDrive(ctx, desiredDriveName, desiredQuota); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("drive %q: %w", desiredDriveName, err)
		}
	}
	if hasDrive {
		outputs["driveManagedName"] = desiredDriveName
		outputs["driveManagedQuotaGB"] = desiredQuota
	} else if prevDriveName != "" {
		delete(outputs, "driveManagedName")
		delete(outputs, "driveManagedQuotaGB")
	}
	if spec.OIDC != nil {
		if prevOIDCName != "" && prevOIDCName != spec.OIDC.Name {
			if err := admin.DeleteOIDC(ctx, prevOIDCName); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression OIDC drive %q: %w", prevOIDCName, err)
			}
		}
		scopes := strings.Join(spec.OIDC.Scopes, ",")
		newHash := sha256Hex(oidcSecret)
		if prevOIDCName != spec.OIDC.Name || prevOIDCIssuer != spec.OIDC.Issuer || prevOIDCClient != spec.OIDC.ClientID || prevOIDCScopes != scopes || prevOIDCHash != newHash {
			if err := admin.EnsureOIDC(ctx, *spec.OIDC, oidcSecret); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("OIDC drive %q: %w", spec.OIDC.Name, err)
			}
		}
		outputs["driveManagedOIDCName"] = spec.OIDC.Name
		outputs["driveManagedOIDCIssuer"] = spec.OIDC.Issuer
		outputs["driveManagedOIDCClientID"] = spec.OIDC.ClientID
		outputs["driveManagedOIDCScopes"] = scopes
		outputs["driveManagedOIDCSecretHash"] = newHash
	} else if prevOIDCName != "" {
		if err := admin.DeleteOIDC(ctx, prevOIDCName); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression OIDC drive %q: %w", prevOIDCName, err)
		}
		delete(outputs, "driveManagedOIDCName")
		delete(outputs, "driveManagedOIDCIssuer")
		delete(outputs, "driveManagedOIDCClientID")
		delete(outputs, "driveManagedOIDCScopes")
		delete(outputs, "driveManagedOIDCSecretHash")
	}
	outputs["driveConfigHash"] = hash
	return status, outputs, mergedRefs, nil
}

func adminUserOf(spec driveSpec) string {
	if spec.Admin == nil {
		return ""
	}
	return spec.Admin.Username
}

func driveNameOf(spec driveSpec, r domain.Resource) string {
	name, _, ok := driveDesired(spec, r)
	if !ok {
		return ""
	}
	return name
}

func copyDriveMetadata(prev map[string]any, outputs map[string]any) {
	for _, key := range []string{
		"driveConfigHash",
		"driveManagedName", "driveManagedQuotaGB", "driveManagedAdminUser", "driveManagedAdminEmail",
		"driveManagedAdminPasswordHash", "driveManagedOIDCName", "driveManagedOIDCIssuer",
		"driveManagedOIDCClientID", "driveManagedOIDCScopes", "driveManagedOIDCSecretHash",
	} {
		if _, ok := outputs[key]; !ok {
			if v, ok := prev[key]; ok {
				outputs[key] = v
			}
		}
	}
}

type driveLister interface {
	ListDrives(ctx context.Context) ([]string, error)
	ListAdmins(ctx context.Context) ([]string, error)
	ListOIDC(ctx context.Context) ([]string, error)
}

func (p *driveProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	spec, err := parseDriveSpec(r.Spec)
	if err != nil {
		return status, err
	}
	if spec.Admin != nil && r.Outputs["driveManagedAdminEmail"] != nil {
		if stored, _ := r.Outputs["driveManagedAdminEmail"].(string); stored != spec.Admin.Email {
			status.Health = "Degraded"
		}
	}
	if spec.OIDC != nil && r.Outputs["driveManagedOIDCIssuer"] != nil {
		if stored, _ := r.Outputs["driveManagedOIDCIssuer"].(string); stored != spec.OIDC.Issuer {
			status.Health = "Degraded"
		}
	}
	if spec.Admin == nil && spec.OIDC == nil {
		if _, _, hasDrive := driveDesired(spec, r); !hasDrive {
			return status, nil
		}
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openDriveAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil {
		return status, err
	}
	lister, ok := admin.(driveLister)
	if !ok {
		return status, nil
	}
	if name, _, hasDrive := driveDesired(spec, r); hasDrive {
		drives, err := lister.ListDrives(ctx)
		if err != nil {
			return status, err
		}
		if !stringSet(drives)[name] {
			status.Health = "Degraded"
		}
	}
	if spec.Admin != nil {
		admins, err := lister.ListAdmins(ctx)
		if err != nil {
			return status, err
		}
		if !stringSet(admins)[spec.Admin.Username] {
			status.Health = "Degraded"
		}
	}
	if spec.OIDC != nil {
		oidcs, err := lister.ListOIDC(ctx)
		if err != nil {
			return status, err
		}
		if !stringSet(oidcs)[spec.OIDC.Name] {
			status.Health = "Degraded"
		}
	}
	return status, nil
}

func execListLines(ctx context.Context, p *simpleProvider, r domain.Resource, command []string) ([]string, error) {
	out, err := p.execInResource(ctx, r, command, nil, nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func (p *driveProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		status, out, refs, err := p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
		if err != nil {
			return status, out, refs, err
		}
		rCopy := r
		rCopy.Outputs = copyOutputs(out)
		copyDriveMetadata(r.Outputs, rCopy.Outputs)
		rCopy.SecretRefs = mergeRefs(r.SecretRefs, refs)
		return p.Apply(ctx, op, rCopy)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}
