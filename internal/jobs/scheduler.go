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

var (
	// ErrTenantRequired is returned when a tenant-scoped trigger lacks tenant ownership.
	ErrTenantRequired = errors.New("tenant uid required")
	// ErrHandlerNotRegistered is returned when a manual trigger targets an unknown handler.
	ErrHandlerNotRegistered = errors.New("job handler not registered")
	// ErrJobNotFound is returned when a job definition is missing or belongs to another tenant.
	ErrJobNotFound = errors.New("job definition not found")
	// ErrScopeUnavailable is returned when a queued run's scope is no longer returned by its handler.
	ErrScopeUnavailable = errors.New("job scope unavailable")
	// ErrJobDisabled is returned when a manual trigger targets a disabled or orphaned definition.
	ErrJobDisabled = errors.New("job disabled")
)

const (
	minJobInterval       = 5 * time.Second
	defaultJobInterval   = 30 * time.Second
	defaultJobBatchSize  = 100
	maxDuePerRun         = 32
	maxQueuedRunsPerTick = 100
	maxRetryBackoff      = 15 * time.Minute
	staleRunningRunAge   = 10 * time.Minute
	staleQueuedRunAge    = time.Hour
	orphanedHandlerError = "job handler not registered"
	orphanedScopeError   = "job scope no longer available"
)

// Report summarizes one scheduler tick. Runs counts executed runs and
// Succeeded/Failed count their terminal outcomes; Errors holds sanitized
// isolated handler/scope errors.
type Report struct {
	Definitions int      `json:"definitions"` // handler scopes ensured during this tick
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
	runMu    sync.Mutex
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

// ListForTenant returns the persisted job definitions owned by one tenant.
func (s *Scheduler) ListForTenant(ctx context.Context, tenantUID string) ([]domain.JobDefinition, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("store required")
	}
	return s.Store.ListJobDefinitionsForTenant(ctx, tenantUID)
}

// ListRuns returns job runs filtered by optional job/scope, newest first.
func (s *Scheduler) ListRuns(ctx context.Context, jobName, scopeKey string, limit int) ([]domain.JobRun, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("store required")
	}
	return s.Store.ListJobRuns(ctx, jobName, scopeKey, limit)
}

// ListRunsForTenant returns one tenant's job runs filtered by optional
// job/scope, newest first.
func (s *Scheduler) ListRunsForTenant(ctx context.Context, tenantUID, jobName, scopeKey string, limit int) ([]domain.JobRun, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("store required")
	}
	return s.Store.ListJobRunsForTenant(ctx, tenantUID, jobName, scopeKey, limit)
}

