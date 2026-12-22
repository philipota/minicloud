package store

import (
	"context"
	"errors"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/operation"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/resourcelock"
)

func operationFromEnt(e *ent.Operation) domain.Operation {
	return domain.Operation{
		UID: e.UID, TargetUID: e.TargetUID, TargetKind: e.TargetKind, TargetID: e.TargetID,
		ProjectUID: e.ProjectUID, Kind: e.Kind, Status: e.Status, TargetGeneration: e.TargetGeneration,
		Progress: e.Progress, Error: e.Error, Actor: e.Actor, RequestID: e.RequestID,
		IdempotencyKey: e.IdempotencyKey, StartedAt: e.StartedAt, FinishedAt: e.FinishedAt, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) CreateOperation(ctx context.Context, op domain.Operation) error {
	now := nowUTC()
	if op.CreatedAt.IsZero() {
		op.CreatedAt = now
	}
	if op.IdempotencyKey != "" {
		count, err := s.client.Operation.Query().Where(
			operation.ActorEQ(op.Actor), operation.TargetUIDEQ(op.TargetUID),
			operation.KindEQ(op.Kind), operation.IdempotencyKeyEQ(op.IdempotencyKey),
		).Count(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
	}
	create := s.client.Operation.Create().
		SetUID(op.UID).SetTargetUID(op.TargetUID).SetTargetKind(op.TargetKind).SetTargetID(op.TargetID).
		SetProjectUID(op.ProjectUID).SetKind(op.Kind).SetStatus(op.Status).
		SetTargetGeneration(op.TargetGeneration).SetProgress(op.Progress).SetError(op.Error).
		SetActor(op.Actor).SetRequestID(op.RequestID).SetIdempotencyKey(op.IdempotencyKey).
		SetCreatedAt(op.CreatedAt)
	if op.StartedAt != nil {
		create.SetStartedAt(*op.StartedAt)
	}
	if op.FinishedAt != nil {
		create.SetFinishedAt(*op.FinishedAt)
	}
	_, err := create.Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetOperation(ctx context.Context, uid string) (domain.Operation, error) {
	op, err := s.client.Operation.Query().Where(operation.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.Operation{}, mapNotFound(err)
	}
	return operationFromEnt(op), nil
}

func (s *Store) GetOperationByIdempotency(ctx context.Context, actor, targetUID, kind, key string) (domain.Operation, error) {
	op, err := s.client.Operation.Query().Where(
		operation.ActorEQ(actor), operation.TargetUIDEQ(targetUID),
		operation.KindEQ(kind), operation.IdempotencyKeyEQ(key),
	).Only(ctx)
	if err != nil {
		return domain.Operation{}, mapNotFound(err)
	}
	return operationFromEnt(op), nil
}

func (s *Store) ListOperations(ctx context.Context, projectUID string) ([]domain.Operation, error) {
	query := s.client.Operation.Query()
	if projectUID != "" {
		query = query.Where(operation.ProjectUIDEQ(projectUID))
	}
	rows, err := query.Order(ent.Desc(operation.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Operation, 0, len(rows))
	for _, row := range rows {
		out = append(out, operationFromEnt(row))
	}
	return out, nil
}

func (s *Store) UpdateOperationStatus(ctx context.Context, uid, status string, progress int, errText string) error {
	switch status {
	case domain.OpPending, domain.OpRunning, domain.OpSucceeded, domain.OpFailed, domain.OpCanceled:
	default:
		return errors.New("invalid operation status")
	}
	op, err := s.client.Operation.Query().Where(operation.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	now := nowUTC()
	update := op.Update().SetStatus(status).SetProgress(progress).SetError(errText)
	if op.StartedAt == nil && status != domain.OpPending {
		update.SetStartedAt(now)
	}
	switch status {
	case domain.OpSucceeded, domain.OpFailed, domain.OpCanceled:
		update.SetFinishedAt(now)
	}
	_, err = update.Save(ctx)
	return err
}

func lockFromEnt(e *ent.ResourceLock) domain.ResourceLock {
	return domain.ResourceLock{UID: e.UID, ScopeType: e.ScopeType, ScopeUID: e.ScopeUID, Name: e.Name, Kind: e.Kind, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt}
}

func (s *Store) CreateLock(ctx context.Context, l domain.ResourceLock) error {
	if l.CreatedAt.IsZero() {
		l.CreatedAt = nowUTC()
	}
	_, err := s.client.ResourceLock.Create().
		SetUID(l.UID).SetScopeType(l.ScopeType).SetScopeUID(l.ScopeUID).SetName(l.Name).
		SetKind(l.Kind).SetCreatedBy(l.CreatedBy).SetCreatedAt(l.CreatedAt).Save(ctx)
	return mapConstraint(err)
}

func (s *Store) ListLocksFor(ctx context.Context, scopeType, scopeUID string) ([]domain.ResourceLock, error) {
	rows, err := s.client.ResourceLock.Query().Where(
		resourcelock.ScopeTypeEQ(scopeType), resourcelock.ScopeUIDEQ(scopeUID),
	).Order(resourcelock.ByName()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ResourceLock, 0, len(rows))
	for _, row := range rows {
		out = append(out, lockFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteLock(ctx context.Context, scopeType, scopeUID, name string) error {
	n, err := s.client.ResourceLock.Delete().Where(
		resourcelock.ScopeTypeEQ(scopeType), resourcelock.ScopeUIDEQ(scopeUID), resourcelock.NameEQ(name),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListPendingOperations(ctx context.Context) ([]domain.Operation, error) {
	rows, err := s.client.Operation.Query().Where(operation.StatusEQ(domain.OpPending)).Order(operation.ByCreatedAt()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Operation, 0, len(rows))
	for _, row := range rows {
		out = append(out, operationFromEnt(row))
	}
	return out, nil
}

func (s *Store) PurgeFinishedOperations(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.client.Operation.Delete().Where(
		operation.StatusIn(domain.OpSucceeded, domain.OpFailed, domain.OpCanceled),
		operation.FinishedAtNotNil(), operation.FinishedAtLT(before),
	).Exec(ctx)
	return int64(n), err
}
