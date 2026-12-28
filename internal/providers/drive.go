package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type driveDecl struct {
	Name    string `json:"name"`
	QuotaGB int    `json:"quotaGb,omitempty"`
	QuotaMb int    `json:"quotaMb,omitempty"`
}

type driveSpec struct {
	Vault     string        `json:"vault"`
	Drive     *driveDecl    `json:"drive"`
	DriveName string        `json:"driveName"`
	QuotaGb   int           `json:"quotaGb"`
	QuotaMb   int           `json:"quotaMb"`
	Admin     *gitAdminSpec `json:"admin"`
	OIDC      *gitOIDCSpec  `json:"oidc"`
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
		if strings.TrimSpace(spec.OIDC.Name) == "" || strings.TrimSpace(spec.OIDC.Issuer) == "" || strings.TrimSpace(spec.OIDC.ClientID) == "" || strings.TrimSpace(spec.OIDC.ClientSecretSecret) == "" {
			return spec, errors.New("spec.oidc requiert name, issuer, clientId et clientSecretSecret")
		}
	}
	return spec, nil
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

func driveConfigHash(spec driveSpec, adminPass, oidcSecret string) string {
	payload := map[string]any{
		"drive": spec.Drive, "driveName": spec.DriveName, "quotaGb": spec.QuotaGb, "quotaMb": spec.QuotaMb,
		"admin": spec.Admin, "adminPasswordHash": sha256Hex(adminPass),
		"oidc": spec.OIDC, "oidcSecretHash": sha256Hex(oidcSecret),
	}
	raw, _ := json.Marshal(payload)
	return sha256Hex(string(raw))
}

func configureSyncInRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	// Sync-in 2.7 runs its entrypoint as root, requires a MySQL-compatible
	// database and stores files under /app/data. Run the server directly as the
	// mapped application UID with an embedded MariaDB sidecar so no host root
	// privilege or external database is required.
	sp.prepare = func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, refs map[string]string) (map[string]any, error) {
		_, password, err := ensureDBStudioSecret(ctx, sp.sec, r, refs, "databasePassword", randomStrongSecret)
		if err != nil {
			return nil, err
		}
		secretEnv["SYNCIN_MYSQL_URL"] = "mysql://root:" + password + "@127.0.0.1:3306/syncin"
		env["SYNCIN_SERVER_HOST"] = "0.0.0.0"
		env["SYNCIN_SERVER_PORT"] = "3000"
		env["SYNCIN_APPLICATIONS_FILES_DATAPATH"] = "/app/data"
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
	var adminPass, oidcSecret string
	if spec.Admin != nil || spec.OIDC != nil {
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
			oidcSecret, err = revealVaultNamedSecret(ctx, p.sec, r, vault, spec.OIDC.ClientSecretSecret)
			if err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs := copyOutputs(out)
	mergedRefs := mergeRefs(r.SecretRefs, refs)
	hash := driveConfigHash(spec, adminPass, oidcSecret)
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
	var admin driveAdmin
	if err := retryTransient(ctx, func() error {
		var openErr error
		admin, openErr = factory(ctx, p.simpleProvider, r, outputs)
		return openErr
	}); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	desiredDriveName, desiredQuota, hasDrive := driveDesired(spec, r)
	if hasDrive && (prevDriveName != desiredDriveName || prevDriveQuota != desiredQuota) {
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

func (p *execDriveAdmin) ListDrives(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"drive-admin", "list-drives"})
}
func (p *execDriveAdmin) ListAdmins(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"drive-admin", "list-admins"})
}
func (p *execDriveAdmin) ListOIDC(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"drive-admin", "list-oidc"})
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

func openDriveAdmin(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
	return &execDriveAdmin{p: p, r: r}, nil
}

type execDriveAdmin struct {
	p *simpleProvider
	r domain.Resource
}

func (a *execDriveAdmin) EnsureDrive(ctx context.Context, name string, quotaGB int) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"drive-admin", "ensure-drive", "--name", name, "--quota-gb", strconv.Itoa(quotaGB)}, nil, nil)
	return err
}
func (a *execDriveAdmin) EnsureAdmin(ctx context.Context, admin gitAdminSpec, password string) error {
	cmd := []string{"drive-admin", "ensure-admin", "--username", admin.Username, "--email", admin.Email}
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"DRIVE_ADMIN_PASSWORD": password}, []byte(password))
	return err
}
func (a *execDriveAdmin) DeleteAdmin(ctx context.Context, username string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"drive-admin", "delete-admin", "--username", username}, nil, nil)
	return err
}
func (a *execDriveAdmin) EnsureOIDC(ctx context.Context, oidc gitOIDCSpec, secret string) error {
	cmd := []string{"drive-admin", "ensure-oidc", "--name", oidc.Name, "--issuer", oidc.Issuer, "--client-id", oidc.ClientID, "--scopes", strings.Join(oidc.Scopes, ",")}
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"DRIVE_OIDC_CLIENT_SECRET": secret}, []byte(secret))
	return err
}
func (a *execDriveAdmin) DeleteOIDC(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"drive-admin", "delete-oidc", "--name", name}, nil, nil)
	return err
}
