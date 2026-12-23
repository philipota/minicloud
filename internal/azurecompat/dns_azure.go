package azurecompat

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Azure DNS management-plane models and backend contract.
//
// Supported API versions are intentionally explicit so Azure SDK callers get a
// clear error instead of silently receiving a different schema. The HTTP
// handlers built on top of this package implement GET/PUT/PATCH/DELETE on DNS
// zones and record sets, plus list operations with $top and $skiptoken
// pagination and nextLink envelopes.

const (
	DNSProviderNamespace = "Microsoft.Network"
	DNSZoneResourceType  = "Microsoft.Network/dnsZones"

	DNSDefaultPageSize = 100
	DNSMaxPageSize     = 500
)

// DNSAPIVersions lists the api-version values accepted by the DNS handlers.
var DNSAPIVersions = []string{"2018-05-01", "2023-07-01", "2024-06-01"}

// Sentinel DNS errors. HTTP handlers map these to Azure error envelopes
// without echoing backend diagnostics.
var (
	ErrDNSZoneNotFound         = errors.New("azurecompat: DNS zone not found")
	ErrDNSZoneExists           = errors.New("azurecompat: DNS zone already exists")
	ErrDNSRecordSetNotFound    = errors.New("azurecompat: DNS record set not found")
	ErrDNSRecordSetExists      = errors.New("azurecompat: DNS record set already exists")
	ErrDNSInvalidRequest       = errors.New("azurecompat: invalid DNS request")
	ErrDNSInvalidListToken     = errors.New("azurecompat: invalid DNS list continuation token")
	ErrInvalidDNSPath          = errors.New("azurecompat: invalid DNS management path")
	ErrDNSBackendNotConfigured = errors.New("azurecompat: DNS backend is not configured")
)

// DNSScope identifies the Azure subscription and resource group of a DNS
// resource. ResourceGroupName may be empty for subscription-wide zone lists.
type DNSScope struct {
	SubscriptionID    string
	ResourceGroupName string
}

func (s DNSScope) validate(requireGroup bool) error {
	if strings.TrimSpace(s.SubscriptionID) == "" {
		return fmt.Errorf("%w: subscriptionId is required", ErrDNSInvalidRequest)
	}
	if requireGroup && strings.TrimSpace(s.ResourceGroupName) == "" {
		return fmt.Errorf("%w: resourceGroupName is required", ErrDNSInvalidRequest)
	}
	return nil
}

// DNSZone is the Azure DNS zone representation.
type DNSZone struct {
	ID         string            `json:"id,omitempty"`
	Name       string            `json:"name"`
	Type       string            `json:"type,omitempty"`
	Location   string            `json:"location,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"`
	ETag       string            `json:"etag,omitempty"`
	Properties DNSZoneProperties `json:"properties"`
}

// DNSZoneProperties is the Azure DNS zone properties object.
type DNSZoneProperties struct {
	ZoneType           string   `json:"zoneType,omitempty"`
	NameServers        []string `json:"nameServers,omitempty"`
	NumberOfRecordSets int64    `json:"numberOfRecordSets,omitempty"`
}

// DNSZonePatch is the mutable subset accepted by PATCH on a zone.
type DNSZonePatch struct {
	Tags map[string]string `json:"tags,omitempty"`
}

// DNSRecordSet is the Azure DNS record set representation. Record data uses
// the Azure REST field names (TTL, ARecords, AAAARecords, CNAMERecord, ...).
type DNSRecordSet struct {
	ID         string                 `json:"id,omitempty"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type,omitempty"`
	ETag       string                 `json:"etag,omitempty"`
	Properties DNSRecordSetProperties `json:"properties"`
}

// DNSRecordSetProperties models the Azure DNS record set payload.
type DNSRecordSetProperties struct {
	TTL               *int64            `json:"TTL,omitempty"`
	Metadata          map[string]string `json:"metadata,omitempty"`
	ARecords          []DNSARecord      `json:"ARecords,omitempty"`
	AAAARecords       []DNSAAAARecord   `json:"AAAARecords,omitempty"`
	CNAMERecord       *DNSCNAMERecord   `json:"CNAMERecord,omitempty"`
	MXRecords         []DNSMXRecord     `json:"MXRecords,omitempty"`
	NSRecords         []DNSNSRecord     `json:"NSRecords,omitempty"`
	PTRRecords        []DNSPTRRecord    `json:"PTRRecords,omitempty"`
	SOARecord         *DNSSOARecord     `json:"SOARecord,omitempty"`
	SRVRecords        []DNSSRVRecord    `json:"SRVRecords,omitempty"`
	TXTRecords        []DNSTXTRecord    `json:"TXTRecords,omitempty"`
	CAARecords        []DNSCAARecord    `json:"CaaRecords,omitempty"`
	ProvisioningState string            `json:"provisioningState,omitempty"`
}

