package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/auditevent"
)

func auditEventFromEnt(e *ent.AuditEvent) domain.AuditEvent {
	return domain.AuditEvent{
		UID: e.UID, TenantUID: e.TenantUID, ProjectUID: e.ProjectUID, ActorUID: e.ActorUID,
		Action: e.Action, TargetUID: e.TargetUID, TargetKind: e.TargetKind, Result: e.Result,
		RequestID: e.RequestID, SourceIP: e.SourceIP, Details: e.Details, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) AppendAudit(ctx context.Context, e domain.AuditEvent) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = nowUTC()
	}
	create := s.client.AuditEvent.Create().
		SetUID(e.UID).SetTenantUID(e.TenantUID).SetProjectUID(e.ProjectUID).SetActorUID(e.ActorUID).
		SetAction(e.Action).SetTargetUID(e.TargetUID).SetTargetKind(e.TargetKind).SetResult(e.Result).
		SetRequestID(e.RequestID).SetSourceIP(e.SourceIP).SetCreatedAt(e.CreatedAt)
	if e.Details != nil {
		create.SetDetails(e.Details)
	}
	_, err := create.Save(ctx)
	return mapConstraint(err)
}

func (s *Store) ListAudit(ctx context.Context, tenantUID, projectUID string, limit int) ([]domain.AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	items, _, err := s.ListAuditFilteredPage(ctx, tenantUID, projectUID, "", limit, 0)
	return items, err
}

// ListAuditFilteredPage lists audit events newest first with an optional
// targetUID filter and offset pagination. limit<=0 defaults to 100; limit>500
// is capped. The returned total counts all matching rows before pagination.
func (s *Store) ListAuditFilteredPage(ctx context.Context, tenantUID, projectUID, targetUID string, limit, offset int) ([]domain.AuditEvent, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	base := s.client.AuditEvent.Query()
	if tenantUID != "" {
		base = base.Where(auditevent.TenantUIDEQ(tenantUID))
	}
	if projectUID != "" {
		base = base.Where(auditevent.ProjectUIDEQ(projectUID))
	}
	if targetUID != "" {
		base = base.Where(auditevent.TargetUIDEQ(targetUID))
	}
	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := base.Order(ent.Desc(auditevent.FieldCreatedAt), ent.Desc(auditevent.FieldUID)).Limit(limit).Offset(offset).All(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.AuditEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, auditEventFromEnt(row))
	}
	return out, total, nil
}
