package server

import (
	"errors"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/vault"
)

// sanitizePublicError returns a safe, client-facing message for err. It never
// interpolates request bodies, parameters or secret values: only a small set of
// known sentinel errors keep a canonical message, and any other error collapses
// to a generic message so no internal detail can leak into a public response.
func sanitizePublicError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, vault.ErrInvalid):
		return "données de coffre invalides"
	case errors.Is(err, vault.ErrAuthentication):
		return "authentification du coffre échouée"
	case errors.Is(err, credentials.ErrInvalidRequest):
		return "demande de credential invalide"
	case errors.Is(err, credentials.ErrInvalidTTL):
		return "durée de vie de credential invalide"
	case errors.Is(err, credentials.ErrInvalidCredential):
		return "credential invalide"
	case errors.Is(err, sharedservices.ErrQuotaExceeded):
		return "quota dépassé"
	case errors.Is(err, sharedservices.ErrNotFound), errors.Is(err, store.ErrNotFound):
		return "introuvable"
	default:
		return "requête invalide"
	}
}
