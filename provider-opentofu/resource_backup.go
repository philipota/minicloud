package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// waitOperation waits for a resource operation to reach a terminal status.
func waitOperation(ctx context.Context, c *Client, op Operation) (Operation, error) {
	for {
		switch op.Status {
		case "", "Succeeded":
			return op, nil
		case "Failed":
			if op.Error != "" {
				return op, fmt.Errorf("opération %s échouée: %s", op.UID, op.Error)
			}
			return op, fmt.Errorf("opération %s échouée", op.UID)
		}
		if op.UID == "" {
			return op, fmt.Errorf("opération sans UID (statut %s)", op.Status)
		}
		select {
		case <-ctx.Done():
			return op, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		next, err := c.GetOperation(ctx, op.UID)
		if err != nil {
			return op, err
		}
		op = next
	}
}

func backupImportID(project, group, provider, typ, name, backupUID string) string {
	return strings.Join([]string{project, group, provider, typ, name, backupUID}, "/")
}

func importResourceBackupState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 6 {
		return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name/backup_uid")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name/backup_uid")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("provider_type", parts[2])
	_ = d.Set("type", parts[3])
	_ = d.Set("name", parts[4])
	d.SetId(parts[5])
	return []*schema.ResourceData{d}, nil
}

// resourceResourceBackup creates a durable backup artifact for a resource and
// tracks its server-side record. Deleting removes the artifact unless
// retain_on_destroy is true.
func resourceResourceBackup() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			backup, op, err := m.client.CreateResourceBackup(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			if _, err := waitOperation(ctx, m.client, op); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(backup.UID)
			_ = d.Set("backup_uid", backup.UID)
			_ = d.Set("path", backup.Path)
			_ = d.Set("size_bytes", backup.SizeBytes)
			if !backup.CreatedAt.IsZero() {
				_ = d.Set("created_at", backup.CreatedAt.Format(time.RFC3339))
			}
			_ = d.Set("operation_uid", backup.OperationUID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			backup, err := m.client.GetResourceBackup(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(backup.UID)
			_ = d.Set("backup_uid", backup.UID)
			_ = d.Set("path", backup.Path)
			_ = d.Set("size_bytes", backup.SizeBytes)
			if !backup.CreatedAt.IsZero() {
				_ = d.Set("created_at", backup.CreatedAt.Format(time.RFC3339))
			}
			_ = d.Set("operation_uid", backup.OperationUID)
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if d.Get("retain_on_destroy").(bool) {
				return nil
			}
			if err := m.client.DeleteResourceBackup(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importResourceBackupState},
		Schema: map[string]*schema.Schema{
			"tenant":            {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":           {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group":    {Type: schema.TypeString, Required: true, ForceNew: true},
			"provider_type":     {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":              {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":              {Type: schema.TypeString, Required: true, ForceNew: true},
			"triggers":          {Type: schema.TypeMap, Optional: true, ForceNew: true, Elem: &schema.Schema{Type: schema.TypeString}, Description: "Arbitrary values; changing them triggers a new backup"},
			"retain_on_destroy": {Type: schema.TypeBool, Optional: true, Default: false, Description: "Keep the backup artifact when this resource is destroyed (default false deletes it via the API)"},
			"backup_uid":        {Type: schema.TypeString, Computed: true},
			"path":              {Type: schema.TypeString, Computed: true},
			"size_bytes":        {Type: schema.TypeInt, Computed: true},
			"created_at":        {Type: schema.TypeString, Computed: true},
			"operation_uid":     {Type: schema.TypeString, Computed: true},
		},
	}
}

func restoreResourceID(project, group, provider, typ, name, backupUID string) string {
	last := "latest"
	if strings.TrimSpace(backupUID) != "" {
		last = strings.TrimSpace(backupUID)
	}
	return strings.Join([]string{project, group, provider, typ, name, last}, "/")
}

func importResourceRestoreState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 5 && len(parts) != 6 {
		return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name[/backup_uid]")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/provider/type/name[/backup_uid]")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("provider_type", parts[2])
	_ = d.Set("type", parts[3])
	_ = d.Set("name", parts[4])
	backupUID := ""
	if len(parts) == 6 && parts[5] != "latest" {
		backupUID = parts[5]
	}
	_ = d.Set("backup_uid", backupUID)
	d.SetId(restoreResourceID(parts[0], parts[1], parts[2], parts[3], parts[4], backupUID))
	return []*schema.ResourceData{d}, nil
}

// resourceResourceRestore performs a one-shot restore action and then tracks
// the existence of the restored resource. Destroy is intentionally a no-op.
func resourceResourceRestore() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			project, group := d.Get("project").(string), d.Get("resource_group").(string)
			provider, typ, name := d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)
			backupUID := strings.TrimSpace(d.Get("backup_uid").(string))
			params := map[string]any{}
			if backupUID != "" {
				backup, err := m.client.GetResourceBackup(ctx, tenant, project, group, provider, typ, name, backupUID)
				if err != nil {
					return diag.FromErr(err)
				}
				if strings.TrimSpace(backup.Path) == "" {
					return diag.Errorf("sauvegarde %s sans chemin d'artefact", backupUID)
				}
				params["backupPath"] = backup.Path
			} else {
				snapshot := strings.TrimSpace(d.Get("snapshot").(string))
				if snapshot != "" && snapshot != "latest" {
					return diag.Errorf("seul le snapshot 'latest' est supporté sans backup_uid")
				}
			}
			op, err := m.client.ResourceActionOperation(ctx, tenant, project, group, provider, typ, name, "restore", params)
			if err != nil {
				return diag.FromErr(err)
			}
			op, err = waitOperation(ctx, m.client, op)
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(restoreResourceID(project, group, provider, typ, name, backupUID))
			_ = d.Set("operation_uid", op.UID)
			_ = d.Set("operation_status", op.Status)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if _, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), d.Get("provider_type").(string), d.Get("type").(string), d.Get("name").(string)); err != nil {
				if errors.Is(err, ErrNotFound) {
					d.SetId("")
					return nil
				}
				return diag.FromErr(err)
			}
			if opUID := d.Get("operation_uid").(string); opUID != "" {
				if op, err := m.client.GetOperation(ctx, opUID); err == nil {
					_ = d.Set("operation_status", op.Status)
				}
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importResourceRestoreState},
		Schema: map[string]*schema.Schema{
			"tenant":           {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":          {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group":   {Type: schema.TypeString, Required: true, ForceNew: true},
			"provider_type":    {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":             {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":             {Type: schema.TypeString, Required: true, ForceNew: true},
			"backup_uid":       {Type: schema.TypeString, Optional: true, ForceNew: true, Description: "Backup UID to restore; when omitted the latest snapshot is restored"},
			"snapshot":         {Type: schema.TypeString, Optional: true, ForceNew: true, Default: "latest", Description: "Snapshot selection when backup_uid is omitted (only 'latest' is supported)"},
			"triggers":         {Type: schema.TypeMap, Optional: true, ForceNew: true, Elem: &schema.Schema{Type: schema.TypeString}, Description: "Arbitrary values; changing them triggers a new restore"},
			"operation_uid":    {Type: schema.TypeString, Computed: true},
			"operation_status": {Type: schema.TypeString, Computed: true},
		},
	}
}
