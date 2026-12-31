package keyvault

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// TestPlatformLegacyEntryNamesAllowedButAzureValidationKept verifies the
// repository accepts legacy /vault/sets entry names only on platform vaults
// and keeps strict Azure names for resource/internal vaults.
func TestPlatformLegacyEntryNamesAllowedButAzureValidationKept(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant = "t1"

	set, err := repo.CreateVaultSet(ctx, tenant, "owner", "legacy-platform", map[string]string{
		"api_key":       "legacy-v1",
		"client_secret": "client-v1",
		"db.password":   "db-v1",
	})
	if err != nil {
		t.Fatalf("create platform vault: %v", err)
	}
	got, err := repo.GetSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "api_key", "")
	if err != nil || got.Value != "legacy-v1" {
		t.Fatalf("get legacy platform secret=%+v err=%v", got, err)
	}
	v2 := "legacy-v2"
	updated, err := repo.PutSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "api_key", SecretSetParameters{Value: &v2})
	if err != nil || updated.Value != v2 {
		t.Fatalf("rotate legacy platform secret=%+v err=%v", updated, err)
	}
	versions, err := repo.ListSecretVersions(ctx, tenant, set.UID, set.Name, "https://vault.test", "api_key")
	if err != nil || len(versions) != 2 {
		t.Fatalf("legacy versions=%d err=%v", len(versions), err)
	}
	if _, err := repo.DeleteSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "api_key", ""); err != nil {
		t.Fatalf("delete legacy platform secret: %v", err)
	}
	if _, err := repo.GetSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "api_key", ""); err == nil {
		t.Fatalf("deleted legacy platform secret still readable")
	} else {
		var ke *Error
		if !errors.As(err, &ke) || ke.Code != ErrorCodeSecretNotFound {
			t.Fatalf("deleted legacy secret err=%v want SecretNotFound", err)
		}
	}
	if _, err := repo.PutSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "new_entry", SecretSetParameters{Value: &v2}); err != nil {
		t.Fatalf("new legacy platform entry should be allowed: %v", err)
	}
	if _, err := repo.PutSecretVersion(ctx, tenant, set.UID, set.Name, "https://vault.test", "bad\nname", SecretSetParameters{Value: &v2}); err == nil {
		t.Fatalf("control characters must stay rejected on platform vaults")
	} else {
		var ke *Error
		if !errors.As(err, &ke) || ke.Code != ErrorCodeBadParameter || ke.Status != http.StatusBadRequest {
			t.Fatalf("invalid platform name err=%v", err)
		}
	}

	createKeyVaultResource(t, st, "t2", "vault-res", "orders")
	if _, err := repo.PutSecretVersion(ctx, "t2", "vault-res", "orders", "https://vault.test", "api_key", SecretSetParameters{Value: &v2}); err == nil {
		t.Fatalf("resource vault must reject non-Azure secret name")
	} else {
		var ke *Error
		if !errors.As(err, &ke) || ke.Code != ErrorCodeBadParameter || ke.Status != http.StatusBadRequest {
			t.Fatalf("resource invalid name err=%v", err)
		}
	}
	if _, err := repo.PutSecretVersion(ctx, "t2", "vault-res", "orders", "https://vault.test", "api-key", SecretSetParameters{Value: &v2}); err != nil {
		t.Fatalf("resource vault should accept valid Azure name: %v", err)
	}
}
