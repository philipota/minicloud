// Package chatjid derives canonical MiniCloud Chat XMPP identifiers from the
// opaque external account identifier stored by the control plane.
//
// The control plane persists an opaque, tenant-isolated external ID such as
// "t1:alice@chat.minicloud". That value is not a valid XMPP JID: it contains a
// tenant prefix and a legacy pseudo-domain. This package keeps the external ID
// opaque and maps it deterministically to a canonical, nodeprep-safe localpart
// under the configured XMPP domain (for example
// "alice-<tenant-hash>@chat.minicloud.ar-philipot.fr").
package chatjid

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// DefaultDomain is the public XMPP domain used by MiniCloud Chat when no
// explicit domain is configured.
const DefaultDomain = "chat.minicloud.ar-philipot.fr"

// NormalizeDomain validates and canonicalises an XMPP domain name.
func NormalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	domain = strings.TrimSuffix(domain, ".")
	if domain == "" {
		return "", errors.New("chatjid: domaine XMPP requis")
	}
	if len(domain) > 253 {
		return "", errors.New("chatjid: domaine XMPP invalide")
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", errors.New("chatjid: domaine XMPP invalide")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", errors.New("chatjid: domaine XMPP invalide")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("chatjid: domaine XMPP invalide")
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return "", errors.New("chatjid: domaine XMPP invalide")
			}
		}
	}
	return domain, nil
}

// SplitExternalID parses the opaque external identifier into its tenant and
// subject components. The historical "@chat.minicloud" pseudo-domain suffix is
// discarded so it can never leak into the canonical JID.
func SplitExternalID(externalID string) (tenant, subject string, err error) {
	raw := strings.TrimSpace(externalID)
	if raw == "" || len(raw) > 512 {
		return "", "", errors.New("chatjid: identifiant externe invalide")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", "", errors.New("chatjid: identifiant externe invalide")
		}
	}
	base := raw
	if at := strings.LastIndex(base, "@"); at > 0 {
		suffix := strings.ToLower(base[at+1:])
		if suffix == "chat.minicloud" || strings.HasPrefix(suffix, "chat.") {
			base = base[:at]
		}
	}
	if colon := strings.IndexByte(base, ':'); colon >= 0 {
		tenant = strings.TrimSpace(base[:colon])
		subject = strings.TrimSpace(base[colon+1:])
	} else {
		subject = strings.TrimSpace(base)
	}
	if subject == "" {
		subject = base
	}
	if subject == "" {
		return "", "", errors.New("chatjid: identifiant externe invalide")
	}
	if tenant != "" && !safeComponent(tenant, 256) {
		return "", "", errors.New("chatjid: identifiant externe invalide")
	}
	return tenant, subject, nil
}

func safeComponent(value string, max int) bool {
	if value == "" || len(value) > max {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func sanitizeLocalpart(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_'
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-._")
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-._")
	}
	if out == "" {
		return "user"
	}
	return out
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:6])
}

// CanonicalLocalpart maps an opaque external identifier to a stable, safe and
// tenant-isolated XMPP localpart. The suffix hashes both the tenant and the
// complete subject so distinct principals whose sanitized localparts collide
// (for example "a+b" and "a-b") still map to distinct JIDs.
func CanonicalLocalpart(externalID string) (string, error) {
	tenant, subject, err := SplitExternalID(externalID)
	if err != nil {
		return "", err
	}
	tokenSource := tenant + "\x00" + subject
	local := sanitizeLocalpart(subject) + "-" + shortHash(tokenSource)
	if len(local) > 63 {
		local = local[:63]
	}
	return local, nil
}

// CanonicalJID returns the canonical localpart@domain JID for an opaque
// external identifier.
func CanonicalJID(externalID, domain string) (string, error) {
	if strings.TrimSpace(domain) == "" {
		domain = DefaultDomain
	}
	normalized, err := NormalizeDomain(domain)
	if err != nil {
		return "", err
	}
	local, err := CanonicalLocalpart(externalID)
	if err != nil {
		return "", err
	}
	return local + "@" + normalized, nil
}
