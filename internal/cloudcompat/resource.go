package cloudcompat

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrInvalidResourceID is returned when an resource-management resource or collection
// path cannot be parsed or constructed.
var ErrInvalidResourceID = errors.New("cloudcompat: invalid resource ID")

// ResourceSegment is one (type, name) pair in an resource-management resource path.
type ResourceSegment struct {
	Type string
	Name string
}

// ResourceID is a parsed or constructed resource-management resource identifier:
//
//	/subscriptions/{subscription}/resourceGroups/{resourceGroup}/providers/{namespace}/{type}/{name}
//
// Child resources append additional /{type}/{name} pairs. Tenant-level
// (/providers/...) and subscription-level (/subscriptions/{sub}/providers/...)
// resource IDs are also accepted by ParseResourceID.
type ResourceID struct {
	SubscriptionID    string
	ResourceGroup     string
	ProviderNamespace string
	Segments          []ResourceSegment
}

// NewResourceID constructs a resource ID under a subscription and resource
// group. resourceType and resourceName may contain one or more slash-separated
// pairs ("vaults/secrets", "kv1/secret1") as long as the segment counts match.
func NewResourceID(subscriptionID, resourceGroup, namespace, resourceType, resourceName string) (ResourceID, error) {
	if err := validateSegment("subscription", subscriptionID); err != nil {
		return ResourceID{}, err
	}
	if err := validateSegment("resourceGroup", resourceGroup); err != nil {
		return ResourceID{}, err
	}
	segments, err := parseTypeNamePairs(resourceType, resourceName)
	if err != nil {
		return ResourceID{}, err
	}
	id := ResourceID{
		SubscriptionID:    subscriptionID,
		ResourceGroup:     resourceGroup,
		ProviderNamespace: namespace,
		Segments:          segments,
	}
	if err := id.Validate(); err != nil {
		return ResourceID{}, err
	}
	return id, nil
}

