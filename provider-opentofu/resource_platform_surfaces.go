package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func sharedServiceManagedKeys() map[string]bool {
	return map[string]bool{
		"enabled": true, "autoProvision": true, "maxParticipants": true,
		"defaultQuota": true, "endpoint": true,
	}
}

func sharedServiceConfigPayload(d *schema.ResourceData) (map[string]any, error) {
	payload := map[string]any{}
	if raw := strings.TrimSpace(d.Get("config_json").(string)); raw != "" {
		var extra map[string]any
		if err := json.Unmarshal([]byte(raw), &extra); err != nil {
			return nil, fmt.Errorf("config_json invalide: %w", err)
		}
		for k, v := range extra {
			payload[k] = v
		}
	}
	payload["enabled"] = d.Get("enabled").(bool)
	payload["autoProvision"] = d.Get("auto_provision").(bool)
	if v, ok := d.GetOk("max_participants"); ok {
		payload["maxParticipants"] = v.(int)
	}
	if v, ok := d.GetOk("default_quota"); ok {
		payload["defaultQuota"] = v.(int)
	}
	if v, ok := d.GetOk("endpoint"); ok {
		payload["endpoint"] = v.(string)
	}
	return payload, nil
}

func setSharedServiceConfigState(d *schema.ResourceData, view SharedServiceConfig) diag.Diagnostics {
	_ = d.Set("enabled", view.Enabled)
	_ = d.Set("auto_provision", view.AutoProvision)
	_ = d.Set("max_participants", view.MaxParticipants)
	_ = d.Set("default_quota", view.DefaultQuota)
	_ = d.Set("endpoint", view.Endpoint)
	_ = d.Set("version", int(view.Version))
	_ = d.Set("adapter_configured", view.AdapterConfigured)
	_ = d.Set("runtime_configured", view.RuntimeConfigured)
	if view.Config != nil {
		extra := map[string]any{}
		managed := sharedServiceManagedKeys()
		for k, v := range view.Config {
			if !managed[k] {
				extra[k] = v
			}
		}
		if len(extra) > 0 {
			raw, err := json.Marshal(extra)
			if err != nil {
				return diag.FromErr(err)
			}
			_ = d.Set("config_json", string(raw))
		} else if strings.TrimSpace(d.Get("config_json").(string)) == "" {
			_ = d.Set("config_json", "{}")
		}
	}
	return nil
}

// resourceSharedService manages the persisted non-secret configuration of one
// shared service (chat, meet, drive or vpn). There is no DELETE route for
// shared-service config; destroying the resource only removes it from state
// and leaves the persisted configuration in place.
func resourceSharedService() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			service := strings.TrimSpace(d.Get("service").(string))
			if service == "" {
				return diag.Errorf("service requis")
			}
			payload, err := sharedServiceConfigPayload(d)
			if err != nil {
				return diag.FromErr(err)
			}
			view, err := m.client.PutSharedServiceConfig(ctx, tenant, service, payload, 0)
			if err != nil {
				return conflictDiagnostic(err, "shared service configuration")
			}
			d.SetId(tenant + "/" + service)
			_ = d.Set("tenant", tenant)
			_ = d.Set("service", service)
			return setSharedServiceConfigState(d, view)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			service := strings.TrimSpace(d.Get("service").(string))
			if tenant == "" && service == "" && strings.Contains(d.Id(), "/") {
				parts := strings.SplitN(d.Id(), "/", 2)
				tenant, service = parts[0], parts[1]
			}
			view, err := m.client.GetSharedServiceConfig(ctx, tenant, service)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(tenant + "/" + service)
			_ = d.Set("tenant", tenant)
			_ = d.Set("service", service)
			return setSharedServiceConfigState(d, view)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			service := strings.TrimSpace(d.Get("service").(string))
			payload, err := sharedServiceConfigPayload(d)
			if err != nil {
				return diag.FromErr(err)
			}
			view, err := m.client.PutSharedServiceConfig(ctx, tenant, service, payload, int64(d.Get("version").(int)))
			if err != nil {
				return conflictDiagnostic(err, "shared service configuration")
			}
			return setSharedServiceConfigState(d, view)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			// No backend DELETE route: keep the persisted config and only
			// forget the resource in Terraform state.
			d.SetId("")
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importSharedServiceState},
		Schema: map[string]*schema.Schema{
			"tenant":             {Type: schema.TypeString, Optional: true, ForceNew: true},
			"service":            {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validationStringInSlice([]string{"chat", "meet", "drive", "vpn"})},
			"enabled":            {Type: schema.TypeBool, Optional: true, Default: true},
			"auto_provision":     {Type: schema.TypeBool, Optional: true, Default: true},
			"max_participants":   {Type: schema.TypeInt, Optional: true, Default: 0},
			"default_quota":      {Type: schema.TypeInt, Optional: true, Default: 0},
			"endpoint":           {Type: schema.TypeString, Optional: true, Default: ""},
			"config_json":        {Type: schema.TypeString, Optional: true, Default: "{}"},
			"version":            {Type: schema.TypeInt, Computed: true},
			"adapter_configured": {Type: schema.TypeBool, Computed: true},
			"runtime_configured": {Type: schema.TypeBool, Computed: true},
		},
	}
}

