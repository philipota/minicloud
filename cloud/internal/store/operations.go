package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

const operationColumns = `uid,target_uid,target_kind,target_id,project_uid,kind,status,target_generation,progress,error,actor,request_id,idempotency_key,started_at,finished_at,created_at`

func scanOperation(row rowScanner) (domain.Operation, error) {
	var op domain.Operation
	var started, finished, created string
	if err := row.Scan(&op.UID, &op.TargetUID, &op.TargetKind, &op.TargetID, &op.ProjectUID, &op.Kind, &op.Status, &op.TargetGeneration, &op.Progress, &op.Error, &op.Actor, &op.RequestID, &op.IdempotencyKey, &started, &finished, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Operation{}, ErrNotFound
		}
		return domain.Operation{}, err
	}
	if started != "" {
		t := parseTS(started)
		op.StartedAt = &t
	}
	if finished != "" {
		t := parseTS(finished)
		op.FinishedAt = &t
	}
	op.CreatedAt = parseTS(created)
	return op, nil
}

func (s *Store) CreateOperation(ctx context.Context, op domain.Operation) error {
	now := nowUTC()
	if op.CreatedAt.IsZero() {
		op.CreatedAt = now
	}
	started, finished := "", ""
	if op.StartedAt != nil {
		started = ts(*op.StartedAt)
	}
	if op.FinishedAt != nil {
		finished = ts(*op.FinishedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO operations(`+operationColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		op.UID, op.TargetUID, op.TargetKind, op.TargetID, op.ProjectUID, op.Kind, op.Status, op.TargetGeneration, op.Progress, op.Error, op.Actor, op.RequestID, op.IdempotencyKey, started, finished, ts(op.CreatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) GetOperation(ctx context.Context, uid string) (domain.Operation, error) {
	return scanOperation(s.db.QueryRowContext(ctx, `SELECT `+operationColumns+` FROM operations WHERE uid=?`, uid))
}

func (s *Store) GetOperationByIdempotency(ctx context.Context, actor, targetUID, kind, key string) (domain.Operation, error) {
	return scanOperation(s.db.QueryRowContext(ctx, `SELECT `+operationColumns+` FROM operations WHERE actor=? AND target_uid=? AND kind=? AND idempotency_key=?`, actor, targetUID, kind, key))
}

func (s *Store) ListOperations(ctx context.Context, projectUID string) ([]domain.Operation, error) {
	q := `SELECT ` + operationColumns + ` FROM operations`
	args := []any{}
	if projectUID != "" {
		q += ` WHERE project_uid=?`
		args = append(args, projectUID)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Operation{}
	for rows.Next() {
		op, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *Store) UpdateOperationStatus(ctx context.Context, uid, status string, progress int, errText string) error {
	switch status {
	case domain.OpPending, domain.OpRunning, domain.OpSucceeded, domain.OpFailed, domain.OpCanceled:
	default:
		return errors.New("invalid operation status")
	}
	now := ts(nowUTC())
	res, err := s.db.ExecContext(ctx, `UPDATE operations SET status=?, progress=?, error=?, started_at=CASE WHEN started_at='' AND ?<>'Pending' THEN ? ELSE started_at END, finished_at=CASE WHEN ? IN ('Succeeded','Failed','Canceled') THEN ? ELSE finished_at END WHERE uid=?`,
		status, progress, errText, status, now, status, now, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateLock(ctx context.Context, l domain.ResourceLock) error {
	if l.CreatedAt.IsZero() {
		l.CreatedAt = nowUTC()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO resource_locks(uid,scope_type,scope_uid,name,kind,created_by,created_at) VALUES (?,?,?,?,?,?,?)`, l.UID, l.ScopeType, l.ScopeUID, l.Name, l.Kind, l.CreatedBy, ts(l.CreatedAt))
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) ListLocksFor(ctx context.Context, scopeType, scopeUID string) ([]domain.ResourceLock, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid,scope_type,scope_uid,name,kind,created_by,created_at FROM resource_locks WHERE scope_type=? AND scope_uid=? ORDER BY name`, scopeType, scopeUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ResourceLock{}
	for rows.Next() {
		var l domain.ResourceLock
		var created string
		if err := rows.Scan(&l.UID, &l.ScopeType, &l.ScopeUID, &l.Name, &l.Kind, &l.CreatedBy, &created); err != nil {
			return nil, err
		}
		l.CreatedAt = parseTS(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) DeleteLock(ctx context.Context, scopeType, scopeUID, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM resource_locks WHERE scope_type=? AND scope_uid=? AND name=?`, scopeType, scopeUID, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

var _ = time.Now

func (s *Store) ListPendingOperations(ctx context.Context) ([]domain.Operation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+operationColumns+` FROM operations WHERE status='Pending' ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Operation{}
	for rows.Next() {
		op, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *Store) PurgeFinishedOperations(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM operations WHERE status IN ('Succeeded','Failed','Canceled') AND finished_at <> '' AND finished_at < ?`, ts(before))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
