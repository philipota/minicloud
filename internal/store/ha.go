package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/store/ent"
	"github.com/philipota/minicloud/internal/store/ent/authflow"
	"github.com/philipota/minicloud/internal/store/ent/clocktick"
	"github.com/philipota/minicloud/internal/store/ent/controlkey"
	"github.com/philipota/minicloud/internal/store/ent/leaderlease"
	"github.com/philipota/minicloud/internal/store/ent/oauthrefreshtoken"
	"github.com/philipota/minicloud/internal/store/ent/ratelimitbucket"
	"github.com/philipota/minicloud/internal/store/ent/setuptoken"
	"github.com/philipota/minicloud/internal/store/ent/token"
	"github.com/philipota/minicloud/internal/store/ent/websession"
)

// DatabaseNow lit l'heure du serveur de base via une ligne dont la colonne
// sampled_at a une valeur par défaut SQL (CURRENT_TIMESTAMP) définie dans le
// schéma Ent. Cela évite de dépendre des horloges des nœuds pour les baux.
func (s *Store) DatabaseNow(ctx context.Context) (time.Time, error) {
	created, err := s.client.ClockTick.Create().Save(ctx)
	if err != nil {
		return time.Time{}, err
	}
	row, err := s.client.ClockTick.Get(ctx, created.ID)
	if err != nil {
		return time.Time{}, err
	}
	if created.ID > 1000 {
		_, _ = s.client.ClockTick.Delete().Where(clocktick.IDLT(created.ID - 1000)).Exec(ctx)
	}
	if row.SampledAt.IsZero() {
		return time.Time{}, errors.New("horodatage serveur indisponible")
	}
	return row.SampledAt.UTC(), nil
}

func (s *Store) effectiveNow(ctx context.Context, now time.Time) (time.Time, error) {
	if !now.IsZero() {
		return now, nil
	}
	return s.DatabaseNow(ctx)
}

func hashStoredKey(kind, raw string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + raw))
	return hex.EncodeToString(sum[:])
}

type AuthFlowRecord struct {
	Kind      string
	Payload   []byte
	ExpiresAt time.Time
	Attempts  int
	CreatedAt time.Time
}

