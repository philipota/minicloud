package store

import (
	"context"
	"encoding/json/jsontext"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
	"github.com/philipota/arp-homelab/cloud/internal/store/ent/setting"
)

func settingFromEnt(e *ent.Setting) domain.Setting {
	return domain.Setting{Section: e.Section, Version: e.Version, Value: []byte(e.Value), UpdatedBy: e.UpdatedBy, UpdatedAt: e.UpdatedAt}
}

func (s *Store) GetSetting(ctx context.Context, section string) (domain.Setting, error) {
	st, err := s.client.Setting.Query().Where(setting.SectionEQ(section)).Only(ctx)
	if err != nil {
		return domain.Setting{}, mapNotFound(err)
	}
	return settingFromEnt(st), nil
}

func (s *Store) SaveSetting(ctx context.Context, st domain.Setting) error {
	now := nowUTC()
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = now
	}
	existing, err := s.client.Setting.Query().Where(setting.SectionEQ(st.Section)).Only(ctx)
	if err != nil && !entIsNotFound(err) {
		return err
	}
	if existing == nil {
		_, err = s.client.Setting.Create().
			SetSection(st.Section).SetVersion(1).SetValue(jsontext.Value(st.Value)).
			SetUpdatedBy(st.UpdatedBy).SetUpdatedAt(st.UpdatedAt).Save(ctx)
		return mapConstraint(err)
	}
	_, err = existing.Update().
		SetVersion(existing.Version + 1).SetValue(jsontext.Value(st.Value)).
		SetUpdatedBy(st.UpdatedBy).SetUpdatedAt(st.UpdatedAt).Save(ctx)
	return err
}

func (s *Store) SavedSetting(ctx context.Context, st domain.Setting) error {
	return s.SaveSetting(ctx, st)
}

// UpdateSettingIfVersion met à jour un réglage avec contrôle optimiste de
// version. expectVersion == 0 signifie "création uniquement".
func (s *Store) UpdateSettingIfVersion(ctx context.Context, st domain.Setting, expectVersion int64) error {
	now := nowUTC()
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = now
	}
	if expectVersion == 0 {
		_, err := s.client.Setting.Create().
			SetSection(st.Section).SetVersion(1).SetValue(jsontext.Value(st.Value)).
			SetUpdatedBy(st.UpdatedBy).SetUpdatedAt(st.UpdatedAt).Save(ctx)
		if entIsNotFound(err) {
			return ErrNotFound
		}
		if entIsConstraintError(err) {
			return ErrStaleGeneration
		}
		return err
	}
	n, err := s.client.Setting.Update().Where(
		setting.SectionEQ(st.Section), setting.VersionEQ(expectVersion),
	).SetVersion(expectVersion + 1).SetValue(jsontext.Value(st.Value)).
		SetUpdatedBy(st.UpdatedBy).SetUpdatedAt(st.UpdatedAt).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		exists, cerr := s.client.Setting.Query().Where(setting.SectionEQ(st.Section)).Count(ctx)
		if cerr != nil {
			return cerr
		}
		if exists == 0 {
			return ErrNotFound
		}
		return ErrStaleGeneration
	}
	return nil
}
