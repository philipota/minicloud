package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
)

type blockingAsyncProvider struct {
	started chan struct{}
	release chan struct{}
	applies atomic.Int32
}

func (p *blockingAsyncProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *blockingAsyncProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	p.applies.Add(1)
	select {
	case p.started <- struct{}{}:
	default:
	}
	select {
	case <-p.release:
	case <-ctx.Done():
		return domain.ResourceStatus{}, nil, nil, ctx.Err()
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, nil, nil, nil
}

type failingAsyncProvider struct {
	applies atomic.Int32
}

func (p *failingAsyncProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *failingAsyncProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	p.applies.Add(1)
	return domain.ResourceStatus{}, nil, nil, errors.New("provider boom")
}

func createOperationResource(t *testing.T, e *testEnv) (string, string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != http.StatusCreated {
		t.Fatalf("project create=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != http.StatusCreated {
		t.Fatalf("group create=%d %v", st, body)
	}
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil)
	if st != http.StatusAccepted {
		t.Fatalf("resource put=%d %v", st, body)
	}
	opID := body["operation"].(map[string]any)["uid"].(string)
	return base, opID
}

func TestOperationRunAsyncNonBlockingAndIdempotent(t *testing.T) {
	e := newEnv(t)
	p := &blockingAsyncProvider{started: make(chan struct{}, 1), release: make(chan struct{})}
	e.srv.deps.Resources.RegisterProvider("db", "postgresql", p)
	_, opID := createOperationResource(t, e)

	released := false
	release := func() {
		if !released {
			released = true
			close(p.release)
		}
	}
	defer release()

	start := time.Now()
	st, body, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil)
	if st != http.StatusAccepted || body["uid"] != opID {
		t.Fatalf("run=%d %v", st, body)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("POST run a bloqué %s", elapsed)
	}
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider Apply jamais démarré")
	}
	st, running, _ := e.do("GET", "/api/v1/operations/"+opID, e.ownerToken, nil, nil)
	if st != http.StatusOK || running["status"] != "Running" {
		t.Fatalf("opération attendue Running: %d %v", st, running)
	}

	// Re-running while the operation is already running is idempotent.
	st, dup, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil)
	if st != http.StatusAccepted {
		t.Fatalf("duplicate run=%d %v", st, dup)
	}

	release()
	out := e.waitOperationTerminal(opID)
	if out["status"] != "Succeeded" {
		t.Fatalf("opération terminale=%v", out)
	}
	if got := p.applies.Load(); got != 1 {
		t.Fatalf("provider Apply appelé %d fois, attendu 1", got)
	}

	// Re-running a terminal operation returns it without relaunching.
	st, again, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil)
	if st != http.StatusOK || again["status"] != "Succeeded" {
		t.Fatalf("terminal rerun=%d %v", st, again)
	}
	if got := p.applies.Load(); got != 1 {
		t.Fatalf("provider Apply appelé %d fois après rerun terminal", got)
	}
}

func TestOperationRunErrorsAuthorizationAndFailureRecording(t *testing.T) {
	e := newEnv(t)
	p := &failingAsyncProvider{}
	e.srv.deps.Resources.RegisterProvider("db", "postgresql", p)
	_, opID := createOperationResource(t, e)

	if st, body, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader run=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/operations/missing/run", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("missing run=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil); st != http.StatusAccepted {
		t.Fatalf("owner run=%d %v", st, body)
	}
	out := e.waitOperationTerminal(opID)
	if out["status"] != "Failed" || !strings.Contains(mustJSON(out), "provider boom") {
		t.Fatalf("opération échouée attendue avec erreur: %v", out)
	}
	if got := p.applies.Load(); got != 1 {
		t.Fatalf("provider Apply appelé %d fois, attendu 1", got)
	}
	// A failed terminal operation is not relaunched.
	st, again, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil)
	if st != http.StatusOK || again["status"] != "Failed" {
		t.Fatalf("failed terminal rerun=%d %v", st, again)
	}
	if got := p.applies.Load(); got != 1 {
		t.Fatalf("provider Apply appelé %d fois après rerun terminal", got)
	}
}