func validationStringInSlice(valid []string) schema.SchemaValidateFunc {
	return func(v any, k string) ([]string, []error) {
		s, _ := v.(string)
		for _, item := range valid {
			if s == item {
				return nil, nil
			}
		}
		return nil, []error{fmt.Errorf("%s doit être l'un de: %s", k, strings.Join(valid, ", "))}
	}
}

func importSharedServiceState(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	parts := strings.Split(strings.TrimSpace(d.Id()), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("format d'import attendu: tenant/service")
	}
	_ = d.Set("tenant", parts[0])
	_ = d.Set("service", parts[1])
	return []*schema.ResourceData{d}, nil
}

// resourceSharedServiceResync triggers account reconciliation through the
// existing resync route. It is action-like: delete is local only.
func resourceSharedServiceResync() *schema.Resource {
	run := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		m := metaOf(meta)
		if diags := m.requireAPIClient(); diags.HasError() {
			return diags
		}
		tenant := tenantOf(d, m)
		service := strings.TrimSpace(d.Get("service").(string))
		var result map[string]any
		var err error
		if service == "all" || service == "" {
			result, err = m.client.ResyncAllSharedServices(ctx, tenant)
		} else {
			result, err = m.client.ResyncSharedService(ctx, tenant, service)
		}
		if err != nil {
			return diag.FromErr(err)
		}
		raw, _ := json.Marshal(result)
		_ = d.Set("status", strVal(result["status"]))
		_ = d.Set("result_json", string(raw))
		d.SetId(tenant + "/" + service)
		return nil
	}
	return &schema.Resource{
		CreateContext: run,
		ReadContext:   func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		UpdateContext: run,
		DeleteContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			d.SetId("")
			return nil
		},
		Schema: map[string]*schema.Schema{
			"tenant":      {Type: schema.TypeString, Optional: true, ForceNew: true},
			"service":     {Type: schema.TypeString, Required: true, ForceNew: true},
			"triggers":    {Type: schema.TypeMap, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"status":      {Type: schema.TypeString, Computed: true},
			"result_json": {Type: schema.TypeString, Computed: true},
		},
	}
}

