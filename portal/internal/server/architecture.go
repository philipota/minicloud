package server

import (
	"fmt"
	"net/http"
	"sort"

	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

type ArchLayer struct {
	ID    string
	Label string
	X     int
	Y     int
	W     int
	H     int
}

type ArchNode struct {
	ID            string
	Label         string
	Subtitle      string
	Layer         string
	Role          string
	URLPublic     string
	URLInternal   string
	Unit          string
	ServiceID     string
	ServiceExists bool
	HealthID      string
	HealthLabel   string
	HealthClass   string
	UnitLabel     string
	UnitClass     string
	UnitActive    bool
	X             int
	Y             int
	W             int
	H             int
}

type ArchEdge struct {
	From  string
	To    string
	Label string
	Kind  string
	Path  string
	MidX  int
	MidY  int
}

type ArchitectureData struct {
	Width   int
	Height  int
	Layers  []ArchLayer
	Nodes   []ArchNode
	Edges   []ArchEdge
	NodeMap map[string]ArchNode
}

type archNodeSpec struct {
	ID          string
	Label       string
	Subtitle    string
	Layer       string
	Role        string
	ServiceID   string
	Unit        string
	URLPublic   string
	URLInternal string
}

type archEdgeSpec struct {
	From  string
	To    string
	Label string
	Kind  string
}

func buildArchitecture() ArchitectureData {
	layerOrder := []string{"acces", "edge", "identity", "apps", "data"}
	layerLabels := map[string]string{
		"acces":    "Accès",
		"edge":     "Edge & réseau",
		"identity": "Identité & PKI",
		"apps":     "Applications",
		"data":     "Données & hôte",
	}
	layerX := map[string]int{
		"acces": 20, "edge": 270, "identity": 520, "apps": 770, "data": 1020,
	}
	specs := []archNodeSpec{
		// Accès
		{ID: "users", Label: "Navigateurs", Subtitle: "Utilisateurs & administrateurs", Layer: "acces", Role: "Accès HTTPS public et interne. Les interfaces web passent par Caddy ; l'authentification et le MFA sont délégués à Authelia (OIDC)."},
		{ID: "mqtt", Label: "Clients MQTT", Subtitle: "MQTT5 · TLS 8883 / WSS 8884", Layer: "acces", Role: "Clients applicatifs et pub/sub. Connexion TLS directe à Artemis via les ports 8883/8884 ouverts au LAN/VPN par firewalld."},
		// Edge & réseau
		{ID: "caddy", Label: "Caddy", Subtitle: "Edge TLS · Let's Encrypt / step-ca", Layer: "edge", Unit: "caddy.service", Role: "Point d'entrée web : certificats Let's Encrypt (public) et step-ca (interne), reverse proxy HTTPS, forward_auth Authelia, CSP/HSTS et logs CrowdSec."},
		{ID: "internal_tls", Label: "internal-tls", Subtitle: "Terminateur TLS interne step-ca", Layer: "edge", Unit: "internal-tls.service", Role: "Terminaison HTTPS des applications HTTP sur homelab-net (Forgejo, Vaultwarden, Gotify, Sync-in, Portail, etc.) avec certificats step-ca."},
		{ID: "dns", Label: "Technitium DNS", Subtitle: "Résolution *.home.lab", Layer: "edge", ServiceID: "dns", Unit: "technitium.service", Role: "Serveur DNS interne du homelab : résolution des domaines *.home.lab et zones locales."},
		// Identité & PKI
		{ID: "auth", Label: "Authelia", Subtitle: "OIDC · MFA · forward_auth", Layer: "identity", ServiceID: "auth", Unit: "authelia.service", Role: "Fournisseur OIDC unique, portail d'authentification, MFA et forward_auth pour les applications sans OIDC natif. Sessions et facteurs dans PostgreSQL."},
		{ID: "directory", Label: "LLDAP", Subtitle: "Annuaire LDAP / LDAPS", Layer: "identity", ServiceID: "directory", Unit: "lldap.service", Role: "Annuaire des utilisateurs et groupes (dont le groupe admins). Authelia s'y connecte en LDAPS ; le portail et les applications consomment les groupes via l'ID token."},
		{ID: "ca", Label: "step-ca", Subtitle: "PKI interne · ACME", Layer: "identity", Unit: "step-ca.service", Role: "Autorité de certification interne et ACME : certificats TLS pour Caddy interne, internal-tls, PostgreSQL, Silo et les services directs."},
		// Applications
		{ID: "portal", Label: "Portail ARP Cloud", Subtitle: "Go SSR + API REST + OIDC", Layer: "apps", Unit: "portal.service", Role: "Portail mini-cloud en Go : pages SSR, API REST JSON, OIDC natif Authelia, catalogue en lecture seule, métriques système, opérations systemd via portal-agent."},
		{ID: "git", Label: "Git & CI", Subtitle: "Forgejo", Layer: "apps", ServiceID: "git", Unit: "forgejo.service", Role: "Dépôts Git, revues et intégration continue. Données dans PostgreSQL et stockage applicatif dédié."},
		{ID: "passwords", Label: "Mots de passe", Subtitle: "Vaultwarden", Layer: "apps", ServiceID: "passwords", Unit: "vaultwarden.service", Role: "Coffre-fort de mots de passe et secrets personnels, données dans PostgreSQL."},
		{ID: "files", Label: "Fichiers", Subtitle: "Sync-in", Layer: "apps", ServiceID: "files", Unit: "sync-in.service", Role: "Synchronisation et partage de fichiers, données dans PostgreSQL et volume dédié."},
		{ID: "notify", Label: "Notifications", Subtitle: "Gotify", Layer: "apps", ServiceID: "notify", Unit: "gotify.service", Role: "Notifications push et alertes des services, notamment les échecs d'unités systemd."},
		{ID: "broker", Label: "Messagerie", Subtitle: "ActiveMQ Artemis · MQTT5", Layer: "apps", ServiceID: "broker", Unit: "artemis.service", Role: "Broker MQTT5/QoS2 sur TLS 8883 et WSS 8884. Authentification MQTT par JWT OIDC Authelia ou compte local de secours."},
		{ID: "vpn", Label: "VPN", Subtitle: "wg-easy · WireGuard", Layer: "apps", ServiceID: "vpn", Unit: "wg-easy.service", Role: "Accès distant WireGuard et gestion des clients (interface OIDC Authelia)."},
		{ID: "security", Label: "Sécurité", Subtitle: "CrowdSec", Layer: "apps", ServiceID: "security", Unit: "crowdsec.service", Role: "Détection d'intrusion à partir des logs Caddy et décisions de sécurité ; console interne protégée par Authelia."},
		// Données & hôte
		{ID: "postgres", Label: "PostgreSQL 18", Subtitle: "Bases applicatives · TLS", Layer: "data", Unit: "postgres.service", Role: "Base de données relationnelle unique : Authelia, Forgejo, Vaultwarden, Sync-in, Gotify, secrets machines. TLS obligatoire (hostssl, verify-full)."},
		{ID: "storage", Label: "Silo S3", Subtitle: "Stockage objet · console + API S3", Layer: "data", ServiceID: "storage", Unit: "silo.service", Role: "Stockage objet compatible S3/MinIO : buckets et clés par application, console OIDC admin, APIs s3.home.lab et s3.ar-philipot.fr, cible de sauvegarde restic."},
		{ID: "secrets", Label: "Secrets machines", Subtitle: "vaultwarden-secrets-api", Layer: "data", ServiceID: "secrets", Unit: "vaultwarden-secrets-api.service", Role: "API de secrets à scope par application, adossée à Vaultwarden."},
		{ID: "portal_agent", Label: "portal-agent", Subtitle: "Socket Unix · allowlist systemd", Layer: "data", Unit: "arp-homelab-portal-agent.service", Role: "Agent hôte du portail : socket Unix protégé par jeton, allowlist d'unités, actions start/stop/restart/reload, logs journalctl --user et métriques /proc."},
		{ID: "systemd", Label: "systemd --user", Subtitle: "Quadlets · Podman rootless", Layer: "data", Role: "Runtime hôte : services systemd utilisateur, conteneurs Podman rootless, healthchecks, auto-update et redémarrages."},
		{ID: "backup", Label: "Sauvegardes", Subtitle: "restic · pg_dumpall · pCloud", Layer: "data", Role: "Sauvegardes chiffrées des données et configurations, dump PostgreSQL, rétention et copie offsite via rclone crypt vers pCloud."},
	}
	edges := []archEdgeSpec{
		{"users", "caddy", "HTTPS · OIDC / MFA", "https"},
		{"mqtt", "broker", "MQTT5 TLS 8883 · WSS 8884", "mqtt"},
		{"caddy", "internal_tls", "HTTPS interne step-ca", "https"},
		{"caddy", "storage", "HTTPS natif step-ca (Silo)", "https"},
		{"caddy", "auth", "forward_auth / OIDC", "auth"},
		{"internal_tls", "portal", "HTTP portail", "https"},
		{"internal_tls", "git", "HTTP Forgejo", "https"},
		{"internal_tls", "passwords", "HTTP Vaultwarden", "https"},
		{"internal_tls", "files", "HTTP Sync-in", "https"},
		{"internal_tls", "notify", "HTTP Gotify", "https"},
		{"internal_tls", "vpn", "HTTP wg-easy", "https"},
		{"internal_tls", "security", "HTTP CrowdSec", "https"},
		{"internal_tls", "secrets", "HTTP secrets API", "https"},
		{"portal", "auth", "OIDC + PKCE", "auth"},
		{"git", "auth", "OIDC / forward_auth", "auth"},
		{"passwords", "auth", "OIDC", "auth"},
		{"files", "auth", "OIDC", "auth"},
		{"notify", "auth", "OIDC", "auth"},
		{"vpn", "auth", "OIDC", "auth"},
		{"broker", "auth", "OIDC JWT MQTT", "auth"},
		{"security", "auth", "forward_auth", "auth"},
		{"portal", "portal_agent", "socket Unix + jeton", "ops"},
		{"portal_agent", "systemd", "systemctl/journalctl --user", "ops"},
		{"systemd", "backup", "timer 02:30", "ops"},
		{"auth", "directory", "LDAPS", "data"},
		{"auth", "postgres", "TLS verify-full", "data"},
		{"git", "postgres", "TLS verify-full", "data"},
		{"passwords", "postgres", "TLS verify-full", "data"},
		{"files", "postgres", "TLS verify-full", "data"},
		{"notify", "postgres", "TLS verify-full", "data"},
		{"secrets", "postgres", "TLS verify-full", "data"},
		{"secrets", "passwords", "API Vaultwarden", "data"},
		{"ca", "caddy", "ACME / certs", "pki"},
		{"ca", "internal_tls", "ACME / certs", "pki"},
		{"ca", "storage", "cert step-ca", "pki"},
		{"ca", "postgres", "cert step-ca", "pki"},
		{"backup", "storage", "S3 local / rclone pCloud", "backup"},
	}

	const (
		nodeW   = 200
		nodeH   = 62
		startY  = 115
		rowStep = 82
	)
	maxRows := 1
	nodesByLayer := map[string][]ArchNode{}
	for _, spec := range specs {
		n := ArchNode{
			ID: spec.ID, Label: spec.Label, Subtitle: spec.Subtitle, Layer: spec.Layer,
			Role: spec.Role, URLPublic: spec.URLPublic, URLInternal: spec.URLInternal,
			Unit: spec.Unit, ServiceID: spec.ServiceID, W: nodeW, H: nodeH,
		}
		nodesByLayer[spec.Layer] = append(nodesByLayer[spec.Layer], n)
		if len(nodesByLayer[spec.Layer]) > maxRows {
			maxRows = len(nodesByLayer[spec.Layer])
		}
	}
	layers := make([]ArchLayer, 0, len(layerOrder))
	nodeIndex := map[string]ArchNode{}
	nodes := make([]ArchNode, 0, len(specs))
	for _, layerID := range layerOrder {
		x := layerX[layerID]
		layerNodes := nodesByLayer[layerID]
		offset := ((maxRows - len(layerNodes)) * rowStep) / 2
		for i := range layerNodes {
			layerNodes[i].X = x
			layerNodes[i].Y = startY + offset + i*rowStep
			nodeIndex[layerNodes[i].ID] = layerNodes[i]
			nodes = append(nodes, layerNodes[i])
		}
		layers = append(layers, ArchLayer{
			ID: layerID, Label: layerLabels[layerID], X: x - 10, Y: 25,
			W: nodeW + 20, H: startY + maxRows*rowStep + 10 - 25,
		})
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		li, lj := layerRank(nodes[i].Layer, layerOrder), layerRank(nodes[j].Layer, layerOrder)
		if li != lj {
			return li < lj
		}
		return nodes[i].Y < nodes[j].Y
	})
	builtEdges := make([]ArchEdge, 0, len(edges))
	for _, es := range edges {
		a, okA := nodeIndex[es.From]
		b, okB := nodeIndex[es.To]
		if !okA || !okB {
			continue
		}
		path, midX, midY := archEdgeGeometry(a, b)
		builtEdges = append(builtEdges, ArchEdge{
			From: es.From, To: es.To, Label: es.Label, Kind: es.Kind,
			Path: path, MidX: midX, MidY: midY,
		})
	}
	return ArchitectureData{
		Width: 1260, Height: startY + maxRows*rowStep + 55,
		Layers: layers, Nodes: nodes, Edges: builtEdges, NodeMap: nodeIndex,
	}
}