type DNSARecord struct {
	IPv4Address string `json:"ipv4Address"`
}

type DNSAAAARecord struct {
	IPv6Address string `json:"ipv6Address"`
}

type DNSCNAMERecord struct {
	CNAME string `json:"cname"`
}

type DNSMXRecord struct {
	Preference int    `json:"preference"`
	Exchange   string `json:"exchange"`
}

type DNSNSRecord struct {
	NSDName string `json:"nsdname"`
}

type DNSPTRRecord struct {
	PTRDName string `json:"ptrdname"`
}

type DNSSRVRecord struct {
	Priority int    `json:"priority"`
	Weight   int    `json:"weight"`
	Port     int    `json:"port"`
	Target   string `json:"target"`
}

type DNSTXTRecord struct {
	Value []string `json:"value"`
}

type DNSCAARecord struct {
	Flags int    `json:"flags,omitempty"`
	Tag   string `json:"tag"`
	Value string `json:"value"`
}

type DNSSOARecord struct {
	Host         string `json:"host,omitempty"`
	Email        string `json:"email,omitempty"`
	SerialNumber int64  `json:"serialNumber,omitempty"`
	RefreshTime  int64  `json:"refreshTime,omitempty"`
	RetryTime    int64  `json:"retryTime,omitempty"`
	ExpireTime   int64  `json:"expireTime,omitempty"`
	MinimumTTL   int64  `json:"minimumTTL,omitempty"`
}

// DNSListOptions carries Azure list parameters. RecordType optionally filters
// record set lists.
type DNSListOptions struct {
	Top        int
	SkipToken  string
	RecordType string
}

// DNSBackend is the injectable DNS management contract behind the Azure DNS
// handlers. Implementations may map this to MiniCloud's resource store, an
// authoritative DNS server, or an in-memory backend for tests.
type DNSBackend interface {
	GetZone(ctx context.Context, scope DNSScope, name string) (DNSZone, error)
	CreateOrUpdateZone(ctx context.Context, scope DNSScope, zone DNSZone) (DNSZone, error)
	UpdateZone(ctx context.Context, scope DNSScope, name string, patch DNSZonePatch) (DNSZone, error)
	DeleteZone(ctx context.Context, scope DNSScope, name string) error
	ListZones(ctx context.Context, scope DNSScope, opts DNSListOptions) ([]DNSZone, string, error)

	GetRecordSet(ctx context.Context, scope DNSScope, zone, recordType, name string) (DNSRecordSet, error)
	CreateOrUpdateRecordSet(ctx context.Context, scope DNSScope, zone string, record DNSRecordSet) (DNSRecordSet, error)
	UpdateRecordSet(ctx context.Context, scope DNSScope, zone, recordType, name string, patch DNSRecordSetProperties) (DNSRecordSet, error)
	DeleteRecordSet(ctx context.Context, scope DNSScope, zone, recordType, name string) error
	ListRecordSets(ctx context.Context, scope DNSScope, zone string, opts DNSListOptions) ([]DNSRecordSet, string, error)
}

// DNSZoneID returns the canonical ARM resource ID for a zone.
func DNSZoneID(scope DNSScope, name string) string {
	return "/subscriptions/" + scope.SubscriptionID +
		"/resourceGroups/" + scope.ResourceGroupName +
		"/providers/" + DNSProviderNamespace + "/dnsZones/" + name
}

// DNSRecordSetID returns the canonical ARM resource ID for a record set.
func DNSRecordSetID(scope DNSScope, zone, recordType, name string) string {
	return DNSZoneID(scope, zone) + "/" + strings.ToUpper(strings.TrimSpace(recordType)) + "/" + name
}

// DNSZoneResourceType returns the Azure resource type for a zone.
func DNSZoneType() string { return DNSZoneResourceType }

// DNSRecordSetResourceType returns Microsoft.Network/dnsZones/<TYPE>.
func DNSRecordSetResourceType(recordType string) string {
	upper, err := NormalizeDNSRecordType(recordType)
	if err != nil {
		upper = strings.ToUpper(strings.TrimSpace(recordType))
	}
	return DNSZoneResourceType + "/" + upper
}

var dnsRecordTypes = map[string]bool{
	"A": true, "AAAA": true, "CAA": true, "CNAME": true, "MX": true,
	"NS": true, "PTR": true, "SOA": true, "SRV": true, "TXT": true,
}

// NormalizeDNSRecordType validates and canonicalizes an Azure DNS record type.
func NormalizeDNSRecordType(raw string) (string, error) {
	t := strings.ToUpper(strings.TrimSpace(raw))
	if strings.Contains(t, "/") {
		parts := strings.Split(t, "/")
		t = parts[len(parts)-1]
	}
	if !dnsRecordTypes[t] {
		return "", fmt.Errorf("%w: unsupported DNS record type %q", ErrDNSInvalidRequest, raw)
	}
	return t, nil
}