func strVal(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// resourceMeetMeeting manages a MiniCloud Meet meeting. The server currently
// restricts creation/revocation to user principals, so a user token is
// required in practice (service principal tokens receive 403).
func resourceMeetMeeting() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			title := strings.TrimSpace(d.Get("title").(string))
			if title == "" {
				return diag.Errorf("title requis")
			}
			created, err := m.client.CreateSharedMeetingWithOptions(ctx, tenant, SharedMeetingCreateOptions{
				Title: title, Lobby: d.Get("lobby").(bool), Password: d.Get("password").(string),
				ExpiresInMinutes: d.Get("expires_in_minutes").(int), MaxParticipants: d.Get("max_participants").(int),
			})
			if err != nil {
				return diag.FromErr(err)
			}
			d.SetId(created.UID)
			_ = d.Set("tenant", tenant)
			return setMeetMeetingState(d, created)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			tenant := tenantOf(d, m)
			meeting, err := m.client.GetSharedMeeting(ctx, tenant, d.Id())
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setMeetMeetingState(d, meeting)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteSharedMeeting(ctx, tenantOf(d, m), d.Id()); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: importPassthrough},
		Schema: map[string]*schema.Schema{
			"tenant":              {Type: schema.TypeString, Optional: true, ForceNew: true},
			"title":               {Type: schema.TypeString, Required: true, ForceNew: true},
			"lobby":               {Type: schema.TypeBool, Optional: true, Default: true, ForceNew: true},
			"password":            {Type: schema.TypeString, Optional: true, Sensitive: true, ForceNew: true},
			"expires_in_minutes":  {Type: schema.TypeInt, Optional: true, Default: 60, ForceNew: true},
			"max_participants":    {Type: schema.TypeInt, Optional: true, Default: 0, ForceNew: true},
			"room":                {Type: schema.TypeString, Computed: true},
			"join_url":            {Type: schema.TypeString, Computed: true},
			"owner_principal_uid": {Type: schema.TypeString, Computed: true},
			"has_password":        {Type: schema.TypeBool, Computed: true},
			"expires_at":          {Type: schema.TypeString, Computed: true},
			"created_at":          {Type: schema.TypeString, Computed: true},
		},
	}
}

func setMeetMeetingState(d *schema.ResourceData, meeting SharedMeeting) diag.Diagnostics {
	_ = d.Set("room", meeting.Room)
	_ = d.Set("join_url", meeting.JoinURL)
	_ = d.Set("owner_principal_uid", meeting.OwnerPrincipalUID)
	_ = d.Set("has_password", meeting.HasPassword)
	_ = d.Set("expires_at", formatTime(meeting.ExpiresAt))
	_ = d.Set("created_at", formatTime(meeting.CreatedAt))
	return nil
}

func splitAzureImport(d *schema.ResourceData, count int) ([]string, error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(d.Id()), "/"), "/")
	if len(parts) != count {
		return nil, fmt.Errorf("identifiant invalide: %s", d.Id())
	}
	return parts, nil
}

// resourceAzureServiceBusQueue manages a queue through the Azure-compatible
// Service Bus HTTP management plane. A broker/administrator must be injected
// server-side or requests return 503.
func resourceAzureServiceBusQueue() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusQueue(ctx, d, meta)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			namespace := d.Get("namespace").(string)
			name := d.Get("name").(string)
			info, err := m.client.GetServiceBusQueue(ctx, namespace, name)
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureServiceBusQueueState(d, info)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusQueue(ctx, d, meta)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteServiceBusQueue(ctx, d.Get("namespace").(string), d.Get("name").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			parts, err := splitAzureImport(d, 2)
			if err != nil {
				return nil, err
			}
			_ = d.Set("namespace", parts[0])
			_ = d.Set("name", parts[1])
			return []*schema.ResourceData{d}, nil
		}},
		Schema: map[string]*schema.Schema{
			"namespace":                            {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":                                 {Type: schema.TypeString, Required: true, ForceNew: true},
			"status":                               {Type: schema.TypeString, Optional: true, Default: "Active"},
			"lock_duration":                        {Type: schema.TypeString, Optional: true},
			"max_size_in_megabytes":                {Type: schema.TypeInt, Optional: true},
			"requires_duplicate_detection":         {Type: schema.TypeBool, Optional: true},
			"requires_session":                     {Type: schema.TypeBool, Optional: true},
			"dead_lettering_on_message_expiration": {Type: schema.TypeBool, Optional: true},
			"enable_partitioning":                  {Type: schema.TypeBool, Optional: true},
			"message_count":                        {Type: schema.TypeInt, Computed: true},
			"etag":                                 {Type: schema.TypeString, Computed: true},
			"created_at":                           {Type: schema.TypeString, Computed: true},
			"updated_at":                           {Type: schema.TypeString, Computed: true},
		},
	}
}

