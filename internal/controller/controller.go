package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

type Deps struct {
	Store          *store.Store
	Settings       *settings.Service
	Audit          *audit.Logger
	Ops            *operations.Manager
	Resources      *resources.Service
	Catalog        *catalog.Registry
	Credentials    CredentialLeaseCleaner
	SharedServices SharedServiceRuntime
	Secrets        sharedservices.SecretDeleter
	DBStudio       DBStudioRuntime
	Jobs           *jobs.Scheduler
}

// DBStudioRuntime is the optional controller seam used to publish the LibreDB
// governance projection (connections, grants, sealed credentials and canary).
type DBStudioRuntime interface {
	ReconcileAll(ctx context.Context, now time.Time) (synced int, failed int, errors []string)
}

type DBStudioReport struct {
	TenantsSynced int      `json:"tenantsSynced"`
	TenantsFailed int      `json:"tenantsFailed"`
	Errors        []string `json:"errors,omitempty"`
}

type Engine struct {
	deps         Deps
	mu           sync.Mutex
	lastBackup   time.Time
	sharedCursor int
	leaseName    string
	holder       string
}

// controllerCredentialSecrets is the cleanup-only secret seam used when the
// controller is not given an explicit credential cleaner. It only needs to
// delete encrypted credential secrets; it never writes them.
type controllerCredentialSecrets struct {
	store *store.Store
}

func (c controllerCredentialSecrets) Put(context.Context, string, string, string, []byte) (domain.Secret, error) {
	return domain.Secret{}, errors.New("controller: credential secret writes are not supported")
}

