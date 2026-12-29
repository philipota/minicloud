package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func notifyChannelSensitiveField(field string) bool {
	switch field {
	case "token_secret", "admin_user", "admin_secret":
		return true
	default:
		return false
	}
}

// notifyChannelID returns the canonical Terraform ID for a Notify channel.
func notifyChannelID(project, group, resource, channel string) string {
	return strings.Join([]string{project, group, resource, channel}, "/")
}

// resourceNotifyChannel manages a channel on a notify/notify resource via the
// put-channel and delete-channel actions.
func resourceNotifyChannel() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			project, group := d.Get("project").(string), d.Get("resource_group").(string)
			resource, name := d.Get("resource").(string), d.Get("name").(string)
			params := map[string]any{
				"name":   name,
				"type":   d.Get("type").(string),
				"target": d.Get("target").(string),
			}
			for _, field := range [][2]string{{"token_secret", "tokenSecret"}, {"admin_user", "adminUser"}, {"admin_secret", "adminSecret"}, {"app_name", "appName"}, {"recipient_uid", "recipientUid"}, {"audience", "audience"}} {
				if value, _ := d.Get(field[0]).(string); strings.TrimSpace(value) != "" {
					params[field[1]] = strings.TrimSpace(value)
				}
			}
			if err := runResourceAction(ctx, m, d, "notify", "notify", resource, "put-channel", params); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(notifyChannelID(project, group, resource, name))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			res, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), "notify", "notify", d.Get("resource").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			channels, _ := res.Outputs["channels"].(map[string]any)
			raw, ok := channels[d.Get("name").(string)]
			if !ok {
				d.SetId("")
				return nil
			}
			channel, ok := raw.(map[string]any)
			if !ok {
				d.SetId("")
				return nil
			}
			if typ, ok := channel["type"].(string); ok {
				_ = d.Set("type", typ)
			}
			if target, ok := channel["target"].(string); ok {
				_ = d.Set("target", target)
			}
			for _, field := range [][2]string{{"tokenSecret", "token_secret"}, {"adminUser", "admin_user"}, {"adminSecret", "admin_secret"}, {"appName", "app_name"}, {"recipientUid", "recipient_uid"}, {"audience", "audience"}} {
				rawValue, present := channel[field[0]]
				if !present {
					// Secret-bearing fields are omitted from API views. Preserve
					// the configured state so redaction does not cause drift or
					// erase credentials from Terraform state.
					if notifyChannelSensitiveField(field[1]) {
						continue
					}
					_ = d.Set(field[1], "")
					continue
				}
				value, _ := rawValue.(string)
				_ = d.Set(field[1], value)
			}
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			params := map[string]any{
				"name":   d.Get("name").(string),
				"type":   d.Get("type").(string),
				"target": d.Get("target").(string),
			}
			for _, field := range [][2]string{{"token_secret", "tokenSecret"}, {"admin_user", "adminUser"}, {"admin_secret", "adminSecret"}, {"app_name", "appName"}, {"recipient_uid", "recipientUid"}, {"audience", "audience"}} {
				if value, _ := d.Get(field[0]).(string); strings.TrimSpace(value) != "" {
					params[field[1]] = strings.TrimSpace(value)
				}
			}
			if err := runResourceAction(ctx, m, d, "notify", "notify", d.Get("resource").(string), "put-channel", params); err != nil {
				return diag.FromErr(err)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			params := map[string]any{"name": d.Get("name").(string)}
			if err := runResourceAction(ctx, m, d, "notify", "notify", d.Get("resource").(string), "delete-channel", params); err != nil && !isMissingActionError(err) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importNotifyChannelState},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource":       {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Notify resource name"},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Channel name"},
			"type":           {Type: schema.TypeString, Required: true, Description: "Channel type (ntfy, gotify, webhook, email, inbox, ...)"},
			"target":         {Type: schema.TypeString, Required: true, Description: "Channel target (ntfy: topic URL; gotify: base URL or .../message URL)"},
			"token_secret":   {Type: schema.TypeString, Optional: true, Description: "Secret name for the delivery token (ntfy KeyVault secret; gotify generated app token stored in the Notify resource)"},
			"admin_user":     {Type: schema.TypeString, Optional: true, Description: "Gotify admin username used to auto-provision the application token"},
			"admin_secret":   {Type: schema.TypeString, Optional: true, Description: "KeyVault secret name containing the Gotify admin password"},
			"app_name":       {Type: schema.TypeString, Optional: true, Description: "Gotify application name created/reused for this channel (default minicloud)"},
			"recipient_uid":  {Type: schema.TypeString, Optional: true, Description: "Optional target MiniCloud principal UID for messages published on this channel"},
			"audience":       {Type: schema.TypeString, Optional: true, Description: "Optional audience selector (all, user:<uid>, group:<name>) for messages published on this channel"},
		},
	}
}

func importNotifyChannelState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 4 {
		return nil, fmt.Errorf("format d'import attendu: project/group/resource/channel")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/resource/channel")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("resource", parts[2])
	_ = d.Set("name", parts[3])
	d.SetId(notifyChannelID(parts[0], parts[1], parts[2], parts[3]))
	return []*schema.ResourceData{d}, nil
}
