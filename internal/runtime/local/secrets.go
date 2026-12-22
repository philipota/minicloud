package local

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
