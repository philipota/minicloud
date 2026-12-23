package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

// StoreAzureDNSBackend implements azurecompat.DNSBackend on top of MiniCloud's
// resource store. Zones are network/dns-zone resources and records live in the
// zone resource's outputs.records map, compatible with the existing DNS
// provider/authoritative server format. A record entry also carries the full
// Azure properties object so round-tripping all Azure DNS record shapes is
// lossless while legacy records remain readable.

type azureDNSTenantContextKey struct{}

// WithAzureDNSTenant binds the authenticated MiniCloud tenant to a context.
// The HTTP DNS handler calls it before invoking the backend; it is also useful
// for direct backend tests and integrations.
func WithAzureDNSTenant(ctx context.Context, tenantUID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, azureDNSTenantContextKey{}, strings.TrimSpace(tenantUID))
}

func azureDNSTenantFromContext(ctx context.Context) (string, bool) {
	if ctx != nil {
		if value, ok := ctx.Value(azureDNSTenantContextKey{}).(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), true
		}
		if p, ok := ctx.Value(principalKey).(auth.Principal); ok && strings.TrimSpace(p.TenantUID) != "" {
			return strings.TrimSpace(p.TenantUID), true
		}
	}
	return "", false
}

// StoreAzureDNSBackend is the production DNS management backend attached to
// the MiniCloud store.
type StoreAzureDNSBackend struct {
	store *store.Store
	mu    sync.Mutex
}

var _ azurecompat.DNSBackend = (*StoreAzureDNSBackend)(nil)

// NewStoreAzureDNSBackend builds the default store-backed Azure DNS backend.
// It accepts a MiniCloud *store.Store, a *Server, or server.Deps; at least one
// of these must provide a non-nil store. Passing a *resources.Service is also
// accepted (and ignored) so callers can pass (store, resources) explicitly.
func NewStoreAzureDNSBackend(args ...any) *StoreAzureDNSBackend {
	backend := &StoreAzureDNSBackend{}
	for _, arg := range args {
		switch value := arg.(type) {
		case *store.Store:
			if value != nil {
				backend.store = value
			}
		case *Server:
			if value != nil && value.deps.Store != nil {
				backend.store = value.deps.Store
			}
		case Deps:
			if value.Store != nil {
				backend.store = value.Store
			}
		}
	}
	return backend
}

func (b *StoreAzureDNSBackend) ready() error {
	if b == nil || b.store == nil {
		return azurecompat.ErrDNSBackendNotConfigured
	}
	return nil
}

func storeDNSValidateScope(scope azurecompat.DNSScope, requireGroup bool) (azurecompat.DNSScope, error) {
	scope.SubscriptionID = strings.TrimSpace(scope.SubscriptionID)
	scope.ResourceGroupName = strings.TrimSpace(scope.ResourceGroupName)
	if scope.SubscriptionID == "" {
		return scope, fmt.Errorf("%w: subscriptionId is required", azurecompat.ErrDNSInvalidRequest)
	}
	if requireGroup && scope.ResourceGroupName == "" {
		return scope, fmt.Errorf("%w: resourceGroupName is required", azurecompat.ErrDNSInvalidRequest)
	}
	return scope, nil
}

func storeDNSNotFound() error { return azurecompat.ErrDNSZoneNotFound }

type storeDNSOrg struct {
	tenant       domain.Tenant
	subscription domain.Subscription
	project      domain.Project
	group        domain.ResourceGroup
}

func (b *StoreAzureDNSBackend) resolveTenantSubscription(ctx context.Context, scope azurecompat.DNSScope) (domain.Tenant, domain.Subscription, error) {
	if err := b.ready(); err != nil {
		return domain.Tenant{}, domain.Subscription{}, err
	}
	if tenantUID, explicit := azureDNSTenantFromContext(ctx); explicit {
		tenant, err := b.store.GetTenant(ctx, tenantUID)
		if err != nil {
			return domain.Tenant{}, domain.Subscription{}, storeDNSNotFound()
		}
		sub, err := b.store.GetSubscription(ctx, tenant.UID, scope.SubscriptionID)
		if err != nil && scope.SubscriptionID == "default" {
			if ensured, ensureErr := b.store.EnsureDefaultSubscription(ctx, tenant.UID); ensureErr == nil {
				sub, err = ensured, nil
			}
		}
		if err != nil {
			return domain.Tenant{}, domain.Subscription{}, storeDNSNotFound()
		}
		return tenant, sub, nil
	}

	// Direct backend callers may omit the tenant context. Only resolve across
	// tenants when exactly one tenant owns a matching subscription; ambiguity
	// is refused rather than guessing.
	tenants, err := b.store.ListTenants(ctx)
	if err != nil {
		return domain.Tenant{}, domain.Subscription{}, err
	}
	var matchedTenant domain.Tenant
	var matchedSub domain.Subscription
	matches := 0
	for _, tenant := range tenants {
		sub, subErr := b.store.GetSubscription(ctx, tenant.UID, scope.SubscriptionID)
		if subErr != nil {
			continue
		}
		matchedTenant, matchedSub = tenant, sub
		matches++
	}
	if matches != 1 {
		return domain.Tenant{}, domain.Subscription{}, storeDNSNotFound()
	}
	return matchedTenant, matchedSub, nil
}

