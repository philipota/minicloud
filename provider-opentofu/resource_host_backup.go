package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/host"
)

// Host backup resources delegate lifecycle operations to the installed
// `minicloudctl` binary (via `minicloudctl system backup-repo ...`) over the host
// transport. The backup passphrase is never placed in argv or logs: it is
// either read from an on-host `passphrase_file` or written to a host temp file
// (mode 0600) that is removed on every path.

// hostBackupPrefix resolves the installation prefix for host backup resources:
// the provider host prefix, else the product default.
func hostBackupPrefix(m *providerMeta) string {
	if m.hostPrefix != "" {
		return m.hostPrefix
	}
	return defaultHostPrefix
}

// hostBackupBinary returns the installed minicloudctl binary path on the host.
func hostBackupBinary(m *providerMeta) string {
	return filepath.Join(hostBackupPrefix(m), "current", "bin", "minicloudctl")
}

// hostBackupStateDir resolves the state directory: explicit resource value,
// then the provider host state dir, then the product default.
func hostBackupStateDir(d *schema.ResourceData, m *providerMeta) string {
	if v := strings.TrimSpace(d.Get("state_dir").(string)); v != "" {
		return v
	}
	if m.hostStateDir != "" {
		return m.hostStateDir
	}
	return defaultHostStateDir
}

// hostBackupPassphrase resolves the `--passphrase-file` value passed to the
// installed minicloudctl CLI and returns a cleanup func. When the resource sets
// `passphrase` directly it is written to a host temp file (mode 0600) that is
// removed on cleanup; when `passphrase_file` points at an existing on-host file
// it is used as-is. The passphrase never appears in argv or logs.
func hostBackupPassphrase(ctx context.Context, t host.Transport, d *schema.ResourceData) (string, func(), error) {
	if pf := strings.TrimSpace(d.Get("passphrase_file").(string)); pf != "" {
		return pf, func() {}, nil
	}
	pass := d.Get("passphrase").(string)
	if pass == "" {
		return "", nil, errors.New("backup passphrase required: set `passphrase` or `passphrase_file`")
	}
	path := filepath.Join(hostStagingBaseDir, "minicloud-provider-pass-"+randHex(8))
	if err := t.WriteFile(ctx, path, []byte(pass), 0o600); err != nil {
		return "", nil, fmt.Errorf("write backup passphrase temp file: %w", err)
	}
	cleanup := func() { _ = t.Remove(context.Background(), path) }
	return path, cleanup, nil
}

// resourceHostBackupRepo manages a MiniCloud backup repository on the host by
// delegating to `minicloudctl system backup-repo init|check|prune`.
func resourceHostBackupRepo() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHostBackupRepoCreate,
		ReadContext:   resourceHostBackupRepoRead,
		UpdateContext: resourceHostBackupRepoUpdate,
		DeleteContext: resourceHostBackupRepoDelete,
		Schema: map[string]*schema.Schema{
			"path": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Backup repository directory on the host",
			},
			"passphrase": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				ForceNew:    true,
				Description: "Backup repository passphrase",
			},
			"passphrase_file": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "On-host file containing the backup passphrase",
			},
			"keep_last":    {Type: schema.TypeInt, Optional: true, Default: 0, Description: "Keep the N most recent snapshots"},
			"keep_daily":   {Type: schema.TypeInt, Optional: true, Default: 0, Description: "Keep one snapshot per day for N days"},
			"keep_weekly":  {Type: schema.TypeInt, Optional: true, Default: 0, Description: "Keep one snapshot per week for N weeks"},
			"keep_monthly": {Type: schema.TypeInt, Optional: true, Default: 0, Description: "Keep one snapshot per month for N months"},
			"remove_on_destroy": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Remove the repository directory on destroy",
			},
		},
	}
}

func resourceHostBackupRepoCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	path := d.Get("path").(string)
	out, err := t.Run(ctx, hostBackupBinary(m), "system", "backup-repo", "init", "--repo", path, "--passphrase-file", passFile, "--json")
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo init: %w", err))
	}
	var res struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return diag.FromErr(fmt.Errorf("parse backup-repo init output: %w", err))
	}
	d.SetId(path)
	return nil
}

func resourceHostBackupRepoRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	path := d.Get("path").(string)
	exists, err := t.Exists(ctx, filepath.Join(path, "config.json"))
	if err != nil {
		return diag.FromErr(fmt.Errorf("check backup repo %s: %w", path, err))
	}
	if !exists {
		d.SetId("")
		return nil
	}
	return hostBackupRepoCheck(ctx, d, t, m)
}

func resourceHostBackupRepoUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	if diags := hostBackupRepoPrune(ctx, d, t, m); diags.HasError() {
		return diags
	}
	return hostBackupRepoCheck(ctx, d, t, m)
}

func resourceHostBackupRepoDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	if d.Get("remove_on_destroy").(bool) {
		if err := t.RemoveAll(ctx, d.Get("path").(string)); err != nil {
			return diag.FromErr(fmt.Errorf("remove backup repo: %w", err))
		}
	}
	d.SetId("")
	return nil
}

// hostBackupRepoCheck runs `minicloudctl system backup-repo check --json` and
// keeps the ID only when the repo verifies.
func hostBackupRepoCheck(ctx context.Context, d *schema.ResourceData, t host.Transport, m *providerMeta) diag.Diagnostics {
	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	path := d.Get("path").(string)
	out, err := t.Run(ctx, hostBackupBinary(m), "system", "backup-repo", "check", "--repo", path, "--passphrase-file", passFile, "--json")
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo check: %w", err))
	}
	var report struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return diag.FromErr(fmt.Errorf("parse backup-repo check output: %w", err))
	}
	if !report.OK {
		return diag.Errorf("backup repo %s failed verification", path)
	}
	d.SetId(path)
	return nil
}

// hostBackupRepoPrune runs `minicloudctl system backup-repo prune --yes --json`
// with any retention flags set on the resource; it is a no-op when no retention
// policy is configured.
func hostBackupRepoPrune(ctx context.Context, d *schema.ResourceData, t host.Transport, m *providerMeta) diag.Diagnostics {
	retention := []struct {
		flag  string
		value int
	}{
		{"--keep-last", d.Get("keep_last").(int)},
		{"--keep-daily", d.Get("keep_daily").(int)},
		{"--keep-weekly", d.Get("keep_weekly").(int)},
		{"--keep-monthly", d.Get("keep_monthly").(int)},
	}
	hasRetention := false
	for _, r := range retention {
		if r.value > 0 {
			hasRetention = true
			break
		}
	}
	if !hasRetention {
		return nil
	}

	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	path := d.Get("path").(string)
	args := []string{"system", "backup-repo", "prune", "--repo", path, "--passphrase-file", passFile}
	for _, r := range retention {
		if r.value > 0 {
			args = append(args, r.flag, strconv.Itoa(r.value))
		}
	}
	args = append(args, "--yes", "--json")
	if _, err := t.Run(ctx, hostBackupBinary(m), args...); err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo prune: %w", err))
	}
	return nil
}

// resourceHostBackupSnapshot takes a single host backup snapshot via
// `minicloudctl system backup-repo snapshot --json`. The snapshot is preserved on
// destroy unless `delete_on_destroy` is set.
func resourceHostBackupSnapshot() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHostBackupSnapshotCreate,
		ReadContext:   resourceHostBackupSnapshotRead,
		UpdateContext: resourceHostBackupSnapshotRead,
		DeleteContext: resourceHostBackupSnapshotDelete,
		Schema: map[string]*schema.Schema{
			"repo": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Backup repository directory on the host",
			},
			"passphrase": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				ForceNew:    true,
				Description: "Backup repository passphrase",
			},
			"passphrase_file": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "On-host file containing the backup passphrase",
			},
			"state_dir": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "State directory to snapshot on the host",
			},
			"resource_uid": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Resource UID metadata attached to the snapshot",
			},
			"triggers": {
				Type:        schema.TypeMap,
				Optional:    true,
				ForceNew:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Arbitrary map of values that, when changed, forces a new snapshot",
			},
			"delete_on_destroy": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Remove the snapshot from the repository on destroy",
			},
			"snapshot_id": {Type: schema.TypeString, Computed: true},
			"files":       {Type: schema.TypeInt, Computed: true},
			"size":        {Type: schema.TypeInt, Computed: true},
		},
	}
}

func resourceHostBackupSnapshotCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	repo := d.Get("repo").(string)
	stateDir := hostBackupStateDir(d, m)
	out, err := t.Run(ctx, hostBackupBinary(m), "system", "backup-repo", "snapshot", "--repo", repo, "--state-dir", stateDir, "--passphrase-file", passFile, "--json")
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo snapshot: %w", err))
	}
	var res struct {
		SnapshotID string `json:"snapshotId"`
		Files      int    `json:"files"`
		Size       int    `json:"size"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return diag.FromErr(fmt.Errorf("parse backup-repo snapshot output: %w", err))
	}
	if res.SnapshotID == "" {
		return diag.Errorf("backup-repo snapshot returned no snapshotId")
	}
	d.SetId(res.SnapshotID)
	_ = d.Set("snapshot_id", res.SnapshotID)
	_ = d.Set("files", res.Files)
	_ = d.Set("size", res.Size)
	return nil
}

func resourceHostBackupSnapshotRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	repo := d.Get("repo").(string)
	exists, err := t.Exists(ctx, filepath.Join(repo, "config.json"))
	if err != nil {
		return diag.FromErr(fmt.Errorf("check backup repo %s: %w", repo, err))
	}
	if !exists {
		d.SetId("")
		return nil
	}

	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	out, err := t.Run(ctx, hostBackupBinary(m), "system", "backup-repo", "list", "--repo", repo, "--passphrase-file", passFile, "--json")
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo list: %w", err))
	}
	var snaps []struct {
		ID    string `json:"id"`
		Files int    `json:"files"`
		Size  int    `json:"size"`
	}
	if err := json.Unmarshal(out, &snaps); err != nil {
		return diag.FromErr(fmt.Errorf("parse backup-repo list output: %w", err))
	}
	for _, s := range snaps {
		if s.ID == d.Id() {
			_ = d.Set("snapshot_id", s.ID)
			_ = d.Set("files", s.Files)
			_ = d.Set("size", s.Size)
			return nil
		}
	}
	d.SetId("")
	return nil
}

func resourceHostBackupSnapshotDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	if d.Get("delete_on_destroy").(bool) && d.Id() != "" {
		repo := d.Get("repo").(string)
		if err := t.Remove(ctx, filepath.Join(repo, "snapshots", d.Id()+".age")); err != nil {
			return diag.FromErr(fmt.Errorf("remove snapshot: %w", err))
		}
	}
	d.SetId("")
	return nil
}

// resourceHostRestore runs a one-shot host restore via `minicloud system
// backup-repo restore --json`. Read keeps the completed marker in state and
// Delete is a no-op; re-running the restore is driven by `triggers` (ForceNew).
func resourceHostRestore() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceHostRestoreCreate,
		ReadContext:   resourceHostRestoreRead,
		DeleteContext: resourceHostRestoreDelete,
		Schema: map[string]*schema.Schema{
			"repo": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Backup repository directory on the host",
			},
			"passphrase": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				ForceNew:    true,
				Description: "Backup repository passphrase",
			},
			"passphrase_file": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "On-host file containing the backup passphrase",
			},
			"snapshot_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Snapshot ID or `latest` to restore",
			},
			"state_dir": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "State directory to restore into on the host",
			},
			"resource_uid": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Restore only this resource UID",
			},
			"triggers": {
				Type:        schema.TypeMap,
				Optional:    true,
				ForceNew:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Arbitrary map of values that, when changed, re-runs the restore",
			},
			"restored":             {Type: schema.TypeBool, Computed: true},
			"restored_snapshot_id": {Type: schema.TypeString, Computed: true},
		},
	}
}

func resourceHostRestoreCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	t, err := m.hostTransport()
	if err != nil {
		return diag.FromErr(err)
	}
	passFile, cleanup, err := hostBackupPassphrase(ctx, t, d)
	if err != nil {
		return diag.FromErr(err)
	}
	defer cleanup()

	repo := d.Get("repo").(string)
	snapshotID := d.Get("snapshot_id").(string)
	stateDir := hostBackupStateDir(d, m)
	args := []string{"system", "backup-repo", "restore", "--repo", repo, "--snapshot", snapshotID, "--state-dir", stateDir, "--passphrase-file", passFile}
	if uid := strings.TrimSpace(d.Get("resource_uid").(string)); uid != "" {
		args = append(args, "--resource", uid)
	}
	args = append(args, "--json")

	out, err := t.Run(ctx, hostBackupBinary(m), args...)
	if err != nil {
		return diag.FromErr(fmt.Errorf("minicloudctl system backup-repo restore: %w", err))
	}
	var res struct {
		Restored   bool   `json:"restored"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return diag.FromErr(fmt.Errorf("parse backup-repo restore output: %w", err))
	}
	id := res.SnapshotID
	if id == "" {
		id = snapshotID
	}
	d.SetId(id)
	_ = d.Set("restored", res.Restored)
	_ = d.Set("restored_snapshot_id", id)
	return nil
}

func resourceHostRestoreRead(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
	// Restore is a one-shot action; the completed marker is kept in state and
	// never re-verified against the live system.
	return nil
}

func resourceHostRestoreDelete(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
	// Restore has no inverse operation; destroying the resource only drops the
	// completed marker from state.
	d.SetId("")
	return nil
}
