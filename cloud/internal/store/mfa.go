package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func (s *Store) GetPrincipalMFA(ctx context.Context, principalUID string) (domain.PrincipalMFA, error) {
	var m domain.PrincipalMFA
	var confirmed int
	var hashes, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT principal_uid,totp_ref,confirmed,recovery_hashes,last_used_step,created_at,updated_at FROM principal_mfa WHERE principal_uid=?`, principalUID).
		Scan(&m.PrincipalUID, &m.TotpRef, &confirmed, &hashes, &m.LastUsedStep, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PrincipalMFA{}, ErrNotFound
	}
	if err != nil {
		return domain.PrincipalMFA{}, err
	}
	m.Confirmed = confirmed != 0
	_ = json.Unmarshal([]byte(hashes), &m.RecoveryHashes)
	if m.RecoveryHashes == nil {
		m.RecoveryHashes = []string{}
	}
	m.RecoveryCodesRemaining = len(m.RecoveryHashes)
	m.CreatedAt = parseTS(created)
	m.UpdatedAt = parseTS(updated)
	return m, nil
}

func (s *Store) SavePrincipalMFA(ctx context.Context, m domain.PrincipalMFA) error {
	now := nowUTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = now
	}
	hashes, _ := json.Marshal(m.RecoveryHashes)
	if m.RecoveryHashes == nil {
		hashes = []byte("[]")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO principal_mfa(principal_uid,totp_ref,confirmed,recovery_hashes,last_used_step,created_at,updated_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(principal_uid) DO UPDATE SET totp_ref=excluded.totp_ref, confirmed=excluded.confirmed, recovery_hashes=excluded.recovery_hashes, last_used_step=excluded.last_used_step, updated_at=excluded.updated_at`,
		m.PrincipalUID, m.TotpRef, boolInt(m.Confirmed), string(hashes), m.LastUsedStep, ts(m.CreatedAt), ts(m.UpdatedAt))
	return err
}

func (s *Store) DeletePrincipalMFA(ctx context.Context, principalUID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM principal_mfa WHERE principal_uid=?`, principalUID)
	return err
}

func (s *Store) RotateSecurityStamp(ctx context.Context, principalUID string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	stamp := hex.EncodeToString(buf)
	res, err := s.db.ExecContext(ctx, `UPDATE principals SET security_stamp=?, updated_at=? WHERE uid=?`, stamp, ts(nowUTC()), principalUID)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return stamp, nil
}
