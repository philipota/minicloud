package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/store"
)

const (
	jobHistoryCleanupJobName   = "job-history-cleanup"
	jobHistoryCleanupInterval  = 6 * time.Hour
	defaultJobHistoryRetention = 30 * 24 * time.Hour
)

// JobHistoryCleanupHandler periodically purges old finished job runs.
type JobHistoryCleanupHandler struct {
	Store     *store.Store
	Retention time.Duration
	Now       func() time.Time
}

var _ Handler = (*JobHistoryCleanupHandler)(nil)

func NewJobHistoryCleanupHandler(st *store.Store, retention time.Duration) *JobHistoryCleanupHandler {
	if retention <= 0 {
		retention = defaultJobHistoryRetention
	}
	return &JobHistoryCleanupHandler{Store: st, Retention: retention, Now: time.Now}
}

func (h *JobHistoryCleanupHandler) Name() string                   { return jobHistoryCleanupJobName }
func (h *JobHistoryCleanupHandler) DefaultInterval() time.Duration { return jobHistoryCleanupInterval }
func (h *JobHistoryCleanupHandler) DefaultBatchSize() int          { return 1 }
func (h *JobHistoryCleanupHandler) Scopes(context.Context) ([]Scope, error) {
	return []Scope{{Key: "platform"}}, nil
}

func (h *JobHistoryCleanupHandler) Run(ctx context.Context, _ Scope, _ string) (Result, error) {
	result := Result{Cursor: "0"}
	if h == nil || h.Store == nil {
		return result, errors.New("job history cleanup: store required")
	}
	now := time.Now().UTC()
	if h.Now != nil {
		now = h.Now().UTC()
	}
	retention := h.Retention
	if retention <= 0 {
		retention = defaultJobHistoryRetention
	}
	purged, err := h.Store.PurgeJobRuns(ctx, now.Add(-retention))
	if err != nil {
		result.Failed = 1
		return result, err
	}
	result.Processed = int(purged)
	result.Succeeded = int(purged)
	return result, nil
}
