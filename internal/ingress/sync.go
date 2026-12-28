package ingress

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/store"
)

func outputPort(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		var n int
		_, _ = fmt.Sscanf(strings.TrimSpace(v), "%d", &n)
		return n
	default:
		return 0
	}
}

// RoutesFromStore builds ingress routes from MiniCloud resources. Public
// resources declaring spec.host keep their host-based route; every resource
// publishing an internalHost/internalPort/internalUrl endpoint also gets a
// private route resolved through the internal ingress certificate authority.
func RoutesFromStore(ctx context.Context, st *store.Store) (map[string]string, error) {
	items, err := st.ListResources(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	routes := map[string]string{}
	for _, r := range items {
		var spec struct {
			Exposure string `json:"exposure"`
			Host     string `json:"host"`
		}
		_ = json.Unmarshal(r.Spec, &spec)
		targetHost := "127.0.0.1"
		if value, ok := r.Outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
			targetHost = strings.TrimSpace(value)
		}
		if strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			if host, herr := normalizeHost(spec.Host); herr == nil {
				if port := outputPort(r.Outputs["port"]); port > 0 {
					if _, exists := routes[host]; exists {
						// Legacy duplicate resource: keep the first valid route instead of
						// stalling every ingress reconciliation. New admission checks reject
						// duplicates at resource creation/update.
						continue
					}
					routes[host] = net.JoinHostPort(targetHost, fmt.Sprintf("%d", port))
				}
			}
		}
		if host, target, ok := internalRoute(r.Outputs, targetHost); ok {
			routes[host] = target
		}
	}
	return routes, nil
}

// internalRoute derives the private route from the additive endpoint outputs
// published by providers. internalPort is preferred; internalUrl is used as a
// fallback to recover a missing port while keeping the loopback target.
func internalRoute(outputs map[string]any, fallbackHost string) (string, string, bool) {
	rawHost, _ := outputs["internalHost"].(string)
	host, err := normalizeHost(rawHost)
	if err != nil {
		return "", "", false
	}
	port := outputPort(outputs["internalPort"])
	if port <= 0 {
		if rawURL, ok := outputs["internalUrl"].(string); ok {
			if u, perr := url.Parse(strings.TrimSpace(rawURL)); perr == nil {
				if p := outputPort(u.Port()); p > 0 {
					port = p
				} else if u.Scheme == "https" {
					port = 443
				} else if u.Scheme == "http" {
					port = 80
				}
			}
		}
	}
	if port <= 0 {
		return "", "", false
	}
	targetHost := fallbackHost
	if targetHost == "" {
		targetHost = "127.0.0.1"
	}
	return host, net.JoinHostPort(targetHost, fmt.Sprintf("%d", port)), true
}

func SyncOnce(ctx context.Context, st *store.Store, srv *Server) error {
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		return err
	}
	for host, target := range srv.staticRoutesSnapshot() {
		// Platform static routes always win over legacy conflicting resources.
		routes[host] = target
	}
	return srv.UpdateRoutes(ctx, routes)
}

func SyncLoop(ctx context.Context, st *store.Store, srv *Server, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if err := SyncOnce(ctx, st, srv); err != nil {
		log.Printf("ingress: synchronisation des routes: %v", err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := SyncOnce(ctx, st, srv); err != nil {
				log.Printf("ingress: synchronisation des routes: %v", err)
			}
		}
	}
}
