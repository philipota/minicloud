// Package cryptomigration migrates persisted application secrets from the
// legacy AES-GCM row format to versioned Tink envelopes in resumable batches.
// Reports and errors never contain secret values, keysets or raw ciphertext.
package cryptomigration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

const (
	stateSection    = "security/crypto-migration"
	migrationLockID = int64(0x4d434d47) // "MCMG"
	stateVersion    = 1
)

var (
	ErrInvalidOptions = errors.New("crypto migration: invalid options")
	ErrConflict       = errors.New("crypto migration: secret changed concurrently")
	ErrUnreadable     = errors.New("crypto migration: unreadable secret blocked migration")
)

// Options controls a migration run. Exactly one of DryRun or Apply must be set.
// Resume continues from the persisted cursor after an interrupted Apply.
type Options struct {
	DryRun    bool
	Apply     bool
	Resume    bool
	BatchSize int
}

// Report is an aggregate, secret-free migration summary.
type Report struct {
	Mode            string `json:"mode"`
	Resumed         bool   `json:"resumed,omitempty"`
	Scanned         int    `json:"scanned"`
	AlreadyMigrated int    `json:"alreadyMigrated"`
	Pending         int    `json:"pending"`
	Migrated        int    `json:"migrated"`
	Conflicts       int    `json:"conflicts,omitempty"`
	Unreadable      int    `json:"unreadable,omitempty"`
	Batches         int    `json:"batches"`
	Completed       bool   `json:"completed"`
}

