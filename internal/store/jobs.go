package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/jobdefinition"
	"github.com/philipota/minicloud/internal/store/ent/jobrun"
)

const (
	defaultJobListLimit = 50
	maxJobListLimit     = 500
)

func normalizeJobKey(jobName, scopeKey string) (string, string, error) {
	jobName = strings.TrimSpace(jobName)
	scopeKey = strings.TrimSpace(scopeKey)
	if jobName == "" {
		return "", "", errors.New("job name required")
	}
	if scopeKey == "" {
		return "", "", errors.New("scope key required")
	}
	return jobName, scopeKey, nil
}

func clampJobLimit(limit int) int {
	if limit <= 0 {
		return defaultJobListLimit
	}
	if limit > maxJobListLimit {
		return maxJobListLimit
	}
	return limit
}

func jobDefinitionFromEnt(e *ent.JobDefinition) domain.JobDefinition {
	return domain.JobDefinition{
		JobName: e.JobName, TenantUID: e.TenantUID, ScopeKey: e.ScopeKey, Status: e.Status,
		LastError: e.LastError, Cursor: e.Cursor,
		IntervalSeconds: e.IntervalSeconds, BatchSize: e.BatchSize,
		FailureCount: e.FailureCount, Enabled: e.Enabled,
		NextRunAt: e.NextRunAt, LastRunAt: e.LastRunAt,
		LastSucceededAt: e.LastSucceededAt,
		CreatedAt:       e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func jobRunFromEnt(e *ent.JobRun) domain.JobRun {
	return domain.JobRun{
		UID: e.UID, JobName: e.JobName, TenantUID: e.TenantUID, ScopeKey: e.ScopeKey,
		Trigger: e.Trigger, Status: e.Status,
		CursorBefore: e.CursorBefore, CursorAfter: e.CursorAfter,
		Error:     e.Error,
		Processed: e.Processed, Succeeded: e.Succeeded,
		Failed: e.Failed, Skipped: e.Skipped, Attempt: e.Attempt,
		StartedAt: e.StartedAt, FinishedAt: e.FinishedAt,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

// EnsureJobDefinition inserts a job definition if the (job_name, scope_key)
// pair does not exist yet. For an existing definition it reconciles handler
// defaults (interval, batch size, tenant metadata) and re-enables a previously
// orphaned definition, while preserving runtime state, cursor, failure count,
// timestamps and explicit enabled/disabled choices.
// New definitions are always created enabled: def.Enabled is ignored because a
// zero-value bool cannot distinguish an omitted value from an explicit false.
// Callers disable a definition explicitly through UpdateJobDefinition.
func (s *Store) EnsureJobDefinition(ctx context.Context, def domain.JobDefinition) error {
	var err error
	def.JobName, def.ScopeKey, err = normalizeJobKey(def.JobName, def.ScopeKey)
	if err != nil {
		return err
	}
	if def.IntervalSeconds <= 0 {
		def.IntervalSeconds = 30
	}
	if def.BatchSize <= 0 {
		def.BatchSize = 100
	}
	if def.Status == "" {
		def.Status = "pending"
	}
	if def.FailureCount < 0 {
		def.FailureCount = 0
	}
	tenantUID := strings.TrimSpace(def.TenantUID)

	existing, err := s.client.JobDefinition.Query().
		Where(
			jobdefinition.JobNameEQ(def.JobName),
			jobdefinition.ScopeKeyEQ(def.ScopeKey),
		).
		Only(ctx)
	if err == nil {
		update := existing.Update()
		changed := false
		if existing.IntervalSeconds != def.IntervalSeconds {
			update.SetIntervalSeconds(def.IntervalSeconds)
			changed = true
		}
		if existing.BatchSize != def.BatchSize {
			update.SetBatchSize(def.BatchSize)
			changed = true
		}
		if tenantUID != "" && existing.TenantUID != tenantUID {
			update.SetTenantUID(tenantUID)
			changed = true
		}
		if existing.Status == "orphaned" {
			update.SetEnabled(true).SetStatus("pending").SetLastError("")
			changed = true
		}
		if !changed {
			return nil
		}
		update.SetUpdatedAt(nowUTC())
		_, err = update.Save(ctx)
		return err
	}
	if !entIsNotFound(err) {
		return err
	}

	now := nowUTC()
	if def.CreatedAt.IsZero() {
		def.CreatedAt = now
	}
	if def.UpdatedAt.IsZero() {
		def.UpdatedAt = def.CreatedAt
	}
	if def.NextRunAt.IsZero() {
		def.NextRunAt = now
	}
	_, err = s.client.JobDefinition.Create().
		SetJobName(def.JobName).SetTenantUID(tenantUID).SetScopeKey(def.ScopeKey).
		SetIntervalSeconds(def.IntervalSeconds).SetBatchSize(def.BatchSize).
		SetEnabled(true).SetCursor(def.Cursor).SetStatus(def.Status).
		SetLastError(def.LastError).SetFailureCount(def.FailureCount).
		SetNextRunAt(def.NextRunAt).
		SetNillableLastRunAt(def.LastRunAt).
		SetNillableLastSucceededAt(def.LastSucceededAt).
		SetCreatedAt(def.CreatedAt).SetUpdatedAt(def.UpdatedAt).
		Save(ctx)
	if err != nil {
		if entIsConstraintError(err) {
			exists, queryErr := s.client.JobDefinition.Query().
				Where(
					jobdefinition.JobNameEQ(def.JobName),
					jobdefinition.ScopeKeyEQ(def.ScopeKey),
				).
				Exist(ctx)
			if queryErr == nil && exists {
				return nil
			}
		}
		return mapConstraint(err)
	}
	return nil
}

func (s *Store) GetJobDefinition(ctx context.Context, jobName, scopeKey string) (domain.JobDefinition, error) {
	var err error
	jobName, scopeKey, err = normalizeJobKey(jobName, scopeKey)
	if err != nil {
		return domain.JobDefinition{}, err
	}
	e, err := s.client.JobDefinition.Query().
		Where(
			jobdefinition.JobNameEQ(jobName),
			jobdefinition.ScopeKeyEQ(scopeKey),
		).
		Only(ctx)
	if err != nil {
		return domain.JobDefinition{}, mapNotFound(err)
	}
	return jobDefinitionFromEnt(e), nil
}

func (s *Store) ListJobDefinitions(ctx context.Context) ([]domain.JobDefinition, error) {
	rows, err := s.client.JobDefinition.Query().
		Order(
			jobdefinition.ByJobName(),
			jobdefinition.ByScopeKey(),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.JobDefinition, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobDefinitionFromEnt(row))
	}
	return out, nil
}

// ListJobDefinitionsForTenant returns the persisted definitions owned by one
// tenant, ordered by job then scope.
func (s *Store) ListJobDefinitionsForTenant(ctx context.Context, tenantUID string) ([]domain.JobDefinition, error) {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return nil, errors.New("tenant uid required")
	}
	rows, err := s.client.JobDefinition.Query().
		Where(jobdefinition.TenantUIDEQ(tenantUID)).
		Order(
			jobdefinition.ByJobName(),
			jobdefinition.ByScopeKey(),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.JobDefinition, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobDefinitionFromEnt(row))
	}
	return out, nil
}

func (s *Store) ListDueJobDefinitions(ctx context.Context, now time.Time, limit int) ([]domain.JobDefinition, error) {
	if now.IsZero() {
		now = nowUTC()
	}
	rows, err := s.client.JobDefinition.Query().
		Where(
			jobdefinition.EnabledEQ(true),
			jobdefinition.NextRunAtLTE(now),
		).
		Order(
			jobdefinition.ByNextRunAt(),
			jobdefinition.ByJobName(),
			jobdefinition.ByScopeKey(),
		).
		Limit(clampJobLimit(limit)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.JobDefinition, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobDefinitionFromEnt(row))
	}
	return out, nil
}

