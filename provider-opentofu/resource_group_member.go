package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resolveGroupUID resolves a configured group reference against the tenant
// group list. A UID is used as-is; a group name is mapped to its UID. Any
// lookup failure falls back to the raw reference so direct UID operations can
// still proceed against the membership endpoint.
func resolveGroupUID(ctx context.Context, c *Client, tenant, ref string) string {
	ref = strings.TrimSpace(ref)
	if groups, err := c.ListGroups(ctx, tenant); err == nil {
		for _, g := range groups {
			if g.UID == ref {
				return g.UID
			}
		}
		for _, g := range groups {
			if g.Name == ref {
				return g.UID
			}
		}
	}
	return ref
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
			groupUID := resolveGroupUID(ctx, m.client, tenant, d.Get("group_uid").(string))
			principalUID := strings.TrimSpace(d.Get("principal_uid").(string))
			if err := m.client.AddGroupMember(ctx, tenant, groupUID, principalUID); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(groupUID + "/" + principalUID)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			groupUID := resolveGroupUID(ctx, m.client, tenant, d.Get("group_uid").(string))
			principalUID := strings.TrimSpace(d.Get("principal_uid").(string))
			members, err := m.client.ListGroupMembers(ctx, tenant, groupUID)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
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
			groupUID := resolveGroupUID(ctx, m.client, tenant, d.Get("group_uid").(string))
			principalUID := strings.TrimSpace(d.Get("principal_uid").(string))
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
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 2 {
		return nil, fmt.Errorf("format d'import attendu: group/principal")
	}
	groupUID, principalUID := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if groupUID == "" || principalUID == "" {
		return nil, fmt.Errorf("format d'import attendu: group/principal")
	}
	_ = d.Set("group_uid", groupUID)
	_ = d.Set("principal_uid", principalUID)
	d.SetId(groupUID + "/" + principalUID)
	return []*schema.ResourceData{d}, nil
}