func (b *StoreAzureDNSBackend) resolveGroups(ctx context.Context, scope azurecompat.DNSScope, requireGroup bool) ([]storeDNSOrg, error) {
	scope, err := storeDNSValidateScope(scope, requireGroup)
	if err != nil {
		return nil, err
	}
	tenant, sub, err := b.resolveTenantSubscription(ctx, scope)
	if err != nil {
		return nil, err
	}
	projects, err := b.store.ListProjectsBySubscription(ctx, tenant.UID, sub.UID)
	if err != nil {
		return nil, err
	}
	out := make([]storeDNSOrg, 0)
	for _, project := range projects {
		if scope.ResourceGroupName == "" {
			groups, gerr := b.store.ListResourceGroups(ctx, project.UID)
			if gerr != nil {
				return nil, gerr
			}
			for _, group := range groups {
				out = append(out, storeDNSOrg{tenant: tenant, subscription: sub, project: project, group: group})
			}
			continue
		}
		group, gerr := b.store.GetResourceGroup(ctx, project.UID, scope.ResourceGroupName)
		if gerr == nil {
			out = append(out, storeDNSOrg{tenant: tenant, subscription: sub, project: project, group: group})
		}
	}
	return out, nil
}

func normalizeStoreDNSZoneName(raw string) (string, error) {
	zone := azurecompat.DNSZone{Name: raw}
	if err := azurecompat.ValidateDNSZone(&zone); err != nil {
		return "", err
	}
	return zone.Name, nil
}

func normalizeStoreDNSRecordName(raw string) (string, error) {
	ttl := int64(1)
	record := azurecompat.DNSRecordSet{
		Name: raw,
		Type: "A",
		Properties: azurecompat.DNSRecordSetProperties{
			TTL:      &ttl,
			ARecords: []azurecompat.DNSARecord{{IPv4Address: "127.0.0.1"}},
		},
	}
	if err := azurecompat.ValidateDNSRecordSet(&record); err != nil {
		return "", err
	}
	return record.Name, nil
}

func storeDNSResourceZoneName(resource domain.Resource) string {
	var spec struct {
		Domain string `json:"domain"`
	}
	if len(resource.Spec) > 0 {
		_ = json.Unmarshal(resource.Spec, &spec)
	}
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(spec.Domain), "."))
	if name == "" && resource.Outputs != nil {
		if value, ok := resource.Outputs["zone"].(string); ok {
			name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
		}
	}
	if name == "" {
		name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(resource.Name), "."))
	}
	return name
}

func cloneStoreStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneStoreAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func storeDNSRecordsMap(outputs map[string]any) map[string]any {
	if outputs == nil {
		return map[string]any{}
	}
	raw, ok := outputs["records"]
	if !ok || raw == nil {
		return map[string]any{}
	}
	switch typed := raw.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = v
		}
		return out
	default:
		data, err := json.Marshal(raw)
		if err != nil {
			return map[string]any{}
		}
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil || out == nil {
			return map[string]any{}
		}
		return out
	}
}

func storeDNSNameServers(outputs map[string]any) []string {
	if outputs != nil {
		switch raw := outputs["nameServers"].(type) {
		case []any:
			out := make([]string, 0, len(raw))
			for _, item := range raw {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					out = append(out, text)
				}
			}
			if len(out) > 0 {
				return out
			}
		case []string:
			out := make([]string, 0, len(raw))
			for _, item := range raw {
				if strings.TrimSpace(item) != "" {
					out = append(out, item)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return []string{"ns1.minicloud.local", "ns2.minicloud.local"}
}

func storeDNSResourceETag(resource domain.Resource) string {
	raw := strings.Trim(strings.TrimSpace(resource.ETag), `"`)
	if raw == "" {
		raw = strconv.FormatInt(resource.Generation, 10)
	}
	if raw == "" || raw == "0" {
		raw = "1"
	}
	return azurecompat.FormatETag(raw)
}

func storeDNSZoneFromResource(scope azurecompat.DNSScope, resource domain.Resource) azurecompat.DNSZone {
	name := storeDNSResourceZoneName(resource)
	groupName := strings.TrimSpace(scope.ResourceGroupName)
	if groupName == "" {
		groupName = resource.ResourceGroup
	}
	zoneScope := azurecompat.DNSScope{SubscriptionID: strings.TrimSpace(scope.SubscriptionID), ResourceGroupName: groupName}
	records := storeDNSRecordsMap(resource.Outputs)
	location := strings.TrimSpace(resource.Location)
	if location == "" {
		location = "global"
	}
	return azurecompat.DNSZone{
		ID:       azurecompat.DNSZoneID(zoneScope, name),
		Name:     name,
		Type:     azurecompat.DNSZoneResourceType,
		Location: location,
		Tags:     cloneStoreStringMap(resource.Tags),
		ETag:     storeDNSResourceETag(resource),
		Properties: azurecompat.DNSZoneProperties{
			ZoneType:           "Public",
			NameServers:        storeDNSNameServers(resource.Outputs),
			NumberOfRecordSets: int64(len(records)),
		},
	}
}

func (b *StoreAzureDNSBackend) findZoneInGroups(ctx context.Context, scope azurecompat.DNSScope, groups []storeDNSOrg, zoneName string) (storeDNSOrg, domain.Resource, bool, error) {
	type candidate struct {
		org      storeDNSOrg
		resource domain.Resource
	}
	var matches []candidate
	for _, org := range groups {
		resources, err := b.store.ListResources(ctx, org.tenant.UID, org.project.UID, org.group.UID)
		if err != nil {
			return storeDNSOrg{}, domain.Resource{}, false, err
		}
		for _, resource := range resources {
			if resource.Provider != "network" || resource.Type != "dns-zone" {
				continue
			}
			if storeDNSResourceZoneName(resource) != zoneName {
				continue
			}
			matches = append(matches, candidate{org: org, resource: resource})
		}
	}
	if len(matches) == 0 {
		return storeDNSOrg{}, domain.Resource{}, false, nil
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].resource.UID == matches[j].resource.UID {
			return matches[i].resource.Name < matches[j].resource.Name
		}
		return matches[i].resource.UID < matches[j].resource.UID
	})
	if len(matches) > 1 {
		return matches[0].org, matches[0].resource, true, azurecompat.ErrDNSZoneExists
	}
	return matches[0].org, matches[0].resource, true, nil
}

func (b *StoreAzureDNSBackend) requireZone(ctx context.Context, scope azurecompat.DNSScope, rawZone string) (storeDNSOrg, domain.Resource, string, error) {
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return storeDNSOrg{}, domain.Resource{}, "", err
	}
	zoneName, err := normalizeStoreDNSZoneName(rawZone)
	if err != nil {
		return storeDNSOrg{}, domain.Resource{}, "", err
	}
	groups, err := b.resolveGroups(ctx, scope, true)
	if err != nil {
		return storeDNSOrg{}, domain.Resource{}, "", err
	}
	if len(groups) == 0 {
		return storeDNSOrg{}, domain.Resource{}, "", storeDNSNotFound()
	}
	org, resource, found, err := b.findZoneInGroups(ctx, scope, groups, zoneName)
	if err != nil {
		return storeDNSOrg{}, domain.Resource{}, "", err
	}
	if !found {
		return storeDNSOrg{}, domain.Resource{}, "", storeDNSNotFound()
	}
	return org, resource, zoneName, nil
}

