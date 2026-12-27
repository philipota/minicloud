package jobs

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	minJobInterval       = 5 * time.Second
	defaultJobInterval   = 30 * time.Second
	defaultJobBatchSize  = 100
	maxDuePerRun         = 32
	maxQueuedRunsPerTick = 100
	maxRetryBackoff      = 15 * time.Minute
)

// Report summarizes one scheduler tick. Runs counts executed runs and
// Succeeded/Failed count their terminal outcomes; Errors holds sanitized
// isolated handler/scope errors.
type Report struct {
	Definitions int      `json:"definitions"`
	Due         int      `json:"due"`
	Runs        int      `json:"runs"`
	Succeeded   int      `json:"succeeded"`
	Failed      int      `json:"failed"`
	Errors      []string `json:"errors,omitempty"`
}

// Scheduler persists job definitions/runs and executes registered handlers.
type Scheduler struct {
	Store *store.Store
	Audit *audit.Logger
	Now   func() time.Time

	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewScheduler builds an empty scheduler backed by st and al.
func NewScheduler(st *store.Store, al *audit.Logger) *Scheduler {
	return &Scheduler{
		Store:    st,
		Audit:    al,
		Now:      time.Now,
		handlers: make(map[string]Handler),
	}
}

// Register adds a handler. Handler names must be non-empty and unique.
func (s *Scheduler) Register(h Handler) error {
	if s == nil {
		return errors.New("scheduler required")
	}
	if isNilHandler(h) {
		return errors.New("handler required")
	}
	name := h.Name()
	if strings.TrimSpace(name) == "" {
		return errors.New("handler name required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handlers == nil {
		s.handlers = make(map[string]Handler)
	}
	if _, exists := s.handlers[name]; exists {
		return fmt.Errorf("handler %q already registered", name)
	}
	s.handlers[name] = h
	return nil
}

func isNilHandler(h Handler) bool {
	if h == nil {
		return true
	}
	v := reflect.ValueOf(h)
	switch v.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

func (s *Scheduler) handler(name string) (Handler, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.handlers[name]
	return h, ok
}

func (s *Scheduler) sortedHandlers() []Handler {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	names := make([]string, 0, len(s.handlers))
	for name := range s.handlers {
		names = append(names, name)
	}
	handlers := make(map[string]Handler, len(s.handlers))
	for name, h := range s.handlers {
		handlers[name] = h
	}
	s.mu.RUnlock()
	sort.Strings(names)
	out := make([]Handler, 0, len(names))
	for _, name := range names {
		out = append(out, handlers[name])
	}
	return out
}

func (s *Scheduler) clock() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// List returns all persisted job definitions ordered by job then scope.
func (s *Scheduler) List(ctx context.Context) ([]domain.JobDefinition, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("store required")
	}
	return s.Store.ListJobDefinitions(ctx)
}

// ListRuns returns job runs filtered by optional job/scope, newest first.
func (s *Scheduler) ListRuns(ctx context.Context, jobName, scopeKey string, limit int) ([]domain.JobRun, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("store required")
	}
	return s.Store.ListJobRuns(ctx, jobName, scopeKey, limit)
}

// RunOnce seeds definitions for registered handlers, drains queued manual
// runs oldest first, then executes due scheduled definitions. Handler/scope
// failures are isolated and reported instead of aborting the tick.
func (s *Scheduler) RunOnce(ctx context.Context, now time.Time) (Report, error) {
	report := Report{}
	if s == nil || s.Store == nil {
		return report, errors.New("store required")
	}
	if now.IsZero() {
		now = s.clock()
	} else {
		now = now.UTC()
	}

	type scopedKey struct {
		jobName  string
		scopeKey string
	}
	scopes := make(map[scopedKey]Scope)

	// 1) Ensure one definition per handler/scope.
	for _, h := range s.sortedHandlers() {
		if err := ctx.Err(); err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			return report, err
		}
		handlerScopes, err := h.Scopes(ctx)
		if err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			continue
		}
		interval := h.DefaultInterval()
		if interval < minJobInterval {
			interval = minJobInterval
		}
		intervalSeconds := int(interval / time.Second)
		if time.Duration(intervalSeconds)*time.Second < interval {
			intervalSeconds++
		}
		if intervalSeconds < int(minJobInterval/time.Second) {
			intervalSeconds = int(minJobInterval / time.Second)
		}
		batch := h.DefaultBatchSize()
		if batch <= 0 {
			batch = defaultJobBatchSize
		}
		for _, scope := range handlerScopes {
			scopes[scopedKey{jobName: h.Name(), scopeKey: scope.Key}] = scope
			def := domain.JobDefinition{
				JobName:         h.Name(),
				ScopeKey:        scope.Key,
				Status:          "pending",
				IntervalSeconds: intervalSeconds,
				BatchSize:       batch,
				Enabled:         true,
				NextRunAt:       now,
			}
			if err := s.Store.EnsureJobDefinition(ctx, def); err != nil {
				report.Errors = append(report.Errors, SanitizeError(err))
				continue
			}
			report.Definitions++
		}
	}

	// 2) Process queued manual runs oldest first.
	queued, err := s.Store.ListQueuedJobRuns(ctx, maxQueuedRunsPerTick)
	if err != nil {
		report.Errors = append(report.Errors, SanitizeError(err))
		return report, err
	}
	for _, run := range queued {
		if err := ctx.Err(); err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			return report, err
		}
		h, _ := s.handler(run.JobName)
		scope := scopes[scopedKey{jobName: run.JobName, scopeKey: run.ScopeKey}]
		if scope.Key == "" {
			scope.Key = run.ScopeKey
		}
		cursor := run.CursorBefore
		if def, defErr := s.Store.GetJobDefinition(ctx, run.JobName, run.ScopeKey); defErr == nil {
			cursor = def.Cursor
		}

		started := now
		run.Status = "running"
		run.StartedAt = &started
		run.Error = ""
		if err := s.Store.UpdateJobRun(ctx, run); err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			continue
		}

		var result Result
		if h == nil {
			err = fmt.Errorf("job handler not registered: %s", run.JobName)
		} else {
			result, err = h.Run(ctx, scope, cursor)
		}
		finished := now
		run.FinishedAt = &finished
		applyResult(&run, result)
		if err != nil {
			safe := SanitizeError(err)
			run.Status = "failed"
			run.Error = safe
			run.CursorAfter = run.CursorBefore
			report.Failed++
			report.Errors = append(report.Errors, safe)
		} else {
			run.Status = "succeeded"
			run.Error = ""
			if result.Cursor != "" {
				run.CursorAfter = result.Cursor
			} else {
				run.CursorAfter = cursor
			}
			report.Succeeded++
		}
		report.Runs++
		if updateErr := s.Store.UpdateJobRun(ctx, run); updateErr != nil {
			report.Errors = append(report.Errors, SanitizeError(updateErr))
		}
		// Manual triggers are already audited as jobs.run.manual; keep an
		// explicit jobs.run audit only for failed manual executions to avoid
		// duplicate success events.
		if run.Status == "failed" || run.Error != "" {
			s.auditRun(ctx, run, scope)
		}
	}

	// 3) Process due scheduled definitions.
	due, err := s.Store.ListDueJobDefinitions(ctx, now, maxDuePerRun)
	if err != nil {
		report.Errors = append(report.Errors, SanitizeError(err))
		return report, err
	}
	report.Due = len(due)
	for _, def := range due {
		if err := ctx.Err(); err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			return report, err
		}
		started := now
		run := domain.JobRun{
			JobName:      def.JobName,
			ScopeKey:     def.ScopeKey,
			Trigger:      "schedule",
			Status:       "running",
			CursorBefore: def.Cursor,
			Attempt:      def.FailureCount + 1,
			StartedAt:    &started,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if run.Attempt <= 0 {
			run.Attempt = 1
		}
		created, createErr := s.Store.CreateJobRun(ctx, run)
		if createErr != nil {
			report.Errors = append(report.Errors, SanitizeError(createErr))
			continue
		}
		run = created

		h, _ := s.handler(def.JobName)
		scope := scopes[scopedKey{jobName: def.JobName, scopeKey: def.ScopeKey}]
		if scope.Key == "" {
			scope.Key = def.ScopeKey
		}

		var result Result
		var runErr error
		if h == nil {
			runErr = fmt.Errorf("job handler not registered: %s", def.JobName)
		} else {
			result, runErr = h.Run(ctx, scope, def.Cursor)
		}
		finished := now
		run.FinishedAt = &finished
		applyResult(&run, result)

		interval := time.Duration(def.IntervalSeconds) * time.Second
		if interval <= 0 {
			interval = defaultJobInterval
		}
		previousStatus := def.Status
		lastRunAt := now
		if runErr != nil {
			safe := SanitizeError(runErr)
			run.Status = "failed"
			run.Error = safe
			cursorAfter := failureCursor(result, def.Cursor)
			run.CursorAfter = cursorAfter
			report.Failed++
			report.Errors = append(report.Errors, safe)

			failureCount := def.FailureCount + 1
			upd := domain.JobDefinitionUpdate{
				NextRunAt:    now.Add(retryBackoff(interval, failureCount)),
				Cursor:       cursorAfter,
				LastStatus:   "failed",
				LastError:    safe,
				FailureCount: failureCount,
				LastRunAt:    &lastRunAt,
			}
			if updateErr := s.Store.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, upd); updateErr != nil {
				report.Errors = append(report.Errors, SanitizeError(updateErr))
			}
		} else {
			run.Error = ""
			cursor := def.Cursor
			if result.Cursor != "" {
				cursor = result.Cursor
			}
			run.CursorAfter = cursor
			run.Status = "succeeded"
			report.Succeeded++

			upd := domain.JobDefinitionUpdate{
				NextRunAt:       now.Add(interval),
				Cursor:          cursor,
				LastStatus:      "succeeded",
				LastError:       "",
				FailureCount:    0,
				LastRunAt:       &lastRunAt,
				LastSucceededAt: &lastRunAt,
			}
			if updateErr := s.Store.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, upd); updateErr != nil {
				report.Errors = append(report.Errors, SanitizeError(updateErr))
			}
		}
		report.Runs++
		if updateErr := s.Store.UpdateJobRun(ctx, run); updateErr != nil {
			report.Errors = append(report.Errors, SanitizeError(updateErr))
		}
		// Audit significant scheduled outcomes only: every failure and the
		// transition from a non-succeeded status (e.g. pending/failed) to
		// succeeded. Repeated successful or skipped ticks must not append
		// jobs.run events.
		if run.Status == "failed" || run.Error != "" || previousStatus != "succeeded" {
			s.auditRun(ctx, run, scope)
		}
	}

	return report, nil
}