func upsertAzureServiceBusQueue(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	if diags := m.requireAPIClient(); diags.HasError() {
		return diags
	}
	info := AzureServiceBusQueue{
		Namespace:                        d.Get("namespace").(string),
		Name:                             d.Get("name").(string),
		Status:                           d.Get("status").(string),
		LockDuration:                     d.Get("lock_duration").(string),
		MaxSizeInMegabytes:               d.Get("max_size_in_megabytes").(int),
		RequiresDuplicateDetection:       d.Get("requires_duplicate_detection").(bool),
		RequiresSession:                  d.Get("requires_session").(bool),
		DeadLetteringOnMessageExpiration: d.Get("dead_lettering_on_message_expiration").(bool),
		EnablePartitioning:               d.Get("enable_partitioning").(bool),
	}
	saved, err := m.client.PutServiceBusQueue(ctx, info.Namespace, info)
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(info.Namespace + "/" + info.Name)
	return setAzureServiceBusQueueState(d, saved)
}

func setAzureServiceBusQueueState(d *schema.ResourceData, info AzureServiceBusQueue) diag.Diagnostics {
	_ = d.Set("namespace", info.Namespace)
	_ = d.Set("name", info.Name)
	_ = d.Set("status", info.Status)
	_ = d.Set("lock_duration", info.LockDuration)
	_ = d.Set("max_size_in_megabytes", info.MaxSizeInMegabytes)
	_ = d.Set("requires_duplicate_detection", info.RequiresDuplicateDetection)
	_ = d.Set("requires_session", info.RequiresSession)
	_ = d.Set("dead_lettering_on_message_expiration", info.DeadLetteringOnMessageExpiration)
	_ = d.Set("enable_partitioning", info.EnablePartitioning)
	_ = d.Set("message_count", int(info.MessageCount))
	_ = d.Set("etag", info.ETag)
	_ = d.Set("created_at", info.CreatedAt)
	_ = d.Set("updated_at", info.UpdatedAt)
	return nil
}

func resourceAzureServiceBusTopic() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusTopic(ctx, d, meta)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			info, err := m.client.GetServiceBusTopic(ctx, d.Get("namespace").(string), d.Get("name").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureServiceBusTopicState(d, info)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusTopic(ctx, d, meta)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteServiceBusTopic(ctx, d.Get("namespace").(string), d.Get("name").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			parts, err := splitAzureImport(d, 2)
			if err != nil {
				return nil, err
			}
			_ = d.Set("namespace", parts[0])
			_ = d.Set("name", parts[1])
			return []*schema.ResourceData{d}, nil
		}},
		Schema: map[string]*schema.Schema{
			"namespace":             {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":                  {Type: schema.TypeString, Required: true, ForceNew: true},
			"status":                {Type: schema.TypeString, Optional: true, Default: "Active"},
			"max_size_in_megabytes": {Type: schema.TypeInt, Optional: true},
			"enable_partitioning":   {Type: schema.TypeBool, Optional: true},
			"partition_count":       {Type: schema.TypeInt, Optional: true},
			"message_count":         {Type: schema.TypeInt, Computed: true},
			"etag":                  {Type: schema.TypeString, Computed: true},
			"created_at":            {Type: schema.TypeString, Computed: true},
			"updated_at":            {Type: schema.TypeString, Computed: true},
		},
	}
}

func upsertAzureServiceBusTopic(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	if diags := m.requireAPIClient(); diags.HasError() {
		return diags
	}
	info := AzureServiceBusTopic{
		Namespace:          d.Get("namespace").(string),
		Name:               d.Get("name").(string),
		Status:             d.Get("status").(string),
		MaxSizeInMegabytes: d.Get("max_size_in_megabytes").(int),
		EnablePartitioning: d.Get("enable_partitioning").(bool),
		PartitionCount:     d.Get("partition_count").(int),
	}
	saved, err := m.client.PutServiceBusTopic(ctx, info.Namespace, info)
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(info.Namespace + "/" + info.Name)
	return setAzureServiceBusTopicState(d, saved)
}