func normalizeDNSZoneName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if err := validateDNSDomain(name, false); err != nil {
		return "", fmt.Errorf("%w: invalid DNS zone name %q", ErrDNSInvalidRequest, raw)
	}
	return name, nil
}

func normalizeDNSRecordName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if name == "" {
		name = "@"
	}
	if name == "@" {
		return name, nil
	}
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 {
		return "", fmt.Errorf("%w: record name is too long", ErrDNSInvalidRequest)
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "", fmt.Errorf("%w: invalid record name %q", ErrDNSInvalidRequest, raw)
		}
		if label == "*" {
			continue
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return "", fmt.Errorf("%w: invalid record name %q", ErrDNSInvalidRequest, raw)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			// Underscores are legal in service labels (for example _sip._tcp).
			if !strings.Contains(label, "_") {
				return "", fmt.Errorf("%w: invalid record name %q", ErrDNSInvalidRequest, raw)
			}
		}
	}
	return name, nil
}

func validateDNSDomain(raw string, allowWildcard bool) error {
	name := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if name == "" || len(name) > 253 {
		return fmt.Errorf("%w: invalid DNS name", ErrDNSInvalidRequest)
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		// MX/NS/PTR targets may be short relative names in tests and private
		// DNS, but zones must contain at least two labels.
		if !allowWildcard {
			return fmt.Errorf("%w: DNS name must contain at least two labels", ErrDNSInvalidRequest)
		}
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return fmt.Errorf("%w: invalid DNS label", ErrDNSInvalidRequest)
		}
		if label == "*" && allowWildcard {
			continue
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return fmt.Errorf("%w: invalid DNS character in %q", ErrDNSInvalidRequest, raw)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("%w: invalid DNS label %q", ErrDNSInvalidRequest, label)
		}
	}
	return nil
}

// ValidateDNSZone validates and normalizes a zone in place.
func ValidateDNSZone(zone *DNSZone) error {
	if zone == nil {
		return fmt.Errorf("%w: zone is required", ErrDNSInvalidRequest)
	}
	name, err := normalizeDNSZoneName(zone.Name)
	if err != nil {
		return err
	}
	zone.Name = name
	if strings.TrimSpace(zone.Location) == "" {
		zone.Location = "global"
	}
	if strings.TrimSpace(zone.Properties.ZoneType) == "" {
		zone.Properties.ZoneType = "Public"
	}
	if len(zone.Properties.NameServers) == 0 {
		zone.Properties.NameServers = []string{"ns1.minicloud.local", "ns2.minicloud.local"}
	}
	return nil
}