func layerRank(layer string, order []string) int {
	for i, v := range order {
		if v == layer {
			return i
		}
	}
	return len(order)
}

func archEdgeGeometry(a, b ArchNode) (string, int, int) {
	var x1, y1, x2, y2 int
	if b.X > a.X {
		x1, y1 = a.X+a.W, a.Y+a.H/2
		x2, y2 = b.X, b.Y+b.H/2
	} else if b.X < a.X {
		x1, y1 = a.X, a.Y+a.H/2
		x2, y2 = b.X+b.W, b.Y+b.H/2
	} else {
		// Même colonne : courbe sur le côté droit.
		x1, y1 = a.X+a.W, a.Y+a.H/2
		x2, y2 = b.X+b.W, b.Y+b.H/2
		dx := (y2 - y1) / 2
		if dx < 50 {
			dx = 50
		}
		path := fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d", x1, y1, x1+dx, y1, x2+dx, y2, x2, y2)
		return path, (x1 + x2 + dx) / 2, (y1 + y2) / 2
	}
	dx := (x2 - x1) / 2
	if dx < 0 {
		dx = -dx
	}
	if dx < 40 {
		dx = 40
	}
	sign := 1
	if x2 < x1 {
		sign = -1
	}
	c1x, c2x := x1+sign*dx, x2-sign*dx
	path := fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d", x1, y1, c1x, y1, c2x, y2, x2, y2)
	return path, (x1 + x2) / 2, (y1 + y2) / 2
}