func setAzureServiceBusTopicState(d *schema.ResourceData, info AzureServiceBusTopic) diag.Diagnostics {
	_ = d.Set("namespace", info.Namespace)
	_ = d.Set("name", info.Name)
	_ = d.Set("status", info.Status)
	_ = d.Set("max_size_in_megabytes", info.MaxSizeInMegabytes)
	_ = d.Set("enable_partitioning", info.EnablePartitioning)
	_ = d.Set("partition_count", info.PartitionCount)
	_ = d.Set("message_count", int(info.MessageCount))
	_ = d.Set("etag", info.ETag)
	_ = d.Set("created_at", info.CreatedAt)
	_ = d.Set("updated_at", info.UpdatedAt)
	return nil
}

func resourceAzureServiceBusSubscription() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusSubscription(ctx, d, meta)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			info, err := m.client.GetServiceBusSubscription(ctx, d.Get("namespace").(string), d.Get("topic").(string), d.Get("name").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureServiceBusSubscriptionState(d, info)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureServiceBusSubscription(ctx, d, meta)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteServiceBusSubscription(ctx, d.Get("namespace").(string), d.Get("topic").(string), d.Get("name").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			parts, err := splitAzureImport(d, 3)
			if err != nil {
				return nil, err
			}
			_ = d.Set("namespace", parts[0])
			_ = d.Set("topic", parts[1])
			_ = d.Set("name", parts[2])
			return []*schema.ResourceData{d}, nil
		}},
		Schema: map[string]*schema.Schema{
			"namespace":                            {Type: schema.TypeString, Required: true, ForceNew: true},
			"topic":                                {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":                                 {Type: schema.TypeString, Required: true, ForceNew: true},
			"status":                               {Type: schema.TypeString, Optional: true, Default: "Active"},
			"lock_duration":                        {Type: schema.TypeString, Optional: true},
			"max_delivery_count":                   {Type: schema.TypeInt, Optional: true},
			"dead_lettering_on_message_expiration": {Type: schema.TypeBool, Optional: true},
			"default_message_time_to_live":         {Type: schema.TypeString, Optional: true},
			"message_count":                        {Type: schema.TypeInt, Computed: true},
			"etag":                                 {Type: schema.TypeString, Computed: true},
			"created_at":                           {Type: schema.TypeString, Computed: true},
			"updated_at":                           {Type: schema.TypeString, Computed: true},
		},
	}
}

func upsertAzureServiceBusSubscription(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	m := metaOf(meta)
	if diags := m.requireAPIClient(); diags.HasError() {
		return diags
	}
	info := AzureServiceBusSubscription{
		Namespace:                        d.Get("namespace").(string),
		Topic:                            d.Get("topic").(string),
		Name:                             d.Get("name").(string),
		Status:                           d.Get("status").(string),
		LockDuration:                     d.Get("lock_duration").(string),
		MaxDeliveryCount:                 d.Get("max_delivery_count").(int),
		DeadLetteringOnMessageExpiration: d.Get("dead_lettering_on_message_expiration").(bool),
		DefaultMessageTimeToLive:         d.Get("default_message_time_to_live").(string),
	}
	saved, err := m.client.PutServiceBusSubscription(ctx, info.Namespace, info.Topic, info)
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(info.Namespace + "/" + info.Topic + "/" + info.Name)
	return setAzureServiceBusSubscriptionState(d, saved)
}

func setAzureServiceBusSubscriptionState(d *schema.ResourceData, info AzureServiceBusSubscription) diag.Diagnostics {
	_ = d.Set("namespace", info.Namespace)
	_ = d.Set("topic", info.Topic)
	_ = d.Set("name", info.Name)
	_ = d.Set("status", info.Status)
	_ = d.Set("lock_duration", info.LockDuration)
	_ = d.Set("max_delivery_count", info.MaxDeliveryCount)
	_ = d.Set("dead_lettering_on_message_expiration", info.DeadLetteringOnMessageExpiration)
	_ = d.Set("default_message_time_to_live", info.DefaultMessageTimeToLive)
	_ = d.Set("message_count", int(info.MessageCount))
	_ = d.Set("etag", info.ETag)
	_ = d.Set("created_at", info.CreatedAt)
	_ = d.Set("updated_at", info.UpdatedAt)
	return nil
}

