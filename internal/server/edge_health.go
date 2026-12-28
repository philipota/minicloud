package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/observability"
	"github.com/philipota/minicloud/internal/store"
)

// directLoopbackRequest reports whether the request reached the control plane
// directly from a loopback peer without reverse-proxy forwarding headers. It
// is used to keep platform-wide edge gauges off the public Corvus/ingress path.
func directLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "CF-Connecting-IP", "True-Client-IP"} {
		if strings.TrimSpace(r.Header.Get(name)) != "" {
			return false
		}
	}
	return true
}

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

func edgeMetricBool(value bool) int {
	if value {
		return 1
	}
	return 0
}

// edgeMetricsText renders sanitized Corvus health gauges from edge/status.
func (s *Server) edgeMetricsText(ctx context.Context) string {
	if s == nil || s.deps.Store == nil {
		return ""
	}
	raw, err := s.deps.Store.GetSetting(ctx, edge.SettingEdgeStatus)
	if err != nil {
		return ""
	}
	var status edge.EdgeStatus
	if err := json.Unmarshal(raw.Value, &status); err != nil {
		return ""
	}
	gatewayUp := status.GatewayUp != nil && *status.GatewayUp
	redisUp := status.RedisUp != nil && *status.RedisUp
	syncFailed := strings.EqualFold(strings.TrimSpace(status.SyncStatus), "Failed") || status.Error != ""
	timestamp := int64(0)
	if activity, ok := edge.ReadEdgeActivity(ctx, s.deps.Store); ok && !activity.HealthCheckedAt.IsZero() {
		timestamp = activity.HealthCheckedAt.Unix()
	} else if !status.CheckedAt.IsZero() {
		timestamp = status.CheckedAt.Unix()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP minicloud_edge_available Corvus edge availability (1 available).\n")
	fmt.Fprintf(&b, "# TYPE minicloud_edge_available gauge\nminicloud_edge_available %d\n", edgeMetricBool(status.Available))
	fmt.Fprintf(&b, "# TYPE minicloud_edge_setup_required gauge\nminicloud_edge_setup_required %d\n", edgeMetricBool(status.SetupRequired))
	fmt.Fprintf(&b, "# TYPE minicloud_edge_gateway_up gauge\nminicloud_edge_gateway_up %d\n", edgeMetricBool(gatewayUp))
	fmt.Fprintf(&b, "# TYPE minicloud_edge_redis_up gauge\nminicloud_edge_redis_up %d\n", edgeMetricBool(redisUp))
	fmt.Fprintf(&b, "# TYPE minicloud_edge_sync_failed gauge\nminicloud_edge_sync_failed %d\n", edgeMetricBool(syncFailed))
	fmt.Fprintf(&b, "# TYPE minicloud_edge_bans gauge\nminicloud_edge_bans %d\n", status.Bans)
	fmt.Fprintf(&b, "# TYPE minicloud_edge_upstream_errors gauge\nminicloud_edge_upstream_errors %d\n", status.UpstreamErrors)
	fmt.Fprintf(&b, "# TYPE minicloud_edge_certificates gauge\nminicloud_edge_certificates %d\n", status.Certificates)
	fmt.Fprintf(&b, "# TYPE minicloud_edge_certificate_errors gauge\nminicloud_edge_certificate_errors %d\n", status.CertificateErrors)
	fmt.Fprintf(&b, "# TYPE minicloud_edge_last_health_timestamp_seconds gauge\nminicloud_edge_last_health_timestamp_seconds %d\n", timestamp)
	return b.String()
}
