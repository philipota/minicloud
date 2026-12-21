package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func (s *Store) GetSetting(ctx context.Context, section string) (domain.Setting, error) {
	var st domain.Setting
	var value, updated string
	err := s.db.QueryRowContext(ctx, `SELECT section,version,value,updated_by,updated_at FROM settings WHERE section=?`, section).Scan(&st.Section, &st.Version, &value, &st.UpdatedBy, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Setting{}, ErrNotFound
	}
	if err != nil {
		return domain.Setting{}, err
	}
	st.Value = []byte(value)
	st.UpdatedAt = parseTS(updated)
	return st, nil
}

func (s *Store) SaveSetting(ctx context.Context, st domain.Setting) error {
	existing, err := s.GetSetting(ctx, st.Section)
	version := int64(1)
	if err == nil {
		version = existing.Version + 1
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	now := nowUTC()
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = now
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings(section,version,value,updated_by,updated_at) VALUES (?,?,?,?,?) ON CONFLICT(section) DO UPDATE SET version=excluded.version,value=excluded.value,updated_by=excluded.updated_by,updated_at=excluded.updated_at`,
		st.Section, version, string(st.Value), st.UpdatedBy, ts(st.UpdatedAt))
	return err
}

func (s *Store) SavedSetting(ctx context.Context, st domain.Setting) error {
	return s.SaveSetting(ctx, st)
}