func resourceAzureDNSZone() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			zone := AzureDNSZone{
				Name:     d.Get("name").(string),
				Location: d.Get("location").(string),
				Tags:     stringMapFromAny(d.Get("tags")),
			}
			saved, err := m.client.PutAzureDNSZone(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), zone, d.Get("api_version").(string), "")
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureDNSZoneState(d, saved)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			zone, err := m.client.GetAzureDNSZone(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), d.Get("name").(string), d.Get("api_version").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureDNSZoneState(d, zone)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			zone := AzureDNSZone{
				Name:     d.Get("name").(string),
				Location: d.Get("location").(string),
				Tags:     stringMapFromAny(d.Get("tags")),
			}
			saved, err := m.client.PutAzureDNSZone(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), zone, d.Get("api_version").(string), d.Get("etag").(string))
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureDNSZoneState(d, saved)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteAzureDNSZone(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), d.Get("name").(string), d.Get("api_version").(string), d.Get("etag").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			parts, err := splitAzureImport(d, 3)
			if err != nil {
				return nil, err
			}
			_ = d.Set("subscription_id", parts[0])
			_ = d.Set("resource_group", parts[1])
			_ = d.Set("name", parts[2])
			return []*schema.ResourceData{d}, nil
		}},
		Schema: map[string]*schema.Schema{
			"subscription_id":       {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group":        {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":                  {Type: schema.TypeString, Required: true, ForceNew: true},
			"location":              {Type: schema.TypeString, Optional: true, Default: "global"},
			"tags":                  {Type: schema.TypeMap, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"api_version":           {Type: schema.TypeString, Optional: true, Default: "2023-07-01", ForceNew: true},
			"arm_id":                {Type: schema.TypeString, Computed: true},
			"zone_type":             {Type: schema.TypeString, Computed: true},
			"name_servers":          {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"number_of_record_sets": {Type: schema.TypeInt, Computed: true},
			"etag":                  {Type: schema.TypeString, Computed: true},
		},
	}
}

func stringMapFromAny(raw any) map[string]string {
	out := map[string]string{}
	if m, ok := raw.(map[string]any); ok {
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func setAzureDNSZoneState(d *schema.ResourceData, zone AzureDNSZone) diag.Diagnostics {
	_ = d.Set("name", zone.Name)
	if zone.Location != "" {
		_ = d.Set("location", zone.Location)
	}
	_ = d.Set("tags", zone.Tags)
	_ = d.Set("arm_id", zone.ID)
	_ = d.Set("zone_type", zone.Properties.ZoneType)
	_ = d.Set("name_servers", zone.Properties.NameServers)
	_ = d.Set("number_of_record_sets", int(zone.Properties.NumberOfRecordSets))
	_ = d.Set("etag", zone.ETag)
	if zone.ID != "" {
		d.SetId(zone.ID)
	} else {
		d.SetId(d.Get("subscription_id").(string) + "/" + d.Get("resource_group").(string) + "/" + zone.Name)
	}
	return nil
}

func resourceAzureDNSRecordSet() *schema.Resource {
	return &schema.Resource{
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureDNSRecordSet(ctx, d, meta, false)
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			rec, err := m.client.GetAzureDNSRecordSet(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), d.Get("zone").(string), d.Get("type").(string), d.Get("name").(string), d.Get("api_version").(string))
			if errors.Is(err, ErrNotFound) {
				d.SetId("")
				return nil
			}
			if err != nil {
				return diag.FromErr(err)
			}
			return setAzureDNSRecordSetState(d, rec)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return upsertAzureDNSRecordSet(ctx, d, meta, true)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			m := metaOf(meta)
			if diags := m.requireAPIClient(); diags.HasError() {
				return diags
			}
			if err := m.client.DeleteAzureDNSRecordSet(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), d.Get("zone").(string), d.Get("type").(string), d.Get("name").(string), d.Get("api_version").(string), d.Get("etag").(string)); err != nil && !errors.Is(err, ErrNotFound) {
				return diag.FromErr(err)
			}
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			parts, err := splitAzureImport(d, 5)
			if err != nil {
				return nil, err
			}
			_ = d.Set("subscription_id", parts[0])
			_ = d.Set("resource_group", parts[1])
			_ = d.Set("zone", parts[2])
			_ = d.Set("type", parts[3])
			_ = d.Set("name", parts[4])
			return []*schema.ResourceData{d}, nil
		}},
		Schema: map[string]*schema.Schema{
			"subscription_id": {Type: schema.TypeString, Required: true, ForceNew: true},
			"resource_group":  {Type: schema.TypeString, Required: true, ForceNew: true},
			"zone":            {Type: schema.TypeString, Required: true, ForceNew: true},
			"name":            {Type: schema.TypeString, Required: true, ForceNew: true},
			"type":            {Type: schema.TypeString, Required: true, ForceNew: true},
			"ttl":             {Type: schema.TypeInt, Required: true},
			"metadata":        {Type: schema.TypeMap, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"a_records":       {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"aaaa_records":    {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"cname_record":    {Type: schema.TypeString, Optional: true},
			"ns_records":      {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"ptr_records":     {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"txt_values":      {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}},
			"mx_records": {
				Type: schema.TypeList, Optional: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"preference": {Type: schema.TypeInt, Required: true},
					"exchange":   {Type: schema.TypeString, Required: true},
				}},
			},
			"srv_records": {
				Type: schema.TypeList, Optional: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"priority": {Type: schema.TypeInt, Required: true},
					"weight":   {Type: schema.TypeInt, Required: true},
					"port":     {Type: schema.TypeInt, Required: true},
					"target":   {Type: schema.TypeString, Required: true},
				}},
			},
			"caa_records": {
				Type: schema.TypeList, Optional: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"flags": {Type: schema.TypeInt, Optional: true},
					"tag":   {Type: schema.TypeString, Required: true},
					"value": {Type: schema.TypeString, Required: true},
				}},
			},
			"properties_json": {Type: schema.TypeString, Optional: true},
			"api_version":     {Type: schema.TypeString, Optional: true, Default: "2023-07-01", ForceNew: true},
			"arm_id":          {Type: schema.TypeString, Computed: true},
			"etag":            {Type: schema.TypeString, Computed: true},
		},
	}
}

