package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResourceJSONContract(t *testing.T) {
	r := Resource{
		UID: "res_1", ID: "acme/prod/data/db/postgresql/orders", Name: "orders",
		Provider: "db", Type: "postgresql", APIVersion: "v1",
		Tenant: "acme", Project: "prod", ResourceGroup: "data", Location: "local", Plan: "small",
		Spec:       json.RawMessage(`{"storageGb":10}`),
		SecretRefs: map[string]string{"password": "secret://orders/password"},
		CreatedAt:  time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC(),
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"uid":"res_1"`, `"apiVersion":"v1"`, `"secretRefs"`, `"spec":{"storageGb":10}`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
	if strings.Contains(s, `"Secrets"`) {
		t.Fatalf("unexpected Secrets field: %s", s)
	}
}