// RunOnce recovers stale running/queued runs, seeds definitions for
// registered handlers, drains queued manual runs oldest first, then executes
// due scheduled definitions whose scope is still returned by the handler.
// Handler/scope failures are isolated and reported instead of aborting the
// tick; orphaned definitions are disabled rather than retried forever.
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
	s.runMu.Lock()
	defer s.runMu.Unlock()

	recovered, err := s.Store.RecoverStaleJobRuns(
		ctx,
		now.Add(-staleRunningRunAge),
		now.Add(-staleQueuedRunAge),
		now,
	)
	if err != nil {
		report.Errors = append(report.Errors, SanitizeError(err))
		return report, err
	}
	for _, run := range recovered {
		s.auditRun(ctx, run, Scope{Key: run.ScopeKey, TenantUID: run.TenantUID})
	}

	type scopedKey struct {
		jobName  string
		scopeKey string
	}
	type handlerState struct {
		handler   Handler
		scopes    map[string]Scope
		scopesErr error
	}
	scopes := make(map[scopedKey]Scope)
	states := make(map[string]handlerState)

	// 1) Ensure one definition per handler/scope and remember the full scope
	// metadata returned for this tick.
	for _, h := range s.sortedHandlers() {
		if err := ctx.Err(); err != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
			return report, err
		}
		name := h.Name()
		handlerScopes, scopesErr := h.Scopes(ctx)
		if scopesErr != nil {
			report.Errors = append(report.Errors, SanitizeError(scopesErr))
			states[name] = handlerState{handler: h, scopesErr: scopesErr}
			continue
		}
		state := handlerState{handler: h, scopes: make(map[string]Scope)}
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
			if strings.TrimSpace(scope.Key) == "" {
				report.Errors = append(report.Errors, "job scope key required")
				continue
			}
			scopes[scopedKey{jobName: name, scopeKey: scope.Key}] = scope
			state.scopes[scope.Key] = scope
			def := domain.JobDefinition{
				JobName:         name,
				TenantUID:       scope.TenantUID,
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
		states[name] = state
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
		state, registered := states[run.JobName]
		if registered && state.scopesErr != nil {
			// Scope discovery failed for this handler; leave the manual run
			// queued so it can execute on a later tick without a partial scope.
			continue
		}
		var h Handler
		if registered {
			h = state.handler
		}
		scope := Scope{Key: run.ScopeKey, TenantUID: run.TenantUID}
		var scopeErr error
		if h != nil {
			if scoped, ok := state.scopes[run.ScopeKey]; ok {
				scope = scoped
				if scope.TenantUID != "" {
					run.TenantUID = scope.TenantUID
				} else {
					scope.TenantUID = run.TenantUID
				}
			} else {
				scopeErr = fmt.Errorf("job scope unavailable: %s/%s", run.JobName, run.ScopeKey)
			}
		}
		cursor := run.CursorBefore
		var def domain.JobDefinition
		hasDef := false
		if loaded, defErr := s.Store.GetJobDefinition(ctx, run.JobName, run.ScopeKey); defErr == nil {
			def = loaded
			hasDef = true
			cursor = def.Cursor
			if run.TenantUID == "" {
				run.TenantUID = def.TenantUID
			}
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
		var execErr error
		if h == nil {
			execErr = fmt.Errorf("job handler not registered: %s", run.JobName)
		} else if scopeErr != nil {
			execErr = scopeErr
		} else {
			result, execErr = h.Run(ctx, scope, cursor)
		}
		finished := now
		run.FinishedAt = &finished
		applyResult(&run, result)
		var manualCursor string
		if execErr != nil {
			safe := SanitizeError(execErr)
			run.Status = "failed"
			run.Error = safe
			manualCursor = failureCursor(result, cursor)
			run.CursorAfter = manualCursor
			report.Failed++
			report.Errors = append(report.Errors, safe)
		} else {
			run.Status = "succeeded"
			run.Error = ""
			manualCursor = cursor
			if result.Cursor != "" {
				manualCursor = result.Cursor
			}
			run.CursorAfter = manualCursor
			report.Succeeded++
		}
		report.Runs++
		if updateErr := s.Store.UpdateJobRun(ctx, run); updateErr != nil {
			report.Errors = append(report.Errors, SanitizeError(updateErr))
		}
		if hasDef {
			upd := domain.JobDefinitionUpdate{
				NextRunAt: def.NextRunAt,
				Cursor:    manualCursor,
				LastRunAt: &finished,
			}
			if run.Status == "failed" {
				upd.LastStatus = "failed"
				upd.LastError = run.Error
				upd.FailureCount = def.FailureCount + 1
			} else {
				upd.LastStatus = "succeeded"
				upd.LastError = ""
				upd.FailureCount = 0
				upd.LastSucceededAt = &finished
			}
			if updateErr := s.Store.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, upd); updateErr != nil {
				report.Errors = append(report.Errors, SanitizeError(updateErr))
			}
		}
		// Manual triggers are already audited as jobs.run.manual; keep an
		// explicit jobs.run audit only for failed manual executions to avoid
		// duplicate success events.
		if run.Status == "failed" || run.Error != "" {
			s.auditRun(ctx, run, scope)
		}
	}

	// 3) Process due scheduled definitions whose handler/scope is still
	// registered and returned by Scopes this tick.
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
		state, registered := states[def.JobName]
		if !registered {
			s.orphanDefinition(ctx, def, orphanedHandlerError, &report)
			continue
		}
		if state.scopesErr != nil {
			// Transient scope discovery failure: skip this definition rather
			// than executing it with incomplete scope metadata or orphaning it.
			continue
		}
		scope, ok := state.scopes[def.ScopeKey]
		if !ok {
			s.orphanDefinition(ctx, def, orphanedScopeError, &report)
			continue
		}
		tenantUID := scope.TenantUID
		if tenantUID == "" {
			tenantUID = def.TenantUID
		}
		if scope.TenantUID == "" {
			scope.TenantUID = tenantUID
		}
		started := now
		run := domain.JobRun{
			JobName:      def.JobName,
			TenantUID:    tenantUID,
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

		result, runErr := state.handler.Run(ctx, scope, def.Cursor)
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

func (s *Scheduler) orphanDefinition(ctx context.Context, def domain.JobDefinition, reason string, report *Report) {
	disabled := false
	upd := domain.JobDefinitionUpdate{
		NextRunAt:       def.NextRunAt,
		Cursor:          def.Cursor,
		LastStatus:      "orphaned",
		LastError:       SanitizeError(errors.New(reason)),
		FailureCount:    def.FailureCount,
		Enabled:         &disabled,
		LastRunAt:       def.LastRunAt,
		LastSucceededAt: def.LastSucceededAt,
	}
	if err := s.Store.UpdateJobDefinition(ctx, def.JobName, def.ScopeKey, upd); err != nil {
		if report != nil {
			report.Errors = append(report.Errors, SanitizeError(err))
		}
	}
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
	if strings.TrimSpace(scope.TenantUID) == "" {
		scope.TenantUID = run.TenantUID
	}
	result := "Succeeded"
	details := map[string]any{
		"jobName":      SanitizeError(errors.New(run.JobName)),
		"scopeKey":     SanitizeError(errors.New(run.ScopeKey)),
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
		TenantUID:  run.TenantUID,
		ActorUID:   actor,
		Action:     "jobs.run.manual",
		TargetUID:  run.UID,
		TargetKind: "job_run",
		Result:     "Succeeded",
		Details: map[string]any{
			"jobName":  SanitizeError(errors.New(run.JobName)),
			"scopeKey": SanitizeError(errors.New(run.ScopeKey)),
			"runUid":   run.UID,
			"trigger":  run.Trigger,
			"status":   run.Status,
		},
	})
}