// BuildResourceID returns the canonical string form of a resource ID.
func BuildResourceID(subscriptionID, resourceGroup, namespace, resourceType, resourceName string) (string, error) {
	id, err := NewResourceID(subscriptionID, resourceGroup, namespace, resourceType, resourceName)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// NewChildResourceID appends a child resource segment to parent.
func NewChildResourceID(parent ResourceID, resourceType, resourceName string) (ResourceID, error) {
	if err := parent.Validate(); err != nil {
		return ResourceID{}, err
	}
	if parent.ProviderNamespace == "" {
		return ResourceID{}, fmt.Errorf("%w: parent has no provider namespace", ErrInvalidResourceID)
	}
	child, err := appendSegment(parent, resourceType, resourceName)
	if err != nil {
		return ResourceID{}, err
	}
	return child, nil
}

func appendSegment(parent ResourceID, resourceType, resourceName string) (ResourceID, error) {
	if err := validateResourceTypeSegment(resourceType); err != nil {
		return ResourceID{}, err
	}
	if err := validateSegment("resource name", resourceName); err != nil {
		return ResourceID{}, err
	}
	out := parent
	out.Segments = append(append([]ResourceSegment(nil), parent.Segments...), ResourceSegment{Type: resourceType, Name: resourceName})
	return out, nil
}

// Child returns a copy of id with a child resource segment appended.
func (id ResourceID) Child(resourceType, resourceName string) (ResourceID, error) {
	return NewChildResourceID(id, resourceType, resourceName)
}

// Validate verifies that the ID has well-formed components and segment counts.
func (id ResourceID) Validate() error {
	if id.SubscriptionID == "" && id.ResourceGroup != "" {
		return fmt.Errorf("%w: resourceGroup requires a subscription", ErrInvalidResourceID)
	}
	if id.SubscriptionID != "" {
		if err := validateSegment("subscription", id.SubscriptionID); err != nil {
			return err
		}
	}
	if id.ResourceGroup != "" {
		if err := validateSegment("resourceGroup", id.ResourceGroup); err != nil {
			return err
		}
	}
	if id.ProviderNamespace == "" {
		if len(id.Segments) > 0 {
			return fmt.Errorf("%w: resource segments require a provider namespace", ErrInvalidResourceID)
		}
		return nil
	}
	if err := validateProviderNamespace(id.ProviderNamespace); err != nil {
		return err
	}
	if len(id.Segments) == 0 {
		return fmt.Errorf("%w: resource type and name are required", ErrInvalidResourceID)
	}
	for _, seg := range id.Segments {
		if err := validateResourceTypeSegment(seg.Type); err != nil {
			return err
		}
		if err := validateSegment("resource name", seg.Name); err != nil {
			return err
		}
	}
	return nil
}

// IsChild reports whether the resource has at least one child segment below
// the top-level resource type.
func (id ResourceID) IsChild() bool { return len(id.Segments) > 1 }

// Type returns the full resource type including the provider namespace,
// for example Microsoft.KeyVault/vaults/secrets.
func (id ResourceID) Type() string {
	if id.ProviderNamespace == "" {
		return ""
	}
	parts := []string{id.ProviderNamespace}
	for _, seg := range id.Segments {
		parts = append(parts, seg.Type)
	}
	return strings.Join(parts, "/")
}

// RelativeType returns the resource type without the provider namespace.
func (id ResourceID) RelativeType() string {
	parts := make([]string, 0, len(id.Segments))
	for _, seg := range id.Segments {
		parts = append(parts, seg.Type)
	}
	return strings.Join(parts, "/")
}

// LeafType returns the last resource type segment.
func (id ResourceID) LeafType() string {
	if len(id.Segments) == 0 {
		return ""
	}
	return id.Segments[len(id.Segments)-1].Type
}

// Name returns the leaf resource name.
func (id ResourceID) Name() string {
	if len(id.Segments) == 0 {
		return ""
	}
	return id.Segments[len(id.Segments)-1].Name
}

// NamePath returns all resource names joined with "/", as used by resource child
// resource names.
func (id ResourceID) NamePath() string {
	parts := make([]string, 0, len(id.Segments))
	for _, seg := range id.Segments {
		parts = append(parts, seg.Name)
	}
	return strings.Join(parts, "/")
}

// Types returns all relative type segments.
func (id ResourceID) Types() []string {
	out := make([]string, 0, len(id.Segments))
	for _, seg := range id.Segments {
		out = append(out, seg.Type)
	}
	return out
}

// Names returns all resource name segments.
func (id ResourceID) Names() []string {
	out := make([]string, 0, len(id.Segments))
	for _, seg := range id.Segments {
		out = append(out, seg.Name)
	}
	return out
}

// Parent returns the immediate parent resource ID. The parent of a top-level
// resource is not itself a resource ID, so ok is false.
func (id ResourceID) Parent() (ResourceID, bool) {
	if len(id.Segments) <= 1 {
		return ResourceID{}, false
	}
	out := id
	out.Segments = append([]ResourceSegment(nil), id.Segments[:len(id.Segments)-1]...)
	return out, true
}

// ScopePath returns the subscription/resource-group scope path for this ID.
func (id ResourceID) ScopePath() string {
	if id.SubscriptionID == "" {
		return "/"
	}
	if id.ResourceGroup == "" {
		return "/subscriptions/" + escapeSegment(id.SubscriptionID)
	}
	return "/subscriptions/" + escapeSegment(id.SubscriptionID) + "/resourceGroups/" + escapeSegment(id.ResourceGroup)
}

// CollectionPath returns the resource collection URL for the resource's list
// operation. For a child resource it lists siblings under its parent:
//
//	/subscriptions/s/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/kv/secrets
func (id ResourceID) CollectionPath() string {
	if id.ProviderNamespace == "" || len(id.Segments) == 0 {
		return id.String()
	}
	var b strings.Builder
	if id.SubscriptionID != "" {
		b.WriteString("/subscriptions/")
		b.WriteString(escapeSegment(id.SubscriptionID))
		if id.ResourceGroup != "" {
			b.WriteString("/resourceGroups/")
			b.WriteString(escapeSegment(id.ResourceGroup))
		}
	}
	b.WriteString("/providers/")
	b.WriteString(escapeSegment(id.ProviderNamespace))
	for i, seg := range id.Segments {
		b.WriteString("/")
		b.WriteString(escapeSegment(seg.Type))
		if i < len(id.Segments)-1 {
			b.WriteString("/")
			b.WriteString(escapeSegment(seg.Name))
		}
	}
	return b.String()
}

// ListPath is an alias for CollectionPath.
func (id ResourceID) ListPath() string { return id.CollectionPath() }

// String returns the canonical resource-management path with segments percent-encoded.
func (id ResourceID) String() string {
	if id.SubscriptionID == "" && id.ResourceGroup == "" && id.ProviderNamespace == "" {
		return "/"
	}
	var b strings.Builder
	if id.SubscriptionID != "" {
		b.WriteString("/subscriptions/")
		b.WriteString(escapeSegment(id.SubscriptionID))
		if id.ResourceGroup != "" {
			b.WriteString("/resourceGroups/")
			b.WriteString(escapeSegment(id.ResourceGroup))
		}
	}
	if id.ProviderNamespace != "" {
		b.WriteString("/providers/")
		b.WriteString(escapeSegment(id.ProviderNamespace))
		for _, seg := range id.Segments {
			b.WriteString("/")
			b.WriteString(escapeSegment(seg.Type))
			b.WriteString("/")
			b.WriteString(escapeSegment(seg.Name))
		}
	}
	return b.String()
}

// ParseResourceID parses an resource-management resource ID. Keywords
// (subscriptions/resourceGroups/providers) are matched case-insensitively and
// output is canonicalized by String. Scope-only subscription and resource
// group paths are accepted with an empty provider namespace.
func ParseResourceID(raw string) (ResourceID, error) {
	parts, err := splitARMPath(raw)
	if err != nil {
		return ResourceID{}, err
	}
	var id ResourceID
	i := 0
	if i+1 < len(parts) && strings.EqualFold(parts[i], "subscriptions") {
		sub, err := validateAndDecode("subscription", parts[i+1])
		if err != nil {
			return ResourceID{}, err
		}
		id.SubscriptionID = sub
		i += 2
		if i < len(parts) && strings.EqualFold(parts[i], "resourceGroups") {
			if i+1 >= len(parts) {
				return ResourceID{}, fmt.Errorf("%w: resourceGroups requires a name", ErrInvalidResourceID)
			}
			rg, err := validateAndDecode("resourceGroup", parts[i+1])
			if err != nil {
				return ResourceID{}, err
			}
			id.ResourceGroup = rg
			i += 2
		}
	}
	if i >= len(parts) {
		if id.SubscriptionID == "" {
			return ResourceID{}, fmt.Errorf("%w: empty path", ErrInvalidResourceID)
		}
		return id, nil
	}
	if !strings.EqualFold(parts[i], "providers") {
		return ResourceID{}, fmt.Errorf("%w: expected providers, got %q", ErrInvalidResourceID, parts[i])
	}
	i++
	if i >= len(parts) {
		return ResourceID{}, fmt.Errorf("%w: provider namespace is required", ErrInvalidResourceID)
	}
	ns, err := validateAndDecodeProvider(parts[i])
	if err != nil {
		return ResourceID{}, err
	}
	id.ProviderNamespace = ns
	i++
	rest := parts[i:]
	if len(rest) == 0 {
		return ResourceID{}, fmt.Errorf("%w: resource type and name are required", ErrInvalidResourceID)
	}
	if len(rest)%2 != 0 {
		return ResourceID{}, fmt.Errorf("%w: resource path must contain type/name pairs", ErrInvalidResourceID)
	}
	for j := 0; j < len(rest); j += 2 {
		typ, err := validateAndDecodeResourceType(rest[j])
		if err != nil {
			return ResourceID{}, err
		}
		name, err := validateAndDecode("resource name", rest[j+1])
		if err != nil {
			return ResourceID{}, err
		}
		id.Segments = append(id.Segments, ResourceSegment{Type: typ, Name: name})
	}
	if err := id.Validate(); err != nil {
		return ResourceID{}, err
	}
	return id, nil
}

// MustParseResourceID parses raw and panics on error. It is intended for
// static IDs and tests.
func MustParseResourceID(raw string) ResourceID {
	id, err := ParseResourceID(raw)
	if err != nil {
		panic(err)
	}
	return id
}

// ResourceCollection is a parsed resource-management collection/list path:
//
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}
//	/subscriptions/{sub}/resourceGroups/{rg}/providers/{namespace}/{type}/{name}/{childType}
type ResourceCollection struct {
	SubscriptionID    string
	ResourceGroup     string
	ProviderNamespace string
	ParentSegments    []ResourceSegment
	ResourceType      string
}

