package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func (s *Store) AppendAudit(ctx context.Context, e domain.AuditEvent) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = nowUTC()
	}
	details, _ := json.Marshal(e.Details)
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(uid,tenant_uid,project_uid,actor_uid,action,target_uid,target_kind,result,request_id,source_ip,details,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.UID, e.TenantUID, e.ProjectUID, e.ActorUID, e.Action, e.TargetUID, e.TargetKind, e.Result, e.RequestID, e.SourceIP, string(details), ts(e.CreatedAt))
	return err
}

func (s *Store) ListAudit(ctx context.Context, tenantUID, projectUID string, limit int) ([]domain.AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT uid,tenant_uid,project_uid,actor_uid,action,target_uid,target_kind,result,request_id,source_ip,details,created_at FROM audit_events WHERE 1=1`
	args := []any{}
	if tenantUID != "" {
		q += ` AND tenant_uid=?`
		args = append(args, tenantUID)
	}
	if projectUID != "" {
		q += ` AND project_uid=?`
		args = append(args, projectUID)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AuditEvent{}
	for rows.Next() {
		var e domain.AuditEvent
		var details, created string
		if err := rows.Scan(&e.UID, &e.TenantUID, &e.ProjectUID, &e.ActorUID, &e.Action, &e.TargetUID, &e.TargetKind, &e.Result, &e.RequestID, &e.SourceIP, &details, &created); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(details), &e.Details)
		e.CreatedAt = parseTS(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

var _ = errors.Is
var _ = sql.ErrNoRows
