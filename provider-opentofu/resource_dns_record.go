package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// dnsRecordID returns the canonical Terraform ID for a DNS record.
func dnsRecordID(project, group, zone, name, typ string) string {
	return strings.Join([]string{project, group, zone, name, typ}, "/")
}

// runResourceAction executes a synchronous resource action and turns a failed
// operation into an error. The API actions used here complete synchronously
// (the action endpoint returns the terminal operation).
func runResourceAction(ctx context.Context, m *providerMeta, d *schema.ResourceData, provider, typ, name, action string, params map[string]any) error {
	op, err := m.client.ResourceActionOperation(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), provider, typ, name, action, params)
	if err != nil {
		return err
	}
	if op.Status == "Failed" {
		if op.Error != "" {
			return fmt.Errorf("action %s échouée: %s", action, op.Error)
		}
		return fmt.Errorf("action %s échouée", action)
	}
	return nil
}

// isMissingActionError reports whether an action error means the target object
// is already gone, which Delete treats as success for idempotency.
func isMissingActionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotFound) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusNotFound {
			return true
		}
		if apiErr.Status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(apiErr.Message), "introuvable") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "introuvable") || strings.Contains(msg, "not found")
}

// numericTTL converts a JSON-decoded TTL value into an int.
func numericTTL(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case int:
		return t, true
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(t)
		return n, err == nil
	default:
		return 0, false
	}
}

// resourceDNSRecord manages a record inside a network/dns-zone resource via
// the put-record and delete-record actions.
func resourceDNSRecord() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			project, group := d.Get("project").(string), d.Get("resource_group").(string)
			zone, name, typ := d.Get("zone").(string), d.Get("name").(string), strings.ToUpper(strings.TrimSpace(d.Get("type").(string)))
			params := map[string]any{
				"name":  name,
				"type":  typ,
				"value": d.Get("value").(string),
				"ttl":   d.Get("ttl").(int),
			}
			if err := runResourceAction(ctx, m, d, "network", "dns-zone", zone, "put-record", params); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(dnsRecordID(project, group, zone, name, d.Get("type").(string)))
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			zoneName := d.Get("zone").(string)
			zone, err := m.client.GetResource(ctx, tenantOf(d, m), d.Get("project").(string), d.Get("resource_group").(string), "network", "dns-zone", zoneName)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			records, _ := zone.Outputs["records"].(map[string]any)
			key := strings.ToLower(d.Get("name").(string)) + "/" + strings.ToUpper(strings.TrimSpace(d.Get("type").(string)))
			raw, ok := records[key]
			if !ok {
				d.SetId("")
				return nil
			}
			record, ok := raw.(map[string]any)
			if !ok {
				d.SetId("")
				return nil
			}
			if value, ok := record["value"].(string); ok {
				_ = d.Set("value", value)
			}
			if ttl, ok := numericTTL(record["ttl"]); ok {
				_ = d.Set("ttl", ttl)
			}
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			params := map[string]any{
				"name":  d.Get("name").(string),
				"type":  strings.ToUpper(strings.TrimSpace(d.Get("type").(string))),
				"value": d.Get("value").(string),
				"ttl":   d.Get("ttl").(int),
			}
			if err := runResourceAction(ctx, m, d, "network", "dns-zone", d.Get("zone").(string), "put-record", params); err != nil {
				return diag.FromErr(err)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			params := map[string]any{
				"name": d.Get("name").(string),
				"type": strings.ToUpper(strings.TrimSpace(d.Get("type").(string))),
			}
			if err := runResourceAction(ctx, m, d, "network", "dns-zone", d.Get("zone").(string), "delete-record", params); err != nil && !isMissingActionError(err) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importDNSRecordState},
		Schema: map[string]*schema.Schema{
			"tenant":         {Type: schema.TypeString, Optional: true, ForceNew: true},
			"project":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group": {Type: schema.TypeString, Required: true, ForceNew: true},
			"zone":           {Type: schema.TypeString, Required: true, ForceNew: true, Description: "DNS zone resource name"},
			"name":           {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Record name"},
			"type":           {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Record type (A, AAAA, CNAME, TXT, MX, NS, SRV)"},
			"value":          {Type: schema.TypeString, Required: true, Description: "Record value"},
			"ttl":            {Type: schema.TypeInt, Optional: true, Default: 300, Description: "Record TTL in seconds"},
		},
	}
}

func importDNSRecordState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) == 3 {
		project := strings.TrimSpace(d.Get("project").(string))
		group := strings.TrimSpace(d.Get("resource_group").(string))
		if project == "" || group == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/zone/name/type")
		}
		parts = append([]string{project, group}, parts...)
	}
	if len(parts) != 5 {
		return nil, fmt.Errorf("format d'import attendu: project/group/zone/name/type")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if parts[i] == "" {
			return nil, fmt.Errorf("format d'import attendu: project/group/zone/name/type")
		}
	}
	_ = d.Set("project", parts[0])
	_ = d.Set("resource_group", parts[1])
	_ = d.Set("zone", parts[2])
	_ = d.Set("name", parts[3])
	_ = d.Set("type", parts[4])
	d.SetId(dnsRecordID(parts[0], parts[1], parts[2], parts[3], parts[4]))
	return []*schema.ResourceData{d}, nil
}
