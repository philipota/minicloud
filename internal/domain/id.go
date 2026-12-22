package domain

import (
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

type ScopeType string

const (
	ScopeTenant        ScopeType = "tenant"
	ScopeProject       ScopeType = "project"
	ScopeResourceGroup ScopeType = "resource_group"
	ScopeResource      ScopeType = "resource"
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
var groupNameRE = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._ @-]{0,127}$`)

func ValidName(s string) bool {
	return nameRE.MatchString(s) && !strings.HasSuffix(s, "-")
}

func ValidGroupName(s string) bool {
	return strings.TrimSpace(s) == s && groupNameRE.MatchString(s)
}

func ValidateScope(scopeType ScopeType, uid string) error {
	if strings.TrimSpace(uid) == "" {
		return errors.New("scope uid required")
	}
	switch scopeType {
	case ScopeTenant, ScopeProject, ScopeResourceGroup, ScopeResource:
		return nil
	default:
		return errors.New("unknown scope type")
	}
}

// NewUID returns a pure UUIDv7 (RFC 9562) identifier with no prefix.
func NewUID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func CanonicalResourceID(tenant, project, group, provider, typ, name string) string {
	return strings.Join([]string{tenant, project, group, provider, typ, name}, "/")
}