func storeDNSZoneResourceName(zone string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(zone) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	name := strings.Trim(builder.String(), "-")
	if name == "" {
		name = "zone"
	}
	if len(name) > 63 {
		sum := sha256.Sum256([]byte(zone))
		suffix := hex.EncodeToString(sum[:4])
		prefix := strings.TrimRight(name[:54], "-")
		name = prefix + "-" + suffix
	}
	if len(name) < 2 {
		name += "-zone"
	}
	if strings.HasSuffix(name, "-") {
		name = strings.TrimRight(name, "-")
		if len(name) < 2 {
			name += "zone"
		}
	}
	return name
}

func storeDNSZoneResourceStatus(current domain.Resource, recordCount int) domain.ResourceStatus {
	status := current.Status
	status.ProvisioningState = domain.ProvisioningSucceeded
	status.Health = "Healthy"
	if status.Usage == nil {
		status.Usage = map[string]float64{}
	}
	status.Usage["records"] = float64(recordCount)
	return status
}

func storeDNSZoneOutputs(resource domain.Resource, zoneName string, nameServers []string, records map[string]any) map[string]any {
	outputs := cloneStoreAnyMap(resource.Outputs)
	outputs["zone"] = zoneName
	outputs["nameServers"] = append([]string(nil), nameServers...)
	if len(records) == 0 {
		outputs["records"] = map[string]any{}
	} else {
		outputs["records"] = records
	}
	if uid := resource.UID; uid != "" {
		outputs["zoneId"] = uid
	}
	return outputs
}

func (b *StoreAzureDNSBackend) commitZoneResource(ctx context.Context, current domain.Resource, spec json.RawMessage, tags map[string]string, outputs map[string]any, status domain.ResourceStatus) (domain.Resource, error) {
	plan := strings.TrimSpace(current.Plan)
	if plan == "" {
		plan = "standard"
	}
	if len(spec) == 0 {
		spec = current.Spec
	}
	desired, err := b.store.UpdateResourceDesired(ctx, current.UID, spec, plan, tags, current.Generation)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.Resource{}, storeDNSNotFound()
		}
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			return domain.Resource{}, azurecompat.ErrDNSZoneExists
		}
		return domain.Resource{}, err
	}
	if len(outputs) == 0 {
		outputs = desired.Outputs
	}
	if status.ProvisioningState == "" {
		status.ProvisioningState = domain.ProvisioningSucceeded
	}
	if status.Health == "" {
		status.Health = "Healthy"
	}
	observed, err := b.store.UpdateResourceObserved(ctx, current.UID, desired.Generation, status, outputs, desired.SecretRefs)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.Resource{}, storeDNSNotFound()
		}
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			return domain.Resource{}, azurecompat.ErrDNSZoneExists
		}
		return domain.Resource{}, err
	}
	return observed, nil
}

func (b *StoreAzureDNSBackend) GetZone(ctx context.Context, scope azurecompat.DNSScope, name string) (azurecompat.DNSZone, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSZone{}, err
	}
	_, resource, _, err := b.requireZone(ctx, scope, name)
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	return storeDNSZoneFromResource(scope, resource), nil
}

