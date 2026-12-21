package server

import "strings"

var protectedUnits = map[string]bool{
	"step-ca.service":                  true,
	"internal-tls.service":             true,
	"caddy.service":                    true,
	"authelia.service":                 true,
	"lldap.service":                    true,
	"postgres.service":                 true,
	"portal.service":                   true,
	"portal-agent.service":             true,
	"arp-homelab-portal-agent.service": true,
}

func healthPresentation(status string) (label, class string) {
	switch status {
	case "up":
		return "En ligne", "ok"
	case "down":
		return "Hors ligne", "danger"
	default:
		return "Non testé", "muted"
	}
}

func unitPresentation(unit, active, sub string, known bool) (label, class string, isActive bool) {
	if unit == "" {
		return "—", "muted", false
	}
	if !known {
		return "Agent indisponible", "muted", false
	}
	if active == "active" {
		if sub != "" && sub != "running" {
			return "Actif (" + sub + ")", "ok", true
		}
		return "Actif", "ok", true
	}
	if active == "activating" || active == "deactivating" || active == "reloading" {
		return strings.ToUpper(active[:1]) + active[1:], "warn", false
	}
	if active == "failed" {
		return "Échec", "danger", false
	}
	if active == "" || active == "inactive" || active == "dead" {
		return "Arrêté", "muted", false
	}
	return active, "warn", false
}
