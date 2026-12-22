package operations

import (
	"context"
	"errors"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type Manager struct {
	store *store.Store
	audit *audit.Logger
}

func NewManager(st *store.Store, al *audit.Logger) *Manager { return &Manager{store: st, audit: al} }

func (m *Manager) Create(ctx context.Context, op domain.Operation) (domain.Operation, bool, error) {
	if op.IdempotencyKey != "" {
		if existing, err := m.store.GetOperationByIdempotency(ctx, op.Actor, op.TargetUID, op.Kind, op.IdempotencyKey); err == nil {
			return existing, false, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return domain.Operation{}, false, err
		}
	}
	if op.UID == "" {
		uid, err := domain.NewUID()
		if err != nil {
			return domain.Operation{}, false, err
		}
		op.UID = uid
	}
	if op.Status == "" {
		op.Status = domain.OpPending
	}
	if err := m.store.CreateOperation(ctx, op); err != nil {
		if errors.Is(err, store.ErrConflict) && op.IdempotencyKey != "" {
			if existing, getErr := m.store.GetOperationByIdempotency(ctx, op.Actor, op.TargetUID, op.Kind, op.IdempotencyKey); getErr == nil {
				return existing, false, nil
			}
		}
		return domain.Operation{}, false, err
	}
	if m.audit != nil {
		_ = m.audit.Record(ctx, domain.AuditEvent{TenantUID: "", ProjectUID: op.ProjectUID, ActorUID: op.Actor, Action: "operation." + op.Kind, TargetUID: op.TargetUID, TargetKind: op.TargetKind, Result: op.Status, RequestID: op.RequestID})
	}
	return op, true, nil
}
func (m *Manager) Get(ctx context.Context, uid string) (domain.Operation, error) {
	return m.store.GetOperation(ctx, uid)
}
func (m *Manager) Transition(ctx context.Context, uid, status string, progress int, errText string) error {
	op, err := m.store.GetOperation(ctx, uid)
	if err != nil {
		return err
	}
	if op.Status == domain.OpSucceeded || op.Status == domain.OpFailed || op.Status == domain.OpCanceled {
		return errors.New("operation already terminal")
	}
	if err := m.store.UpdateOperationStatus(ctx, uid, status, progress, errText); err != nil {
		return err
	}
	if m.audit != nil {
		_ = m.audit.Record(ctx, domain.AuditEvent{ProjectUID: op.ProjectUID, ActorUID: op.Actor, Action: "operation." + op.Kind, TargetUID: op.TargetUID, TargetKind: op.TargetKind, Result: status, RequestID: op.RequestID})
	}
	return nil
}
func (m *Manager) TransitionOwned(ctx context.Context, uid, owner, status string, progress int, errText string) error {
	op, err := m.store.GetOperation(ctx, uid)
	if err != nil {
		return err
	}
	if err := m.store.UpdateOperationStatusForOwner(ctx, uid, owner, status, progress, errText, time.Now().UTC()); err != nil {
		return err
	}
	if m.audit != nil {
		_ = m.audit.Record(ctx, domain.AuditEvent{ProjectUID: op.ProjectUID, ActorUID: op.Actor, Action: "operation." + op.Kind, TargetUID: op.TargetUID, TargetKind: op.TargetKind, Result: status, RequestID: op.RequestID})
	}
	return nil
}
func (m *Manager) RenewLease(ctx context.Context, uid, owner string, ttl time.Duration) (bool, error) {
	return m.store.RenewOperationLease(ctx, uid, owner, ttl, time.Now().UTC())
}
func (m *Manager) List(ctx context.Context, projectUID string) ([]domain.Operation, error) {
	return m.store.ListOperations(ctx, projectUID)
}

var _ = time.Now