func applyResult(run *domain.JobRun, result Result) {
	run.Processed = result.Processed
	run.Succeeded = result.Succeeded
	run.Failed = result.Failed
	run.Skipped = result.Skipped
}

// failureCursor preserves the previous cursor when an attempt made no
// progress, but persists partial progress (at least one succeeded or skipped
// item) so one persistently failing account cannot pin a batched job to the
// same slice forever. The run still fails and its error is recorded/sanitized.
func failureCursor(result Result, previous string) string {
	if strings.TrimSpace(result.Cursor) == "" {
		return previous
	}
	if result.Succeeded > 0 || result.Skipped > 0 {
		return result.Cursor
	}
	return previous
}

func retryBackoff(interval time.Duration, failureCount int) time.Duration {
	if interval <= 0 {
		interval = defaultJobInterval
	}
	if failureCount < 1 {
		failureCount = 1
	}
	backoff := interval
	for i := 1; i < failureCount; i++ {
		if backoff >= maxRetryBackoff/2 {
			return maxRetryBackoff
		}
		backoff *= 2
	}
	if backoff > maxRetryBackoff {
		return maxRetryBackoff
	}
	return backoff
}

func (s *Scheduler) auditRun(ctx context.Context, run domain.JobRun, scope Scope) {
	if s == nil || s.Audit == nil {
		return
	}
	result := "Succeeded"
	details := map[string]any{
		"jobName":      run.JobName,
		"scopeKey":     run.ScopeKey,
		"runUid":       run.UID,
		"trigger":      run.Trigger,
		"status":       run.Status,
		"attempt":      run.Attempt,
		"processed":    run.Processed,
		"succeeded":    run.Succeeded,
		"failed":       run.Failed,
		"skipped":      run.Skipped,
		"cursorBefore": run.CursorBefore,
		"cursorAfter":  run.CursorAfter,
	}
	if run.Status == "failed" || run.Error != "" {
		result = "Failed"
		details["error"] = SanitizeError(errors.New(run.Error))
	}
	_ = s.Audit.Record(ctx, domain.AuditEvent{
		TenantUID:  scope.TenantUID,
		ActorUID:   "system",
		Action:     "jobs.run",
		TargetUID:  run.UID,
		TargetKind: "job_run",
		Result:     result,
		Details:    details,
	})
}