// ParseCollectionPath parses a list/collection path. The final segment is the
// resource type being listed; preceding type/name pairs identify the parent
// resource when listing sub-resources.
func ParseCollectionPath(raw string) (ResourceCollection, error) {
	parts, err := splitARMPath(raw)
	if err != nil {
		return ResourceCollection{}, err
	}
	var out ResourceCollection
	i := 0
	if i+1 < len(parts) && strings.EqualFold(parts[i], "subscriptions") {
		sub, err := validateAndDecode("subscription", parts[i+1])
		if err != nil {
			return ResourceCollection{}, err
		}
		out.SubscriptionID = sub
		i += 2
		if i < len(parts) && strings.EqualFold(parts[i], "resourceGroups") {
			if i+1 >= len(parts) {
				return ResourceCollection{}, fmt.Errorf("%w: resourceGroups requires a name", ErrInvalidResourceID)
			}
			rg, err := validateAndDecode("resourceGroup", parts[i+1])
			if err != nil {
				return ResourceCollection{}, err
			}
			out.ResourceGroup = rg
			i += 2
		}
	}
	if i >= len(parts) || !strings.EqualFold(parts[i], "providers") {
		return ResourceCollection{}, fmt.Errorf("%w: expected providers", ErrInvalidResourceID)
	}
	i++
	if i >= len(parts) {
		return ResourceCollection{}, fmt.Errorf("%w: provider namespace is required", ErrInvalidResourceID)
	}
	ns, err := validateAndDecodeProvider(parts[i])
	if err != nil {
		return ResourceCollection{}, err
	}
	out.ProviderNamespace = ns
	i++
	rest := parts[i:]
	if len(rest) == 0 || len(rest)%2 == 0 {
		return ResourceCollection{}, fmt.Errorf("%w: collection path must end with a resource type", ErrInvalidResourceID)
	}
	finalType, err := validateAndDecodeResourceType(rest[len(rest)-1])
	if err != nil {
		return ResourceCollection{}, err
	}
	for j := 0; j < len(rest)-1; j += 2 {
		typ, err := validateAndDecodeResourceType(rest[j])
		if err != nil {
			return ResourceCollection{}, err
		}
		name, err := validateAndDecode("resource name", rest[j+1])
		if err != nil {
			return ResourceCollection{}, err
		}
		out.ParentSegments = append(out.ParentSegments, ResourceSegment{Type: typ, Name: name})
	}
	out.ResourceType = finalType
	return out, nil
}

