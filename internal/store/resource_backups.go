package store

import (
	"context"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/resourcebackup"
)

func resourceBackupFromEnt(e *ent.ResourceBackup) domain.ResourceBackup {
	return domain.ResourceBackup{
		UID: e.UID, TenantUID: e.TenantUID, ProjectUID: e.ProjectUID, ResourceUID: e.ResourceUID,
		OperationUID: e.OperationUID, Path: e.Path, SizeBytes: e.SizeBytes, CreatedAt: e.CreatedAt,
	}
}

func (s *Store) CreateResourceBackup(ctx context.Context, b domain.ResourceBackup) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = nowUTC()
	}
	_, err := s.client.ResourceBackup.Create().
		SetUID(b.UID).SetTenantUID(b.TenantUID).SetProjectUID(b.ProjectUID).SetResourceUID(b.ResourceUID).
		SetOperationUID(b.OperationUID).SetPath(b.Path).SetSizeBytes(b.SizeBytes).SetCreatedAt(b.CreatedAt).
		Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetResourceBackup(ctx context.Context, uid string) (domain.ResourceBackup, error) {
	e, err := s.client.ResourceBackup.Query().Where(resourcebackup.UIDEQ(uid)).Only(ctx)
	if err != nil {
		return domain.ResourceBackup{}, mapNotFound(err)
	}
	return resourceBackupFromEnt(e), nil
}

func (s *Store) GetResourceBackupByOperation(ctx context.Context, operationUID string) (domain.ResourceBackup, error) {
	e, err := s.client.ResourceBackup.Query().Where(resourcebackup.OperationUIDEQ(operationUID)).Only(ctx)
	if err != nil {
		return domain.ResourceBackup{}, mapNotFound(err)
	}
	return resourceBackupFromEnt(e), nil
}

func (s *Store) ListResourceBackups(ctx context.Context, resourceUID string) ([]domain.ResourceBackup, error) {
	rows, err := s.client.ResourceBackup.Query().Where(resourcebackup.ResourceUIDEQ(resourceUID)).
		Order(ent.Desc(resourcebackup.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ResourceBackup, 0, len(rows))
	for _, row := range rows {
		out = append(out, resourceBackupFromEnt(row))
	}
	return out, nil
}

func (s *Store) DeleteResourceBackup(ctx context.Context, uid string) error {
	n, err := s.client.ResourceBackup.Delete().Where(resourcebackup.UIDEQ(uid)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