type persistedState struct {
	Version   int       `json:"version"`
	Cursor    string    `json:"cursor,omitempty"`
	Migrated  int64     `json:"migrated,omitempty"`
	Completed bool      `json:"completed,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// Migrator runs the crypto migration over a store and secrets service.
type Migrator struct {
	store   *store.Store
	secrets *secrets.Service

	// OnBatch is called after each successfully committed Apply batch.
	OnBatch func(Report)
	// now is injectable for deterministic state timestamps in tests.
	now func() time.Time
	// beforeUpdate is an internal test hook used to simulate a concurrent row
	// update between read and compare-and-swap.
	beforeUpdate func(*domain.Secret)
}

func New(st *store.Store, sec *secrets.Service) *Migrator {
	return &Migrator{store: st, secrets: sec, now: time.Now}
}

func (m *Migrator) readState(ctx context.Context) (persistedState, bool, error) {
	setting, err := m.store.GetSetting(ctx, stateSection)
	if errors.Is(err, store.ErrNotFound) {
		return persistedState{Version: stateVersion}, false, nil
	}
	if err != nil {
		return persistedState{}, false, errors.New("crypto migration: read migration state failed")
	}
	var state persistedState
	if err := json.Unmarshal(setting.Value, &state); err != nil || state.Version != stateVersion {
		return persistedState{}, false, errors.New("crypto migration: migration state is corrupt")
	}
	return state, true, nil
}

func (m *Migrator) saveState(ctx context.Context, state persistedState) error {
	state.Version = stateVersion
	if state.UpdatedAt.IsZero() {
		state.UpdatedAt = m.now().UTC()
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return errors.New("crypto migration: encode migration state failed")
	}
	for attempt := 0; attempt < 8; attempt++ {
		var expect int64
		if current, err := m.store.GetSetting(ctx, stateSection); err == nil {
			expect = current.Version
		} else if !errors.Is(err, store.ErrNotFound) {
			return errors.New("crypto migration: read migration state failed")
		}
		err := m.store.UpdateSettingIfVersion(ctx, domain.Setting{
			Section: stateSection, Value: json.RawMessage(raw), UpdatedBy: "crypto-migration",
		}, expect)
		if err == nil {
			return nil
		}
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			continue
		}
		return errors.New("crypto migration: save migration state failed")
	}
	return errors.New("crypto migration: save migration state failed")
}

func isTinkRow(row domain.Secret) (bool, error) {
	if !bytes.HasPrefix(row.Ciphertext, []byte(cryptox.TinkPrefix)) {
		return false, nil
	}
	env, err := cryptox.ParseEnvelope(row.Ciphertext)
	if err != nil || env.Version != cryptox.EnvelopeVersionTink || env.Format != cryptox.EnvelopeFormatTink {
		return false, ErrUnreadable
	}
	return true, nil
}

func (m *Migrator) Run(ctx context.Context, opts Options) (Report, error) {
	if m == nil || m.store == nil || m.secrets == nil {
		return Report{}, ErrInvalidOptions
	}
	if opts.DryRun == opts.Apply {
		return Report{}, ErrInvalidOptions
	}
	if opts.BatchSize <= 0 {
		return Report{}, ErrInvalidOptions
	}
	if opts.Resume && opts.DryRun {
		// Dry-run may inspect the persisted cursor without writing it.
	}
	mode := "apply"
	if opts.DryRun {
		mode = "dry-run"
	}
	rep := Report{Mode: mode}
	state, existed, err := m.readState(ctx)
	if err != nil {
		return rep, err
	}
	cursor := ""
	if opts.Resume {
		rep.Resumed = existed
		if existed {
			cursor = state.Cursor
			rep.Scanned = 0
		}
	} else {
		state = persistedState{Version: stateVersion}
	}
	if opts.Apply {
		if err := m.secrets.PrepareMigration(ctx); err != nil {
			return rep, errors.New("crypto migration: prepare Tink keyset failed")
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if opts.DryRun {
			rows, err := m.store.ListSecretsBatch(ctx, cursor, opts.BatchSize)
			if err != nil {
				return rep, errors.New("crypto migration: list secrets failed")
			}
			if len(rows) == 0 {
				rep.Completed = true
				break
			}
			for _, row := range rows {
				cursor = row.UID
				rep.Scanned++
				tink, err := isTinkRow(row)
				if err != nil {
					rep.Unreadable++
					return rep, ErrUnreadable
				}
				if tink {
					rep.AlreadyMigrated++
					continue
				}
				rep.Pending++
				if _, err := m.secrets.OpenLegacyRow(row); err != nil {
					rep.Unreadable++
					return rep, ErrUnreadable
				}
			}
			rep.Batches++
			if len(rows) < opts.BatchSize {
				rep.Completed = true
				break
			}
			continue
		}

		var batchRows []domain.Secret
		nextCursor := cursor
		batchMigrated := 0
		err := m.store.WithAdvisoryLock(ctx, migrationLockID, func(ctx context.Context, rot store.SecretRotator) error {
			rows, err := rot.ListSecretsBatch(ctx, cursor, opts.BatchSize)
			if err != nil {
				return errors.New("crypto migration: list secrets failed")
			}
			batchRows = rows
			for i := range rows {
				row := rows[i]
				nextCursor = row.UID
				rep.Scanned++
				tink, err := isTinkRow(row)
				if err != nil {
					rep.Unreadable++
					return ErrUnreadable
				}
				if tink {
					rep.AlreadyMigrated++
					continue
				}
				rep.Pending++
				plain, err := m.secrets.OpenLegacyRow(row)
				if err != nil {
					rep.Unreadable++
					return ErrUnreadable
				}
				ct, nonce, keyID, err := m.secrets.SealRow(ctx, row, plain)
				if err != nil {
					return errors.New("crypto migration: encrypt row failed")
				}
				if m.beforeUpdate != nil {
					m.beforeUpdate(&row)
				}
				updated, err := rot.UpdateSecretCiphertextIfUnchanged(ctx, row.UID, row.KeyID, row.Version, row.Ciphertext, ct, nonce, keyID)
				if err != nil {
					return errors.New("crypto migration: update row failed")
				}
				if !updated {
					rep.Conflicts++
					return ErrConflict
				}
				rep.Migrated++
				batchMigrated++
			}
			return nil
		})
		if err != nil {
			return rep, err
		}
		if len(batchRows) == 0 {
			rep.Completed = true
			break
		}
		cursor = nextCursor
		rep.Batches++
		state.Cursor = cursor
		state.Migrated += int64(batchMigrated)
		state.Completed = len(batchRows) < opts.BatchSize
		if err := m.saveState(ctx, state); err != nil {
			return rep, err
		}
		if m.OnBatch != nil {
			m.OnBatch(rep)
		}
		if state.Completed {
			rep.Completed = true
			break
		}
	}
	if opts.Apply && !rep.Completed {
		return rep, errors.New("crypto migration: incomplete run")
	}
	if opts.Apply {
		state.Cursor = cursor
		state.Completed = true
		if err := m.saveState(ctx, state); err != nil {
			return rep, err
		}
	}
	return rep, nil
}
