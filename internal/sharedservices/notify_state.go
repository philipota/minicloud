package sharedservices

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

const sharedNotifyStatePath = "secret://shared-services/"

// NotifyStateServices lists the shared notification services that keep
// per-principal encrypted account state (local password and token metadata).
var NotifyStateServices = []string{ServiceGotify, ServiceNtfy}

// IsNotifyStateService reports whether serviceID stores per-principal
// encrypted notification account state.
func IsNotifyStateService(serviceID string) bool {
	switch strings.TrimSpace(serviceID) {
	case ServiceGotify, ServiceNtfy:
		return true
	default:
		return false
	}
}

// NotifyAccountStateRef returns the stable encrypted-secret reference used for
// a principal's notification account state.
func NotifyAccountStateRef(service, tenantUID, principalUID string) string {
	return sharedNotifyStatePath + url.PathEscape(service) + "/accounts/" + url.PathEscape(tenantUID) + "/" + url.PathEscape(principalUID)
}

// SecretDeleter is the narrow secret-cleanup seam used to remove per-user
// encrypted state. *secrets.Service satisfies it in production.
type SecretDeleter interface {
	Delete(ctx context.Context, tenantUID, ref string) error
}

// DeleteNotifyAccountState idempotently removes the encrypted Gotify and ntfy
// account state for one principal. Missing records are ignored by the deleter;
// errors are joined so both services are attempted.
func DeleteNotifyAccountState(ctx context.Context, deleter SecretDeleter, tenantUID, principalUID string) error {
	tenantUID = strings.TrimSpace(tenantUID)
	principalUID = strings.TrimSpace(principalUID)
	if tenantUID == "" || principalUID == "" {
		return nil
	}
	if deleter == nil {
		return errors.New("sharedservices: nettoyage des secrets de notification indisponible")
	}
	var errs []error
	for _, serviceID := range NotifyStateServices {
		if err := deleter.Delete(ctx, tenantUID, NotifyAccountStateRef(serviceID, tenantUID, principalUID)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
