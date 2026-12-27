package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type fakeHandler struct {
	name     string
	interval time.Duration
	batch    int
	scopes   []Scope
	scopeErr error

	mu        sync.Mutex
	runFn     func(ctx context.Context, scope Scope, cursor string) (Result, error)
	runCalls  []runCall
	scopeCall int
}

type runCall struct {
	scope  Scope
	cursor string
}

func (h *fakeHandler) Name() string                   { return h.name }
func (h *fakeHandler) DefaultInterval() time.Duration { return h.interval }
func (h *fakeHandler) DefaultBatchSize() int          { return h.batch }
func (h *fakeHandler) Scopes(ctx context.Context) ([]Scope, error) {
	h.mu.Lock()
	h.scopeCall++
	h.mu.Unlock()
	if h.scopeErr != nil {
		return nil, h.scopeErr
	}
	return append([]Scope(nil), h.scopes...), nil
}
func (h *fakeHandler) Run(ctx context.Context, scope Scope, cursor string) (Result, error) {
	h.mu.Lock()
	h.runCalls = append(h.runCalls, runCall{scope: scope, cursor: cursor})
	fn := h.runFn
	h.mu.Unlock()
	if fn != nil {
		return fn(ctx, scope, cursor)
	}
	return Result{}, nil
}
func (h *fakeHandler) calls() []runCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]runCall(nil), h.runCalls...)
}

func newTestScheduler(t *testing.T) (*store.Store, *audit.Logger, *Scheduler) {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	al := audit.NewLogger(st)
	sched := NewScheduler(st, al)
	sched.Now = func() time.Time { return time.Now().UTC() }
	return st, al, sched
}