// Trigger queues a manual run for an already registered handler and seeded
// definition. It never executes the handler inline.
func (s *Scheduler) Trigger(ctx context.Context, jobName, scopeKey, actor string) (domain.JobRun, error) {
	return s.trigger(ctx, "", jobName, scopeKey, actor, false)
}

// TriggerForTenant queues a manual run only when the definition belongs to
// tenantUID. Cross-tenant scopes are reported as not found.
func (s *Scheduler) TriggerForTenant(ctx context.Context, tenantUID, jobName, scopeKey, actor string) (domain.JobRun, error) {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return domain.JobRun{}, ErrTenantRequired
	}
	return s.trigger(ctx, tenantUID, jobName, scopeKey, actor, true)
}

func (s *Scheduler) trigger(ctx context.Context, tenantUID, jobName, scopeKey, actor string, requireTenant bool) (domain.JobRun, error) {
	if s == nil || s.Store == nil {
		return domain.JobRun{}, errors.New("store required")
	}
	jobName = strings.TrimSpace(jobName)
	scopeKey = strings.TrimSpace(scopeKey)
	if _, ok := s.handler(jobName); !ok {
		return domain.JobRun{}, fmt.Errorf("%w: %s", ErrHandlerNotRegistered, jobName)
	}
	def, err := s.Store.GetJobDefinition(ctx, jobName, scopeKey)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.JobRun{}, fmt.Errorf("%w: %s/%s", ErrJobNotFound, jobName, scopeKey)
		}
		return domain.JobRun{}, err
	}
	if requireTenant && def.TenantUID != tenantUID {
		return domain.JobRun{}, fmt.Errorf("%w: %s/%s", ErrJobNotFound, jobName, scopeKey)
	}
	if !def.Enabled || def.Status == "orphaned" {
		return domain.JobRun{}, fmt.Errorf("%w: %s/%s", ErrJobDisabled, jobName, scopeKey)
	}
	now := s.clock()
	run, err := s.Store.CreateJobRun(ctx, domain.JobRun{
		JobName:      jobName,
		TenantUID:    def.TenantUID,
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
