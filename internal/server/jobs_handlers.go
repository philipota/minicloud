package server

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/rbac"
)

type jobDefinitionView struct {
	JobName         string     `json:"jobName"`
	TenantUID       string     `json:"tenantUid,omitempty"`
	ScopeKey        string     `json:"scopeKey"`
	Enabled         bool       `json:"enabled"`
	IntervalSeconds int        `json:"intervalSeconds"`
	Cursor          string     `json:"cursor"`
	Status          string     `json:"status"`
	LastError       string     `json:"lastError"`
	FailureCount    int        `json:"failureCount"`
	NextRunAt       time.Time  `json:"nextRunAt"`
	LastRunAt       *time.Time `json:"lastRunAt"`
	LastSucceededAt *time.Time `json:"lastSucceededAt"`
}

type jobRunView struct {
	UID        string     `json:"uid"`
	JobName    string     `json:"jobName"`
	TenantUID  string     `json:"tenantUid,omitempty"`
	ScopeKey   string     `json:"scopeKey"`
	Trigger    string     `json:"trigger"`
	Status     string     `json:"status"`
	Processed  int        `json:"processed"`
	Succeeded  int        `json:"succeeded"`
	Failed     int        `json:"failed"`
	Skipped    int        `json:"skipped"`
	Error      string     `json:"error"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

func sanitizeJobText(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return jobs.SanitizeError(errors.New(v))
}

func jobDefinitionToView(def domain.JobDefinition) jobDefinitionView {
	return jobDefinitionView{
		JobName:         def.JobName,
		TenantUID:       def.TenantUID,
		ScopeKey:        def.ScopeKey,
		Enabled:         def.Enabled,
		IntervalSeconds: def.IntervalSeconds,
		Cursor:          def.Cursor,
		Status:          def.Status,
		LastError:       sanitizeJobText(def.LastError),
		FailureCount:    def.FailureCount,
		NextRunAt:       def.NextRunAt,
		LastRunAt:       def.LastRunAt,
		LastSucceededAt: def.LastSucceededAt,
	}
}

func jobRunToView(run domain.JobRun) jobRunView {
	return jobRunView{
		UID:        run.UID,
		JobName:    run.JobName,
		TenantUID:  run.TenantUID,
		ScopeKey:   run.ScopeKey,
		Trigger:    run.Trigger,
		Status:     run.Status,
		Processed:  run.Processed,
		Succeeded:  run.Succeeded,
		Failed:     run.Failed,
		Skipped:    run.Skipped,
		Error:      sanitizeJobText(run.Error),
		StartedAt:  run.StartedAt,
		FinishedAt: run.FinishedAt,
		CreatedAt:  run.CreatedAt,
	}
}

// RegisterJobRoutes exposes persisted job definitions/runs and the queued
// manual trigger endpoint.
func (s *Server) RegisterJobRoutes() {
	s.mux.HandleFunc("GET /api/v1/jobs", s.auth(s.handleJobsList))
	s.mux.HandleFunc("POST /api/v1/jobs/{name}/run", s.auth(s.handleJobRun))
}

func (s *Server) handleJobsList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	if strings.TrimSpace(p.TenantUID) == "" {
		writeErr(w, http.StatusForbidden, "forbidden", "tenant requis", nil)
		return
	}
	if s.deps.Jobs == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "planificateur de jobs indisponible", nil)
		return
	}
	runsPage, err := parsePageRequestWith(r, "runsLimit", "runsOffset", "runsCursor")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	if !runsPage.Enabled {
		runsPage, err = parsePageRequest(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
			return
		}
	}
	defs, err := s.deps.Jobs.ListForTenant(r.Context(), p.TenantUID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", jobs.SanitizeError(err), nil)
		return
	}
	q := r.URL.Query()
	jobName := strings.TrimSpace(q.Get("job"))
	scopeKey := strings.TrimSpace(q.Get("scope"))
	runsLimit, runsOffset := 50, 0
	if runsPage.Enabled {
		runsLimit, runsOffset = runsPage.Limit, runsPage.Offset
	}
	runs, runsTotal, err := s.deps.Store.ListJobRunsForTenantPage(r.Context(), p.TenantUID, jobName, scopeKey, runsLimit, runsOffset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", jobs.SanitizeError(err), nil)
		return
	}
	items := make([]jobDefinitionView, 0, len(defs))
	for _, def := range defs {
		items = append(items, jobDefinitionToView(def))
	}
	recentRuns := make([]jobRunView, 0, len(runs))
	for _, run := range runs {
		recentRuns = append(recentRuns, jobRunToView(run))
	}
	resp := map[string]any{"items": items, "runs": recentRuns}
	if runsPage.Enabled {
		hasMore := runsPage.Offset+len(runs) < runsTotal
		nextCursor := ""
		if hasMore {
			nextCursor = encodePageCursor(runsPage.Offset + len(runs))
			resp["runsNextCursor"] = nextCursor
		}
		resp["runsTotal"] = runsTotal
		resp["runsHasMore"] = hasMore
		resp["runsLimit"] = runsPage.Limit
		resp["runsOffset"] = runsPage.Offset
		pageMeta := map[string]any{
			"limit": runsPage.Limit, "offset": runsPage.Offset, "total": runsTotal, "count": len(runs), "hasMore": hasMore,
		}
		if nextCursor != "" {
			pageMeta["nextCursor"] = nextCursor
		}
		resp["runsPage"] = pageMeta
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleJobRun(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsManage, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	if strings.TrimSpace(p.TenantUID) == "" {
		writeErr(w, http.StatusForbidden, "forbidden", "tenant requis", nil)
		return
	}
	if s.deps.Jobs == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "planificateur de jobs indisponible", nil)
		return
	}
	var req struct {
		ScopeKey string `json:"scopeKey"`
	}
	if err := decodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid_json", "corps de requête invalide", nil)
		return
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = "platform"
	}
	jobName := strings.TrimSpace(r.PathValue("name"))
	if jobName == "" {
		writeErr(w, http.StatusNotFound, "not_found", "job ou scope inconnu", nil)
		return
	}
	run, err := s.deps.Jobs.TriggerForTenant(r.Context(), p.TenantUID, jobName, scopeKey, p.UID)
	if err != nil {
		switch {
		case errors.Is(err, jobs.ErrHandlerNotRegistered), errors.Is(err, jobs.ErrJobNotFound), errors.Is(err, jobs.ErrScopeUnavailable):
			writeErr(w, http.StatusNotFound, "not_found", "job ou scope inconnu", nil)
		case errors.Is(err, jobs.ErrTenantRequired):
			writeErr(w, http.StatusForbidden, "forbidden", "tenant requis", nil)
		case errors.Is(err, jobs.ErrJobDisabled):
			writeErr(w, http.StatusConflict, "conflict", "job désactivé ou orphelin", nil)
		default:
			writeErr(w, http.StatusInternalServerError, "internal_error", jobs.SanitizeError(err), nil)
		}
		return
	}
	if run.Error != "" {
		run.Error = sanitizeJobText(run.Error)
	}
	writeJSON(w, http.StatusAccepted, run)
}