func (s *Scheduler) auditManualTrigger(ctx context.Context, run domain.JobRun, actor string) {
	if s == nil || s.Audit == nil {
		return
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	_ = s.Audit.Record(ctx, domain.AuditEvent{
		ActorUID:   actor,
		Action:     "jobs.run.manual",
		TargetUID:  run.UID,
		TargetKind: "job_run",
		Result:     "Succeeded",
		Details: map[string]any{
			"jobName":  run.JobName,
			"scopeKey": run.ScopeKey,
			"runUid":   run.UID,
			"trigger":  run.Trigger,
			"status":   run.Status,
		},
	})
}

// Trigger queues a manual run for an already registered handler and seeded
// definition. It never executes the handler inline.
func (s *Scheduler) Trigger(ctx context.Context, jobName, scopeKey, actor string) (domain.JobRun, error) {
	if s == nil || s.Store == nil {
		return domain.JobRun{}, errors.New("store required")
	}
	if _, ok := s.handler(jobName); !ok {
		return domain.JobRun{}, fmt.Errorf("job handler not registered: %s", jobName)
	}
	def, err := s.Store.GetJobDefinition(ctx, jobName, scopeKey)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.JobRun{}, fmt.Errorf("job definition not found: %s/%s", jobName, scopeKey)
		}
		return domain.JobRun{}, err
	}
	now := s.clock()
	run, err := s.Store.CreateJobRun(ctx, domain.JobRun{
		JobName:      jobName,
		ScopeKey:     scopeKey,
		Trigger:      "manual",
		Status:       "queued",
		CursorBefore: def.Cursor,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return domain.JobRun{}, err
	}
	s.auditManualTrigger(ctx, run, actor)
	return run, nil
}
