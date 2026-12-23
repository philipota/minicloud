package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resolveGroupUID resolves a configured group reference against the tenant
// group list. A UID is used as-is; a group name is mapped to its UID. Any
// lookup failure is returned so callers never fall back to a raw name.
func resolveGroupUID(ctx context.Context, c *Client, tenant, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("group_uid requis")
	}
	groups, err := c.ListGroups(ctx, tenant)
	if err != nil {
		return "", err
	}
	for _, g := range groups {
		if g.UID == ref {
			return g.UID, nil
		}
	}
	for _, g := range groups {
		if g.Name == ref {
			return g.UID, nil
		}
	}
	return "", fmt.Errorf("groupe introuvable: %s", ref)
}

func parseGroupMemberID(id string) (string, string, error) {
	parts := strings.Split(strings.TrimSpace(id), "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("format d'import attendu: group/principal")
	}
	groupUID, principalUID := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if groupUID == "" || principalUID == "" {
		return "", "", fmt.Errorf("format d'import attendu: group/principal")
	}
	return groupUID, principalUID, nil
}

func isConflictError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict
}

// resourceGroupMember manages membership of a principal in a group.
func resourceGroupMember() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			groupUID, err := resolveGroupUID(ctx, m.client, tenant, d.Get("group_uid").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			principalUID := strings.TrimSpace(d.Get("principal_uid").(string))
			if err := m.client.AddGroupMember(ctx, tenant, groupUID, principalUID); err != nil && !isConflictError(err) {
				return diag.FromErr(err)
			}
			_ = d.Set("group_uid", groupUID)
			_ = d.Set("principal_uid", principalUID)
			d.SetId(groupUID + "/" + principalUID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			groupUID, principalUID, err := parseGroupMemberID(d.Id())
			if err != nil {
				return diag.FromErr(err)
			}
			members, err := m.client.ListGroupMembers(ctx, tenant, groupUID)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("group_uid", groupUID)
			_ = d.Set("principal_uid", principalUID)
			for _, member := range members {
				if member.UID == principalUID {
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			groupUID, principalUID, err := parseGroupMemberID(d.Id())
			if err != nil {
				return diag.FromErr(err)
			}
			if err := m.client.RemoveGroupMember(ctx, tenant, groupUID, principalUID); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importGroupMemberState},
		Schema: map[string]*schema.Schema{
			"tenant":        {Type: schema.TypeString, Optional: true, ForceNew: true},
			"group_uid":     {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Group UID, or a group name resolved against the tenant groups"},
			"principal_uid": {Type: schema.TypeString, Required: true, ForceNew: true},
		},
	}
}

func importGroupMemberState(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	groupUID, principalUID, err := parseGroupMemberID(d.Id())
	if err != nil {
		return nil, err
	}
	_ = d.Set("group_uid", groupUID)
	_ = d.Set("principal_uid", principalUID)
	d.SetId(groupUID + "/" + principalUID)
	return []*schema.ResourceData{d}, nil
}
