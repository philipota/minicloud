package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestJobDefinitionEnsureUpdateAndGet(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	def := domain.JobDefinition{
		JobName: "directory-sync-shared", ScopeKey: "platform",
		IntervalSeconds: 30, BatchSize: 100, Enabled: true, NextRunAt: now,
	}
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.JobName != def.JobName || got.ScopeKey != def.ScopeKey {
		t.Fatalf("unexpected identity: %+v", got)
	}
	if !got.Enabled || got.IntervalSeconds != 30 || got.BatchSize != 100 {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if got.Status != "pending" || got.Cursor != "" || got.LastError != "" || got.FailureCount != 0 {
		t.Fatalf("unexpected initial state: %+v", got)
	}
	if !got.NextRunAt.Equal(now) {
		t.Fatalf("NextRunAt = %v, want %v", got.NextRunAt, now)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not set: %+v", got)
	}

	next := now.Add(30 * time.Second)
	lastRun := now
	lastSuccess := now.Add(-time.Minute)
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: next, Cursor: "cursor-1", LastStatus: "succeeded", LastError: "",
		FailureCount: 0, LastRunAt: &lastRun, LastSucceededAt: &lastSuccess,
	}); err != nil {
		t.Fatal(err)
	}

	// Ensuring again must not overwrite runtime state.
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cursor != "cursor-1" || !got.NextRunAt.Equal(next) || got.Status != "succeeded" {
		t.Fatalf("Ensure overwrote runtime state: %+v", got)
	}
	if got.LastRunAt == nil || !got.LastRunAt.Equal(lastRun) {
		t.Fatalf("LastRunAt = %v, want %v", got.LastRunAt, lastRun)
	}
	if got.LastSucceededAt == nil || !got.LastSucceededAt.Equal(lastSuccess) {
		t.Fatalf("LastSucceededAt = %v, want %v", got.LastSucceededAt, lastSuccess)
	}

	// A failure update must persist error/backoff/failure count and preserve last success.
	lastRun2 := now.Add(time.Minute)
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: next.Add(time.Minute), Cursor: "cursor-2", LastStatus: "failed",
		LastError: "backend unavailable", FailureCount: 2, LastRunAt: &lastRun2,
	}); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cursor != "cursor-2" || got.Status != "failed" || got.LastError != "backend unavailable" || got.FailureCount != 2 {
		t.Fatalf("unexpected failure update: %+v", got)
	}
	if !got.NextRunAt.Equal(next.Add(time.Minute)) || got.LastRunAt == nil || !got.LastRunAt.Equal(lastRun2) {
		t.Fatalf("unexpected update timestamps: %+v", got)
	}
	if got.LastSucceededAt == nil || !got.LastSucceededAt.Equal(lastSuccess) {
		t.Fatalf("failure update cleared LastSucceededAt: %+v", got.LastSucceededAt)
	}
}

func TestJobDefinitionEnsureEnabledDefaultAndExplicitDisable(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	// Omitting Enabled (zero-value false) must still create an enabled
	// definition, matching the schema default.
	def := domain.JobDefinition{
		JobName: "default-enabled", ScopeKey: "platform", NextRunAt: now,
	}
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled {
		t.Fatalf("zero-value Enabled created disabled definition: %+v", got)
	}
	due, err := st.ListDueJobDefinitions(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].JobName != def.JobName {
		t.Fatalf("enabled-by-default definition not due: %+v", due)
	}

	// Explicit disablement goes through UpdateJobDefinition.
	disabled := false
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: now, LastStatus: "pending", Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled {
		t.Fatalf("explicit disable did not persist: %+v", got)
	}
	due, err = st.ListDueJobDefinitions(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("disabled definition should not be due: %+v", due)
	}

	// Nil Enabled in an update preserves the current value.
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: now, LastStatus: "pending", Cursor: "c1",
	}); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.Cursor != "c1" {
		t.Fatalf("nil Enabled should preserve disabled state: %+v", got)
	}

	// Re-enable through the same API.
	enabled := true
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: now, LastStatus: "pending", Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}
	due, err = st.ListDueJobDefinitions(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].JobName != def.JobName {
		t.Fatalf("re-enabled definition not due: %+v", due)
	}
}