func (s *Store) PutAuthFlow(ctx context.Context, kind, rawKey string, payload []byte, expiresAt time.Time) error {
	if string(payload) == "" {
		payload = []byte("{}")
	}
	now := nowUTC()
	_, _ = s.client.AuthFlow.Delete().Where(authflow.ExpiresAtLT(now)).Exec(ctx)
	count, err := s.client.AuthFlow.Query().Where(authflow.KindEQ(kind), authflow.ExpiresAtGT(now)).Count(ctx)
	if err != nil {
		return err
	}
	if count >= 10000 {
		return ErrConflict
	}
	_, err = s.client.AuthFlow.Create().
		SetFlowKey(hashStoredKey(kind, rawKey)).
		SetKind(kind).
		SetPayload(payload).
		SetExpiresAt(expiresAt).
		SetAttempts(0).
		SetCreatedAt(nowUTC()).
		Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetAuthFlow(ctx context.Context, kind, rawKey string) (AuthFlowRecord, error) {
	row, err := s.client.AuthFlow.Query().Where(
		authflow.FlowKeyEQ(hashStoredKey(kind, rawKey)), authflow.KindEQ(kind),
	).Only(ctx)
	if err != nil {
		return AuthFlowRecord{}, mapNotFound(err)
	}
	if !row.ExpiresAt.After(nowUTC()) {
		_, _ = s.client.AuthFlow.Delete().Where(authflow.ID(row.ID)).Exec(ctx)
		return AuthFlowRecord{}, ErrNotFound
	}
	return AuthFlowRecord{Kind: row.Kind, Payload: append([]byte(nil), row.Payload...), ExpiresAt: row.ExpiresAt, Attempts: row.Attempts, CreatedAt: row.CreatedAt}, nil
}

func (s *Store) ConsumeAuthFlow(ctx context.Context, kind, rawKey string) (AuthFlowRecord, error) {
	key := hashStoredKey(kind, rawKey)
	row, err := s.client.AuthFlow.Query().Where(authflow.FlowKeyEQ(key), authflow.KindEQ(kind)).Only(ctx)
	if err != nil {
		return AuthFlowRecord{}, mapNotFound(err)
	}
	n, err := s.client.AuthFlow.Delete().Where(authflow.ID(row.ID), authflow.FlowKeyEQ(key)).Exec(ctx)
	if err != nil {
		return AuthFlowRecord{}, err
	}
	if n == 0 {
		return AuthFlowRecord{}, ErrNotFound
	}
	if !row.ExpiresAt.After(nowUTC()) {
		return AuthFlowRecord{}, ErrNotFound
	}
	return AuthFlowRecord{Kind: row.Kind, Payload: append([]byte(nil), row.Payload...), ExpiresAt: row.ExpiresAt, Attempts: row.Attempts, CreatedAt: row.CreatedAt}, nil
}

func (s *Store) DeleteAuthFlow(ctx context.Context, kind, rawKey string) error {
	_, err := s.client.AuthFlow.Delete().Where(
		authflow.FlowKeyEQ(hashStoredKey(kind, rawKey)), authflow.KindEQ(kind),
	).Exec(ctx)
	return err
}

func (s *Store) IncrementAuthFlowAttempts(ctx context.Context, kind, rawKey string) (AuthFlowRecord, error) {
	rec, err := s.GetAuthFlow(ctx, kind, rawKey)
	if err != nil {
		return AuthFlowRecord{}, err
	}
	key := hashStoredKey(kind, rawKey)
	for i := 0; i < 5; i++ {
		n, err := s.client.AuthFlow.Update().Where(
			authflow.FlowKeyEQ(key), authflow.AttemptsEQ(rec.Attempts),
		).SetAttempts(rec.Attempts + 1).Save(ctx)
		if err != nil {
			return AuthFlowRecord{}, err
		}
		if n > 0 {
			rec.Attempts++
			return rec, nil
		}
		rec, err = s.GetAuthFlow(ctx, kind, rawKey)
		if err != nil {
			return AuthFlowRecord{}, err
		}
	}
	return AuthFlowRecord{}, ErrConflict
}

type WebSessionRecord struct {
	PrincipalPayload []byte
	CSRFToken        string
	SecurityStamp    string
	ExpiresAt        time.Time
	LastSeen         time.Time
	CreatedAt        time.Time
}

func (s *Store) CreateWebSession(ctx context.Context, tokenHash string, rec WebSessionRecord) error {
	now := nowUTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	if rec.LastSeen.IsZero() {
		rec.LastSeen = now
	}
	_, err := s.client.WebSession.Create().
		SetTokenHash(tokenHash).
		SetPrincipalPayload(rec.PrincipalPayload).
		SetCsrfToken(rec.CSRFToken).
		SetSecurityStamp(rec.SecurityStamp).
		SetExpiresAt(rec.ExpiresAt).
		SetLastSeen(rec.LastSeen).
		SetCreatedAt(rec.CreatedAt).
		Save(ctx)
	return mapConstraint(err)
}

func (s *Store) GetWebSession(ctx context.Context, tokenHash string) (WebSessionRecord, error) {
	row, err := s.client.WebSession.Query().Where(websession.TokenHashEQ(tokenHash)).Only(ctx)
	if err != nil {
		return WebSessionRecord{}, mapNotFound(err)
	}
	now := nowUTC()
	if !row.ExpiresAt.After(now) || now.Sub(row.LastSeen) > 2*time.Hour {
		_, _ = s.client.WebSession.Delete().Where(websession.ID(row.ID)).Exec(ctx)
		return WebSessionRecord{}, ErrNotFound
	}
	if now.Sub(row.LastSeen) >= time.Minute {
		_, _ = s.client.WebSession.Update().Where(websession.ID(row.ID)).SetLastSeen(now).Save(ctx)
	}
	return WebSessionRecord{
		PrincipalPayload: append([]byte(nil), row.PrincipalPayload...),
		CSRFToken:        row.CsrfToken,
		SecurityStamp:    row.SecurityStamp,
		ExpiresAt:        row.ExpiresAt,
		LastSeen:         row.LastSeen,
		CreatedAt:        row.CreatedAt,
	}, nil
}

func (s *Store) DeleteWebSession(ctx context.Context, tokenHash string) error {
	_, err := s.client.WebSession.Delete().Where(websession.TokenHashEQ(tokenHash)).Exec(ctx)
	return err
}

func (s *Store) PruneWebSessions(ctx context.Context, before time.Time) error {
	_, err := s.client.WebSession.Delete().Where(websession.ExpiresAtLT(before)).Exec(ctx)
	return err
}

type RateLimitState struct {
	FirstAt      time.Time
	Failures     int
	BlockedUntil *time.Time
}

func (st RateLimitState) Blocked(now time.Time) bool {
	return st.BlockedUntil != nil && now.Before(*st.BlockedUntil)
}

func hashRateLimitKey(scope, key string) string {
	return hashStoredKey("rate:"+scope, key)
}

func (s *Store) GetRateLimitState(ctx context.Context, scope, key string, now time.Time, window time.Duration) (RateLimitState, error) {
	row, err := s.client.RateLimitBucket.Query().Where(ratelimitbucket.BucketKeyEQ(hashRateLimitKey(scope, key))).Only(ctx)
	if entIsNotFound(err) {
		return RateLimitState{}, nil
	}
	if err != nil {
		return RateLimitState{}, err
	}
	if row.BlockedUntil != nil {
		if now.Before(*row.BlockedUntil) {
			blocked := *row.BlockedUntil
			return RateLimitState{FirstAt: row.FirstAt, Failures: row.Failures, BlockedUntil: &blocked}, nil
		}
		_, _ = s.client.RateLimitBucket.Delete().Where(ratelimitbucket.ID(row.ID)).Exec(ctx)
		return RateLimitState{}, nil
	}
	if now.Sub(row.FirstAt) > window {
		_, _ = s.client.RateLimitBucket.Delete().Where(ratelimitbucket.ID(row.ID)).Exec(ctx)
		return RateLimitState{}, nil
	}
	return RateLimitState{FirstAt: row.FirstAt, Failures: row.Failures}, nil
}

func (s *Store) RecordRateLimitFailure(ctx context.Context, scope, key string, now time.Time, window time.Duration, maxFailures int) (RateLimitState, error) {
	if maxFailures <= 0 {
		maxFailures = 5
	}
	bucketKey := hashRateLimitKey(scope, key)
	for attempt := 0; attempt < 5; attempt++ {
		tx, err := s.client.Tx(ctx)
		if err != nil {
			return RateLimitState{}, err
		}
		row, qerr := tx.RateLimitBucket.Query().Where(ratelimitbucket.BucketKeyEQ(bucketKey)).Only(ctx)
		if qerr != nil && !entIsNotFound(qerr) {
			_ = tx.Rollback()
			return RateLimitState{}, qerr
		}
		first := now
		failures := 0
		var blocked *time.Time
		if qerr == nil {
			first = row.FirstAt
			failures = row.Failures
			if row.BlockedUntil != nil {
				if now.Before(*row.BlockedUntil) {
					b := *row.BlockedUntil
					_ = tx.Rollback()
					return RateLimitState{FirstAt: first, Failures: failures, BlockedUntil: &b}, nil
				}
				first, failures, blocked = now, 0, nil
			} else if now.Sub(first) > window {
				first, failures = now, 0
			}
		}
		failures++
		if failures >= maxFailures {
			b := now.Add(window)
			blocked = &b
		}
		if qerr != nil {
			create := tx.RateLimitBucket.Create().
				SetBucketKey(bucketKey).SetScope(scope).SetFirstAt(first).SetFailures(failures).SetUpdatedAt(now)
			if blocked != nil {
				create.SetBlockedUntil(*blocked)
			}
			if _, err := create.Save(ctx); err != nil {
				_ = tx.Rollback()
				if ent.IsConstraintError(err) {
					continue
				}
				return RateLimitState{}, err
			}
		} else {
			update := tx.RateLimitBucket.Update().Where(
				ratelimitbucket.ID(row.ID),
				ratelimitbucket.FailuresEQ(row.Failures),
				ratelimitbucket.FirstAtEQ(row.FirstAt),
				ratelimitbucket.UpdatedAtEQ(row.UpdatedAt),
			).SetFirstAt(first).SetFailures(failures).SetUpdatedAt(now)
			if blocked != nil {
				update.SetBlockedUntil(*blocked)
			} else {
				update.ClearBlockedUntil()
			}
			n, err := update.Save(ctx)
			if err != nil {
				_ = tx.Rollback()
				return RateLimitState{}, err
			}
			if n == 0 {
				_ = tx.Rollback()
				continue
			}
		}
		if err := tx.Commit(); err != nil {
			continue
		}
		return RateLimitState{FirstAt: first, Failures: failures, BlockedUntil: blocked}, nil
	}
	return RateLimitState{}, ErrConflict
}

func (s *Store) ResetRateLimit(ctx context.Context, scope, key string) error {
	_, err := s.client.RateLimitBucket.Delete().Where(ratelimitbucket.BucketKeyEQ(hashRateLimitKey(scope, key))).Exec(ctx)
	return err
}

func (s *Store) PruneEphemeral(ctx context.Context, now time.Time) error {
	if now.IsZero() {
		now = nowUTC()
	}
	if _, err := s.client.AuthFlow.Delete().Where(authflow.ExpiresAtLT(now)).Exec(ctx); err != nil {
		return err
	}
	if _, err := s.client.WebSession.Delete().Where(websession.ExpiresAtLT(now)).Exec(ctx); err != nil {
		return err
	}
	if _, err := s.client.Token.Delete().Where(token.ExpiresAtLT(now)).Exec(ctx); err != nil {
		return err
	}
	if _, err := s.client.OAuthRefreshToken.Delete().Where(oauthrefreshtoken.ExpiresAtLT(now)).Exec(ctx); err != nil {
		return err
	}
	_, err := s.client.RateLimitBucket.Delete().Where(
		ratelimitbucket.Or(
			ratelimitbucket.BlockedUntilLT(now),
			ratelimitbucket.UpdatedAtLT(now.Add(-24*time.Hour)),
		),
	).Exec(ctx)
	return err
}

func (s *Store) AcquireLease(ctx context.Context, name, holder string, ttl time.Duration, now time.Time) (bool, error) {
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return false, err
	}
	expires := now.Add(ttl)
	n, err := s.client.LeaderLease.Update().Where(
		leaderlease.NameEQ(name),
		leaderlease.Or(leaderlease.HolderEQ(holder), leaderlease.ExpiresAtLT(now)),
	).SetHolder(holder).SetExpiresAt(expires).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	count, err := s.client.LeaderLease.Query().Where(leaderlease.NameEQ(name)).Count(ctx)
	if err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	_, err = s.client.LeaderLease.Create().
		SetName(name).SetHolder(holder).SetExpiresAt(expires).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			n, retryErr := s.client.LeaderLease.Update().Where(
				leaderlease.NameEQ(name),
				leaderlease.Or(leaderlease.HolderEQ(holder), leaderlease.ExpiresAtLT(now)),
			).SetHolder(holder).SetExpiresAt(expires).SetUpdatedAt(now).Save(ctx)
			return n > 0, retryErr
		}
		return false, err
	}
	return true, nil
}

