package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/observability"
	"github.com/philipota/minicloud/internal/store"
)

func sanitizeEdgeHealthMessage(raw string) string {
	raw = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, raw)
	raw = strings.TrimSpace(raw)
	if len(raw) > 200 {
		raw = raw[:200]
	}
	return raw
}

// edgeHealthProbe is only added to the health aggregator once the edge-health
// job has published a status, keeping the legacy component set unchanged on
// installations where the edge is disabled.
func (s *Server) edgeHealthProbe(ctx context.Context) (healthProbe, bool) {
	if s == nil || s.deps.Store == nil {
		return healthProbe{}, false
	}
	if _, err := s.deps.Store.GetSetting(ctx, edge.SettingEdgeStatus); err != nil {
		return healthProbe{}, false
	}
	return healthProbe{name: "edge", check: func(ctx context.Context) observability.ComponentStatus {
		raw, err := s.deps.Store.GetSetting(ctx, edge.SettingEdgeStatus)
		if errors.Is(err, store.ErrNotFound) {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "statut edge absent"}
		}
		if err != nil {
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: "statut edge illisible"}
		}
		var status edge.EdgeStatus
		if err := json.Unmarshal(raw.Value, &status); err != nil {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "statut edge invalide"}
		}
		if status.SetupRequired {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "configuration edge requise"}
		}
		if status.Error != "" || !status.Available {
			message := sanitizeEdgeHealthMessage(status.Error)
			if message == "" {
				message = "gateway edge indisponible"
			}
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: message}
		}
		if !status.Runtime.Running {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "runtime edge arrêté"}
		}
		if strings.EqualFold(strings.TrimSpace(status.SyncStatus), "Failed") {
			message := "synchronisation edge en échec"
			if detail := sanitizeEdgeHealthMessage(status.SyncError); detail != "" {
				message += ": " + detail
			}
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: message}
		}
		provider := strings.TrimSpace(status.Provider)
		if provider == "" {
			provider = "edge"
		}
		message := provider
		if v := strings.TrimSpace(status.Version); v != "" {
			message += " " + sanitizeEdgeHealthMessage(v)
		}
		message += " actif"
		if status.Bans > 0 {
			message += " (bans: " + itoa(int64(status.Bans)) + ")"
		}
		return observability.ComponentStatus{Status: observability.StatusOK, Message: message}
	}}, true
}
