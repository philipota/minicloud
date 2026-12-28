package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/store"
)

// defaultEdgeReadyCheck verifies that the asynchronous edge jobs completed the
// runtime bootstrap and first successful synchronisation before the installer
// reports success; failure triggers the lifecycle transactional rollback.
func defaultEdgeReadyCheck(ctx context.Context, stateDir string) error {
	timeout := 2 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_READY_TIMEOUT")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			timeout = parsed
		}
	}
	deadline := time.Now().Add(timeout)
	st, _, err := database.OpenStateStore(ctx, stateDir)
	if err != nil {
		return fmt.Errorf("ouverture état edge: %w", err)
	}
	defer st.Close()
	var lastErr error
	for {
		lastErr = checkEdgeReadyOnce(ctx, st)
		if lastErr == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("délai %s dépassé: %w", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func checkEdgeReadyOnce(ctx context.Context, st *store.Store) error {
	rawStatus, err := st.GetSetting(ctx, edge.SettingEdgeStatus)
	if err != nil {
		return fmt.Errorf("statut edge indisponible: %w", err)
	}
	var status edge.EdgeStatus
	if err := json.Unmarshal(rawStatus.Value, &status); err != nil {
		return errors.New("statut edge invalide")
	}
	if status.Error != "" || !status.Available || status.SetupRequired || !status.Runtime.Running {
		return errors.New("runtime/gateway edge non disponible")
	}
	rawSync, err := st.GetSetting(ctx, edge.SettingEdgeSync)
	if err != nil {
		return fmt.Errorf("état de synchronisation edge indisponible: %w", err)
	}
	var sync struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rawSync.Value, &sync); err != nil || !strings.EqualFold(strings.TrimSpace(sync.Status), "Succeeded") {
		return errors.New("synchronisation edge non réussie")
	}
	return nil
}

// markEdgeStarting invalidates any persisted edge readiness from a previous
// process before the service is restarted, so the installer gate only accepts
// status/sync produced by the new process.
func markEdgeStarting(ctx context.Context, stateDir string) error {
	st, _, err := database.OpenStateStore(ctx, stateDir)
	if err != nil {
		return fmt.Errorf("ouverture état edge: %w", err)
	}
	defer st.Close()
	if err := st.SaveSetting(ctx, domain.Setting{
		Section: edge.SettingEdgeStatus, UpdatedBy: "lifecycle",
		Value: json.RawMessage(`{"provider":"corvus","available":false,"setupRequired":true,"runtime":{"running":false}}`),
	}); err != nil {
		return err
	}
	if err := st.SaveSetting(ctx, domain.Setting{
		Section: edge.SettingEdgeSync, UpdatedBy: "lifecycle",
		Value: json.RawMessage(`{"provider":"corvus","status":"Starting"}`),
	}); err != nil {
		return err
	}
	return nil
}
