package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestJobHistoryCleanupHandlerPurgesOnlyOldFinishedRuns(t *testing.T) {
	ctx := context.Background()
	st, _, _ := newTestScheduler(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	old := now.Add(-40 * 24 * time.Hour)
	recent := now.Add(-time.Hour)
	oldFinished := old.Add(time.Minute)
	for _, tc := range []struct {
		name   string
		status string
		at     time.Time
		finish *time.Time
	}{
		{"old-finished", "succeeded", old, &oldFinished},
		{"old-running", "running", old, nil},
		{"recent-finished", "succeeded", recent, &recent},
	} {
		if _, err := st.CreateJobRun(ctx, domain.JobRun{
			JobName: "cleanup-test", ScopeKey: "platform", Status: tc.status,
			CreatedAt: tc.at, UpdatedAt: tc.at, FinishedAt: tc.finish,
		}); err != nil {
			t.Fatal(err)
		}
	}
	h := NewJobHistoryCleanupHandler(st, 30*24*time.Hour)
	h.Now = func() time.Time { return now }
	res, err := h.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Processed != 1 || res.Succeeded != 1 {
		t.Fatalf("cleanup result=%+v", res)
	}
	runs, err := st.ListJobRuns(ctx, "cleanup-test", "platform", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("remaining runs=%+v", runs)
	}
	for _, run := range runs {
		if run.Status == "running" && run.UID == "" {
			t.Fatal("unexpected empty uid")
		}
	}
}
