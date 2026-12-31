package store

import (
	"context"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent/sharedmeeting"
)

func (s *Store) CreateSharedMeeting(ctx context.Context, m domain.SharedMeeting) (domain.SharedMeeting, error) {
	now := nowUTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	row, err := s.client.SharedMeeting.Create().
		SetUID(m.UID).SetTenantUID(m.TenantUID).SetOwnerPrincipalUID(m.OwnerPrincipalUID).
		SetRoom(m.Room).SetTitle(m.Title).SetLobby(m.Lobby).SetPasswordHash(m.PasswordHash).
		SetExpiresAt(m.ExpiresAt).SetCreatedAt(m.CreatedAt).Save(ctx)
	if err != nil {
		return domain.SharedMeeting{}, mapConstraint(err)
	}
	m.HasPassword = row.PasswordHash != ""
	m.CreatedAt = row.CreatedAt
	return m, nil
}

// DeleteSharedMeeting removes a meeting record for a tenant. It reports whether
// a row was actually deleted so cleanup callers stay idempotent.
func (s *Store) DeleteSharedMeeting(ctx context.Context, tenantUID, uid string) (bool, error) {
	n, err := s.client.SharedMeeting.Delete().Where(
		sharedmeeting.TenantUIDEQ(tenantUID),
		sharedmeeting.UIDEQ(uid),
	).Exec(ctx)
	if err != nil {
		return false, mapConstraint(err)
	}
	return n > 0, nil
}

func (s *Store) ListSharedMeetings(ctx context.Context, tenantUID string) ([]domain.SharedMeeting, error) {
	rows, err := s.client.SharedMeeting.Query().Where(sharedmeeting.TenantUIDEQ(tenantUID)).Order(sharedmeeting.ByCreatedAt(), sharedmeeting.ByUID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SharedMeeting, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SharedMeeting{
			UID: row.UID, TenantUID: row.TenantUID, OwnerPrincipalUID: row.OwnerPrincipalUID,
			Room: row.Room, Title: row.Title, Lobby: row.Lobby,
			HasPassword: strings.TrimSpace(row.PasswordHash) != "",
			ExpiresAt:   row.ExpiresAt, CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}
