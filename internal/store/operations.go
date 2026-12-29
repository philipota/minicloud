package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/operation"
	"github.com/philipota/minicloud/internal/store/ent/operationidempotency"
	"github.com/philipota/minicloud/internal/store/ent/resourcelock"
)

func operationFromEnt(e *ent.Operation) domain.Operation {
	return domain.Operation{
		UID: e.UID, TargetUID: e.TargetUID, TargetKind: e.TargetKind, TargetID: e.TargetID,
		ProjectUID: e.ProjectUID, Kind: e.Kind, Status: e.Status, TargetGeneration: e.TargetGeneration,
		Progress: e.Progress, Error: e.Error, Actor: e.Actor, RequestID: e.RequestID,
		IdempotencyKey: e.IdempotencyKey, StartedAt: e.StartedAt, FinishedAt: e.FinishedAt, CreatedAt: e.CreatedAt,
		LeaseOwner: e.LeaseOwner, LeaseExpiresAt: e.LeaseExpiresAt,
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
	if op.IdempotencyKey != "" {
		tx, err := s.client.Tx(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		create := tx.Operation.Create().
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
		if op.LeaseOwner != "" {
			create.SetLeaseOwner(op.LeaseOwner)
		}
		if op.LeaseExpiresAt != nil {
			create.SetLeaseExpiresAt(*op.LeaseExpiresAt)
		}
		if _, err := create.Save(ctx); err != nil {
			return mapConstraint(err)
		}
		sum := sha256.Sum256([]byte(op.Actor + "\x00" + op.TargetUID + "\x00" + op.Kind + "\x00" + op.IdempotencyKey))
		if _, err := tx.OperationIdempotency.Create().SetKeyHash(hex.EncodeToString(sum[:])).SetOperationUID(op.UID).SetCreatedAt(now).Save(ctx); err != nil {
			if ent.IsConstraintError(err) {
				return ErrConflict
			}
			return err
		}
		return tx.Commit()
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
	if op.LeaseOwner != "" {
		create.SetLeaseOwner(op.LeaseOwner)
	}
	if op.LeaseExpiresAt != nil {
		create.SetLeaseExpiresAt(*op.LeaseExpiresAt)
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
	items, _, err := s.ListOperationsFilteredPage(ctx, projectUID, "", "", 0, 0)
	return items, err
}

// ListOperationsFilteredPage lists operations newest first with optional
// target/status filters. limit<=0 returns all matching rows; offset applies
// when limit>0. total counts all matching rows before pagination.
func (s *Store) ListOperationsFilteredPage(ctx context.Context, projectUID, targetUID, status string, limit, offset int) ([]domain.Operation, int, error) {
	base := s.client.Operation.Query()
	if projectUID != "" {
		base = base.Where(operation.ProjectUIDEQ(projectUID))
	}
	if targetUID != "" {
		base = base.Where(operation.TargetUIDEQ(targetUID))
	}
	if status != "" {
		base = base.Where(operation.StatusEQ(status))
	}
	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := base.Order(ent.Desc(operation.FieldCreatedAt), ent.Desc(operation.FieldUID))
	if limit > 0 {
		if offset < 0 {
			offset = 0
		}
		query = query.Limit(limit).Offset(offset)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.Operation, 0, len(rows))
	for _, row := range rows {
		out = append(out, operationFromEnt(row))
	}
	return out, total, nil
}

func (s *Store) UpdateOperationStatus(ctx context.Context, uid, status string, progress int, errText string) error {
	if err := validateOperationStatus(status); err != nil {
		return err
	}
	op, err := s.client.Operation.Query().Where(operation.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return mapNotFound(err)
	}
	if isTerminalOperation(op.Status) {
		return ErrConflict
	}
	now := nowUTC()
	update := s.client.Operation.Update().Where(
		operation.UIDEQ(uid),
		operation.StatusNotIn(domain.OpSucceeded, domain.OpFailed, domain.OpCanceled),
	).SetStatus(status).SetProgress(progress).SetError(errText)
	if op.StartedAt == nil && status != domain.OpPending {
		update.SetStartedAt(now)
	}
	if isTerminalOperation(status) {
		update.SetFinishedAt(now).SetLeaseOwner("").ClearLeaseExpiresAt()
	}
	n, err := update.Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

func validateOperationStatus(status string) error {
	switch status {
	case domain.OpPending, domain.OpRunning, domain.OpSucceeded, domain.OpFailed, domain.OpCanceled:
		return nil
	default:
		return errors.New("invalid operation status")
	}
}

func isTerminalOperation(status string) bool {
	return status == domain.OpSucceeded || status == domain.OpFailed || status == domain.OpCanceled
}

// UpdateOperationStatusForOwner applique une transition uniquement si le bail
// appartient encore à owner et que l'opération n'est pas terminale.
func (s *Store) UpdateOperationStatusForOwner(ctx context.Context, uid, owner, status string, progress int, errText string, now time.Time) error {
	if err := validateOperationStatus(status); err != nil {
		return err
	}
	if owner == "" {
		return ErrConflict
	}
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return err
	}
	update := s.client.Operation.Update().Where(
		operation.UIDEQ(uid),
		operation.LeaseOwnerEQ(owner),
		operation.StatusNotIn(domain.OpSucceeded, domain.OpFailed, domain.OpCanceled),
	).SetStatus(status).SetProgress(progress).SetError(errText)
	if isTerminalOperation(status) {
		update.SetFinishedAt(now).SetLeaseOwner("").ClearLeaseExpiresAt()
	}
	n, err := update.Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

// ClaimOperation réserve atomiquement une opération en attente, ou une
// opération Running dont le bail est expiré/absent.
func (s *Store) ClaimOperation(ctx context.Context, uid, owner string, ttl time.Duration, now time.Time) (bool, error) {
	if owner == "" {
		return false, ErrConflict
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return false, err
	}
	expires := now.Add(ttl)
	n, err := s.client.Operation.Update().Where(
		operation.UIDEQ(uid),
		operation.Or(
			operation.StatusEQ(domain.OpPending),
			operation.And(
				operation.StatusEQ(domain.OpRunning),
				operation.Or(operation.LeaseExpiresAtIsNil(), operation.LeaseExpiresAtLT(now)),
			),
		),
	).SetStatus(domain.OpRunning).SetLeaseOwner(owner).SetLeaseExpiresAt(expires).SetStartedAt(now).Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) RenewOperationLease(ctx context.Context, uid, owner string, ttl time.Duration, now time.Time) (bool, error) {
	if owner == "" || ttl <= 0 {
		return false, nil
	}
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return false, err
	}
	n, err := s.client.Operation.Update().Where(
		operation.UIDEQ(uid), operation.LeaseOwnerEQ(owner), operation.StatusEQ(domain.OpRunning),
	).SetLeaseExpiresAt(now.Add(ttl)).Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListClaimableOperations retourne les opérations en attente ainsi que les
// opérations Running dont le bail est expiré ou absent.
func (s *Store) ListClaimableOperations(ctx context.Context, now time.Time) ([]domain.Operation, error) {
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return nil, err
	}
	rows, err := s.client.Operation.Query().Where(
		operation.Or(
			operation.StatusEQ(domain.OpPending),
			operation.And(
				operation.StatusEQ(domain.OpRunning),
				operation.Or(operation.LeaseExpiresAtIsNil(), operation.LeaseExpiresAtLT(now)),
			),
		),
	).Order(operation.ByCreatedAt()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Operation, 0, len(rows))
	for _, row := range rows {
		out = append(out, operationFromEnt(row))
	}
	return out, nil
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

func (s *Store) GetLock(ctx context.Context, scopeType, scopeUID, name string) (domain.ResourceLock, error) {
	e, err := s.client.ResourceLock.Query().Where(
		resourcelock.ScopeTypeEQ(scopeType), resourcelock.ScopeUIDEQ(scopeUID), resourcelock.NameEQ(name),
	).Only(ctx)
	if err != nil {
		return domain.ResourceLock{}, mapNotFound(err)
	}
	return lockFromEnt(e), nil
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
	rows, err := s.client.Operation.Query().Where(
		operation.StatusIn(domain.OpSucceeded, domain.OpFailed, domain.OpCanceled),
		operation.FinishedAtNotNil(), operation.FinishedAtLT(before),
	).All(ctx)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	uids := make([]string, 0, len(rows))
	for _, r := range rows {
		uids = append(uids, r.UID)
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.OperationIdempotency.Delete().Where(operationidempotency.OperationUIDIn(uids...)).Exec(ctx); err != nil {
		return 0, err
	}
	n, err := tx.Operation.Delete().Where(
		operation.StatusIn(domain.OpSucceeded, domain.OpFailed, domain.OpCanceled),
		operation.FinishedAtNotNil(), operation.FinishedAtLT(before),
	).Exec(ctx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int64(n), nil
}