// ParentResourceID returns the parent resource ID when the collection lists
// sub-resources, or false for a top-level resource collection.
func (c ResourceCollection) ParentResourceID() (ResourceID, bool) {
	if len(c.ParentSegments) == 0 {
		return ResourceID{}, false
	}
	return ResourceID{
		SubscriptionID:    c.SubscriptionID,
		ResourceGroup:     c.ResourceGroup,
		ProviderNamespace: c.ProviderNamespace,
		Segments:          append([]ResourceSegment(nil), c.ParentSegments...),
	}, true
}

// String returns the canonical collection path.
func (c ResourceCollection) String() string {
	var b strings.Builder
	if c.SubscriptionID != "" {
		b.WriteString("/subscriptions/")
		b.WriteString(escapeSegment(c.SubscriptionID))
		if c.ResourceGroup != "" {
			b.WriteString("/resourceGroups/")
			b.WriteString(escapeSegment(c.ResourceGroup))
		}
	}
	b.WriteString("/providers/")
	b.WriteString(escapeSegment(c.ProviderNamespace))
	for _, seg := range c.ParentSegments {
		b.WriteString("/")
		b.WriteString(escapeSegment(seg.Type))
		b.WriteString("/")
		b.WriteString(escapeSegment(seg.Name))
	}
	b.WriteString("/")
	b.WriteString(escapeSegment(c.ResourceType))
	return b.String()
}