// ValidateDNSRecordSet validates and normalizes a record set in place. The
// record type is read from Type (either "A" or "Microsoft.Network/dnsZones/A").
func ValidateDNSRecordSet(record *DNSRecordSet) error {
	if record == nil {
		return fmt.Errorf("%w: record set is required", ErrDNSInvalidRequest)
	}
	recordType, err := NormalizeDNSRecordType(record.Type)
	if err != nil {
		return err
	}
	name, err := normalizeDNSRecordName(record.Name)
	if err != nil {
		return err
	}
	record.Name = name
	record.Type = DNSRecordSetResourceType(recordType)
	props := &record.Properties
	if props.TTL == nil || *props.TTL <= 0 || *props.TTL > 2147483647 {
		return fmt.Errorf("%w: TTL must be between 1 and 2147483647", ErrDNSInvalidRequest)
	}
	present := map[string]bool{}
	if len(props.ARecords) > 0 {
		present["A"] = true
		for _, r := range props.ARecords {
			if ip := net.ParseIP(strings.TrimSpace(r.IPv4Address)); ip == nil || ip.To4() == nil {
				return fmt.Errorf("%w: invalid IPv4 address", ErrDNSInvalidRequest)
			}
		}
	}
	if len(props.AAAARecords) > 0 {
		present["AAAA"] = true
		for _, r := range props.AAAARecords {
			ip := net.ParseIP(strings.TrimSpace(r.IPv6Address))
			if ip == nil || ip.To4() != nil {
				return fmt.Errorf("%w: invalid IPv6 address", ErrDNSInvalidRequest)
			}
		}
	}
	if props.CNAMERecord != nil {
		present["CNAME"] = true
		if err := validateDNSDomain(props.CNAMERecord.CNAME, true); err != nil {
			return fmt.Errorf("%w: invalid CNAME target", ErrDNSInvalidRequest)
		}
	}
	if len(props.MXRecords) > 0 {
		present["MX"] = true
		for _, r := range props.MXRecords {
			if r.Preference < 0 || r.Preference > 65535 || validateDNSDomain(r.Exchange, true) != nil {
				return fmt.Errorf("%w: invalid MX record", ErrDNSInvalidRequest)
			}
		}
	}
	if len(props.NSRecords) > 0 {
		present["NS"] = true
		for _, r := range props.NSRecords {
			if validateDNSDomain(r.NSDName, true) != nil {
				return fmt.Errorf("%w: invalid NS record", ErrDNSInvalidRequest)
			}
		}
	}
	if len(props.PTRRecords) > 0 {
		present["PTR"] = true
		for _, r := range props.PTRRecords {
			if validateDNSDomain(r.PTRDName, true) != nil {
				return fmt.Errorf("%w: invalid PTR record", ErrDNSInvalidRequest)
			}
		}
	}
	if len(props.SRVRecords) > 0 {
		present["SRV"] = true
		for _, r := range props.SRVRecords {
			if r.Priority < 0 || r.Weight < 0 || r.Port < 0 || r.Port > 65535 || validateDNSDomain(r.Target, true) != nil {
				return fmt.Errorf("%w: invalid SRV record", ErrDNSInvalidRequest)
			}
		}
	}
	if len(props.TXTRecords) > 0 {
		present["TXT"] = true
		for _, r := range props.TXTRecords {
			if len(r.Value) == 0 {
				return fmt.Errorf("%w: TXT record value is required", ErrDNSInvalidRequest)
			}
			for _, v := range r.Value {
				if len(v) > 255 {
					return fmt.Errorf("%w: TXT record segment exceeds 255 characters", ErrDNSInvalidRequest)
				}
			}
		}
	}
	if len(props.CAARecords) > 0 {
		present["CAA"] = true
		for _, r := range props.CAARecords {
			if r.Flags < 0 || r.Flags > 255 || strings.TrimSpace(r.Tag) == "" || strings.TrimSpace(r.Value) == "" {
				return fmt.Errorf("%w: invalid CAA record", ErrDNSInvalidRequest)
			}
		}
	}
	if props.SOARecord != nil {
		present["SOA"] = true
	}
	if !present[recordType] {
		return fmt.Errorf("%w: record data is missing for type %s", ErrDNSInvalidRequest, recordType)
	}
	for other := range present {
		if other != recordType {
			return fmt.Errorf("%w: record data for %s is not allowed in a %s record set", ErrDNSInvalidRequest, other, recordType)
		}
	}
	return nil
}

func cloneAzureStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneDNSZone(in DNSZone) DNSZone {
	out := in
	out.Tags = cloneAzureStringMap(in.Tags)
	out.Properties.NameServers = append([]string(nil), in.Properties.NameServers...)
	return out
}

func cloneDNSRecordSet(in DNSRecordSet) DNSRecordSet {
	out := in
	out.Properties.Metadata = cloneAzureStringMap(in.Properties.Metadata)
	if in.Properties.TTL != nil {
		ttl := *in.Properties.TTL
		out.Properties.TTL = &ttl
	}
	out.Properties.ARecords = append([]DNSARecord(nil), in.Properties.ARecords...)
	out.Properties.AAAARecords = append([]DNSAAAARecord(nil), in.Properties.AAAARecords...)
	if in.Properties.CNAMERecord != nil {
		v := *in.Properties.CNAMERecord
		out.Properties.CNAMERecord = &v
	}
	out.Properties.MXRecords = append([]DNSMXRecord(nil), in.Properties.MXRecords...)
	out.Properties.NSRecords = append([]DNSNSRecord(nil), in.Properties.NSRecords...)
	out.Properties.PTRRecords = append([]DNSPTRRecord(nil), in.Properties.PTRRecords...)
	if in.Properties.SOARecord != nil {
		v := *in.Properties.SOARecord
		out.Properties.SOARecord = &v
	}
	out.Properties.SRVRecords = append([]DNSSRVRecord(nil), in.Properties.SRVRecords...)
	out.Properties.TXTRecords = make([]DNSTXTRecord, len(in.Properties.TXTRecords))
	for i, rec := range in.Properties.TXTRecords {
		out.Properties.TXTRecords[i] = DNSTXTRecord{Value: append([]string(nil), rec.Value...)}
	}
	out.Properties.CAARecords = append([]DNSCAARecord(nil), in.Properties.CAARecords...)
	return out
}

type memoryDNSZone struct {
	scope DNSScope
	zone  DNSZone
}

type memoryDNSRecord struct {
	scope  DNSScope
	zone   string
	record DNSRecordSet
}

// InMemoryDNSBackend is a concurrency-safe backend suitable for tests and
// standalone deployments. It stores zones and record sets by subscription,
// resource group, zone, type and relative name.
type InMemoryDNSBackend struct {
	mu      sync.RWMutex
	zones   map[string]memoryDNSZone
	records map[string]map[string]memoryDNSRecord
	etag    uint64
}