func (b *StoreAzureDNSBackend) CreateOrUpdateZone(ctx context.Context, scope azurecompat.DNSScope, zone azurecompat.DNSZone) (azurecompat.DNSZone, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSZone{}, err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	if err := azurecompat.ValidateDNSZone(&zone); err != nil {
		return azurecompat.DNSZone{}, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	groups, err := b.resolveGroups(ctx, scope, true)
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	if len(groups) == 0 {
		return azurecompat.DNSZone{}, storeDNSNotFound()
	}
	org, existing, found, findErr := b.findZoneInGroups(ctx, scope, groups, zone.Name)
	if findErr != nil {
		return azurecompat.DNSZone{}, findErr
	}
	if found {
		nameServers := storeDNSNameServers(existing.Outputs)
		records := storeDNSRecordsMap(existing.Outputs)
		outputs := storeDNSZoneOutputs(existing, zone.Name, nameServers, records)
		tags := cloneStoreStringMap(zone.Tags)
		if tags == nil {
			tags = map[string]string{}
		}
		updated, err := b.commitZoneResource(ctx, existing, existing.Spec, tags, outputs, storeDNSZoneResourceStatus(existing, len(records)))
		if err != nil {
			return azurecompat.DNSZone{}, err
		}
		return storeDNSZoneFromResource(scope, updated), nil
	}

	org = groups[0]
	resourceName := storeDNSZoneResourceName(zone.Name)
	if collision, err := b.store.GetResourceByPath(ctx, org.tenant.Name, org.project.Name, org.group.Name, "network", "dns-zone", resourceName); err == nil && storeDNSResourceZoneName(collision) != zone.Name {
		sum := sha256.Sum256([]byte(zone.Name))
		resourceName = storeDNSZoneResourceName(zone.Name + "-" + hex.EncodeToString(sum[:4]))
	}
	uid, err := domain.NewUID()
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	tags := cloneStoreStringMap(zone.Tags)
	if tags == nil {
		tags = map[string]string{}
	}
	spec, _ := json.Marshal(map[string]string{"domain": zone.Name})
	nameServers := append([]string(nil), zone.Properties.NameServers...)
	if len(nameServers) == 0 {
		nameServers = []string{"ns1.minicloud.local", "ns2.minicloud.local"}
	}
	resource := domain.Resource{
		UID:             uid,
		ID:              domain.CanonicalResourceID(org.tenant.Name, org.project.Name, org.group.Name, "network", "dns-zone", resourceName),
		Name:            resourceName,
		Provider:        "network",
		Type:            "dns-zone",
		APIVersion:      "v1",
		Tenant:          org.tenant.Name,
		TenantUID:       org.tenant.UID,
		Subscription:    org.subscription.Name,
		SubscriptionUID: org.subscription.UID,
		Project:         org.project.Name,
		ProjectUID:      org.project.UID,
		ResourceGroup:   org.group.Name,
		GroupUID:        org.group.UID,
		Location:        zone.Location,
		Plan:            "standard",
		Tags:            tags,
		Spec:            spec,
		Generation:      1,
		ETag:            "1",
		Status:          domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: 1, Health: "Healthy", Usage: map[string]float64{"records": 0}},
		Outputs:         storeDNSZoneOutputs(domain.Resource{UID: uid}, zone.Name, nameServers, map[string]any{}),
		SecretRefs:      map[string]string{},
	}
	if err := b.store.CreateResource(ctx, resource); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return azurecompat.DNSZone{}, azurecompat.ErrDNSZoneExists
		}
		if errors.Is(err, store.ErrNotFound) {
			return azurecompat.DNSZone{}, storeDNSNotFound()
		}
		return azurecompat.DNSZone{}, err
	}
	created, err := b.store.GetResource(ctx, uid)
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	return storeDNSZoneFromResource(scope, created), nil
}