func (c controllerCredentialSecrets) Delete(ctx context.Context, tenantUID, ref string) error {
	err := c.store.DeleteSecretForTenant(ctx, tenantUID, ref)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

type autonomy struct {
	ReconcileIntervalSeconds int  `json:"reconcileIntervalSeconds"`
	AutoHeal                 bool `json:"autoHeal"`
	AutoBackup               bool `json:"autoBackup"`
	BackupIntervalHours      int  `json:"backupIntervalHours"`
	OperationRetentionDays   int  `json:"operationRetentionDays"`
}

type Report struct {
	PendingProcessed   int                       `json:"pendingProcessed"`
	PendingErrors      int                       `json:"pendingErrors"`
	Reconcile          resources.ReconcileReport `json:"reconcile"`
	Backups            int                       `json:"backups"`
	PurgedOperations   int64                     `json:"purgedOperations"`
	CredentialsCleaned int                       `json:"credentialsCleaned"`
	SharedServices     SharedServicesReport      `json:"sharedServices"`
	DBStudio           DBStudioReport            `json:"dbStudio"`
	Jobs               jobs.Report               `json:"jobs"`
}

func New(deps Deps) *Engine {
	host, _ := os.Hostname()
	if host == "" {
		host = "minicloud"
	}
	id, _ := domain.NewUID()
	return &Engine{deps: deps, leaseName: "minicloud-controller", holder: fmt.Sprintf("%s-%d-%s", host, os.Getpid(), id)}
}

func (e *Engine) autonomyConfig(ctx context.Context) autonomy {
	cfg := autonomy{ReconcileIntervalSeconds: 30, AutoHeal: true, AutoBackup: true, BackupIntervalHours: 24, OperationRetentionDays: 30}
	if e.deps.Settings == nil {
		return cfg
	}
	st, err := e.deps.Settings.Get(ctx, settings.SectionAutonomy)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(st.Value, &cfg)
	if cfg.ReconcileIntervalSeconds < 5 {
		cfg.ReconcileIntervalSeconds = 30
	}
	if cfg.BackupIntervalHours < 1 {
		cfg.BackupIntervalHours = 24
	}
	if cfg.OperationRetentionDays < 1 {
		cfg.OperationRetentionDays = 30
	}
	return cfg
}

func (e *Engine) RunOnce(ctx context.Context, now time.Time) (Report, error) {
	report := Report{}
	if e.deps.Store == nil || e.deps.Resources == nil {
		return report, errors.New("deps manquantes")
	}
	leaseNow := now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cfg := e.autonomyConfig(ctx)
	workCtx := ctx
	var leaseLost atomic.Bool
	if e.deps.Store != nil {
		ttl := time.Duration(cfg.ReconcileIntervalSeconds*2) * time.Second
		if ttl < time.Minute {
			ttl = time.Minute
		}
		leader, err := e.deps.Store.AcquireLease(ctx, e.leaseName, e.holder, ttl, leaseNow)
		if err != nil {
			return report, err
		}
		if !leader {
			return report, nil
		}
		var cancel context.CancelFunc
		workCtx, cancel = context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		defer func() {
			cancel()
			<-done
		}()
		go func() {
			defer close(done)
			interval := ttl / 3
			if interval < time.Second {
				interval = time.Second
			}
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-workCtx.Done():
					return
				case <-ticker.C:
					ok, renewErr := e.deps.Store.RenewLease(context.Background(), e.leaseName, e.holder, ttl, time.Time{})
					if renewErr != nil || !ok {
						leaseLost.Store(true)
						cancel()
						return
					}
				}
			}
		}()
	}
	if purged, err := e.deps.Store.PurgeFinishedOperations(workCtx, now.Add(-time.Duration(cfg.OperationRetentionDays)*24*time.Hour)); err == nil {
		report.PurgedOperations = purged
	}
	_ = e.deps.Store.PruneEphemeral(workCtx, now)
	if leaseLost.Load() {
		return report, nil
	}
	credentialCleaner := e.deps.Credentials
	if credentialCleaner == nil && e.deps.Store != nil {
		credentialCleaner = credentials.NewBroker(e.deps.Store, controllerCredentialSecrets{store: e.deps.Store})
	}
	if credentialCleaner != nil {
		if cleaned, err := CleanupExpiredCredentials(workCtx, credentialCleaner, now); err == nil {
			report.CredentialsCleaned += cleaned
		}
	}
	if leaseLost.Load() {
		return report, nil
	}
	report.SharedServices = e.reconcileSharedServices(workCtx)
	if leaseLost.Load() {
		return report, nil
	}
	if e.deps.DBStudio != nil {
		synced, failed, errs := e.deps.DBStudio.ReconcileAll(workCtx, now)
		report.DBStudio = DBStudioReport{TenantsSynced: synced, TenantsFailed: failed, Errors: errs}
	}
	if leaseLost.Load() {
		return report, nil
	}
	if e.deps.Jobs != nil {
		report.Jobs, _ = e.deps.Jobs.RunOnce(workCtx, now)
	}
	if leaseLost.Load() {
		return report, nil
	}
	pending, err := e.deps.Store.ListClaimableOperations(workCtx, leaseNow)
	if err != nil {
		if leaseLost.Load() {
			return report, nil
		}
		return report, err
	}
	for _, op := range pending {
		if leaseLost.Load() {
			return report, nil
		}
		if err := e.deps.Resources.RunOperation(workCtx, op.UID); err != nil {
			report.PendingErrors++
			continue
		}
		report.PendingProcessed++
	}
	if leaseLost.Load() {
		return report, nil
	}
	if cfg.AutoHeal {
		rec, err := e.deps.Resources.ReconcileAll(workCtx)
		if err != nil {
			if leaseLost.Load() {
				return report, nil
			}
			return report, err
		}
		report.Reconcile = rec
	}
	if cfg.AutoBackup {
		e.mu.Lock()
		due := e.lastBackup.IsZero() || now.Sub(e.lastBackup) >= time.Duration(cfg.BackupIntervalHours)*time.Hour
		if due {
			e.lastBackup = now
		}
		e.mu.Unlock()
		if due {
			list, err := e.deps.Store.ListResources(workCtx, "", "", "")
			if err == nil {
				for _, r := range list {
					if leaseLost.Load() {
						return report, nil
					}
					if !e.hasAction(r, "backup") {
						continue
					}
					key := "auto-backup:" + r.UID + ":" + now.UTC().Format("2006-01-02")
					if _, err := e.deps.Resources.ActionWithParams(workCtx, "system", r, "backup", nil, key); err != nil {
						continue
					}
					report.Backups++
					if e.deps.Audit != nil {
						_ = e.deps.Audit.Record(ctx, domain.AuditEvent{TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ActorUID: "system", Action: "autonomy.backup", TargetUID: r.UID, TargetKind: "resource", Result: "Succeeded"})
					}
				}
			}
		}
	}
	return report, nil
}

func (e *Engine) hasAction(r domain.Resource, wanted string) bool {
	if e.deps.Catalog == nil {
		return false
	}
	rt, err := e.deps.Catalog.Get(r.Provider, r.Type)
	if err != nil {
		return false
	}
	for _, a := range rt.Actions {
		if a == wanted {
			return true
		}
	}
	return false
}

func (e *Engine) Run(ctx context.Context) {
	if _, err := e.RunOnce(ctx, time.Time{}); err != nil { /* log via audit if available */
	}
	for {
		cfg := e.autonomyConfig(ctx)
		timer := time.NewTimer(time.Duration(cfg.ReconcileIntervalSeconds) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			_, _ = e.RunOnce(ctx, time.Time{})
		}
	}
}