func (s *Store) RenewLease(ctx context.Context, name, holder string, ttl time.Duration, now time.Time) (bool, error) {
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	var err error
	now, err = s.effectiveNow(ctx, now)
	if err != nil {
		return false, err
	}
	n, err := s.client.LeaderLease.Update().Where(
		leaderlease.NameEQ(name), leaderlease.HolderEQ(holder),
	).SetExpiresAt(now.Add(ttl)).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) ReleaseLease(ctx context.Context, name, holder string) error {
	_, err := s.client.LeaderLease.Delete().Where(
		leaderlease.NameEQ(name), leaderlease.HolderEQ(holder),
	).Exec(ctx)
	return err
}

func hashSetupToken(raw string) string {
	sum := sha256.Sum256([]byte("setup\x00" + raw))
	return hex.EncodeToString(sum[:])
}

func (s *Store) EnsureSetupToken(ctx context.Context, raw string, now time.Time) error {
	if raw == "" {
		return errors.New("token de setup vide")
	}
	if now.IsZero() {
		now = nowUTC()
	}
	_, err := s.client.SetupToken.Create().
		SetSlot("primary").SetTokenHash(hashSetupToken(raw)).SetCreatedAt(now).Save(ctx)
	if err != nil && ent.IsConstraintError(err) {
		return nil
	}
	return err
}