func (s *Server) handleArchitecturePage(w http.ResponseWriter, r *http.Request) {
	data, _, ok := s.basePage(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return
	}
	arch := buildArchitecture()
	services, _ := s.store.List(catalog.ListFilter{})
	svcMap := make(map[string]catalog.Service, len(services))
	for _, svc := range services {
		svcMap[svc.ID] = svc
	}
	snap := s.status.snapshot(r.Context(), false)
	units, agentOK := s.agentStatuses(r)
	for i := range arch.Nodes {
		n := &arch.Nodes[i]
		if n.ServiceID != "" {
			if svc, ok := svcMap[n.ServiceID]; ok {
				n.ServiceExists = true
				if n.URLPublic == "" {
					n.URLPublic = svc.URLPublic
				}
				if n.URLInternal == "" {
					n.URLInternal = svc.URLInternal
				}
				if n.Unit == "" {
					n.Unit = svc.Unit
				}
				if svc.HealthURL != "" {
					n.HealthID = svc.ID
				}
			}
		}
		if n.HealthID != "" {
			label, class := healthPresentation(snap.ByID[n.HealthID].Status)
			n.HealthLabel, n.HealthClass = label, class
		}
		if n.Unit != "" {
			var active, sub string
			known := false
			if agentOK {
				if us, ok := units[n.Unit]; ok {
					active, sub, known = us.ActiveState, us.SubState, true
				}
			}
			n.UnitLabel, n.UnitClass, n.UnitActive = unitPresentation(n.Unit, active, sub, known)
		}
		arch.NodeMap[n.ID] = *n
	}
	data.Title = "Architecture"
	data.ActiveNav = "architecture"
	data.AgentEnabled = agentOK || s.agent.Enabled()
	data.Architecture = arch
	s.renderPage(w, http.StatusOK, "architecture.html", data)
}