func TestSchedulerSeedsRunsAndAdvancesCursor(t *testing.T) {
	ctx := context.Background()
	st, _, sched := newTestScheduler(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	h := &fakeHandler{
		name:     "directory-sync-shared",
		interval: 30 * time.Second,
		batch:    42,
		scopes:   []Scope{{Key: "tenant:t1", TenantUID: "t1"}},
		runFn: func(_ context.Context, _ Scope, cursor string) (Result, error) {
			if cursor == "" {
				return Result{Processed: 2, Succeeded: 1, Skipped: 1, Cursor: "c1"}, nil
			}
			if cursor == "c1" {
				return Result{Processed: 1, Succeeded: 1, Cursor: "c2"}, nil
			}
			t.Fatalf("unexpected cursor %q", cursor)
			return Result{}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Definitions != 1 || report.Due != 1 || report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 || len(report.Errors) != 0 {
		t.Fatalf("unexpected first report: %+v", report)
	}
	calls := h.calls()
	if len(calls) != 1 || calls[0].scope.Key != "tenant:t1" || calls[0].scope.TenantUID != "t1" || calls[0].cursor != "" {
		t.Fatalf("unexpected first run calls: %+v", calls)
	}
	def, err := st.GetJobDefinition(ctx, h.name, "tenant:t1")
	if err != nil {
		t.Fatal(err)
	}
	if !def.Enabled || def.IntervalSeconds != 30 || def.BatchSize != 42 {
		t.Fatalf("unexpected definition defaults: %+v", def)
	}
	if def.Cursor != "c1" || def.Status != "succeeded" || def.FailureCount != 0 || def.LastError != "" {
		t.Fatalf("unexpected definition runtime state: %+v", def)
	}
	if !def.NextRunAt.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("NextRunAt = %v, want %v", def.NextRunAt, now.Add(30*time.Second))
	}
	if def.LastRunAt == nil || !def.LastRunAt.Equal(now) {
		t.Fatalf("LastRunAt = %v, want %v", def.LastRunAt, now)
	}
	if def.LastSucceededAt == nil || !def.LastSucceededAt.Equal(now) {
		t.Fatalf("LastSucceededAt = %v, want %v", def.LastSucceededAt, now)
	}

	runs, err := sched.ListRuns(ctx, h.name, "tenant:t1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	run := runs[0]
	if run.Trigger != "schedule" || run.Status != "succeeded" || run.CursorBefore != "" || run.CursorAfter != "c1" {
		t.Fatalf("unexpected run: %+v", run)
	}
	if run.Processed != 2 || run.Succeeded != 1 || run.Failed != 0 || run.Skipped != 1 {
		t.Fatalf("unexpected run counters: %+v", run)
	}
	if run.StartedAt == nil || !run.StartedAt.Equal(now) || run.FinishedAt == nil || !run.FinishedAt.Equal(now) {
		t.Fatalf("unexpected run timestamps: %+v", run)
	}

	report, err = sched.RunOnce(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Due != 0 || report.Runs != 0 || report.Succeeded != 0 || report.Failed != 0 {
		t.Fatalf("job should not be due before interval: %+v", report)
	}
	if len(h.calls()) != 1 {
		t.Fatalf("handler ran before interval: %+v", h.calls())
	}

	report, err = sched.RunOnce(ctx, now.Add(31*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Due != 1 || report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("unexpected third report: %+v", report)
	}
	calls = h.calls()
	if len(calls) != 2 || calls[1].cursor != "c1" {
		t.Fatalf("second due run did not receive preserved cursor: %+v", calls)
	}
	def, err = st.GetJobDefinition(ctx, h.name, "tenant:t1")
	if err != nil {
		t.Fatal(err)
	}
	if def.Cursor != "c2" {
		t.Fatalf("cursor did not advance: %+v", def)
	}
	if !def.NextRunAt.Equal(now.Add(61 * time.Second)) {
		t.Fatalf("NextRunAt = %v, want %v", def.NextRunAt, now.Add(61*time.Second))
	}

	defs, err := sched.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 1 || defs[0].JobName != h.name {
		t.Fatalf("unexpected list: %+v", defs)
	}
}

func TestSchedulerFailureBacksOffAndSanitizesError(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	base := time.Now().UTC().Truncate(time.Microsecond)
	const failingSecret = "abc-s3cr3t"

	fail := true
	h := &fakeHandler{
		name:     "flaky-job",
		interval: 30 * time.Second,
		scopes:   []Scope{{Key: "platform"}},
		runFn: func(_ context.Context, _ Scope, _ string) (Result, error) {
			if fail {
				return Result{Processed: 1, Failed: 1, Cursor: "must-not-advance"},
					errors.New("upstream Bearer super-secret password=" + failingSecret + " unavailable")
			}
			return Result{Processed: 1, Succeeded: 1, Cursor: "cursor-ok"}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	current := base
	for i := 1; i <= 6; i++ {
		report, err := sched.RunOnce(ctx, current)
		if err != nil {
			t.Fatal(err)
		}
		if report.Runs != 1 || report.Failed != 1 || report.Succeeded != 0 || len(report.Errors) != 1 {
			t.Fatalf("attempt %d report = %+v", i, report)
		}
		if strings.Contains(report.Errors[0], "super-secret") || strings.Contains(report.Errors[0], failingSecret) {
			t.Fatalf("report error leaked secret: %q", report.Errors[0])
		}
		if !strings.Contains(report.Errors[0], "[redacted]") {
			t.Fatalf("report error missing redaction marker: %q", report.Errors[0])
		}

		def, err := st.GetJobDefinition(ctx, h.name, "platform")
		if err != nil {
			t.Fatal(err)
		}
		if def.FailureCount != i || def.Status != "failed" || def.LastError == "" {
			t.Fatalf("attempt %d definition = %+v", i, def)
		}
		if strings.Contains(def.LastError, "super-secret") || strings.Contains(def.LastError, failingSecret) {
			t.Fatalf("definition error leaked secret: %q", def.LastError)
		}
		if def.Cursor != "" {
			t.Fatalf("failed attempt advanced cursor: %+v", def)
		}
		wantBackoff := 30 * time.Second
		for n := 1; n < i; n++ {
			wantBackoff *= 2
			if wantBackoff > 15*time.Minute {
				wantBackoff = 15 * time.Minute
				break
			}
		}
		if !def.NextRunAt.Equal(current.Add(wantBackoff)) {
			t.Fatalf("attempt %d NextRunAt = %v, want %v (backoff %v)", i, def.NextRunAt, current.Add(wantBackoff), wantBackoff)
		}
		current = def.NextRunAt
	}

	// Next due attempt succeeds and resets failure state and cursor.
	fail = false
	report, err := sched.RunOnce(ctx, current)
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("success report = %+v", report)
	}
	def, err := st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if def.FailureCount != 0 || def.Status != "succeeded" || def.LastError != "" || def.Cursor != "cursor-ok" {
		t.Fatalf("success did not reset definition: %+v", def)
	}
	if !def.NextRunAt.Equal(current.Add(30 * time.Second)) {
		t.Fatalf("NextRunAt = %v, want %v", def.NextRunAt, current.Add(30*time.Second))
	}

	runs, err := sched.ListRuns(ctx, h.name, "platform", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 7 {
		t.Fatalf("expected 7 runs, got %d", len(runs))
	}
	for _, run := range runs {
		if strings.Contains(run.Error, "super-secret") || strings.Contains(run.Error, failingSecret) {
			t.Fatalf("run error leaked secret: %q", run.Error)
		}
		if run.Status == "failed" && run.CursorAfter != run.CursorBefore {
			t.Fatalf("failed run advanced cursor: %+v", run)
		}
	}

	events, err := al.List(ctx, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 7 {
		t.Fatalf("expected audit events for terminal runs, got %d", len(events))
	}
	for _, event := range events {
		payload, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(payload), "super-secret") || strings.Contains(string(payload), failingSecret) {
			t.Fatalf("audit event leaked secret: %s", payload)
		}
	}
}

func TestSchedulerScheduledAuditsTransitionsAndFailuresOnly(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	base := time.Now().UTC().Truncate(time.Microsecond)

	fail := false
	h := &fakeHandler{
		name:     "anti-spam-job",
		interval: 30 * time.Second,
		scopes:   []Scope{{Key: "platform"}},
		runFn: func(context.Context, Scope, string) (Result, error) {
			if fail {
				return Result{Processed: 1, Failed: 1}, errors.New("upstream unavailable")
			}
			return Result{Processed: 1, Succeeded: 1, Skipped: 1}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	countAudits := func() (succeeded, failed int) {
		t.Helper()
		events, err := al.List(ctx, "", "", 200)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Action != "jobs.run" {
				continue
			}
			if event.Result == "Failed" {
				failed++
			} else {
				succeeded++
			}
		}
		return succeeded, failed
	}

	// First scheduled success transitions pending -> succeeded and is audited.
	if _, err := sched.RunOnce(ctx, base); err != nil {
		t.Fatal(err)
	}
	if succeeded, failed := countAudits(); succeeded != 1 || failed != 0 {
		t.Fatalf("after first success audits succeeded=%d failed=%d", succeeded, failed)
	}

	// Repeated successful/skipped ticks must not append jobs.run events.
	if _, err := sched.RunOnce(ctx, base.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := sched.RunOnce(ctx, base.Add(60*time.Second)); err != nil {
		t.Fatal(err)
	}
	if succeeded, failed := countAudits(); succeeded != 1 || failed != 0 {
		t.Fatalf("after repeated successes audits succeeded=%d failed=%d", succeeded, failed)
	}

	// Every failure is audited, including repeated failures on retry.
	fail = true
	if _, err := sched.RunOnce(ctx, base.Add(90*time.Second)); err != nil {
		t.Fatal(err)
	}
	def, err := st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sched.RunOnce(ctx, def.NextRunAt); err != nil {
		t.Fatal(err)
	}
	if succeeded, failed := countAudits(); succeeded != 1 || failed != 2 {
		t.Fatalf("after failures audits succeeded=%d failed=%d", succeeded, failed)
	}

	// Recovery failed -> succeeded is a transition and is audited once.
	fail = false
	def, err = st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sched.RunOnce(ctx, def.NextRunAt); err != nil {
		t.Fatal(err)
	}
	if succeeded, failed := countAudits(); succeeded != 2 || failed != 2 {
		t.Fatalf("after recovery audits succeeded=%d failed=%d", succeeded, failed)
	}
	def, err = st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sched.RunOnce(ctx, def.NextRunAt); err != nil {
		t.Fatal(err)
	}
	if succeeded, failed := countAudits(); succeeded != 2 || failed != 2 {
		t.Fatalf("after repeated post-recovery success audits succeeded=%d failed=%d", succeeded, failed)
	}

	runs, err := sched.ListRuns(ctx, h.name, "platform", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 7 {
		t.Fatalf("expected 7 runs, got %d", len(runs))
	}
}

func TestSchedulerManualTriggerQueuesAndRuns(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	t0 := time.Now().UTC().Truncate(time.Microsecond)
	sched.Now = func() time.Time { return t0 }

	callCount := 0
	var triggered domain.JobRun
	var triggerErr error
	var triggerOnce sync.Once
	var queuedUID string
	h := &fakeHandler{
		name:     "manual-job",
		interval: 30 * time.Second,
		scopes:   []Scope{{Key: "platform", TenantUID: "t1"}},
		runFn: func(_ context.Context, _ Scope, cursor string) (Result, error) {
			callCount++
			if cursor == "c0" {
				triggerOnce.Do(func() {
					if queuedUID != "" {
						current, err := st.GetJobRun(ctx, queuedUID)
						if err != nil {
							triggerErr = err
						} else if current.Status != "running" || current.StartedAt == nil {
							triggerErr = errors.New("manual run not marked running before handler call")
						}
					}
					triggered, triggerErr = sched.Trigger(ctx, "manual-job", "platform", "user-2")
				})
			}
			if cursor == "" {
				return Result{Processed: 1, Succeeded: 1, Cursor: "c0"}, nil
			}
			return Result{Processed: 1, Succeeded: 1, Cursor: "manual-" + cursor}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	if _, err := sched.RunOnce(ctx, t0); err != nil {
		t.Fatal(err)
	}
	if len(h.calls()) != 1 {
		t.Fatalf("expected initial scheduled call, got %d", len(h.calls()))
	}

	if _, err := sched.Trigger(ctx, "unknown-job", "platform", "user-1"); err == nil {
		t.Fatal("expected unknown job error")
	}
	if _, err := sched.Trigger(ctx, "manual-job", "missing-scope", "user-1"); err == nil {
		t.Fatal("expected missing scope definition error")
	}

	triggerAt := t0.Add(time.Second)
	sched.Now = func() time.Time { return triggerAt }
	queued, err := sched.Trigger(ctx, "manual-job", "platform", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	queuedUID = queued.UID
	if queued.UID == "" || queued.Status != "queued" || queued.Trigger != "manual" {
		t.Fatalf("unexpected queued run: %+v", queued)
	}
	if !queued.CreatedAt.Equal(triggerAt) || !queued.UpdatedAt.Equal(triggerAt) {
		t.Fatalf("unexpected queued timestamps: %+v", queued)
	}
	if queued.CursorBefore != "c0" {
		t.Fatalf("queued run should capture definition cursor, got %+v", queued)
	}
	events, err := al.List(ctx, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundManualAudit := false
	for _, event := range events {
		if event.Action == "jobs.run.manual" && event.ActorUID == "user-1" && event.TargetUID == queued.UID {
			foundManualAudit = true
		}
	}
	if !foundManualAudit {
		t.Fatalf("missing manual trigger audit event: %+v", events)
	}

	before, err := st.GetJobDefinition(ctx, "manual-job", "platform")
	if err != nil {
		t.Fatal(err)
	}
	// Definition is not due at triggerAt+1s (next run is t0+30s), but the queued
	// manual run still executes and triggers another queued run from inside Run.
	report, err := sched.RunOnce(ctx, triggerAt.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Due != 0 || report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("unexpected manual execution report: %+v", report)
	}
	if triggerErr != nil {
		t.Fatalf("trigger from running handler failed: %v", triggerErr)
	}
	if triggered.Status != "queued" || triggered.Trigger != "manual" {
		t.Fatalf("trigger while running should queue: %+v", triggered)
	}
	if callCount != 2 {
		t.Fatalf("manual run should not execute queued trigger concurrently: %d calls", callCount)
	}
	gotRun, err := st.GetJobRun(ctx, queued.UID)
	if err != nil {
		t.Fatal(err)
	}
	if gotRun.Status != "succeeded" || gotRun.CursorAfter != "manual-c0" {
		t.Fatalf("unexpected manual run result: %+v", gotRun)
	}
	if gotRun.StartedAt == nil || gotRun.FinishedAt == nil {
		t.Fatalf("manual run timestamps missing: %+v", gotRun)
	}
	after, err := st.GetJobDefinition(ctx, "manual-job", "platform")
	if err != nil {
		t.Fatal(err)
	}
	if !after.NextRunAt.Equal(before.NextRunAt) {
		t.Fatalf("manual run should not move schedule: before=%v after=%v", before.NextRunAt, after.NextRunAt)
	}

	// The queued run created while the previous manual run was executing runs
	// on the next tick, oldest first.
	laterAt := triggerAt.Add(time.Second)
	sched.Now = func() time.Time { return laterAt }
	nextQueued, err := sched.Trigger(ctx, "manual-job", "platform", "user-3")
	if err != nil {
		t.Fatal(err)
	}
	report, err = sched.RunOnce(ctx, laterAt)
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 2 || report.Succeeded != 2 {
		t.Fatalf("expected two queued runs to execute in order, report=%+v", report)
	}
	if callCount != 4 {
		t.Fatalf("expected 4 total handler calls, got %d", callCount)
	}
	for _, uid := range []string{triggered.UID, nextQueued.UID} {
		got, err := st.GetJobRun(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "succeeded" || got.FinishedAt == nil {
			t.Fatalf("queued run %s did not finish successfully: %+v", uid, got)
		}
	}
	finalEvents, err := al.List(ctx, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	runAudits := 0
	triggerAudits := 0
	for _, event := range finalEvents {
		switch event.Action {
		case "jobs.run":
			runAudits++
		case "jobs.run.manual":
			triggerAudits++
		}
	}
	if runAudits != 1 {
		t.Fatalf("successful manual runs should not duplicate jobs.run audit: got %d", runAudits)
	}
	if triggerAudits < 3 {
		t.Fatalf("manual trigger audits=%d want at least 3: %+v", triggerAudits, finalEvents)
	}
}

func TestSchedulerScopeIsolationAndLimit(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	h := &fakeHandler{
		name:     "scoped-job",
		interval: 30 * time.Second,
		batch:    0, // default 100 must be used
		scopes: []Scope{
			{Key: "scope-a", TenantUID: "t1"},
			{Key: "scope-b", TenantUID: "t2"},
		},
		runFn: func(_ context.Context, scope Scope, _ string) (Result, error) {
			if scope.Key == "scope-a" {
				return Result{Processed: 1, Failed: 1}, errors.New("Bearer super-secret token=abc password=xyz backend down")
			}
			return Result{Processed: 2, Succeeded: 2, Skipped: 1, Cursor: "c-" + scope.Key}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Definitions != 2 || report.Due != 2 || report.Runs != 2 || report.Succeeded != 1 || report.Failed != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if len(report.Errors) != 1 {
		t.Fatalf("expected one isolated error, got %+v", report.Errors)
	}
	if strings.Contains(report.Errors[0], "super-secret") || strings.Contains(report.Errors[0], "abc") || strings.Contains(report.Errors[0], "xyz") {
		t.Fatalf("report error leaked secret: %q", report.Errors[0])
	}
	if !strings.Contains(report.Errors[0], "[redacted]") {
		t.Fatalf("report error missing redaction marker: %q", report.Errors[0])
	}

	failedDef, err := st.GetJobDefinition(ctx, h.name, "scope-a")
	if err != nil {
		t.Fatal(err)
	}
	if failedDef.Status != "failed" || failedDef.FailureCount != 1 || failedDef.BatchSize != 100 {
		t.Fatalf("unexpected failed scope definition: %+v", failedDef)
	}
	if strings.Contains(failedDef.LastError, "super-secret") || strings.Contains(failedDef.LastError, "abc") || strings.Contains(failedDef.LastError, "xyz") {
		t.Fatalf("definition error leaked secret: %q", failedDef.LastError)
	}
	okDef, err := st.GetJobDefinition(ctx, h.name, "scope-b")
	if err != nil {
		t.Fatal(err)
	}
	if okDef.Status != "succeeded" || okDef.FailureCount != 0 || okDef.Cursor != "c-scope-b" || okDef.BatchSize != 100 {
		t.Fatalf("unexpected healthy scope definition: %+v", okDef)
	}

	allRuns, err := st.ListJobRuns(ctx, h.name, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, run := range allRuns {
		statuses[run.ScopeKey] = run.Status
	}
	if statuses["scope-a"] != "failed" || statuses["scope-b"] != "succeeded" {
		t.Fatalf("unexpected run statuses: %+v", statuses)
	}

	events, err := al.List(ctx, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	sawFailureAudit := false
	sawSuccessAudit := false
	for _, event := range events {
		payload, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(payload), "super-secret") || strings.Contains(string(payload), "token=abc") || strings.Contains(string(payload), "password=xyz") {
			t.Fatalf("audit event leaked secret: %s", payload)
		}
		if event.Action == "jobs.run" && event.Result == "Failed" {
			sawFailureAudit = true
			if detailsErr, _ := event.Details["error"].(string); !strings.Contains(detailsErr, "[redacted]") {
				t.Fatalf("failure audit error not sanitized: %+v", event.Details)
			}
		}
		if event.Action == "jobs.run" && event.Result == "Succeeded" {
			sawSuccessAudit = true
		}
	}
	if !sawFailureAudit || !sawSuccessAudit {
		t.Fatalf("expected success and failure audit events: %+v", events)
	}

	// Minimal interval is clamped to 5 seconds and batch defaults to 100.
	short := &fakeHandler{
		name:     "short-job",
		interval: time.Second,
		scopes:   []Scope{{Key: "platform"}},
	}
	if err := sched.Register(short); err != nil {
		t.Fatal(err)
	}
	if _, err := sched.RunOnce(ctx, now.Add(31*time.Second)); err != nil {
		t.Fatal(err)
	}
	shortDef, err := st.GetJobDefinition(ctx, "short-job", "platform")
	if err != nil {
		t.Fatal(err)
	}
	if shortDef.IntervalSeconds != 5 || shortDef.BatchSize != 100 {
		t.Fatalf("unexpected clamped defaults: %+v", shortDef)
	}
}

func TestSchedulerMissingHandlerAndValidation(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	if err := sched.Register(nil); err == nil {
		t.Fatal("expected nil handler error")
	}
	empty := &fakeHandler{name: "  "}
	if err := sched.Register(empty); err == nil {
		t.Fatal("expected empty handler name error")
	}
	h := &fakeHandler{name: "dup"}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}
	if err := sched.Register(&fakeHandler{name: "dup"}); err == nil {
		t.Fatal("expected duplicate handler error")
	}

	run, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "missing-job", ScopeKey: "platform", Trigger: "manual",
		Status: "queued", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Failed != 1 || len(report.Errors) != 1 {
		t.Fatalf("unexpected missing handler report: %+v", report)
	}
	got, err := st.GetJobRun(ctx, run.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "failed" || got.Error == "" || got.FinishedAt == nil {
		t.Fatalf("missing handler run should be marked failed: %+v", got)
	}
	events, err := al.List(ctx, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.Action == "jobs.run" && event.Result == "Failed" && event.TargetUID == run.UID {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing handler failure not audited: %+v", events)
	}
}

func TestSanitizeError(t *testing.T) {
	if got := SanitizeError(nil); got != "" {
		t.Fatalf("nil error sanitized to %q", got)
	}
	cases := []struct {
		input  string
		secret string
	}{
		{"Bearer super-secret", "super-secret"},
		{"password=abc", "abc"},
		{"token: " + "tokvalue", "tokvalue"},
		{"api_key=" + "keyvalue", "keyvalue"},
		{"authorization: " + "authvalue", "authvalue"},
		{"private_key privatevalue", "privatevalue"},
		{"secret=shh", "shh"},
		{"credential credvalue", "credvalue"},
		{"access_token=abc123", "abc123"},
		{"refresh_token=xyz", "xyz"},
		{"client_secret=shh", "shh"},
		{"GITHUB_TOKEN=" + "ghp_1234567890", "ghp_1234567890"},
		{"Authorization: Basic " + "dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		{"authorization_header=abc123", "abc123"},
		{"authorization_header: " + "dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		{"password is abc", "abc"},
		{"x-api-key: " + "keyvalue", "keyvalue"},
		{"password = \"two words\"", "two words"},
		{"failed access_token=abc123 and refresh_token=xyz", "abc123"},
		{`{"password":"hunter2"}`, "hunter2"},
		{`{"token": "abc123"}`, "abc123"},
		{`{"client_secret":"shh"}`, "shh"},
		{`{"authorization":"Basic ` + "dXNlcjpwYXNz" + `"}`, "dXNlcjpwYXNz"},
		{`{"error":"denied","password":"quoted-secret","ok":false}`, "quoted-secret"},
	}
	for _, tc := range cases {
		got := SanitizeError(errors.New(tc.input))
		if !strings.Contains(got, "[redacted]") {
			t.Fatalf("SanitizeError(%q) = %q, missing redaction marker", tc.input, got)
		}
		if strings.Contains(got, tc.secret) {
			t.Fatalf("SanitizeError(%q) = %q leaked %q", tc.input, got, tc.secret)
		}
		if again := SanitizeError(errors.New(got)); again != got {
			t.Fatalf("SanitizeError not idempotent for %q: %q -> %q", tc.input, got, again)
		}
	}
	combined := SanitizeError(errors.New("failed access_token=abc123 and refresh_token=xyz"))
	if strings.Contains(combined, "abc123") || strings.Contains(combined, "xyz") {
		t.Fatalf("combined error leaked secret: %q", combined)
	}
	long := SanitizeError(errors.New(strings.Repeat("a", 600)))
	if len(long) > 512+len("…") || !strings.HasSuffix(long, "…") {
		t.Fatalf("long error not capped at 512: len=%d", len(long))
	}
	if len([]rune(long)) != 513 {
		t.Fatalf("long error rune len = %d, want 513", len([]rune(long)))
	}
	multibyte := SanitizeError(errors.New(strings.Repeat("é", 300)))
	if !utf8.ValidString(multibyte) {
		t.Fatalf("multibyte truncation produced invalid UTF-8: %q", multibyte)
	}
	if len(multibyte) > 512+len("…") || !strings.HasSuffix(multibyte, "…") {
		t.Fatalf("multibyte error not capped: len=%d", len(multibyte))
	}
	threeByte := SanitizeError(errors.New(strings.Repeat("€", 300)))
	if !utf8.ValidString(threeByte) || len(threeByte) > 512+len("…") || !strings.HasSuffix(threeByte, "…") {
		t.Fatalf("3-byte multibyte truncation invalid: valid=%v len=%d", utf8.ValidString(threeByte), len(threeByte))
	}
}

func TestSchedulerRecoversStaleRuns(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	calls := 0
	h := &fakeHandler{
		name:     "recover-job",
		interval: 30 * time.Second,
		scopes:   []Scope{{Key: "platform", TenantUID: "t1"}},
		runFn: func(context.Context, Scope, string) (Result, error) {
			calls++
			return Result{Processed: 1, Succeeded: 1}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}

	oldStart := base.Add(-time.Hour)
	staleRunning, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "recover-job", TenantUID: "t1", ScopeKey: "platform", Trigger: "schedule",
		Status: "running", StartedAt: &oldStart, CreatedAt: oldStart, UpdatedAt: oldStart,
	})
	if err != nil {
		t.Fatal(err)
	}
	oldQueued := base.Add(-48 * time.Hour)
	staleQueued, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "recover-job", TenantUID: "t1", ScopeKey: "platform", Trigger: "manual",
		Status: "queued", CursorBefore: "pending-cursor", CreatedAt: oldQueued, UpdatedAt: oldQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	recentStart := base.Add(-time.Minute)
	recentRunning, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "recover-job", TenantUID: "t1", ScopeKey: "platform", Trigger: "schedule",
		Status: "running", StartedAt: &recentStart, CreatedAt: recentStart, UpdatedAt: recentStart,
	})
	if err != nil {
		t.Fatal(err)
	}

	report, err := sched.RunOnce(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("recovery tick report=%+v", report)
	}
	if calls != 1 {
		t.Fatalf("handler calls=%d want=1 (stale queued must not execute)", calls)
	}

	gotRunning, err := st.GetJobRun(ctx, staleRunning.UID)
	if err != nil {
		t.Fatal(err)
	}
	if gotRunning.Status != "failed" || !strings.Contains(gotRunning.Error, "stale running") || gotRunning.FinishedAt == nil || !gotRunning.FinishedAt.Equal(base) {
		t.Fatalf("stale running run not failed: %+v", gotRunning)
	}
	gotQueued, err := st.GetJobRun(ctx, staleQueued.UID)
	if err != nil {
		t.Fatal(err)
	}
	if gotQueued.Status != "failed" || !strings.Contains(gotQueued.Error, "stale queued") || gotQueued.CursorAfter != "pending-cursor" || gotQueued.FinishedAt == nil {
		t.Fatalf("stale queued run not expired: %+v", gotQueued)
	}
	gotRecent, err := st.GetJobRun(ctx, recentRunning.UID)
	if err != nil {
		t.Fatal(err)
	}
	if gotRecent.Status != "running" || gotRecent.FinishedAt != nil {
		t.Fatalf("recent running run was wrongly recovered: %+v", gotRecent)
	}

	events, err := al.List(ctx, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	sawRecoveredAudit := map[string]bool{}
	for _, event := range events {
		if event.Action == "jobs.run" && event.Result == "Failed" {
			if event.TargetUID == staleRunning.UID || event.TargetUID == staleQueued.UID {
				sawRecoveredAudit[event.TargetUID] = true
			}
		}
	}
	if !sawRecoveredAudit[staleRunning.UID] || !sawRecoveredAudit[staleQueued.UID] {
		t.Fatalf("recovered stale runs not audited: %+v", events)
	}
}

func TestSchedulerSkipsDueDefinitionsWhenScopesFail(t *testing.T) {
	ctx := context.Background()
	st, _, sched := newTestScheduler(t)
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	h := &fakeHandler{
		name:     "flaky-scopes",
		interval: 30 * time.Second,
		scopes:   []Scope{{Key: "tenant:t1", TenantUID: "t1"}},
		runFn: func(context.Context, Scope, string) (Result, error) {
			return Result{Processed: 1, Succeeded: 1, Cursor: "c1"}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}
	if report, err := sched.RunOnce(ctx, base); err != nil || report.Runs != 1 {
		t.Fatalf("first tick report=%+v err=%v", report, err)
	}
	if len(h.calls()) != 1 {
		t.Fatalf("calls=%d want=1", len(h.calls()))
	}

	h.scopeErr = errors.New("discovery failed Bearer secret-token password=hunter2")
	report, err := sched.RunOnce(ctx, base.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 0 || report.Succeeded != 0 || report.Failed != 0 || len(report.Errors) != 1 {
		t.Fatalf("scope-error tick report=%+v", report)
	}
	if strings.Contains(report.Errors[0], "secret-token") || strings.Contains(report.Errors[0], "hunter2") {
		t.Fatalf("scope error leaked secret: %q", report.Errors[0])
	}
	if len(h.calls()) != 1 {
		t.Fatalf("due definition ran despite Scopes error: %+v", h.calls())
	}
	def, err := st.GetJobDefinition(ctx, h.name, "tenant:t1")
	if err != nil {
		t.Fatal(err)
	}
	if !def.Enabled || def.Status != "succeeded" || def.TenantUID != "t1" || def.Cursor != "c1" {
		t.Fatalf("scope error mutated definition: %+v", def)
	}
	runs, err := st.ListJobRuns(ctx, h.name, "tenant:t1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("scope error created runs: %+v", runs)
	}

	h.scopeErr = nil
	report, err = sched.RunOnce(ctx, base.Add(31*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Succeeded != 1 {
		t.Fatalf("recovered scope tick report=%+v", report)
	}
	calls := h.calls()
	if len(calls) != 2 || calls[1].scope.TenantUID != "t1" || calls[1].cursor != "c1" {
		t.Fatalf("recovered scope did not receive full metadata/cursor: %+v", calls)
	}
}

func TestSchedulerDisablesOrphanedScopesAndRemovedHandlers(t *testing.T) {
	ctx := context.Background()
	st, al, sched := newTestScheduler(t)
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	h := &fakeHandler{
		name:     "scoped-job",
		interval: 30 * time.Second,
		scopes: []Scope{
			{Key: "scope-a", TenantUID: "t1"},
			{Key: "scope-b", TenantUID: "t2"},
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}
	if report, err := sched.RunOnce(ctx, base); err != nil || report.Runs != 2 {
		t.Fatalf("seed tick report=%+v err=%v", report, err)
	}

	// scope-a disappears from Scopes; its definition must be disabled/flagged
	// rather than executed with incomplete metadata forever.
	h.scopes = []Scope{{Key: "scope-b", TenantUID: "t2"}}
	report, err := sched.RunOnce(ctx, base.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Succeeded != 1 || report.Failed != 0 {
		t.Fatalf("removed scope tick report=%+v", report)
	}
	orphanA, err := st.GetJobDefinition(ctx, h.name, "scope-a")
	if err != nil {
		t.Fatal(err)
	}
	if orphanA.Enabled || orphanA.Status != "orphaned" || orphanA.LastError != orphanedScopeError {
		t.Fatalf("removed scope definition not orphaned: %+v", orphanA)
	}
	if orphanA.TenantUID != "t1" || orphanA.Cursor != "" {
		t.Fatalf("orphaned definition lost metadata: %+v", orphanA)
	}
	due, err := st.ListDueJobDefinitions(ctx, base.Add(60*time.Second), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range due {
		if def.ScopeKey == "scope-a" {
			t.Fatalf("orphaned definition still due: %+v", def)
		}
	}

	// A scheduler without the handler disables remaining due definitions and
	// does not create repeated failed runs or audits.
	beforeRuns, err := st.ListJobRuns(ctx, h.name, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	beforeEvents, err := al.List(ctx, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewScheduler(st, al)
	report, err = restarted.RunOnce(ctx, base.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 0 || report.Failed != 0 {
		t.Fatalf("removed handler tick report=%+v", report)
	}
	orphanB, err := st.GetJobDefinition(ctx, h.name, "scope-b")
	if err != nil {
		t.Fatal(err)
	}
	if orphanB.Enabled || orphanB.Status != "orphaned" || orphanB.LastError != orphanedHandlerError {
		t.Fatalf("removed handler definition not orphaned: %+v", orphanB)
	}
	afterRuns, err := st.ListJobRuns(ctx, h.name, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRuns) != len(beforeRuns) {
		t.Fatalf("removed handler created runs: before=%d after=%d", len(beforeRuns), len(afterRuns))
	}
	afterEvents, err := al.List(ctx, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterEvents) != len(beforeEvents) {
		t.Fatalf("removed handler wrote audits: before=%d after=%d", len(beforeEvents), len(afterEvents))
	}
}

func TestSchedulerRefreshesHandlerDefaultsPreservingState(t *testing.T) {
	ctx := context.Background()
	st, _, sched := newTestScheduler(t)
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	cursor := 0
	h := &fakeHandler{
		name:     "upgrade-job",
		interval: 30 * time.Second,
		batch:    10,
		scopes:   []Scope{{Key: "platform", TenantUID: "t1"}},
		runFn: func(context.Context, Scope, string) (Result, error) {
			cursor++
			return Result{Processed: 1, Succeeded: 1, Cursor: "c" + string(rune('0'+cursor))}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}
	if report, err := sched.RunOnce(ctx, base); err != nil || report.Runs != 1 {
		t.Fatalf("seed report=%+v err=%v", report, err)
	}
	// Upgrade handler defaults; the definition is due at base+30s and must run
	// with refreshed defaults while keeping its cursor and runtime state.
	h.interval = 60 * time.Second
	h.batch = 25
	report, err := sched.RunOnce(ctx, base.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 1 || report.Succeeded != 1 {
		t.Fatalf("upgrade tick report=%+v", report)
	}
	def, err := st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if def.IntervalSeconds != 60 || def.BatchSize != 25 {
		t.Fatalf("defaults not refreshed: %+v", def)
	}
	if def.Cursor != "c2" || def.Status != "succeeded" || def.TenantUID != "t1" {
		t.Fatalf("runtime state/cursor not preserved: %+v", def)
	}
	if !def.NextRunAt.Equal(base.Add(90 * time.Second)) {
		t.Fatalf("next run did not use refreshed interval: %+v", def)
	}
	calls := h.calls()
	if len(calls) != 2 || calls[1].cursor != "c1" {
		t.Fatalf("handler did not receive preserved cursor: %+v", calls)
	}
}

func TestSchedulerManualRunUpdatesDefinitionAndRejectsDisabled(t *testing.T) {
	ctx := context.Background()
	st, _, sched := newTestScheduler(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	h := &fakeHandler{
		name: "manual-state", interval: 30 * time.Second, batch: 10,
		scopes: []Scope{{Key: "platform"}},
		runFn: func(context.Context, Scope, string) (Result, error) {
			return Result{Processed: 1, Succeeded: 1, Cursor: "manual-cursor"}, nil
		},
	}
	if err := sched.Register(h); err != nil {
		t.Fatal(err)
	}
	report, err := sched.RunOnce(ctx, now)
	if err != nil || report.Runs != 1 {
		t.Fatalf("seed report=%+v err=%v", report, err)
	}
	def, err := st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil {
		t.Fatal(err)
	}
	run, err := sched.Trigger(ctx, h.name, "platform", "alice")
	if err != nil || run.Status != "queued" {
		t.Fatalf("trigger run=%+v err=%v", run, err)
	}
	if _, err := sched.RunOnce(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	def, err = st.GetJobDefinition(ctx, h.name, "platform")
	if err != nil || def.Cursor != "manual-cursor" || def.Status != "succeeded" {
		t.Fatalf("definition after manual run=%+v err=%v", def, err)
	}
	disabled := false
	if err := st.UpdateJobDefinition(ctx, h.name, "platform", domain.JobDefinitionUpdate{
		NextRunAt: def.NextRunAt, Cursor: def.Cursor, LastStatus: def.Status, Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sched.Trigger(ctx, h.name, "platform", "alice"); !errors.Is(err, ErrJobDisabled) {
		t.Fatalf("disabled trigger err=%v", err)
	}
}