func TestJobDefinitionValidationAndNotFound(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)

	if err := st.EnsureJobDefinition(ctx, domain.JobDefinition{ScopeKey: "platform"}); err == nil {
		t.Fatal("expected error for empty job name")
	}
	if err := st.EnsureJobDefinition(ctx, domain.JobDefinition{JobName: "job"}); err == nil {
		t.Fatal("expected error for empty scope key")
	}
	if _, err := st.GetJobDefinition(ctx, "", "platform"); err == nil {
		t.Fatal("expected error for empty job name")
	}
	if _, err := st.GetJobDefinition(ctx, "job", ""); err == nil {
		t.Fatal("expected error for empty scope key")
	}
	if _, err := st.GetJobDefinition(ctx, "missing", "platform"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := st.UpdateJobDefinition(ctx, "missing", "platform", domain.JobDefinitionUpdate{NextRunAt: time.Now().UTC()}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := st.UpdateJobDefinition(ctx, "", "platform", domain.JobDefinitionUpdate{NextRunAt: time.Now().UTC()}); err == nil {
		t.Fatal("expected error for empty job name")
	}
}

func TestJobDefinitionListDueAndListAll(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	mustEnsure := func(def domain.JobDefinition) {
		t.Helper()
		if err := st.EnsureJobDefinition(ctx, def); err != nil {
			t.Fatal(err)
		}
	}
	mustEnsure(domain.JobDefinition{JobName: "b-job", ScopeKey: "scope-2", Enabled: true, NextRunAt: now.Add(-time.Minute)})
	mustEnsure(domain.JobDefinition{JobName: "a-job", ScopeKey: "scope-2", Enabled: true, NextRunAt: now.Add(-time.Minute)})
	mustEnsure(domain.JobDefinition{JobName: "a-job", ScopeKey: "scope-1", Enabled: true, NextRunAt: now.Add(-2 * time.Minute)})
	mustEnsure(domain.JobDefinition{JobName: "future", ScopeKey: "platform", Enabled: true, NextRunAt: now.Add(time.Minute)})
	mustEnsure(domain.JobDefinition{JobName: "disabled", ScopeKey: "platform", NextRunAt: now.Add(-time.Minute)})
	disabled := false
	if err := st.UpdateJobDefinition(ctx, "disabled", "platform", domain.JobDefinitionUpdate{
		NextRunAt: now.Add(-time.Minute), LastStatus: "pending", Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}

	all, err := st.ListJobDefinitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 {
		t.Fatalf("ListJobDefinitions len = %d, want 5", len(all))
	}

	due, err := st.ListDueJobDefinitions(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 3 {
		t.Fatalf("ListDueJobDefinitions len = %d, want 3: %+v", len(due), due)
	}
	wantOrder := [][2]string{{"a-job", "scope-1"}, {"a-job", "scope-2"}, {"b-job", "scope-2"}}
	for i, want := range wantOrder {
		if due[i].JobName != want[0] || due[i].ScopeKey != want[1] {
			t.Fatalf("due[%d] = %s/%s, want %s/%s", i, due[i].JobName, due[i].ScopeKey, want[0], want[1])
		}
	}

	limited, err := st.ListDueJobDefinitions(ctx, now, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 2 {
		t.Fatalf("limited due len = %d, want 2", len(limited))
	}
	if limited[0].JobName != "a-job" || limited[0].ScopeKey != "scope-1" || limited[1].JobName != "a-job" || limited[1].ScopeKey != "scope-2" {
		t.Fatalf("unexpected limited order: %+v", limited)
	}

	// Zero limit falls back to the default and cannot exceed the max clamp.
	if lenAll, err := st.ListDueJobDefinitions(ctx, now, 0); err != nil || len(lenAll) != 3 {
		t.Fatalf("zero limit results = %d, err = %v", len(lenAll), err)
	}
}

func TestJobRunCreateDefaultsUpdateAndGet(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	created, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "directory-sync-shared", ScopeKey: "platform", Trigger: "manual",
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.UID == "" {
		t.Fatal("expected generated UID")
	}
	if created.Status != "queued" {
		t.Fatalf("Status = %q, want queued", created.Status)
	}
	if created.Attempt != 1 {
		t.Fatalf("Attempt = %d, want 1", created.Attempt)
	}

	got, err := st.GetJobRun(ctx, created.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.UID != created.UID || got.JobName != created.JobName || got.ScopeKey != created.ScopeKey ||
		got.Trigger != "manual" || got.Status != "queued" {
		t.Fatalf("unexpected stored run: %+v", got)
	}

	// Explicit status on create is preserved.
	explicit, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "job", ScopeKey: "scope", Trigger: "schedule", Status: "succeeded",
	})
	if err != nil {
		t.Fatal(err)
	}
	if explicit.Status != "succeeded" {
		t.Fatalf("explicit Status = %q, want succeeded", explicit.Status)
	}

	started := now.Add(time.Second)
	finished := now.Add(2 * time.Second)
	got.Status = "succeeded"
	got.Attempt = 2
	got.CursorBefore = "cursor-a"
	got.CursorAfter = "cursor-b"
	got.Processed = 10
	got.Succeeded = 8
	got.Failed = 1
	got.Skipped = 1
	got.Error = ""
	got.StartedAt = &started
	got.FinishedAt = &finished
	if err := st.UpdateJobRun(ctx, got); err != nil {
		t.Fatal(err)
	}
	updated, err := st.GetJobRun(ctx, created.UID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "succeeded" || updated.Attempt != 2 ||
		updated.CursorBefore != "cursor-a" || updated.CursorAfter != "cursor-b" ||
		updated.Processed != 10 || updated.Succeeded != 8 || updated.Failed != 1 || updated.Skipped != 1 {
		t.Fatalf("UpdateJobRun did not persist fields: %+v", updated)
	}
	if updated.StartedAt == nil || !updated.StartedAt.Equal(started) || updated.FinishedAt == nil || !updated.FinishedAt.Equal(finished) {
		t.Fatalf("UpdateJobRun did not persist times: %+v", updated)
	}

	if err := st.UpdateJobRun(ctx, domain.JobRun{UID: "missing", JobName: "job", ScopeKey: "scope"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing run, got %v", err)
	}
	if err := st.UpdateJobRun(ctx, domain.JobRun{UID: created.UID, ScopeKey: "platform"}); err == nil {
		t.Fatal("expected error for empty job name on update")
	}
	if err := st.UpdateJobRun(ctx, domain.JobRun{UID: created.UID, JobName: "job"}); err == nil {
		t.Fatal("expected error for empty scope key on update")
	}
	if _, err := st.GetJobRun(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := st.CreateJobRun(ctx, domain.JobRun{ScopeKey: "platform"}); err == nil {
		t.Fatal("expected error for empty job name")
	}
	if _, err := st.CreateJobRun(ctx, domain.JobRun{JobName: "job"}); err == nil {
		t.Fatal("expected error for empty scope key")
	}
}

func TestJobRunListsFilterAndLimit(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	mustCreate := func(run domain.JobRun) domain.JobRun {
		t.Helper()
		created, err := st.CreateJobRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	oldest := mustCreate(domain.JobRun{JobName: "job-a", ScopeKey: "s1", Trigger: "schedule", Status: "queued", CreatedAt: now.Add(-3 * time.Minute)})
	middle := mustCreate(domain.JobRun{JobName: "job-a", ScopeKey: "s1", Trigger: "manual", Status: "queued", CreatedAt: now.Add(-2 * time.Minute)})
	newest := mustCreate(domain.JobRun{JobName: "job-a", ScopeKey: "s1", Trigger: "schedule", Status: "queued", CreatedAt: now.Add(-time.Minute)})
	mustCreate(domain.JobRun{JobName: "job-a", ScopeKey: "s1", Trigger: "schedule", Status: "running", CreatedAt: now.Add(-4 * time.Minute)})
	jobB := mustCreate(domain.JobRun{JobName: "job-b", ScopeKey: "s2", Trigger: "schedule", Status: "queued", CreatedAt: now.Add(-5 * time.Minute)})

	queued, err := st.ListQueuedJobRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 4 {
		t.Fatalf("queued len = %d, want 4", len(queued))
	}
	if queued[0].UID != jobB.UID || queued[1].UID != oldest.UID || queued[2].UID != middle.UID || queued[3].UID != newest.UID {
		t.Fatalf("queued runs not oldest first: %+v", queued)
	}
	limitedQueued, err := st.ListQueuedJobRuns(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limitedQueued) != 2 || limitedQueued[0].UID != jobB.UID || limitedQueued[1].UID != oldest.UID {
		t.Fatalf("limited queued runs = %+v", limitedQueued)
	}

	filtered, err := st.ListJobRuns(ctx, "job-a", "s1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 2 {
		t.Fatalf("ListJobRuns len = %d, want 2", len(filtered))
	}
	if filtered[0].UID != newest.UID || filtered[1].UID != middle.UID {
		t.Fatalf("ListJobRuns should be newest first: %+v", filtered)
	}
	other, err := st.ListJobRuns(ctx, "job-b", "s2", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].JobName != "job-b" || other[0].ScopeKey != "s2" {
		t.Fatalf("filtered other = %+v", other)
	}
	none, err := st.ListJobRuns(ctx, "job-a", "missing", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no runs, got %+v", none)
	}
}

func TestJobRunPurgeFinishedOlderThanCutoff(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := now.Add(-2 * time.Hour)
	cutoff := now.Add(-time.Hour)

	mustCreate := func(run domain.JobRun) domain.JobRun {
		t.Helper()
		created, err := st.CreateJobRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	oldSucceeded := old
	mustCreate(domain.JobRun{JobName: "job", ScopeKey: "platform", Trigger: "schedule", Status: "succeeded", CreatedAt: old, UpdatedAt: old, FinishedAt: &oldSucceeded})
	oldFailed := old
	mustCreate(domain.JobRun{JobName: "job", ScopeKey: "platform", Trigger: "schedule", Status: "failed", CreatedAt: old, UpdatedAt: old, FinishedAt: &oldFailed})
	recentFinished := now.Add(-time.Minute)
	mustCreate(domain.JobRun{JobName: "job", ScopeKey: "platform", Trigger: "schedule", Status: "succeeded", CreatedAt: now, UpdatedAt: now, FinishedAt: &recentFinished})
	oldQueued := mustCreate(domain.JobRun{JobName: "job", ScopeKey: "platform", Trigger: "manual", Status: "queued", CreatedAt: old, UpdatedAt: old})
	oldRunning := mustCreate(domain.JobRun{JobName: "job", ScopeKey: "platform", Trigger: "schedule", Status: "running", CreatedAt: old, UpdatedAt: old})

	deleted, err := st.PurgeJobRuns(ctx, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("PurgeJobRuns deleted = %d, want 2", deleted)
	}

	runs, err := st.ListJobRuns(ctx, "job", "platform", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("remaining runs = %d, want 3: %+v", len(runs), runs)
	}
	seen := map[string]bool{}
	for _, r := range runs {
		seen[r.UID] = true
	}
	if !seen[oldQueued.UID] || !seen[oldRunning.UID] {
		t.Fatalf("queued/running runs were purged: %+v", runs)
	}
}

func TestJobDefinitionEnsureRefreshesDefaultsAndPreservesRuntimeState(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	def := domain.JobDefinition{
		JobName: "upgrade-job", TenantUID: "tenant-a", ScopeKey: "scope-a",
		IntervalSeconds: 30, BatchSize: 100, Enabled: true, NextRunAt: now,
	}
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	next := now.Add(30 * time.Second)
	lastRun := now
	lastSuccess := now.Add(-time.Minute)
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: next, Cursor: "cursor-preserved", LastStatus: "succeeded",
		FailureCount: 0, LastRunAt: &lastRun, LastSucceededAt: &lastSuccess,
	}); err != nil {
		t.Fatal(err)
	}
	def.IntervalSeconds = 60
	def.BatchSize = 250
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.IntervalSeconds != 60 || got.BatchSize != 250 {
		t.Fatalf("defaults were not refreshed: %+v", got)
	}
	if got.Cursor != "cursor-preserved" || !got.NextRunAt.Equal(next) || got.Status != "succeeded" || got.FailureCount != 0 {
		t.Fatalf("runtime state was overwritten: %+v", got)
	}
	if got.LastRunAt == nil || !got.LastRunAt.Equal(lastRun) || got.LastSucceededAt == nil || !got.LastSucceededAt.Equal(lastSuccess) {
		t.Fatalf("runtime timestamps were overwritten: %+v", got)
	}

	// Orphaned definitions are re-enabled by Ensure when the scope returns.
	disabled := false
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: next, Cursor: "cursor-preserved", LastStatus: "orphaned", LastError: "scope gone",
		FailureCount: 1, Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Status != "pending" || got.LastError != "" || got.Cursor != "cursor-preserved" {
		t.Fatalf("orphaned definition not restored cleanly: %+v", got)
	}

	// Explicit disablement with a non-orphaned status stays disabled.
	if err := st.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, domain.JobDefinitionUpdate{
		NextRunAt: next, LastStatus: "pending", Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	def.IntervalSeconds = 45
	if err := st.EnsureJobDefinition(ctx, def); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetJobDefinition(ctx, def.JobName, def.ScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.IntervalSeconds != 45 {
		t.Fatalf("explicit disable/refresh mismatch: %+v", got)
	}
}

func TestJobTenantFilteringAndMetadata(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	for _, def := range []domain.JobDefinition{
		{JobName: "job", TenantUID: "tenant-a", ScopeKey: "scope-a", NextRunAt: now},
		{JobName: "job", TenantUID: "tenant-b", ScopeKey: "scope-b", NextRunAt: now},
	} {
		if err := st.EnsureJobDefinition(ctx, def); err != nil {
			t.Fatal(err)
		}
	}
	defsA, err := st.ListJobDefinitionsForTenant(ctx, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(defsA) != 1 || defsA[0].TenantUID != "tenant-a" || defsA[0].ScopeKey != "scope-a" {
		t.Fatalf("tenant A definitions=%+v", defsA)
	}
	if _, err := st.ListJobDefinitionsForTenant(ctx, ""); err == nil {
		t.Fatal("expected error for empty tenant UID")
	}

	runA, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "job", TenantUID: "tenant-a", ScopeKey: "scope-a", Trigger: "schedule",
		Status: "succeeded", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if runA.TenantUID != "tenant-a" {
		t.Fatalf("run tenant metadata not persisted: %+v", runA)
	}
	if _, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: "job", TenantUID: "tenant-b", ScopeKey: "scope-b", Trigger: "schedule",
		Status: "succeeded", CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	runsA, err := st.ListJobRunsForTenant(ctx, "tenant-a", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsA) != 1 || runsA[0].UID != runA.UID || runsA[0].TenantUID != "tenant-a" {
		t.Fatalf("tenant A runs=%+v", runsA)
	}
	if _, err := st.ListJobRunsForTenant(ctx, "", "", "", 50); err == nil {
		t.Fatal("expected error for empty tenant UID on runs")
	}
}

func TestRecoverStaleJobRuns(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := now.Add(-2 * time.Hour)

	mustCreate := func(run domain.JobRun) domain.JobRun {
		t.Helper()
		created, err := st.CreateJobRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	startedOld := old
	staleRunning := mustCreate(domain.JobRun{
		JobName: "job", ScopeKey: "s1", Trigger: "schedule", Status: "running",
		StartedAt: &startedOld, CreatedAt: old, UpdatedAt: old,
	})
	staleRunningNilStart := mustCreate(domain.JobRun{
		JobName: "job", ScopeKey: "s2", Trigger: "manual", Status: "running",
		CreatedAt: old, UpdatedAt: old,
	})
	staleQueuedAt := now.Add(-48 * time.Hour)
	staleQueued := mustCreate(domain.JobRun{
		JobName: "job", TenantUID: "tenant-a", ScopeKey: "s3", Trigger: "manual",
		Status: "queued", CursorBefore: "c-before", CreatedAt: staleQueuedAt, UpdatedAt: staleQueuedAt,
	})
	recentStarted := now.Add(-time.Minute)
	recentRunning := mustCreate(domain.JobRun{
		JobName: "job", ScopeKey: "s1", Trigger: "schedule", Status: "running",
		StartedAt: &recentStarted, CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
	})
	recentQueued := mustCreate(domain.JobRun{
		JobName: "job", ScopeKey: "s4", Trigger: "manual", Status: "queued",
		CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	})

	recovered, err := st.RecoverStaleJobRuns(ctx, now.Add(-10*time.Minute), now.Add(-24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 3 {
		t.Fatalf("recovered=%d want=3: %+v", len(recovered), recovered)
	}
	for _, uid := range []string{staleRunning.UID, staleRunningNilStart.UID, staleQueued.UID} {
		got, err := st.GetJobRun(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "failed" || got.Error == "" || got.FinishedAt == nil || !got.FinishedAt.Equal(now) {
			t.Fatalf("stale run not recovered: %+v", got)
		}
	}
	staleQueuedGot, err := st.GetJobRun(ctx, staleQueued.UID)
	if err != nil {
		t.Fatal(err)
	}
	if staleQueuedGot.CursorAfter != "c-before" {
		t.Fatalf("expired queued run cursor changed: %+v", staleQueuedGot)
	}
	for _, uid := range []string{recentRunning.UID, recentQueued.UID} {
		got, err := st.GetJobRun(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == "failed" || got.FinishedAt != nil {
			t.Fatalf("recent run was wrongly recovered: %+v", got)
		}
	}

	// Recovered runs are terminal and can be purged after retention; recent
	// queued/running runs remain protected.
	purged, err := st.PurgeJobRuns(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if purged != 3 {
		t.Fatalf("purged=%d want=3", purged)
	}
	for _, uid := range []string{recentRunning.UID, recentQueued.UID} {
		if _, err := st.GetJobRun(ctx, uid); err != nil {
			t.Fatalf("recent run %s was purged: %v", uid, err)
		}
	}
}

func TestJobStoreTrimsKeysWildcardLimitAndError(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := st.EnsureJobDefinition(ctx, domain.JobDefinition{
		JobName: "  trim-job  ", ScopeKey: " scope ", TenantUID: " t1 ",
		IntervalSeconds: 30, BatchSize: 10, Enabled: true, NextRunAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	def, err := st.GetJobDefinition(ctx, " trim-job ", " scope ")
	if err != nil || def.JobName != "trim-job" || def.ScopeKey != "scope" || def.TenantUID != "t1" {
		t.Fatalf("trimmed definition=%+v err=%v", def, err)
	}
	run, err := st.CreateJobRun(ctx, domain.JobRun{
		JobName: " trim-job ", ScopeKey: " scope ", TenantUID: " t1 ", Status: "failed",
		Error: "initial error", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || run.JobName != "trim-job" || run.ScopeKey != "scope" {
		t.Fatalf("trimmed run=%+v err=%v", run, err)
	}
	run.Error = "non-empty persisted error"
	if err := st.UpdateJobRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetJobRun(ctx, run.UID)
	if err != nil || got.Error != "non-empty persisted error" {
		t.Fatalf("persisted error=%q err=%v", got.Error, err)
	}
	all, err := st.ListJobRuns(ctx, "", "", 0)
	if err != nil || len(all) != 1 || all[0].UID != run.UID {
		t.Fatalf("wildcard runs=%+v err=%v", all, err)
	}
	if clampJobLimit(0) != 50 || clampJobLimit(501) != 500 || clampJobLimit(7) != 7 {
		t.Fatalf("limit clamp: %d %d %d", clampJobLimit(0), clampJobLimit(501), clampJobLimit(7))
	}
}