func buildAzureDNSRecordProperties(d *schema.ResourceData) (AzureDNSRecordSetProperties, error) {
	props := AzureDNSRecordSetProperties{}
	if raw := strings.TrimSpace(d.Get("properties_json").(string)); raw != "" {
		if err := json.Unmarshal([]byte(raw), &props); err != nil {
			return props, fmt.Errorf("properties_json invalide: %w", err)
		}
	}
	ttl := int64(d.Get("ttl").(int))
	props.TTL = &ttl
	props.Metadata = stringMapFromAny(d.Get("metadata"))
	props.ARecords = nil
	for _, v := range stringSlice(d.Get("a_records")) {
		props.ARecords = append(props.ARecords, map[string]string{"ipv4Address": v})
	}
	props.AAAARecords = nil
	for _, v := range stringSlice(d.Get("aaaa_records")) {
		props.AAAARecords = append(props.AAAARecords, map[string]string{"ipv6Address": v})
	}
	if cname := strings.TrimSpace(d.Get("cname_record").(string)); cname != "" {
		props.CNAMERecord = map[string]string{"cname": cname}
	}
	props.NSRecords = nil
	for _, v := range stringSlice(d.Get("ns_records")) {
		props.NSRecords = append(props.NSRecords, map[string]string{"nsdname": v})
	}
	props.PTRRecords = nil
	for _, v := range stringSlice(d.Get("ptr_records")) {
		props.PTRRecords = append(props.PTRRecords, map[string]string{"ptrdname": v})
	}
	props.TXTRecords = nil
	if values := stringSlice(d.Get("txt_values")); len(values) > 0 {
		props.TXTRecords = []map[string]any{{"value": values}}
	}
	props.MXRecords = nil
	for _, raw := range listOfMaps(d.Get("mx_records")) {
		props.MXRecords = append(props.MXRecords, map[string]any{"preference": raw["preference"], "exchange": raw["exchange"]})
	}
	props.SRVRecords = nil
	for _, raw := range listOfMaps(d.Get("srv_records")) {
		props.SRVRecords = append(props.SRVRecords, map[string]any{
			"priority": raw["priority"], "weight": raw["weight"], "port": raw["port"], "target": raw["target"],
		})
	}
	props.CAARecords = nil
	for _, raw := range listOfMaps(d.Get("caa_records")) {
		props.CAARecords = append(props.CAARecords, map[string]any{
			"flags": raw["flags"], "tag": raw["tag"], "value": raw["value"],
		})
	}
	return props, nil
}

