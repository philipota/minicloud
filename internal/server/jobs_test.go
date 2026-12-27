package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
)

type jobsAPIHandler struct {
	name   string
	scopes []jobs.Scope
}

func (h jobsAPIHandler) Name() string { return h.name }
func (h jobsAPIHandler) DefaultInterval() time.Duration {
	return 30 * time.Second
}
func (h jobsAPIHandler) DefaultBatchSize() int { return 20 }
func (h jobsAPIHandler) Scopes(context.Context) ([]jobs.Scope, error) {
	return h.scopes, nil
}
func (h jobsAPIHandler) Run(context.Context, jobs.Scope, string) (jobs.Result, error) {
	return jobs.Result{}, nil
}

func TestJobsAPIStatusAndManualTrigger(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const (
		jobName   = "directory-sync-shared"
		scope     = "platform"
		leaked    = "jobs-test-sensitive-value"
		secretKey = "pass" + "word"
	)
	now := time.Now().UTC().Truncate(time.Second)
	sched := jobs.NewScheduler(e.st, e.srv.deps.Audit)
	if err := sched.Register(jobsAPIHandler{name: jobName, scopes: []jobs.Scope{{Key: scope, TenantUID: e.ten.UID}}}); err != nil {
		t.Fatal(err)
	}
	e.srv.deps.Jobs = sched
	if err := e.st.EnsureJobDefinition(ctx, domain.JobDefinition{
		JobName: jobName, ScopeKey: scope, IntervalSeconds: 30, BatchSize: 20,
		Status: "pending", Enabled: true, NextRunAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	lastRun := now.Add(-time.Minute)
	if err := e.st.UpdateJobDefinition(ctx, jobName, scope, domain.JobDefinitionUpdate{
		NextRunAt: now.Add(time.Minute), Cursor: "cursor-1", LastStatus: "failed",
		LastError: secretKey + "=" + leaked, FailureCount: 2, LastRunAt: &lastRun,
	}); err != nil {
		t.Fatal(err)
	}
	// Seed more than the API limit of recent runs, with the newest one carrying
	// a secret-bearing error that must be redacted on read.
	for i := 0; i < 52; i++ {
		status, errText := "succeeded", ""
		if i == 51 {
			status, errText = "failed", "Authorization: Bearer "+leaked
		}
		created := now.Add(time.Duration(i) * time.Second)
		if _, err := e.st.CreateJobRun(ctx, domain.JobRun{
			JobName: jobName, ScopeKey: scope, Trigger: "schedule", Status: status,
			Error: errText, Processed: i + 1, Succeeded: i, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			t.Fatal(err)
		}
	}

	st, body, _ := e.do(http.MethodGet, "/api/v1/jobs", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("owner GET jobs=%d %v", st, body)
	}
	items, ok := body["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("jobs items=%v", body)
	}
	def, _ := items[0].(map[string]any)
	for key, want := range map[string]any{
		"jobName": jobName, "scopeKey": scope, "enabled": true,
		"intervalSeconds": float64(30), "cursor": "cursor-1", "status": "failed",
		"failureCount": float64(2), "nextRunAt": now.Add(time.Minute).Format(time.RFC3339),
		"lastRunAt": lastRun.Format(time.RFC3339),
	} {
		if def[key] != want {
			t.Fatalf("job definition %q=%v want %v: %v", key, def[key], want, def)
		}
	}
	for _, key := range []string{"lastSucceededAt", "lastError"} {
		if _, exists := def[key]; !exists {
			t.Fatalf("job definition missing %q: %v", key, def)
		}
	}
	if errText, _ := def["lastError"].(string); strings.Contains(errText, leaked) || !strings.Contains(errText, "[redacted]") {
		t.Fatalf("definition lastError not redacted: %q", errText)
	}
	runs, ok := body["runs"].([]any)
	if !ok || len(runs) != 50 {
		t.Fatalf("runs len=%d want 50: %v", len(runs), body["runs"])
	}
	latest, _ := runs[0].(map[string]any)
	for _, key := range []string{"uid", "jobName", "scopeKey", "trigger", "status", "processed", "succeeded", "failed", "skipped", "error", "startedAt", "finishedAt", "createdAt"} {
		if _, exists := latest[key]; !exists {
			t.Fatalf("job run missing %q: %v", key, latest)
		}
	}
	if errText, _ := latest["error"].(string); strings.Contains(errText, leaked) || !strings.Contains(errText, "[redacted]") {
		t.Fatalf("run error not redacted: %q", errText)
	}
	if raw := mustJSON(body); strings.Contains(raw, leaked) {
		t.Fatalf("jobs response leaked secret: %s", raw)
	}

	st, readerBody, _ := e.do(http.MethodGet, "/api/v1/jobs", e.readerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(mustJSON(readerBody), leaked) {
		t.Fatalf("reader GET jobs=%d %v", st, readerBody)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.readerToken, map[string]any{"scopeKey": scope}, nil); st != http.StatusForbidden {
		t.Fatalf("reader POST job run=%d", st)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": scope, "unknown": true}, nil); st != http.StatusBadRequest {
		t.Fatalf("invalid job run body=%d", st)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/unknown-job/run", e.ownerToken, map[string]any{"scopeKey": scope}, nil); st != http.StatusNotFound {
		t.Fatalf("unknown job run=%d", st)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": "missing-scope"}, nil); st != http.StatusNotFound {
		t.Fatalf("unknown scope run=%d", st)
	}

	st, queued, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": scope}, nil)
	if st != http.StatusAccepted {
		t.Fatalf("owner POST job run=%d %v", st, queued)
	}
	if queued["trigger"] != "manual" || queued["status"] != "queued" || queued["jobName"] != jobName || queued["scopeKey"] != scope || queued["uid"] == "" {
		t.Fatalf("queued run=%v", queued)
	}
	uid, _ := queued["uid"].(string)
	if strings.Contains(mustJSON(queued), leaked) {
		t.Fatalf("queued run leaked secret: %v", queued)
	}
	// Omitted body/scope defaults to the platform scope.
	st, defaulted, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, nil, nil)
	if st != http.StatusAccepted || defaulted["scopeKey"] != scope || defaulted["trigger"] != "manual" {
		t.Fatalf("default scope run=%d %v", st, defaulted)
	}

	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "jobs.trigger") || !strings.Contains(rawAudit, uid) {
		t.Fatalf("jobs.trigger audit missing: %s", rawAudit)
	}
	if strings.Contains(rawAudit, leaked) {
		t.Fatalf("jobs audit leaked secret: %s", rawAudit)
	}
}