func (s *Store) UpdateJobDefinition(ctx context.Context, jobName, scopeKey string, upd domain.JobDefinitionUpdate) error {
	var err error
	jobName, scopeKey, err = normalizeJobKey(jobName, scopeKey)
	if err != nil {
		return err
	}
	now := nowUTC()
	if upd.NextRunAt.IsZero() {
		upd.NextRunAt = now
	}
	update := s.client.JobDefinition.Update().
		Where(
			jobdefinition.JobNameEQ(jobName),
			jobdefinition.ScopeKeyEQ(scopeKey),
		).
		SetNextRunAt(upd.NextRunAt).
		SetCursor(upd.Cursor).
		SetStatus(upd.LastStatus).
		SetLastError(upd.LastError).
		SetFailureCount(upd.FailureCount).
		SetUpdatedAt(now)
	if upd.Enabled != nil {
		update.SetEnabled(*upd.Enabled)
	}
	if upd.LastRunAt != nil {
		lastRunAt := *upd.LastRunAt
		if lastRunAt.IsZero() {
			lastRunAt = now
		}
		update.SetLastRunAt(lastRunAt)
	}
	if upd.LastSucceededAt != nil {
		lastSucceededAt := *upd.LastSucceededAt
		if lastSucceededAt.IsZero() {
			lastSucceededAt = now
		}
		update.SetLastSucceededAt(lastSucceededAt)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return mapConstraint(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateJobRun(ctx context.Context, run domain.JobRun) (domain.JobRun, error) {
	var err error
	run.JobName, run.ScopeKey, err = normalizeJobKey(run.JobName, run.ScopeKey)
	if err != nil {
		return domain.JobRun{}, err
	}
	if run.UID == "" {
		uid, err := domain.NewUID()
		if err != nil {
			return domain.JobRun{}, err
		}
		run.UID = uid
	}
	now := nowUTC()
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	if run.UpdatedAt.IsZero() {
		run.UpdatedAt = run.CreatedAt
	}
	if run.Status == "" {
		run.Status = "queued"
	}
	if run.Attempt <= 0 {
		run.Attempt = 1
	}
	e, err := s.client.JobRun.Create().
		SetUID(run.UID).SetJobName(run.JobName).SetTenantUID(strings.TrimSpace(run.TenantUID)).SetScopeKey(run.ScopeKey).
		SetTrigger(run.Trigger).SetStatus(run.Status).SetAttempt(run.Attempt).
		SetCursorBefore(run.CursorBefore).SetCursorAfter(run.CursorAfter).
		SetProcessed(run.Processed).SetSucceeded(run.Succeeded).
		SetFailed(run.Failed).SetSkipped(run.Skipped).SetError(run.Error).
		SetNillableStartedAt(run.StartedAt).SetNillableFinishedAt(run.FinishedAt).
		SetCreatedAt(run.CreatedAt).SetUpdatedAt(run.UpdatedAt).
		Save(ctx)
	if err != nil {
		return domain.JobRun{}, mapConstraint(err)
	}
	return jobRunFromEnt(e), nil
}

func (s *Store) UpdateJobRun(ctx context.Context, run domain.JobRun) error {
	if strings.TrimSpace(run.UID) == "" {
		return errors.New("job run uid required")
	}
	var err error
	run.JobName, run.ScopeKey, err = normalizeJobKey(run.JobName, run.ScopeKey)
	if err != nil {
		return err
	}
	if run.Attempt <= 0 {
		run.Attempt = 1
	}
	update := s.client.JobRun.Update().
		Where(jobrun.UIDEQ(run.UID)).
		SetJobName(run.JobName).SetTenantUID(strings.TrimSpace(run.TenantUID)).SetScopeKey(run.ScopeKey).
		SetTrigger(run.Trigger).SetStatus(run.Status).SetAttempt(run.Attempt).
		SetCursorBefore(run.CursorBefore).SetCursorAfter(run.CursorAfter).
		SetProcessed(run.Processed).SetSucceeded(run.Succeeded).
		SetFailed(run.Failed).SetSkipped(run.Skipped).SetError(run.Error).
		SetUpdatedAt(nowUTC())
	if run.StartedAt != nil {
		update.SetStartedAt(*run.StartedAt)
	}
	if run.FinishedAt != nil {
		update.SetFinishedAt(*run.FinishedAt)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return mapConstraint(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetJobRun(ctx context.Context, uid string) (domain.JobRun, error) {
	e, err := s.client.JobRun.Query().Where(jobrun.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.JobRun{}, mapNotFound(err)
	}
	return jobRunFromEnt(e), nil
}

func (s *Store) ListQueuedJobRuns(ctx context.Context, limit int) ([]domain.JobRun, error) {
	rows, err := s.client.JobRun.Query().
		Where(jobrun.StatusEQ("queued")).
		Order(
			jobrun.ByCreatedAt(),
			jobrun.ByUID(),
		).
		Limit(clampJobLimit(limit)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobRunFromEnt(row))
	}
	return out, nil
}

// ListJobRuns returns runs newest first. Empty jobName/scopeKey act as
// wildcard filters.
func (s *Store) ListJobRuns(ctx context.Context, jobName, scopeKey string, limit int) ([]domain.JobRun, error) {
	jobName = strings.TrimSpace(jobName)
	scopeKey = strings.TrimSpace(scopeKey)
	query := s.client.JobRun.Query()
	if jobName != "" {
		query = query.Where(jobrun.JobNameEQ(jobName))
	}
	if scopeKey != "" {
		query = query.Where(jobrun.ScopeKeyEQ(scopeKey))
	}
	rows, err := query.
		Order(
			ent.Desc(jobrun.FieldCreatedAt),
			ent.Desc(jobrun.FieldUID),
		).
		Limit(clampJobLimit(limit)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobRunFromEnt(row))
	}
	return out, nil
}

// ListJobRunsForTenant returns job runs owned by one tenant, filtered by
// optional job/scope, newest first.
func (s *Store) ListJobRunsForTenant(ctx context.Context, tenantUID, jobName, scopeKey string, limit int) ([]domain.JobRun, error) {
	items, _, err := s.ListJobRunsForTenantPage(ctx, tenantUID, jobName, scopeKey, clampJobLimit(limit), 0)
	return items, err
}

// ListJobRunsForTenantPage returns one page of tenant job runs newest first
// along with the total number of matching runs.
func (s *Store) ListJobRunsForTenantPage(ctx context.Context, tenantUID, jobName, scopeKey string, limit, offset int) ([]domain.JobRun, int, error) {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return nil, 0, errors.New("tenant uid required")
	}
	if offset < 0 {
		offset = 0
	}
	base := s.client.JobRun.Query().Where(jobrun.TenantUIDEQ(tenantUID))
	jobName = strings.TrimSpace(jobName)
	scopeKey = strings.TrimSpace(scopeKey)
	if jobName != "" {
		base = base.Where(jobrun.JobNameEQ(jobName))
	}
	if scopeKey != "" {
		base = base.Where(jobrun.ScopeKeyEQ(scopeKey))
	}
	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := base.Order(
		ent.Desc(jobrun.FieldCreatedAt),
		ent.Desc(jobrun.FieldUID),
	)
	if limit > 0 {
		query = query.Limit(clampJobLimit(limit)).Offset(offset)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobRunFromEnt(row))
	}
	return out, total, nil
}

const (
	staleRunningRunError = "job run interrupted: stale running run recovered after crash or lease loss"
	staleQueuedRunError  = "job run expired: stale queued run removed after timeout"
)

// RecoverStaleJobRuns fails running runs stuck since before runningBefore and
// queued runs older than queuedBefore so crash/lease-loss leftovers cannot stay
// active forever. It is called by the scheduler while it holds the leader lease.
func (s *Store) RecoverStaleJobRuns(ctx context.Context, runningBefore, queuedBefore, now time.Time) ([]domain.JobRun, error) {
	if now.IsZero() {
		now = nowUTC()
	}
	recovered := make([]domain.JobRun, 0)
	if !runningBefore.IsZero() {
		rows, err := s.client.JobRun.Query().
			Where(
				jobrun.StatusEQ("running"),
				jobrun.Or(
					jobrun.And(
						jobrun.StartedAtNotNil(),
						jobrun.StartedAtLT(runningBefore),
					),
					jobrun.And(
						jobrun.StartedAtIsNil(),
						jobrun.UpdatedAtLT(runningBefore),
					),
				),
			).
			Order(jobrun.ByCreatedAt(), jobrun.ByUID()).
			All(ctx)
		if err != nil {
			return recovered, err
		}
		for _, row := range rows {
			updated, err := row.Update().
				SetStatus("failed").
				SetError(staleRunningRunError).
				SetFinishedAt(now).
				SetUpdatedAt(now).
				Save(ctx)
			if err != nil {
				return recovered, mapConstraint(err)
			}
			recovered = append(recovered, jobRunFromEnt(updated))
		}
	}
	if !queuedBefore.IsZero() {
		rows, err := s.client.JobRun.Query().
			Where(
				jobrun.StatusEQ("queued"),
				jobrun.CreatedAtLT(queuedBefore),
			).
			Order(jobrun.ByCreatedAt(), jobrun.ByUID()).
			All(ctx)
		if err != nil {
			return recovered, err
		}
		for _, row := range rows {
			updated, err := row.Update().
				SetStatus("failed").
				SetError(staleQueuedRunError).
				SetCursorAfter(row.CursorBefore).
				SetFinishedAt(now).
				SetUpdatedAt(now).
				Save(ctx)
			if err != nil {
				return recovered, mapConstraint(err)
			}
			recovered = append(recovered, jobRunFromEnt(updated))
		}
	}
	return recovered, nil
}

// PurgeJobRuns deletes finished runs older than the cutoff, preserving queued
// and running runs regardless of age.
func (s *Store) PurgeJobRuns(ctx context.Context, before time.Time) (int64, error) {
	if before.IsZero() {
		before = nowUTC()
	}
	n, err := s.client.JobRun.Delete().
		Where(
			jobrun.StatusNotIn("queued", "running"),
			jobrun.Or(
				jobrun.And(
					jobrun.FinishedAtNotNil(),
					jobrun.FinishedAtLT(before),
				),
				jobrun.And(
					jobrun.FinishedAtIsNil(),
					jobrun.UpdatedAtLT(before),
				),
			),
		).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return int64(n), nil
}