func splitARMPath(raw string) ([]string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("%w: empty", ErrInvalidResourceID)
	}
	if !strings.HasPrefix(s, "/") {
		return nil, fmt.Errorf("%w: must start with /", ErrInvalidResourceID)
	}
	if strings.ContainsAny(s, "?#") {
		return nil, fmt.Errorf("%w: query and fragment are not allowed", ErrInvalidResourceID)
	}
	if strings.Contains(s, "//") {
		return nil, fmt.Errorf("%w: empty path segment", ErrInvalidResourceID)
	}
	trimmed := strings.TrimPrefix(s, "/")
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty path", ErrInvalidResourceID)
	}
	if strings.HasSuffix(trimmed, "/") {
		return nil, fmt.Errorf("%w: trailing slash", ErrInvalidResourceID)
	}
	parts := strings.Split(trimmed, "/")
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("%w: empty path segment", ErrInvalidResourceID)
		}
	}
	return parts, nil
}

func validateAndDecode(kind, raw string) (string, error) {
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return "", fmt.Errorf("%w: invalid escape in %s", ErrInvalidResourceID, kind)
	}
	if err := validateSegment(kind, decoded); err != nil {
		return "", err
	}
	return decoded, nil
}

func validateAndDecodeProvider(raw string) (string, error) {
	ns, err := validateAndDecode("provider namespace", raw)
	if err != nil {
		return "", err
	}
	if err := validateProviderNamespace(ns); err != nil {
		return "", err
	}
	return ns, nil
}

func validateAndDecodeResourceType(raw string) (string, error) {
	typ, err := validateAndDecode("resource type", raw)
	if err != nil {
		return "", err
	}
	if err := validateResourceTypeSegment(typ); err != nil {
		return "", err
	}
	return typ, nil
}

func validateProviderNamespace(ns string) error {
	if err := validateSegment("provider namespace", ns); err != nil {
		return err
	}
	if strings.Contains(ns, "/") {
		return fmt.Errorf("%w: provider namespace must not contain /", ErrInvalidResourceID)
	}
	return nil
}

func validateResourceTypeSegment(typ string) error {
	if err := validateSegment("resource type", typ); err != nil {
		return err
	}
	if strings.Contains(typ, "/") {
		return fmt.Errorf("%w: resource type segment must not contain /", ErrInvalidResourceID)
	}
	return nil
}

func validateSegment(kind, value string) error {
	if value == "" {
		return fmt.Errorf("%w: %s is required", ErrInvalidResourceID, kind)
	}
	if value == "." || value == ".." {
		return fmt.Errorf("%w: invalid %s %q", ErrInvalidResourceID, kind, value)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '/' || r == '\\' || r == '?' || r == '#' {
			return fmt.Errorf("%w: invalid character in %s %q", ErrInvalidResourceID, kind, value)
		}
	}
	return nil
}

func parseTypeNamePairs(resourceType, resourceName string) ([]ResourceSegment, error) {
	types := strings.Split(resourceType, "/")
	names := strings.Split(resourceName, "/")
	if len(types) != len(names) || len(types) == 0 {
		return nil, fmt.Errorf("%w: resource type and name segment counts differ", ErrInvalidResourceID)
	}
	out := make([]ResourceSegment, 0, len(types))
	for i := range types {
		if err := validateResourceTypeSegment(types[i]); err != nil {
			return nil, err
		}
		if err := validateSegment("resource name", names[i]); err != nil {
			return nil, err
		}
		out = append(out, ResourceSegment{Type: types[i], Name: names[i]})
	}
	return out, nil
}

func escapeSegment(s string) string {
	return url.PathEscape(s)
}