func (b *StoreAzureDNSBackend) UpdateZone(ctx context.Context, scope azurecompat.DNSScope, name string, patch azurecompat.DNSZonePatch) (azurecompat.DNSZone, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSZone{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, resource, _, err := b.requireZone(ctx, scope, name)
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	tags := resource.Tags
	if patch.Tags != nil {
		tags = cloneStoreStringMap(patch.Tags)
		if tags == nil {
			tags = map[string]string{}
		}
	}
	updated, err := b.commitZoneResource(ctx, resource, resource.Spec, tags, resource.Outputs, storeDNSZoneResourceStatus(resource, len(storeDNSRecordsMap(resource.Outputs))))
	if err != nil {
		return azurecompat.DNSZone{}, err
	}
	return storeDNSZoneFromResource(scope, updated), nil
}

func (b *StoreAzureDNSBackend) DeleteZone(ctx context.Context, scope azurecompat.DNSScope, name string) error {
	if err := b.ready(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, resource, _, err := b.requireZone(ctx, scope, name)
	if err != nil {
		return err
	}
	if err := b.store.DeleteResource(ctx, resource.UID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return storeDNSNotFound()
		}
		return err
	}
	return nil
}

func storeDNSPaginate[T any](items []T, opts azurecompat.DNSListOptions) ([]T, string, error) {
	top := opts.Top
	if top <= 0 {
		top = azurecompat.DNSDefaultPageSize
	}
	if top > azurecompat.DNSMaxPageSize {
		top = azurecompat.DNSMaxPageSize
	}
	offset := 0
	if token := strings.TrimSpace(opts.SkipToken); token != "" {
		parsed, err := strconv.Atoi(token)
		if err != nil || parsed < 0 || parsed > len(items) {
			return nil, "", fmt.Errorf("%w", azurecompat.ErrDNSInvalidListToken)
		}
		offset = parsed
	}
	if offset >= len(items) {
		return []T{}, "", nil
	}
	end := offset + top
	if end > len(items) {
		end = len(items)
	}
	next := ""
	if end < len(items) {
		next = strconv.Itoa(end)
	}
	return append([]T(nil), items[offset:end]...), next, nil
}

func (b *StoreAzureDNSBackend) ListZones(ctx context.Context, scope azurecompat.DNSScope, opts azurecompat.DNSListOptions) ([]azurecompat.DNSZone, string, error) {
	if err := b.ready(); err != nil {
		return nil, "", err
	}
	scope, err := storeDNSValidateScope(scope, false)
	if err != nil {
		return nil, "", err
	}
	groups, err := b.resolveGroups(ctx, scope, false)
	if err != nil {
		return nil, "", err
	}
	if len(groups) == 0 {
		if scope.ResourceGroupName != "" {
			return nil, "", storeDNSNotFound()
		}
		return []azurecompat.DNSZone{}, "", nil
	}
	items := make([]azurecompat.DNSZone, 0)
	for _, org := range groups {
		resources, err := b.store.ListResources(ctx, org.tenant.UID, org.project.UID, org.group.UID)
		if err != nil {
			return nil, "", err
		}
		for _, resource := range resources {
			if resource.Provider != "network" || resource.Type != "dns-zone" {
				continue
			}
			zoneScope := scope
			if strings.TrimSpace(zoneScope.ResourceGroupName) == "" {
				zoneScope.ResourceGroupName = resource.ResourceGroup
				if strings.TrimSpace(zoneScope.ResourceGroupName) == "" {
					zoneScope.ResourceGroupName = org.group.Name
				}
			}
			items = append(items, storeDNSZoneFromResource(zoneScope, resource))
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID == items[j].ID {
			return items[i].Name < items[j].Name
		}
		return items[i].ID < items[j].ID
	})
	return storeDNSPaginate(items, opts)
}

func storeDNSNumberInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case json.Number:
		n, err := typed.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func storeDNSStringMap(value any) map[string]string {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case map[string]string:
		return cloneStoreStringMap(typed)
	case map[string]any:
		out := map[string]string{}
		for k, v := range typed {
			if text, ok := v.(string); ok {
				out[k] = text
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var out map[string]string
		if err := json.Unmarshal(data, &out); err != nil || len(out) == 0 {
			return nil
		}
		return out
	}
}

func storeDNSSplitValues(raw string, whitespace bool) []string {
	if whitespace {
		parts := strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
		})
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func storeDNSDecodeProperties(entry map[string]any, recordType string) (azurecompat.DNSRecordSetProperties, error) {
	var props azurecompat.DNSRecordSetProperties
	if raw, ok := entry["azureProperties"]; ok && raw != nil {
		data, err := json.Marshal(raw)
		if err == nil {
			if err := json.Unmarshal(data, &props); err == nil {
				if props.Metadata == nil {
					props.Metadata = storeDNSStringMap(entry["metadata"])
				}
				if props.TTL == nil {
					if ttl, ok := storeDNSNumberInt64(entry["ttl"]); ok && ttl > 0 {
						props.TTL = &ttl
					}
				}
				props.ProvisioningState = "Succeeded"
				return props, nil
			}
		}
	}
	ttl := int64(300)
	if value, ok := storeDNSNumberInt64(entry["ttl"]); ok && value > 0 {
		ttl = value
	}
	props.TTL = &ttl
	props.Metadata = storeDNSStringMap(entry["metadata"])
	props.ProvisioningState = "Succeeded"
	value, _ := entry["value"].(string)
	value = strings.TrimSpace(value)
	switch recordType {
	case "A":
		for _, item := range storeDNSSplitValues(value, true) {
			props.ARecords = append(props.ARecords, azurecompat.DNSARecord{IPv4Address: item})
		}
	case "AAAA":
		for _, item := range storeDNSSplitValues(value, true) {
			props.AAAARecords = append(props.AAAARecords, azurecompat.DNSAAAARecord{IPv6Address: item})
		}
	case "CNAME":
		if value != "" {
			props.CNAMERecord = &azurecompat.DNSCNAMERecord{CNAME: value}
		}
	case "MX":
		for _, item := range storeDNSSplitValues(value, false) {
			fields := strings.Fields(item)
			if len(fields) < 2 {
				continue
			}
			preference, err := strconv.Atoi(fields[0])
			if err != nil {
				preference = 0
			}
			props.MXRecords = append(props.MXRecords, azurecompat.DNSMXRecord{Preference: preference, Exchange: fields[1]})
		}
	case "NS":
		for _, item := range storeDNSSplitValues(value, false) {
			props.NSRecords = append(props.NSRecords, azurecompat.DNSNSRecord{NSDName: item})
		}
	case "PTR":
		for _, item := range storeDNSSplitValues(value, false) {
			props.PTRRecords = append(props.PTRRecords, azurecompat.DNSPTRRecord{PTRDName: item})
		}
	case "SRV":
		for _, item := range storeDNSSplitValues(value, false) {
			fields := strings.Fields(item)
			if len(fields) < 4 {
				continue
			}
			priority, _ := strconv.Atoi(fields[0])
			weight, _ := strconv.Atoi(fields[1])
			port, _ := strconv.Atoi(fields[2])
			props.SRVRecords = append(props.SRVRecords, azurecompat.DNSSRVRecord{Priority: priority, Weight: weight, Port: port, Target: fields[3]})
		}
	case "TXT":
		for _, item := range storeDNSSplitValues(value, false) {
			props.TXTRecords = append(props.TXTRecords, azurecompat.DNSTXTRecord{Value: []string{item}})
		}
	case "CAA":
		for _, item := range storeDNSSplitValues(value, false) {
			fields := strings.Fields(item)
			if len(fields) < 3 {
				continue
			}
			flags, _ := strconv.Atoi(fields[0])
			props.CAARecords = append(props.CAARecords, azurecompat.DNSCAARecord{Flags: flags, Tag: fields[1], Value: strings.Join(fields[2:], " ")})
		}
	case "SOA":
		fields := strings.Fields(value)
		if len(fields) >= 2 {
			soa := &azurecompat.DNSSOARecord{Host: fields[0], Email: fields[1]}
			if len(fields) >= 7 {
				soa.SerialNumber, _ = strconv.ParseInt(fields[2], 10, 64)
				soa.RefreshTime, _ = strconv.ParseInt(fields[3], 10, 64)
				soa.RetryTime, _ = strconv.ParseInt(fields[4], 10, 64)
				soa.ExpireTime, _ = strconv.ParseInt(fields[5], 10, 64)
				soa.MinimumTTL, _ = strconv.ParseInt(fields[6], 10, 64)
			}
			props.SOARecord = soa
		}
	}
	return props, nil
}

func storeDNSEncodeValue(recordType string, props azurecompat.DNSRecordSetProperties) string {
	switch recordType {
	case "A":
		values := make([]string, 0, len(props.ARecords))
		for _, item := range props.ARecords {
			values = append(values, item.IPv4Address)
		}
		return strings.Join(values, ",")
	case "AAAA":
		values := make([]string, 0, len(props.AAAARecords))
		for _, item := range props.AAAARecords {
			values = append(values, item.IPv6Address)
		}
		return strings.Join(values, ",")
	case "CNAME":
		if props.CNAMERecord != nil {
			return props.CNAMERecord.CNAME
		}
	case "MX":
		values := make([]string, 0, len(props.MXRecords))
		for _, item := range props.MXRecords {
			values = append(values, fmt.Sprintf("%d %s", item.Preference, item.Exchange))
		}
		return strings.Join(values, ", ")
	case "NS":
		values := make([]string, 0, len(props.NSRecords))
		for _, item := range props.NSRecords {
			values = append(values, item.NSDName)
		}
		return strings.Join(values, ", ")
	case "PTR":
		values := make([]string, 0, len(props.PTRRecords))
		for _, item := range props.PTRRecords {
			values = append(values, item.PTRDName)
		}
		return strings.Join(values, ", ")
	case "SRV":
		values := make([]string, 0, len(props.SRVRecords))
		for _, item := range props.SRVRecords {
			values = append(values, fmt.Sprintf("%d %d %d %s", item.Priority, item.Weight, item.Port, item.Target))
		}
		return strings.Join(values, ", ")
	case "TXT":
		values := make([]string, 0, len(props.TXTRecords))
		for _, item := range props.TXTRecords {
			values = append(values, strings.Join(item.Value, ""))
		}
		return strings.Join(values, ", ")
	case "CAA":
		values := make([]string, 0, len(props.CAARecords))
		for _, item := range props.CAARecords {
			values = append(values, fmt.Sprintf("%d %s %s", item.Flags, item.Tag, item.Value))
		}
		return strings.Join(values, ", ")
	case "SOA":
		if props.SOARecord != nil {
			soa := props.SOARecord
			return fmt.Sprintf("%s %s %d %d %d %d %d", soa.Host, soa.Email, soa.SerialNumber, soa.RefreshTime, soa.RetryTime, soa.ExpireTime, soa.MinimumTTL)
		}
	}
	return ""
}

func storeDNSRecordPropertiesMap(props azurecompat.DNSRecordSetProperties) map[string]any {
	copyProps := props
	copyProps.ProvisioningState = ""
	data, err := json.Marshal(copyProps)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func storeDNSEncodeEntry(record azurecompat.DNSRecordSet, recordType string) map[string]any {
	props := record.Properties
	props.ProvisioningState = "Succeeded"
	ttl := int64(300)
	if props.TTL != nil && *props.TTL > 0 {
		ttl = *props.TTL
	}
	entry := map[string]any{
		"name":            record.Name,
		"type":            recordType,
		"value":           storeDNSEncodeValue(recordType, props),
		"ttl":             ttl,
		"azureProperties": storeDNSRecordPropertiesMap(props),
	}
	if len(props.Metadata) > 0 {
		entry["metadata"] = cloneStoreStringMap(props.Metadata)
	}
	return entry
}

func storeDNSRecordETag(resource domain.Resource, recordType, name string, props azurecompat.DNSRecordSetProperties) string {
	props.ProvisioningState = ""
	payload, _ := json.Marshal(struct {
		ZoneUID string                             `json:"zoneUid"`
		Type    string                             `json:"type"`
		Name    string                             `json:"name"`
		Props   azurecompat.DNSRecordSetProperties `json:"props"`
	}{ZoneUID: resource.UID, Type: recordType, Name: name, Props: props})
	sum := sha256.Sum256(payload)
	return azurecompat.FormatETag("rec-" + hex.EncodeToString(sum[:8]))
}

func storeDNSEntryIdentity(key string, entry map[string]any) (string, string, bool) {
	recordType := ""
	if value, ok := entry["type"].(string); ok {
		if normalized, err := azurecompat.NormalizeDNSRecordType(value); err == nil {
			recordType = normalized
		}
	}
	rawName := ""
	if value, ok := entry["name"].(string); ok {
		rawName = value
	}
	if recordType == "" || rawName == "" {
		if idx := strings.LastIndex(key, "/"); idx >= 0 {
			if recordType == "" {
				if normalized, err := azurecompat.NormalizeDNSRecordType(key[idx+1:]); err == nil {
					recordType = normalized
				}
			}
			if rawName == "" {
				rawName = key[:idx]
			}
		}
	}
	if recordType == "" || rawName == "" {
		return "", "", false
	}
	name, err := normalizeStoreDNSRecordName(rawName)
	if err != nil {
		return "", "", false
	}
	return recordType, name, true
}

func storeDNSRecordFromEntry(scope azurecompat.DNSScope, zoneName string, resource domain.Resource, key string, entry map[string]any) (azurecompat.DNSRecordSet, bool) {
	recordType, name, ok := storeDNSEntryIdentity(key, entry)
	if !ok {
		return azurecompat.DNSRecordSet{}, false
	}
	props, err := storeDNSDecodeProperties(entry, recordType)
	if err != nil {
		return azurecompat.DNSRecordSet{}, false
	}
	props.ProvisioningState = "Succeeded"
	return azurecompat.DNSRecordSet{
		ID:         azurecompat.DNSRecordSetID(scope, zoneName, recordType, name),
		Name:       name,
		Type:       azurecompat.DNSRecordSetResourceType(recordType),
		ETag:       storeDNSRecordETag(resource, recordType, name, props),
		Properties: props,
	}, true
}

func storeDNSFindRecord(records map[string]any, recordType, name string) (string, map[string]any, bool) {
	canonical := strings.ToLower(name) + "/" + recordType
	if raw, ok := records[canonical]; ok {
		if entry, ok := raw.(map[string]any); ok {
			return canonical, entry, true
		}
	}
	for key, raw := range records {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		entryType, entryName, ok := storeDNSEntryIdentity(key, entry)
		if ok && entryType == recordType && entryName == name {
			return key, entry, true
		}
	}
	return "", nil, false
}

func storeDNSScopeForRecord(scope azurecompat.DNSScope, resource domain.Resource) azurecompat.DNSScope {
	scope.SubscriptionID = strings.TrimSpace(scope.SubscriptionID)
	scope.ResourceGroupName = strings.TrimSpace(scope.ResourceGroupName)
	if scope.ResourceGroupName == "" {
		scope.ResourceGroupName = resource.ResourceGroup
	}
	return scope
}

func (b *StoreAzureDNSBackend) GetRecordSet(ctx context.Context, scope azurecompat.DNSScope, zone, recordType, name string) (azurecompat.DNSRecordSet, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rtype, err := azurecompat.NormalizeDNSRecordType(recordType)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rname, err := normalizeStoreDNSRecordName(name)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	_, resource, zoneName, err := b.requireZone(ctx, scope, zone)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	records := storeDNSRecordsMap(resource.Outputs)
	_, entry, ok := storeDNSFindRecord(records, rtype, rname)
	if !ok {
		return azurecompat.DNSRecordSet{}, azurecompat.ErrDNSRecordSetNotFound
	}
	recordScope := storeDNSScopeForRecord(scope, resource)
	record, ok := storeDNSRecordFromEntry(recordScope, zoneName, resource, strings.ToLower(rname)+"/"+rtype, entry)
	if !ok {
		return azurecompat.DNSRecordSet{}, azurecompat.ErrDNSRecordSetNotFound
	}
	return record, nil
}

func (b *StoreAzureDNSBackend) CreateOrUpdateRecordSet(ctx context.Context, scope azurecompat.DNSScope, zone string, record azurecompat.DNSRecordSet) (azurecompat.DNSRecordSet, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	if err := azurecompat.ValidateDNSRecordSet(&record); err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rtype, err := azurecompat.NormalizeDNSRecordType(record.Type)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rname, err := normalizeStoreDNSRecordName(record.Name)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	record.Name = rname
	record.Type = azurecompat.DNSRecordSetResourceType(rtype)

	b.mu.Lock()
	defer b.mu.Unlock()
	org, resource, zoneName, err := b.requireZone(ctx, scope, zone)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	records := storeDNSRecordsMap(resource.Outputs)
	if oldKey, _, ok := storeDNSFindRecord(records, rtype, rname); ok {
		delete(records, oldKey)
	}
	records[strings.ToLower(rname)+"/"+rtype] = storeDNSEncodeEntry(record, rtype)
	nameServers := storeDNSNameServers(resource.Outputs)
	outputs := storeDNSZoneOutputs(resource, zoneName, nameServers, records)
	updated, err := b.commitZoneResource(ctx, resource, resource.Spec, resource.Tags, outputs, storeDNSZoneResourceStatus(resource, len(records)))
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	recordScope := storeDNSScopeForRecord(scope, updated)
	if recordScope.ResourceGroupName == "" {
		recordScope.ResourceGroupName = org.group.Name
	}
	record.ID = azurecompat.DNSRecordSetID(recordScope, zoneName, rtype, rname)
	record.ETag = storeDNSRecordETag(updated, rtype, rname, record.Properties)
	record.Properties.ProvisioningState = "Succeeded"
	return record, nil
}

func storeDNSCloneProps(props azurecompat.DNSRecordSetProperties) azurecompat.DNSRecordSetProperties {
	return props
}

func storeDNSMergeRecordProperties(existing azurecompat.DNSRecordSetProperties, patch azurecompat.DNSRecordSetProperties) azurecompat.DNSRecordSetProperties {
	out := storeDNSCloneProps(existing)
	if patch.TTL != nil {
		ttl := *patch.TTL
		out.TTL = &ttl
	}
	if patch.Metadata != nil {
		out.Metadata = cloneStoreStringMap(patch.Metadata)
	}
	if patch.ARecords != nil {
		out.ARecords = append([]azurecompat.DNSARecord(nil), patch.ARecords...)
	}
	if patch.AAAARecords != nil {
		out.AAAARecords = append([]azurecompat.DNSAAAARecord(nil), patch.AAAARecords...)
	}
	if patch.CNAMERecord != nil {
		value := *patch.CNAMERecord
		out.CNAMERecord = &value
	}
	if patch.MXRecords != nil {
		out.MXRecords = append([]azurecompat.DNSMXRecord(nil), patch.MXRecords...)
	}
	if patch.NSRecords != nil {
		out.NSRecords = append([]azurecompat.DNSNSRecord(nil), patch.NSRecords...)
	}
	if patch.PTRRecords != nil {
		out.PTRRecords = append([]azurecompat.DNSPTRRecord(nil), patch.PTRRecords...)
	}
	if patch.SOARecord != nil {
		value := *patch.SOARecord
		out.SOARecord = &value
	}
	if patch.SRVRecords != nil {
		out.SRVRecords = append([]azurecompat.DNSSRVRecord(nil), patch.SRVRecords...)
	}
	if patch.TXTRecords != nil {
		out.TXTRecords = make([]azurecompat.DNSTXTRecord, len(patch.TXTRecords))
		for i, item := range patch.TXTRecords {
			out.TXTRecords[i] = azurecompat.DNSTXTRecord{Value: append([]string(nil), item.Value...)}
		}
	}
	if patch.CAARecords != nil {
		out.CAARecords = append([]azurecompat.DNSCAARecord(nil), patch.CAARecords...)
	}
	return out
}

func (b *StoreAzureDNSBackend) UpdateRecordSet(ctx context.Context, scope azurecompat.DNSScope, zone, recordType, name string, patch azurecompat.DNSRecordSetProperties) (azurecompat.DNSRecordSet, error) {
	if err := b.ready(); err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rtype, err := azurecompat.NormalizeDNSRecordType(recordType)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	rname, err := normalizeStoreDNSRecordName(name)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	_, resource, zoneName, err := b.requireZone(ctx, scope, zone)
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	records := storeDNSRecordsMap(resource.Outputs)
	key, entry, ok := storeDNSFindRecord(records, rtype, rname)
	if !ok {
		return azurecompat.DNSRecordSet{}, azurecompat.ErrDNSRecordSetNotFound
	}
	existing, err := storeDNSDecodeProperties(entry, rtype)
	if err != nil {
		return azurecompat.DNSRecordSet{}, azurecompat.ErrDNSInvalidRequest
	}
	updatedProps := storeDNSMergeRecordProperties(existing, patch)
	updatedRecord := azurecompat.DNSRecordSet{
		Name:       rname,
		Type:       azurecompat.DNSRecordSetResourceType(rtype),
		Properties: updatedProps,
	}
	if err := azurecompat.ValidateDNSRecordSet(&updatedRecord); err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	updatedProps = updatedRecord.Properties
	records[key] = storeDNSEncodeEntry(updatedRecord, rtype)
	nameServers := storeDNSNameServers(resource.Outputs)
	outputs := storeDNSZoneOutputs(resource, zoneName, nameServers, records)
	updatedResource, err := b.commitZoneResource(ctx, resource, resource.Spec, resource.Tags, outputs, storeDNSZoneResourceStatus(resource, len(records)))
	if err != nil {
		return azurecompat.DNSRecordSet{}, err
	}
	recordScope := storeDNSScopeForRecord(scope, updatedResource)
	updatedRecord.ID = azurecompat.DNSRecordSetID(recordScope, zoneName, rtype, rname)
	updatedRecord.ETag = storeDNSRecordETag(updatedResource, rtype, rname, updatedProps)
	updatedRecord.Properties.ProvisioningState = "Succeeded"
	return updatedRecord, nil
}

func (b *StoreAzureDNSBackend) DeleteRecordSet(ctx context.Context, scope azurecompat.DNSScope, zone, recordType, name string) error {
	if err := b.ready(); err != nil {
		return err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return err
	}
	rtype, err := azurecompat.NormalizeDNSRecordType(recordType)
	if err != nil {
		return err
	}
	rname, err := normalizeStoreDNSRecordName(name)
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	_, resource, zoneName, err := b.requireZone(ctx, scope, zone)
	if err != nil {
		return err
	}
	records := storeDNSRecordsMap(resource.Outputs)
	key, _, ok := storeDNSFindRecord(records, rtype, rname)
	if !ok {
		return azurecompat.ErrDNSRecordSetNotFound
	}
	delete(records, key)
	nameServers := storeDNSNameServers(resource.Outputs)
	outputs := storeDNSZoneOutputs(resource, zoneName, nameServers, records)
	_, err = b.commitZoneResource(ctx, resource, resource.Spec, resource.Tags, outputs, storeDNSZoneResourceStatus(resource, len(records)))
	return err
}

func (b *StoreAzureDNSBackend) ListRecordSets(ctx context.Context, scope azurecompat.DNSScope, zone string, opts azurecompat.DNSListOptions) ([]azurecompat.DNSRecordSet, string, error) {
	if err := b.ready(); err != nil {
		return nil, "", err
	}
	scope, err := storeDNSValidateScope(scope, true)
	if err != nil {
		return nil, "", err
	}
	filterType := ""
	if strings.TrimSpace(opts.RecordType) != "" {
		filterType, err = azurecompat.NormalizeDNSRecordType(opts.RecordType)
		if err != nil {
			return nil, "", err
		}
	}
	_, resource, zoneName, err := b.requireZone(ctx, scope, zone)
	if err != nil {
		return nil, "", err
	}
	recordScope := storeDNSScopeForRecord(scope, resource)
	records := storeDNSRecordsMap(resource.Outputs)
	items := make([]azurecompat.DNSRecordSet, 0, len(records))
	for key, raw := range records {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if filterType != "" {
			entryType, _, ok := storeDNSEntryIdentity(key, entry)
			if !ok || entryType != filterType {
				continue
			}
		}
		record, ok := storeDNSRecordFromEntry(recordScope, zoneName, resource, key, entry)
		if !ok {
			continue
		}
		if filterType != "" {
			entryType, _ := azurecompat.NormalizeDNSRecordType(record.Type)
			if entryType != filterType {
				continue
			}
		}
		items = append(items, record)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Type == items[j].Type {
			return items[i].Name < items[j].Name
		}
		return items[i].Type < items[j].Type
	})
	return storeDNSPaginate(items, opts)
}