func (s *Store) HasActiveSetupToken(ctx context.Context) (bool, error) {
	count, err := s.client.SetupToken.Query().Where(setuptoken.ConsumedAtIsNil()).Count(ctx)
	return count > 0, err
}

func (s *Store) SetupTokenStatus(ctx context.Context, raw string) (exists, active, matches bool, err error) {
	row, qerr := s.client.SetupToken.Query().Where(setuptoken.SlotEQ("primary")).Only(ctx)
	if entIsNotFound(qerr) {
		return false, false, false, nil
	}
	if qerr != nil {
		return false, false, false, qerr
	}
	return true, row.ConsumedAt == nil, raw != "" && row.TokenHash == hashSetupToken(raw), nil
}

func (s *Store) ConsumeSetupToken(ctx context.Context, raw string, now time.Time) (bool, error) {
	if raw == "" {
		return false, nil
	}
	n, err := s.client.SetupToken.Update().Where(
		setuptoken.SlotEQ("primary"),
		setuptoken.TokenHashEQ(hashSetupToken(raw)), setuptoken.ConsumedAtIsNil(),
	).SetConsumedAt(now).Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) GetControlKey(ctx context.Context, name string) (ciphertext, nonce []byte, err error) {
	row, err := s.client.ControlKey.Query().Where(controlkey.NameEQ(name)).Only(ctx)
	if err != nil {
		return nil, nil, mapNotFound(err)
	}
	return append([]byte(nil), row.Ciphertext...), append([]byte(nil), row.Nonce...), nil
}

func (s *Store) PutControlKeyIfAbsent(ctx context.Context, name string, ciphertext, nonce []byte) error {
	now := nowUTC()
	_, err := s.client.ControlKey.Create().
		SetName(name).SetCiphertext(ciphertext).SetNonce(nonce).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if ent.IsConstraintError(err) {
		return nil
	}
	return err
}

func (s *Store) HasAnySetupToken(ctx context.Context) (bool, error) {
	count, err := s.client.SetupToken.Query().Count(ctx)
	return count > 0, err
}
