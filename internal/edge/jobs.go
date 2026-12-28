package edge

import (
	"context"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/jobs"
)

const (
	JobNameEdgeBootstrap = "edge-bootstrap"
	JobNameEdgeSync      = "edge-sync"
	JobNameEdgeHealth    = "edge-health"
	JobNameEdgeBackup    = "edge-backup"
)

var (
	_ jobs.Handler = (*BootstrapJob)(nil)
	_ jobs.Handler = (*SyncJob)(nil)
	_ jobs.Handler = (*HealthJob)(nil)
	_ jobs.Handler = (*BackupJob)(nil)
)

type BootstrapJob struct{ Manager *Manager }

func NewBootstrapJob(m *Manager) *BootstrapJob { return &BootstrapJob{Manager: m} }

func (*BootstrapJob) Name() string                   { return JobNameEdgeBootstrap }
func (*BootstrapJob) DefaultInterval() time.Duration { return 30 * time.Second }
func (*BootstrapJob) DefaultBatchSize() int          { return 1 }
func (*BootstrapJob) Scopes(context.Context) ([]jobs.Scope, error) {
	return []jobs.Scope{{Key: "platform"}}, nil
}
func (j *BootstrapJob) Run(ctx context.Context, _ jobs.Scope, _ string) (jobs.Result, error) {
	if j == nil || j.Manager == nil {
		return jobs.Result{Failed: 1}, errors.New("edge-bootstrap: manager requis")
	}
	if _, err := j.Manager.Bootstrap(ctx); err != nil {
		return jobs.Result{Failed: 1}, err
	}
	return jobs.Result{Processed: 1, Succeeded: 1, Cursor: "ready"}, nil
}

type SyncJob struct{ Manager *Manager }

func NewSyncJob(m *Manager) *SyncJob { return &SyncJob{Manager: m} }

func (*SyncJob) Name() string                   { return JobNameEdgeSync }
func (*SyncJob) DefaultInterval() time.Duration { return 15 * time.Second }
func (*SyncJob) DefaultBatchSize() int          { return 1 }
func (*SyncJob) Scopes(context.Context) ([]jobs.Scope, error) {
	return []jobs.Scope{{Key: "platform"}}, nil
}
func (j *SyncJob) Run(ctx context.Context, _ jobs.Scope, _ string) (jobs.Result, error) {
	if j == nil || j.Manager == nil {
		return jobs.Result{Failed: 1}, errors.New("edge-sync: manager requis")
	}
	if _, err := j.Manager.Sync(ctx); err != nil {
		return jobs.Result{Failed: 1}, err
	}
	return jobs.Result{Processed: 1, Succeeded: 1, Cursor: "synced"}, nil
}

type HealthJob struct{ Manager *Manager }

func NewHealthJob(m *Manager) *HealthJob { return &HealthJob{Manager: m} }

func (*HealthJob) Name() string                   { return JobNameEdgeHealth }
func (*HealthJob) DefaultInterval() time.Duration { return 30 * time.Second }
func (*HealthJob) DefaultBatchSize() int          { return 1 }
func (*HealthJob) Scopes(context.Context) ([]jobs.Scope, error) {
	return []jobs.Scope{{Key: "platform"}}, nil
}
func (j *HealthJob) Run(ctx context.Context, _ jobs.Scope, _ string) (jobs.Result, error) {
	if j == nil || j.Manager == nil {
		return jobs.Result{Failed: 1}, errors.New("edge-health: manager requis")
	}
	if _, err := j.Manager.Health(ctx); err != nil {
		return jobs.Result{Failed: 1}, err
	}
	return jobs.Result{Processed: 1, Succeeded: 1, Cursor: "healthy"}, nil
}

type BackupJob struct{ Manager *Manager }

func NewBackupJob(m *Manager) *BackupJob { return &BackupJob{Manager: m} }

func (*BackupJob) Name() string                   { return JobNameEdgeBackup }
func (*BackupJob) DefaultInterval() time.Duration { return 24 * time.Hour }
func (*BackupJob) DefaultBatchSize() int          { return 1 }
func (*BackupJob) Scopes(context.Context) ([]jobs.Scope, error) {
	return []jobs.Scope{{Key: "platform"}}, nil
}
func (j *BackupJob) Run(ctx context.Context, _ jobs.Scope, _ string) (jobs.Result, error) {
	if j == nil || j.Manager == nil {
		return jobs.Result{Failed: 1}, errors.New("edge-backup: manager requis")
	}
	if _, err := j.Manager.Backup(ctx); err != nil {
		return jobs.Result{Failed: 1}, err
	}
	return jobs.Result{Processed: 1, Succeeded: 1, Cursor: "backed-up"}, nil
}
