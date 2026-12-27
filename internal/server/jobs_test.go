package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
)

type jobsAPIHandler struct {
	name       string
	scopes     []jobs.Scope
	scopeError map[string]string
}

func (h jobsAPIHandler) Name() string { return h.name }
func (h jobsAPIHandler) DefaultInterval() time.Duration {
	return 30 * time.Second
}
func (h jobsAPIHandler) DefaultBatchSize() int { return 20 }
func (h jobsAPIHandler) Scopes(context.Context) ([]jobs.Scope, error) {
	return h.scopes, nil
}
func (h jobsAPIHandler) Run(_ context.Context, scope jobs.Scope, _ string) (jobs.Result, error) {
	if msg, ok := h.scopeError[scope.Key]; ok {
		return jobs.Result{Processed: 1, Failed: 1}, errors.New(msg)
	}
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
		JobName: jobName, TenantUID: e.ten.UID, ScopeKey: scope, IntervalSeconds: 30, BatchSize: 20,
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
			JobName: jobName, TenantUID: e.ten.UID, ScopeKey: scope, Trigger: "schedule", Status: status,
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
		"jobName": jobName, "tenantUid": e.ten.UID, "scopeKey": scope, "enabled": true,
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
	for _, key := range []string{"uid", "jobName", "tenantUid", "scopeKey", "trigger", "status", "processed", "succeeded", "failed", "skipped", "error", "startedAt", "finishedAt", "createdAt"} {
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

	disabled := false
	nowDefinition, err := e.st.GetJobDefinition(ctx, jobName, scope)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpdateJobDefinition(ctx, jobName, scope, domain.JobDefinitionUpdate{
		NextRunAt: nowDefinition.NextRunAt, Cursor: nowDefinition.Cursor, LastStatus: nowDefinition.Status, Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": scope}, nil); st != http.StatusConflict {
		t.Fatalf("disabled job run=%d", st)
	}

	rawAudit := auditRaw(t, e)
	if !strings.Contains(rawAudit, "jobs.run.manual") || !strings.Contains(rawAudit, uid) {
		t.Fatalf("jobs.run.manual audit missing: %s", rawAudit)
	}
	if strings.Contains(rawAudit, leaked) {
		t.Fatalf("jobs audit leaked secret: %s", rawAudit)
	}
}

func TestJobsAPITenantIsolation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tenB, tokenB := createSecondTenantOwner(t, e, "globex")
	const (
		jobName = "tenant-sync"
		leaked  = "tenant-b-run-secret"
	)
	scopeA := "tenant:" + e.ten.UID + "/service:chat"
	scopeB := "tenant:" + tenB.UID + "/service:chat"
	now := time.Now().UTC().Truncate(time.Second)

	sched := jobs.NewScheduler(e.st, e.srv.deps.Audit)
	handler := jobsAPIHandler{
		name: jobName,
		scopes: []jobs.Scope{
			{Key: scopeA, TenantUID: e.ten.UID, InstanceUID: "chat"},
			{Key: scopeB, TenantUID: tenB.UID, InstanceUID: "chat"},
		},
		scopeError: map[string]string{scopeB: "upstream failed password=" + leaked},
	}
	if err := sched.Register(handler); err != nil {
		t.Fatal(err)
	}
	e.srv.deps.Jobs = sched
	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Runs != 2 || report.Succeeded != 1 || report.Failed != 1 || len(report.Errors) != 1 {
		t.Fatalf("seed report=%+v", report)
	}

	// Tenant A only sees its own definition and run, never tenant B metadata
	// or error text.
	st, bodyA, _ := e.do(http.MethodGet, "/api/v1/jobs", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("tenant A GET jobs=%d %v", st, bodyA)
	}
	rawA := mustJSON(bodyA)
	if strings.Contains(rawA, tenB.UID) || strings.Contains(rawA, scopeB) || strings.Contains(rawA, leaked) {
		t.Fatalf("tenant A jobs response leaked tenant B data: %s", rawA)
	}
	itemsA, _ := bodyA["items"].([]any)
	runsA, _ := bodyA["runs"].([]any)
	if len(itemsA) != 1 || len(runsA) != 1 {
		t.Fatalf("tenant A items=%v runs=%v", bodyA["items"], bodyA["runs"])
	}
	defA, _ := itemsA[0].(map[string]any)
	if defA["scopeKey"] != scopeA || defA["tenantUid"] != e.ten.UID {
		t.Fatalf("tenant A definition=%v", defA)
	}
	runA, _ := runsA[0].(map[string]any)
	if runA["scopeKey"] != scopeA || runA["tenantUid"] != e.ten.UID {
		t.Fatalf("tenant A run=%v", runA)
	}

	st, bodyB, _ := e.do(http.MethodGet, "/api/v1/jobs", tokenB, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("tenant B GET jobs=%d %v", st, bodyB)
	}
	rawB := mustJSON(bodyB)
	if strings.Contains(rawB, e.ten.UID) || strings.Contains(rawB, scopeA) {
		t.Fatalf("tenant B jobs response leaked tenant A data: %s", rawB)
	}
	if strings.Contains(rawB, leaked) || !strings.Contains(rawB, "[redacted]") {
		t.Fatalf("tenant B run error not sanitized: %s", rawB)
	}
	itemsB, _ := bodyB["items"].([]any)
	runsB, _ := bodyB["runs"].([]any)
	if len(itemsB) != 1 || len(runsB) != 1 {
		t.Fatalf("tenant B items=%v runs=%v", bodyB["items"], bodyB["runs"])
	}

	// Tenant A cannot trigger tenant B's scope; tenant B's run count is unchanged.
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": scopeB}, nil); st != http.StatusNotFound {
		t.Fatalf("tenant A trigger tenant B scope=%d", st)
	}
	if st, _, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", tokenB, map[string]any{"scopeKey": scopeA}, nil); st != http.StatusNotFound {
		t.Fatalf("tenant B trigger tenant A scope=%d", st)
	}
	runsBBefore, err := e.st.ListJobRunsForTenant(ctx, tenB.UID, jobName, scopeB, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsBBefore) != 1 {
		t.Fatalf("cross-tenant trigger queued a run: %+v", runsBBefore)
	}

	st, queued, _ := e.do(http.MethodPost, "/api/v1/jobs/"+jobName+"/run", e.ownerToken, map[string]any{"scopeKey": scopeA}, nil)
	if st != http.StatusAccepted {
		t.Fatalf("tenant A own trigger=%d %v", st, queued)
	}
	if queued["tenantUid"] != e.ten.UID || queued["scopeKey"] != scopeA {
		t.Fatalf("tenant A queued run=%v", queued)
	}
}
