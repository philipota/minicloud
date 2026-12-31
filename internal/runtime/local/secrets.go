package local

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	msipkg "github.com/philipota/minicloud/internal/msi"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secretsync"
)

func (d *Driver) applySecrets(ctx context.Context, resDir, uid string, plan []plannedSecret, oldNames []string) ([]string, error) {
	secretDir := filepath.Join(resDir, "secrets")
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(secretDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chown(secretDir, d.owner.UID, d.owner.GID); err != nil {
		return nil, err
	}
	desired := make([]string, 0, len(plan))
	desiredSet := map[string]bool{}
	for _, secret := range plan {
		desired = append(desired, secret.Name)
		desiredSet[secret.Name] = true
		tmp, err := os.CreateTemp(secretDir, ".secret-*")
		if err != nil {
			return nil, err
		}
		tmpPath := tmp.Name()
		cleanup := func() { _ = os.Remove(tmpPath) }
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			cleanup()
			return nil, err
		}
		if _, err := tmp.WriteString(secret.Value); err != nil {
			_ = tmp.Close()
			cleanup()
			return nil, err
		}
		if err := tmp.Close(); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.Chown(tmpPath, d.owner.UID, d.owner.GID); err != nil {
			cleanup()
			return nil, err
		}
		out, err := d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "secret", "create", "--replace",
			"--label", "minicloud.resource="+uid, secret.Name, tmpPath)
		cleanup()
		if err != nil {
			return nil, fmt.Errorf("podman secret create %s: %w: %s", secret.Name, err, strings.TrimSpace(string(out)))
		}
	}
	labeled, err := d.listLabeledSecrets(ctx, uid)
	if err != nil {
		return nil, err
	}
	stale := map[string]bool{}
	for _, name := range oldNames {
		if !desiredSet[name] {
			stale[name] = true
		}
	}
	for _, name := range labeled {
		if !desiredSet[name] {
			stale[name] = true
		}
	}
	staleNames := make([]string, 0, len(stale))
	for name := range stale {
		staleNames = append(staleNames, name)
	}
	sort.Strings(staleNames)
	for _, name := range staleNames {
		_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "secret", "rm", name)
	}
	return desired, nil
}

func (d *Driver) listLabeledSecrets(ctx context.Context, uid string) ([]string, error) {
	out, err := d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "secret", "ls", "--format", "{{.Name}}")
	if err != nil {
		return nil, fmt.Errorf("podman secret ls: %w: %s", err, strings.TrimSpace(string(out)))
	}
	names := parseSecretNames(string(out))
	matched := make([]string, 0, len(names))
	for _, name := range names {
		raw, ierr := d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "secret", "inspect", name, "--format", "{{json .Spec.Labels}}")
		if ierr != nil {
			continue
		}
		var labels map[string]string
		if json.Unmarshal(raw, &labels) != nil {
			continue
		}
		if labels["minicloud.resource"] == uid {
			matched = append(matched, name)
		}
	}
	sort.Strings(matched)
	return matched, nil
}

func parseSecretNames(raw string) []string {
	seen := map[string]bool{}
	var names []string
	for _, line := range strings.Split(raw, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (d *Driver) removeSecrets(ctx context.Context, uid string, names []string) {
	all := append([]string{}, names...)
	if labeled, err := d.listLabeledSecrets(ctx, uid); err == nil {
		all = append(all, labeled...)
	}
	unique := map[string]bool{}
	for _, name := range all {
		name = strings.TrimSpace(name)
		if name == "" || unique[name] {
			continue
		}
		unique[name] = true
		_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "secret", "rm", name)
	}
}

// buildSecretSyncConfig assembles the read-only secret-sync sidecar
// configuration: every projected binding (ref/path/mode/version/reload mode)
// plus the identity and data-plane endpoints and certificate file paths. It
// never contains a secret value. Certificate paths default to the standard MSI
// mount directory when the provider did not override them.
func buildSecretSyncConfig(spec cloudruntime.ServiceSpec) secretsync.Config {
	cfg := secretsync.Config{}
	if proj := spec.SecretProjection; proj != nil {
		cfg.TokenURL = strings.TrimSpace(proj.TokenURL)
		cfg.TokenAudience = strings.TrimSpace(proj.TokenAudience)
		cfg.VaultURL = strings.TrimSpace(proj.VaultURL)
		cfg.ClientID = strings.TrimSpace(proj.ClientID)
		cfg.Scope = strings.TrimSpace(proj.Scope)
		cfg.CertFile = strings.TrimSpace(proj.CertFile)
		cfg.KeyFile = strings.TrimSpace(proj.KeyFile)
		cfg.FullChainFile = strings.TrimSpace(proj.FullChainFile)
		cfg.CAFile = strings.TrimSpace(proj.CAFile)
	}
	if cfg.CertFile == "" {
		cfg.CertFile = msipkg.CertFile
	}
	if cfg.KeyFile == "" {
		cfg.KeyFile = msipkg.KeyFile
	}
	if cfg.FullChainFile == "" {
		cfg.FullChainFile = msipkg.FullChainFile
	}
	if cfg.CAFile == "" {
		cfg.CAFile = msipkg.CAFile
	}
	bindings := make([]secretsync.Binding, 0, len(spec.SecretBindings))
	for _, b := range spec.SecretBindings {
		bindings = append(bindings, secretsync.Binding{
			Name: b.Name, Ref: b.Ref, Version: b.Version,
			Mode: b.Mode, Path: b.Path, ReloadMode: b.ReloadMode,
		})
	}
	for _, sc := range spec.Sidecars {
		for _, b := range sc.SecretBindings {
			bindings = append(bindings, secretsync.Binding{
				Name: b.Name, Ref: b.Ref, Version: b.Version,
				Mode: b.Mode, Path: b.Path, ReloadMode: b.ReloadMode,
			})
		}
	}
	cfg.Bindings = bindings
	return cfg
}