func stringSlice(raw any) []string {
	out := []string{}
	if list, ok := raw.([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func listOfMaps(raw any) []map[string]any {
	out := []map[string]any{}
	if list, ok := raw.([]any); ok {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func upsertAzureDNSRecordSet(ctx context.Context, d *schema.ResourceData, meta any, update bool) diag.Diagnostics {
	m := metaOf(meta)
	if diags := m.requireAPIClient(); diags.HasError() {
		return diags
	}
	props, err := buildAzureDNSRecordProperties(d)
	if err != nil {
		return diag.FromErr(err)
	}
	recordType := strings.ToUpper(strings.TrimSpace(d.Get("type").(string)))
	record := AzureDNSRecordSet{
		Name:       d.Get("name").(string),
		Type:       recordType,
		Properties: props,
	}
	etag := ""
	if update {
		etag = d.Get("etag").(string)
	}
	saved, err := m.client.PutAzureDNSRecordSet(ctx, d.Get("subscription_id").(string), d.Get("resource_group").(string), d.Get("zone").(string), record, d.Get("api_version").(string), etag)
	if err != nil {
		return diag.FromErr(err)
	}
	return setAzureDNSRecordSetState(d, saved)
}

func setAzureDNSRecordSetState(d *schema.ResourceData, rec AzureDNSRecordSet) diag.Diagnostics {
	_ = d.Set("name", rec.Name)
	if rec.Type != "" {
		parts := strings.Split(rec.Type, "/")
		_ = d.Set("type", parts[len(parts)-1])
	}
	if rec.Properties.TTL != nil {
		_ = d.Set("ttl", int(*rec.Properties.TTL))
	}
	_ = d.Set("metadata", rec.Properties.Metadata)
	aRecords := make([]string, 0, len(rec.Properties.ARecords))
	for _, r := range rec.Properties.ARecords {
		aRecords = append(aRecords, r["ipv4Address"])
	}
	_ = d.Set("a_records", aRecords)
	aaaaRecords := make([]string, 0, len(rec.Properties.AAAARecords))
	for _, r := range rec.Properties.AAAARecords {
		aaaaRecords = append(aaaaRecords, r["ipv6Address"])
	}
	_ = d.Set("aaaa_records", aaaaRecords)
	if rec.Properties.CNAMERecord != nil {
		_ = d.Set("cname_record", rec.Properties.CNAMERecord["cname"])
	}
	nsRecords := make([]string, 0, len(rec.Properties.NSRecords))
	for _, r := range rec.Properties.NSRecords {
		nsRecords = append(nsRecords, r["nsdname"])
	}
	_ = d.Set("ns_records", nsRecords)
	ptrRecords := make([]string, 0, len(rec.Properties.PTRRecords))
	for _, r := range rec.Properties.PTRRecords {
		ptrRecords = append(ptrRecords, r["ptrdname"])
	}
	_ = d.Set("ptr_records", ptrRecords)
	var txt []string
	if len(rec.Properties.TXTRecords) > 0 {
		if values, ok := rec.Properties.TXTRecords[0]["value"].([]any); ok {
			for _, v := range values {
				if s, ok := v.(string); ok {
					txt = append(txt, s)
				}
			}
		} else if values, ok := rec.Properties.TXTRecords[0]["value"].([]string); ok {
			txt = append(txt, values...)
		}
	}
	_ = d.Set("txt_values", txt)
	_ = d.Set("arm_id", rec.ID)
	_ = d.Set("etag", rec.ETag)
	if rec.ID != "" {
		d.SetId(rec.ID)
	} else {
		d.SetId(d.Get("subscription_id").(string) + "/" + d.Get("resource_group").(string) + "/" + d.Get("zone").(string) + "/" + strings.ToUpper(rec.Type) + "/" + rec.Name)
	}
	return nil
}
