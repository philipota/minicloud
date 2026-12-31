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

func outputTarget(outputs map[string]any, host string, port int) string {
	target := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	if rawURL, ok := outputs["internalUrl"].(string); ok {
		if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil && u.Scheme == "https" {
			return "https://" + target
		}
	}
	return target
}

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
	configs, err := RoutesFromStoreWithProfiles(ctx, st)
	if err != nil {
		return nil, err
	}
	routes := make(map[string]string, len(configs))
	for host, cfg := range configs {
		routes[host] = cfg.Target
	}
	return routes, nil
}

// RoutesFromStoreWithProfiles is RoutesFromStore plus the edge traffic profile
// used to select per-route ingress read/write deadlines.
func RoutesFromStoreWithProfiles(ctx context.Context, st *store.Store) (map[string]RouteConfig, error) {
	items, err := st.ListResources(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	routes := map[string]RouteConfig{}
	for _, r := range items {
		var spec struct {
			Exposure    string          `json:"exposure"`
			Host        string          `json:"host"`
			ConsoleHost string          `json:"consoleHost"`
			Edge        json.RawMessage `json:"edge"`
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
					profile := resourceRouteProfile(spec.Edge, r.Provider, r.Type, r.Name)
					target := port
					consoleHost := ""
					if strings.EqualFold(strings.TrimSpace(r.Provider), "messaging") && strings.EqualFold(strings.TrimSpace(r.Type), "broker") {
						consolePort := outputPort(r.Outputs["consolePort"])
						if normalized, cerr := normalizeHost(spec.ConsoleHost); cerr == nil && normalized != "" && normalized != host && consolePort > 0 {
							// Distinct console host: keep the MQTT host on the MQTT
							// acceptor (MQTT over WebSocket) and serve the Artemis
							// web console on its own hostname.
							consoleHost = normalized
						} else if consolePort > 0 {
							// Legacy single-host broker: its public HTTP host serves
							// the Artemis web console, not the MQTT acceptor.
							target = consolePort
						}
					}
					routes[host] = RouteConfig{
						Target:  outputTarget(r.Outputs, targetHost, target),
						Profile: profile,
					}
					if consoleHost != "" {
						if _, exists := routes[consoleHost]; !exists {
							routes[consoleHost] = RouteConfig{
								Target:  outputTarget(r.Outputs, targetHost, outputPort(r.Outputs["consolePort"])),
								Profile: profile,
							}
						}
					}
				}
			}
		}
		if host, target, ok := internalRoute(r.Outputs, targetHost); ok {
			routes[host] = RouteConfig{Target: target, Profile: "browser"}
		}
	}
	return routes, nil
}

// resourceRouteProfile mirrors internal/edge defaultProfileFor so ingress
// deadlines match the profile pushed to Corvus even without an explicit
// spec.edge.profile override. Keep both mappings in sync.
func resourceRouteProfile(edgeSpec json.RawMessage, provider, kind, name string) string {
	if len(strings.TrimSpace(string(edgeSpec))) > 0 && string(edgeSpec) != "null" {
		var override struct {
			Profile string `json:"profile"`
		}
		if json.Unmarshal(edgeSpec, &override) == nil {
			if p := strings.ToLower(strings.TrimSpace(override.Profile)); p != "" {
				return p
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(provider)) + "/" + strings.ToLower(strings.TrimSpace(kind)) {
	case "web/static":
		return "static"
	case "dev/git":
		return "service"
	case "dbstudio/studio":
		return "browser"
	case "messaging/broker":
		return "streaming"
	}
	lowerName := strings.ToLower(strings.TrimSpace(name))
	for _, fragment := range []string{"ntfy", "gotify", "webhook", "hook"} {
		if strings.Contains(lowerName, fragment) {
			return "service"
		}
	}
	return "browser"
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
	return host, outputTarget(outputs, targetHost, port), true
}

// StreamRoutesFromStore derives public TCP TLS termination targets (MQTT TLS)
// from messaging/broker resources. Targets are always loopback internal-CA TLS
// sidecars; the public certificate is managed by ingress/certmagic for the
// same public host on the HTTP/WSS route.
func StreamRoutesFromStore(ctx context.Context, st *store.Store) (map[string]StreamRoute, error) {
	items, err := st.ListResources(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	routes := map[string]StreamRoute{}
	for _, r := range items {
		if !strings.EqualFold(strings.TrimSpace(r.Provider), "messaging") || !strings.EqualFold(strings.TrimSpace(r.Type), "broker") {
			continue
		}
		var spec struct {
			Exposure string `json:"exposure"`
			Host     string `json:"host"`
		}
		if json.Unmarshal(r.Spec, &spec) != nil || !strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			continue
		}
		host, herr := normalizeHost(spec.Host)
		if herr != nil {
			continue
		}
		port := outputPort(r.Outputs["mqttPort"])
		if port <= 0 {
			port = outputPort(r.Outputs["mqttStreamPort"])
		}
		if port <= 0 {
			continue
		}
		targetHost := "127.0.0.1"
		if value, ok := r.Outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
			targetHost = strings.TrimSpace(value)
		}
		ip := net.ParseIP(targetHost)
		if targetHost != "localhost" && (ip == nil || !ip.IsLoopback()) {
			continue
		}
		serverName, _ := r.Outputs["internalHost"].(string)
		serverName = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(serverName)), ".")
		if serverName == "" {
			continue
		}
		if _, exists := routes[host]; exists {
			continue
		}
		routes[host] = StreamRoute{Host: host, TargetHost: targetHost, TargetPort: port, ServerName: serverName}
	}
	return routes, nil
}

func SyncOnce(ctx context.Context, st *store.Store, srv *Server) error {
	routes, err := RoutesFromStoreWithProfiles(ctx, st)
	if err != nil {
		return err
	}
	for host, cfg := range srv.staticRoutesSnapshot() {
		// Platform static routes always win over legacy conflicting resources.
		profile := strings.ToLower(strings.TrimSpace(cfg.Profile))
		if profile == "" {
			profile = "browser"
		}
		routes[host] = RouteConfig{Target: cfg.Target, Profile: profile}
	}
	if err := srv.UpdateRouteConfigs(ctx, routes); err != nil {
		return err
	}
	streams, err := StreamRoutesFromStore(ctx, st)
	if err != nil {
		return err
	}
	return srv.UpdateStreamRoutes(streams)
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
