package controller

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

type controllerFakeJobHandler struct {
	name     string
	scopeKey string
	interval time.Duration

	mu   sync.Mutex
	runs int
}

func (h *controllerFakeJobHandler) Name() string                   { return h.name }
func (h *controllerFakeJobHandler) DefaultInterval() time.Duration { return h.interval }
func (h *controllerFakeJobHandler) DefaultBatchSize() int          { return 10 }
func (h *controllerFakeJobHandler) Scopes(context.Context) ([]jobs.Scope, error) {
	return []jobs.Scope{{Key: h.scopeKey}}, nil
}
func (h *controllerFakeJobHandler) Run(context.Context, jobs.Scope, string) (jobs.Result, error) {
	h.mu.Lock()
	h.runs++
	h.mu.Unlock()
	return jobs.Result{Processed: 1, Succeeded: 1}, nil
}
func (h *controllerFakeJobHandler) callCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runs
}

func newControllerJobsTestDeps(t *testing.T) (Deps, *store.Store) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	return Deps{Store: st, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat}, st
}

func TestControllerRunsScheduledJobs(t *testing.T) {
	ctx := context.Background()
	deps, st := newControllerJobsTestDeps(t)
	sched := jobs.NewScheduler(st, deps.Audit)
	handler := &controllerFakeJobHandler{
		name:     "platform-maintenance",
		scopeKey: "platform",
		interval: 30 * time.Second,
	}
	if err := sched.Register(handler); err != nil {
		t.Fatal(err)
	}
	deps.Jobs = sched
	eng := New(deps)
	fixedNow := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	report, err := eng.RunOnce(ctx, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs.Runs != 1 || report.Jobs.Succeeded != 1 || report.Jobs.Failed != 0 {
		t.Fatalf("unexpected jobs report=%+v", report.Jobs)
	}
	if handler.callCount() != 1 {
		t.Fatalf("handler runs=%d want=1", handler.callCount())
	}
	def, err := st.GetJobDefinition(ctx, handler.Name(), handler.scopeKey)
	if err != nil {
		t.Fatalf("expected job definition: %v", err)
	}
	if !def.NextRunAt.Equal(fixedNow.Add(handler.interval)) {
		t.Fatalf("NextRunAt=%v want=%v", def.NextRunAt, fixedNow.Add(handler.interval))
	}
	if def.LastRunAt == nil || !def.LastRunAt.Equal(fixedNow) {
		t.Fatalf("LastRunAt=%v want=%v", def.LastRunAt, fixedNow)
	}

	report, err = eng.RunOnce(ctx, fixedNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs.Runs != 0 || report.Jobs.Due != 0 {
		t.Fatalf("job ran before interval: %+v", report.Jobs)
	}
	if handler.callCount() != 1 {
		t.Fatalf("handler runs=%d want=1 before interval", handler.callCount())
	}
}

func TestControllerRunOnceWithoutJobsScheduler(t *testing.T) {
	ctx := context.Background()
	deps, _ := newControllerJobsTestDeps(t)
	eng := New(deps)
	fixedNow := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	report, err := eng.RunOnce(ctx, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs.Definitions != 0 || report.Jobs.Due != 0 || report.Jobs.Runs != 0 ||
		report.Jobs.Succeeded != 0 || report.Jobs.Failed != 0 || len(report.Jobs.Errors) != 0 {
		t.Fatalf("expected zero jobs report without scheduler, got %+v", report.Jobs)
	}
}
