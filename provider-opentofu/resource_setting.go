package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// settingSecretFields lists the write-only fields per settings section. Read
// strips them defensively even if an older server echoes them back.
var settingSecretFields = map[string]map[string]bool{
	"identity": {"clientSecret": true},
	"backup":   {"encryptionKey": true},
}

func isSettingSecretField(section, key string) bool {
	if fields, ok := settingSecretFields[section]; ok && fields[key] {
		return true
	}
	return key == "clientSecret" || key == "encryptionKey"
}

func sanitizeSettingValue(section string, raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return trimmed
	}
	for key := range obj {
		if isSettingSecretField(section, key) {
			delete(obj, key)
		}
	}
	clean, err := json.Marshal(obj)
	if err != nil {
		return trimmed
	}
	return string(clean)
}

func settingSectionOf(d *schema.ResourceData) string {
	if section := strings.TrimSpace(d.Id()); section != "" {
		return section
	}
	if raw, ok := d.Get("section").(string); ok {
		return strings.TrimSpace(raw)
	}
	return ""
}

// resourceSetting manages a versioned platform settings section. Secret fields
// are write-only and are never kept in state.
func resourceSetting() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			section := strings.TrimSpace(d.Get("section").(string))
			raw := json.RawMessage(d.Get("value").(string))
			if !json.Valid(raw) {
				return diag.Errorf("setting value must be valid JSON")
			}
			set, err := m.client.PutSetting(ctx, section, raw, 0)
			if err != nil {
				return conflictDiagnostic(err, "setting")
			}
			d.SetId(section)
			_ = d.Set("section", section)
			_ = d.Set("version", int(set.Version))
			_ = d.Set("value", sanitizeSettingValue(section, set.Value))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			section := settingSectionOf(d)
			if section == "" {
				return diag.Errorf("setting section is empty")
			}
			set, err := m.client.GetSetting(ctx, section)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			if set.Section != "" {
				section = set.Section
			}
			d.SetId(section)
			_ = d.Set("section", section)
			_ = d.Set("version", int(set.Version))
			_ = d.Set("value", sanitizeSettingValue(section, set.Value))
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			section := settingSectionOf(d)
			if section == "" {
				return diag.Errorf("setting section is empty")
			}
			raw := json.RawMessage(d.Get("value").(string))
			if !json.Valid(raw) {
				return diag.Errorf("setting value must be valid JSON")
			}
			set, err := m.client.PutSetting(ctx, section, raw, int64(d.Get("version").(int)))
			if err != nil {
				return conflictDiagnostic(err, "setting")
			}
			_ = d.Set("section", section)
			_ = d.Set("version", int(set.Version))
			_ = d.Set("value", sanitizeSettingValue(section, set.Value))
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			section := settingSectionOf(d)
			if section == "" {
				return diag.Errorf("setting section is empty")
			}
			if _, err := m.client.ResetSetting(ctx, section, int64(d.Get("version").(int))); err != nil && !errors.Is(err, ErrNotFound) {
				return conflictDiagnostic(err, "setting")
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"section": {Type: schema.TypeString, Required: true, ForceNew: true},
			"value":   {Type: schema.TypeString, Required: true, Sensitive: true},
			"version": {Type: schema.TypeInt, Computed: true},
		},
	}
}
