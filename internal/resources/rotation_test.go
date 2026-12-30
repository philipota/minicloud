package resources

import (
	"context"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

// rotationProvider is a provider whose rotate-secret action returns the reserved
// rotation metadata keys, letting the test drive the action-layer restart
// coordination without a real runtime.
type rotationProvider struct {
	restart    bool
	secretName string
}

func (p *rotationProvider) PlanUpdate(cur, des domain.Resource) (UpdateDecision, error) {
	return UpdateDecision{InPlace: true}, nil
}
func (p *rotationProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{}, map[string]string{"password": "secret://orders/password"}, nil
}
func (p *rotationProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	out := map[string]any{}
	if action == "rotate-secret" && p.restart {
		out[RotationRestartKey] = true
		out[RotationSecretKey] = p.secretName
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, out, map[string]string{"password": "secret://orders/password"}, nil
}

type confirmCall struct{ uid, name, version string }

func createRotationResource(t *testing.T, ctx context.Context, svc *Service, st *store.Store) domain.Resource {
	t.Helper()
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem-rot-create")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetResource(ctx, r.UID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestRotateSecretActionDrivesRotationConfirm verifies the action layer invokes
// the rotation-confirmation callback exactly once (with the operation UID as the
// dedup token) and strips the reserved rotation metadata before persisting.
func TestRotateSecretActionDrivesRotationConfirm(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	svc.RegisterProvider("db", "postgresql", &rotationProvider{restart: true, secretName: "password"})
	var calls []confirmCall
	svc.SetRotationConfirm(func(_ context.Context, uid, name, version string) error {
		calls = append(calls, confirmCall{uid, name, version})
		return nil
	})
	got := createRotationResource(t, ctx, svc, st)

	op, err := svc.ActionWithParams(ctx, "u1", got, "rotate-secret", map[string]any{"name": "password"}, "idem-rot-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("confirm calls=%v want 1", calls)
	}
	if calls[0].uid != got.UID || calls[0].name != "password" || calls[0].version != op.UID {
		t.Fatalf("confirm call=%+v op=%q", calls[0], op.UID)
	}
	persisted, _ := st.GetResource(ctx, got.UID)
	if _, ok := persisted.Outputs[RotationRestartKey]; ok {
		t.Fatalf("rotationRestart persisted into outputs: %+v", persisted.Outputs)
	}
	if _, ok := persisted.Outputs[RotationSecretKey]; ok {
		t.Fatalf("rotationSecret persisted into outputs: %+v", persisted.Outputs)
	}

	// A retry with the same idempotency key returns the existing operation and
	// must not confirm (and thus not restart) a second time.
	if _, err := svc.ActionWithParams(ctx, "u1", got, "rotate-secret", map[string]any{"name": "password"}, "idem-rot-1"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("confirm calls after retry=%v want 1", calls)
	}
}

// TestRotateSecretFileReloadDoesNotConfirm verifies a file-reload rotation (no
// restart marker) does not invoke the restart confirmation callback.
func TestRotateSecretFileReloadDoesNotConfirm(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	svc.RegisterProvider("db", "postgresql", &rotationProvider{restart: false})
	calls := 0
	svc.SetRotationConfirm(func(context.Context, string, string, string) error {
		calls++
		return nil
	})
	got := createRotationResource(t, ctx, svc, st)
	if _, err := svc.ActionWithParams(ctx, "u1", got, "rotate-secret", map[string]any{"name": "cert"}, "idem-rot-file"); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("confirm calls=%d want 0 (file-reload)", calls)
	}
}
