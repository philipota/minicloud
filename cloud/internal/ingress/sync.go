package ingress

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/store"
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

// RoutesFromStore builds ingress routes from public MiniCloud resources that
// declare spec.host and expose a local host/port output.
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
		if !strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			continue
		}
		host, err := normalizeHost(spec.Host)
		if err != nil {
			continue
		}
		port := outputPort(r.Outputs["port"])
		if port <= 0 {
			continue
		}
		targetHost := "127.0.0.1"
		if value, ok := r.Outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
			targetHost = strings.TrimSpace(value)
		}
		target := net.JoinHostPort(targetHost, fmt.Sprintf("%d", port))
		routes[host] = target
	}
	return routes, nil
}

func SyncOnce(ctx context.Context, st *store.Store, srv *Server) error {
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		return err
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