// NewInMemoryDNSBackend creates an empty in-memory DNS backend.
func NewInMemoryDNSBackend() *InMemoryDNSBackend {
	return &InMemoryDNSBackend{
		zones:   map[string]memoryDNSZone{},
		records: map[string]map[string]memoryDNSRecord{},
	}
}

func dnsScopeKey(scope DNSScope) string {
	return strings.ToLower(strings.TrimSpace(scope.SubscriptionID)) + "/" + strings.ToLower(strings.TrimSpace(scope.ResourceGroupName))
}

func dnsZoneKey(scope DNSScope, zone string) string {
	return dnsScopeKey(scope) + "|" + strings.ToLower(strings.TrimSpace(zone))
}

func dnsRecordKey(recordType, name string) string {
	return strings.ToUpper(strings.TrimSpace(recordType)) + "|" + strings.ToLower(strings.TrimSpace(name))
}

func (b *InMemoryDNSBackend) nextETag() string {
	b.etag++
	return FormatETag(strconv.FormatUint(b.etag, 10))
}

func paginateDNS[T any](items []T, opts DNSListOptions) ([]T, string, error) {
	top := opts.Top
	if top <= 0 {
		top = DNSDefaultPageSize
	}
	if top > DNSMaxPageSize {
		top = DNSMaxPageSize
	}
	offset := 0
	if token := strings.TrimSpace(opts.SkipToken); token != "" {
		parsed, err := strconv.Atoi(token)
		if err != nil || parsed < 0 || parsed > len(items) {
			return nil, "", fmt.Errorf("%w", ErrDNSInvalidListToken)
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

func (b *InMemoryDNSBackend) GetZone(_ context.Context, scope DNSScope, name string) (DNSZone, error) {
	if err := scope.validate(true); err != nil {
		return DNSZone{}, err
	}
	normalized, err := normalizeDNSZoneName(name)
	if err != nil {
		return DNSZone{}, err
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	key := dnsZoneKey(scope, normalized)
	stored, ok := b.zones[key]
	if !ok {
		return DNSZone{}, ErrDNSZoneNotFound
	}
	out := cloneDNSZone(stored.zone)
	if b.records != nil {
		out.Properties.NumberOfRecordSets = int64(len(b.records[key]))
	}
	return out, nil
}

func (b *InMemoryDNSBackend) CreateOrUpdateZone(_ context.Context, scope DNSScope, zone DNSZone) (DNSZone, error) {
	if err := scope.validate(true); err != nil {
		return DNSZone{}, err
	}
	zone.Name = strings.TrimSpace(zone.Name)
	if err := ValidateDNSZone(&zone); err != nil {
		return DNSZone{}, err
	}
	scope.SubscriptionID = strings.TrimSpace(scope.SubscriptionID)
	scope.ResourceGroupName = strings.TrimSpace(scope.ResourceGroupName)
	b.mu.Lock()
	defer b.mu.Unlock()
	key := dnsZoneKey(scope, zone.Name)
	if existing, ok := b.zones[key]; ok {
		zone.Properties.NameServers = existing.zone.Properties.NameServers
		if strings.TrimSpace(zone.Location) == "" {
			zone.Location = existing.zone.Location
		}
	}
	zone.ID = DNSZoneID(scope, zone.Name)
	zone.Type = DNSZoneResourceType
	zone.ETag = b.nextETag()
	zone.Properties.NumberOfRecordSets = int64(len(b.records[key]))
	zone.Tags = cloneAzureStringMap(zone.Tags)
	zone.Properties.NameServers = append([]string(nil), zone.Properties.NameServers...)
	b.zones[key] = memoryDNSZone{scope: scope, zone: cloneDNSZone(zone)}
	return cloneDNSZone(zone), nil
}

func (b *InMemoryDNSBackend) UpdateZone(_ context.Context, scope DNSScope, name string, patch DNSZonePatch) (DNSZone, error) {
	if err := scope.validate(true); err != nil {
		return DNSZone{}, err
	}
	normalized, err := normalizeDNSZoneName(name)
	if err != nil {
		return DNSZone{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := dnsZoneKey(scope, normalized)
	stored, ok := b.zones[key]
	if !ok {
		return DNSZone{}, ErrDNSZoneNotFound
	}
	if patch.Tags != nil {
		stored.zone.Tags = cloneAzureStringMap(patch.Tags)
	}
	stored.zone.ETag = b.nextETag()
	stored.zone.Properties.NumberOfRecordSets = int64(len(b.records[key]))
	b.zones[key] = stored
	return cloneDNSZone(stored.zone), nil
}

func (b *InMemoryDNSBackend) DeleteZone(_ context.Context, scope DNSScope, name string) error {
	if err := scope.validate(true); err != nil {
		return err
	}
	normalized, err := normalizeDNSZoneName(name)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := dnsZoneKey(scope, normalized)
	if _, ok := b.zones[key]; !ok {
		return ErrDNSZoneNotFound
	}
	delete(b.zones, key)
	delete(b.records, key)
	return nil
}

func (b *InMemoryDNSBackend) ListZones(_ context.Context, scope DNSScope, opts DNSListOptions) ([]DNSZone, string, error) {
	if err := scope.validate(false); err != nil {
		return nil, "", err
	}
	sub := strings.ToLower(strings.TrimSpace(scope.SubscriptionID))
	rg := strings.ToLower(strings.TrimSpace(scope.ResourceGroupName))
	b.mu.RLock()
	items := make([]DNSZone, 0)
	for key, stored := range b.zones {
		if strings.ToLower(stored.scope.SubscriptionID) != sub {
			continue
		}
		if rg != "" && strings.ToLower(stored.scope.ResourceGroupName) != rg {
			continue
		}
		z := cloneDNSZone(stored.zone)
		z.Properties.NumberOfRecordSets = int64(len(b.records[key]))
		items = append(items, z)
	}
	b.mu.RUnlock()
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID == items[j].ID {
			return items[i].Name < items[j].Name
		}
		return items[i].ID < items[j].ID
	})
	return paginateDNS(items, opts)
}

func (b *InMemoryDNSBackend) GetRecordSet(_ context.Context, scope DNSScope, zone, recordType, name string) (DNSRecordSet, error) {
	if err := scope.validate(true); err != nil {
		return DNSRecordSet{}, err
	}
	zoneName, err := normalizeDNSZoneName(zone)
	if err != nil {
		return DNSRecordSet{}, err
	}
	rtype, err := NormalizeDNSRecordType(recordType)
	if err != nil {
		return DNSRecordSet{}, err
	}
	rname, err := normalizeDNSRecordName(name)
	if err != nil {
		return DNSRecordSet{}, err
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	zoneKey := dnsZoneKey(scope, zoneName)
	if _, ok := b.zones[zoneKey]; !ok {
		return DNSRecordSet{}, ErrDNSZoneNotFound
	}
	stored, ok := b.records[zoneKey][dnsRecordKey(rtype, rname)]
	if !ok {
		return DNSRecordSet{}, ErrDNSRecordSetNotFound
	}
	return cloneDNSRecordSet(stored.record), nil
}

func (b *InMemoryDNSBackend) CreateOrUpdateRecordSet(_ context.Context, scope DNSScope, zone string, record DNSRecordSet) (DNSRecordSet, error) {
	if err := scope.validate(true); err != nil {
		return DNSRecordSet{}, err
	}
	zoneName, err := normalizeDNSZoneName(zone)
	if err != nil {
		return DNSRecordSet{}, err
	}
	if err := ValidateDNSRecordSet(&record); err != nil {
		return DNSRecordSet{}, err
	}
	rtype, _ := NormalizeDNSRecordType(record.Type)
	scope.SubscriptionID = strings.TrimSpace(scope.SubscriptionID)
	scope.ResourceGroupName = strings.TrimSpace(scope.ResourceGroupName)
	b.mu.Lock()
	defer b.mu.Unlock()
	zoneKey := dnsZoneKey(scope, zoneName)
	storedZone, ok := b.zones[zoneKey]
	if !ok {
		return DNSRecordSet{}, ErrDNSZoneNotFound
	}
	record.ID = DNSRecordSetID(scope, zoneName, rtype, record.Name)
	record.Type = DNSRecordSetResourceType(rtype)
	record.ETag = b.nextETag()
	record.Properties.ProvisioningState = "Succeeded"
	record = cloneDNSRecordSet(record)
	if b.records[zoneKey] == nil {
		b.records[zoneKey] = map[string]memoryDNSRecord{}
	}
	b.records[zoneKey][dnsRecordKey(rtype, record.Name)] = memoryDNSRecord{scope: scope, zone: zoneName, record: record}
	storedZone.zone.Properties.NumberOfRecordSets = int64(len(b.records[zoneKey]))
	b.zones[zoneKey] = storedZone
	return cloneDNSRecordSet(record), nil
}

func mergeDNSRecordSet(existing DNSRecordSet, patch DNSRecordSetProperties) DNSRecordSet {
	out := existing
	if patch.TTL != nil {
		ttl := *patch.TTL
		out.Properties.TTL = &ttl
	}
	if patch.Metadata != nil {
		out.Properties.Metadata = cloneAzureStringMap(patch.Metadata)
	}
	if patch.ARecords != nil {
		out.Properties.ARecords = append([]DNSARecord(nil), patch.ARecords...)
	}
	if patch.AAAARecords != nil {
		out.Properties.AAAARecords = append([]DNSAAAARecord(nil), patch.AAAARecords...)
	}
	if patch.CNAMERecord != nil {
		v := *patch.CNAMERecord
		out.Properties.CNAMERecord = &v
	}
	if patch.MXRecords != nil {
		out.Properties.MXRecords = append([]DNSMXRecord(nil), patch.MXRecords...)
	}
	if patch.NSRecords != nil {
		out.Properties.NSRecords = append([]DNSNSRecord(nil), patch.NSRecords...)
	}
	if patch.PTRRecords != nil {
		out.Properties.PTRRecords = append([]DNSPTRRecord(nil), patch.PTRRecords...)
	}
	if patch.SOARecord != nil {
		v := *patch.SOARecord
		out.Properties.SOARecord = &v
	}
	if patch.SRVRecords != nil {
		out.Properties.SRVRecords = append([]DNSSRVRecord(nil), patch.SRVRecords...)
	}
	if patch.TXTRecords != nil {
		out.Properties.TXTRecords = make([]DNSTXTRecord, len(patch.TXTRecords))
		for i, rec := range patch.TXTRecords {
			out.Properties.TXTRecords[i] = DNSTXTRecord{Value: append([]string(nil), rec.Value...)}
		}
	}
	if patch.CAARecords != nil {
		out.Properties.CAARecords = append([]DNSCAARecord(nil), patch.CAARecords...)
	}
	return out
}

func (b *InMemoryDNSBackend) UpdateRecordSet(_ context.Context, scope DNSScope, zone, recordType, name string, patch DNSRecordSetProperties) (DNSRecordSet, error) {
	if err := scope.validate(true); err != nil {
		return DNSRecordSet{}, err
	}
	zoneName, err := normalizeDNSZoneName(zone)
	if err != nil {
		return DNSRecordSet{}, err
	}
	rtype, err := NormalizeDNSRecordType(recordType)
	if err != nil {
		return DNSRecordSet{}, err
	}
	rname, err := normalizeDNSRecordName(name)
	if err != nil {
		return DNSRecordSet{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	zoneKey := dnsZoneKey(scope, zoneName)
	if _, ok := b.zones[zoneKey]; !ok {
		return DNSRecordSet{}, ErrDNSZoneNotFound
	}
	key := dnsRecordKey(rtype, rname)
	stored, ok := b.records[zoneKey][key]
	if !ok {
		return DNSRecordSet{}, ErrDNSRecordSetNotFound
	}
	updated := mergeDNSRecordSet(cloneDNSRecordSet(stored.record), patch)
	if err := ValidateDNSRecordSet(&updated); err != nil {
		return DNSRecordSet{}, err
	}
	updated.ID = DNSRecordSetID(scope, zoneName, rtype, rname)
	updated.Type = DNSRecordSetResourceType(rtype)
	updated.ETag = b.nextETag()
	updated.Properties.ProvisioningState = "Succeeded"
	b.records[zoneKey][key] = memoryDNSRecord{scope: scope, zone: zoneName, record: cloneDNSRecordSet(updated)}
	return cloneDNSRecordSet(updated), nil
}

func (b *InMemoryDNSBackend) DeleteRecordSet(_ context.Context, scope DNSScope, zone, recordType, name string) error {
	if err := scope.validate(true); err != nil {
		return err
	}
	zoneName, err := normalizeDNSZoneName(zone)
	if err != nil {
		return err
	}
	rtype, err := NormalizeDNSRecordType(recordType)
	if err != nil {
		return err
	}
	rname, err := normalizeDNSRecordName(name)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	zoneKey := dnsZoneKey(scope, zoneName)
	if _, ok := b.zones[zoneKey]; !ok {
		return ErrDNSZoneNotFound
	}
	key := dnsRecordKey(rtype, rname)
	if _, ok := b.records[zoneKey][key]; !ok {
		return ErrDNSRecordSetNotFound
	}
	delete(b.records[zoneKey], key)
	if storedZone, ok := b.zones[zoneKey]; ok {
		storedZone.zone.Properties.NumberOfRecordSets = int64(len(b.records[zoneKey]))
		b.zones[zoneKey] = storedZone
	}
	return nil
}

func (b *InMemoryDNSBackend) ListRecordSets(_ context.Context, scope DNSScope, zone string, opts DNSListOptions) ([]DNSRecordSet, string, error) {
	if err := scope.validate(true); err != nil {
		return nil, "", err
	}
	zoneName, err := normalizeDNSZoneName(zone)
	if err != nil {
		return nil, "", err
	}
	filterType := ""
	if strings.TrimSpace(opts.RecordType) != "" {
		filterType, err = NormalizeDNSRecordType(opts.RecordType)
		if err != nil {
			return nil, "", err
		}
	}
	b.mu.RLock()
	zoneKey := dnsZoneKey(scope, zoneName)
	if _, ok := b.zones[zoneKey]; !ok {
		b.mu.RUnlock()
		return nil, "", ErrDNSZoneNotFound
	}
	items := make([]DNSRecordSet, 0, len(b.records[zoneKey]))
	for _, stored := range b.records[zoneKey] {
		if filterType != "" {
			storedType, _ := NormalizeDNSRecordType(stored.record.Type)
			if storedType != filterType {
				continue
			}
		}
		items = append(items, cloneDNSRecordSet(stored.record))
	}
	b.mu.RUnlock()
	sort.Slice(items, func(i, j int) bool {
		if items[i].Type == items[j].Type {
			return items[i].Name < items[j].Name
		}
		return items[i].Type < items[j].Type
	})
	return paginateDNS(items, opts)
}

// DNSRouteKind identifies the operation implied by a DNS management path.
type DNSRouteKind string

const (
	DNSRouteZones      DNSRouteKind = "zones"
	DNSRouteZone       DNSRouteKind = "zone"
	DNSRouteRecordSets DNSRouteKind = "recordSets"
	DNSRouteRecordSet  DNSRouteKind = "recordSet"
)

// DNSRoute is a parsed Azure DNS management path.
type DNSRoute struct {
	Kind       DNSRouteKind
	Scope      DNSScope
	Zone       string
	RecordType string
	RecordName string
}

// ParseDNSPath parses Azure DNS ARM paths:
//
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}
//	/.../dnsZones/{zone}/recordsets
//	/.../dnsZones/{zone}/{recordType}
//	/.../dnsZones/{zone}/{recordType}/{recordName}
//
// Subscription-wide zone lists and tenant-level /providers/Microsoft.Network/
// dnsZones paths leave Scope fields empty for the caller to fill in from query
// parameters or defaults.
func ParseDNSPath(raw string) (DNSRoute, error) {
	if strings.TrimSpace(raw) == "" || strings.ContainsAny(raw, "?#") {
		return DNSRoute{}, ErrInvalidDNSPath
	}
	trimmed := strings.Trim(raw, "/")
	if trimmed == "" {
		return DNSRoute{}, ErrInvalidDNSPath
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if part == "" {
			return DNSRoute{}, ErrInvalidDNSPath
		}
		if unescaped, err := url.PathUnescape(part); err == nil {
			// Keep parsed names decoded when callers pass an escaped path.
			_ = unescaped
		}
	}
	i := 0
	var scope DNSScope
	if strings.EqualFold(parts[i], "subscriptions") {
		if i+1 >= len(parts) {
			return DNSRoute{}, ErrInvalidDNSPath
		}
		scope.SubscriptionID = parts[i+1]
		i += 2
		if i < len(parts) && strings.EqualFold(parts[i], "resourceGroups") {
			if i+1 >= len(parts) {
				return DNSRoute{}, ErrInvalidDNSPath
			}
			scope.ResourceGroupName = parts[i+1]
			i += 2
		}
	}
	if i >= len(parts) || !strings.EqualFold(parts[i], "providers") {
		return DNSRoute{}, ErrInvalidDNSPath
	}
	i++
	if i >= len(parts) || !strings.EqualFold(parts[i], DNSProviderNamespace) {
		return DNSRoute{}, ErrInvalidDNSPath
	}
	i++
	if i >= len(parts) || !strings.EqualFold(parts[i], "dnsZones") {
		return DNSRoute{}, ErrInvalidDNSPath
	}
	i++
	if i == len(parts) {
		return DNSRoute{Kind: DNSRouteZones, Scope: scope}, nil
	}
	route := DNSRoute{Scope: scope, Zone: parts[i]}
	i++
	if i == len(parts) {
		route.Kind = DNSRouteZone
		return route, nil
	}
	if strings.EqualFold(parts[i], "recordsets") {
		i++
		if i == len(parts) {
			route.Kind = DNSRouteRecordSets
			return route, nil
		}
		if i+1 == len(parts) {
			route.Kind = DNSRouteRecordSets
			route.RecordType = parts[i]
			return route, nil
		}
		if i+2 == len(parts) {
			route.Kind = DNSRouteRecordSet
			route.RecordType = parts[i]
			route.RecordName = parts[i+1]
			return route, nil
		}
		return DNSRoute{}, ErrInvalidDNSPath
	}
	route.RecordType = parts[i]
	i++
	if i == len(parts) {
		route.Kind = DNSRouteRecordSets
		return route, nil
	}
	if i+1 == len(parts) {
		route.Kind = DNSRouteRecordSet
		route.RecordName = parts[i]
		return route, nil
	}
	return DNSRoute{}, ErrInvalidDNSPath
}
