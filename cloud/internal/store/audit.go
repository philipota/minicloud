package store

import (
	"context"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/auditevent"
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
	query := s.client.AuditEvent.Query()
	if tenantUID != "" {
		query = query.Where(auditevent.TenantUIDEQ(tenantUID))
	}
	if projectUID != "" {
		query = query.Where(auditevent.ProjectUIDEQ(projectUID))
	}
	rows, err := query.Order(ent.Desc(auditevent.FieldCreatedAt)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AuditEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, auditEventFromEnt(row))
	}
	return out, nil
}
