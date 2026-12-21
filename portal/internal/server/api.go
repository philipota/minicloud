package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/arp-homelab/portal/internal/agent"
)

func (s *Server) passkeysURL() string {
	return strings.TrimRight(s.cfg.OIDCIssuer, "/") + "/settings/two-factor-authentication"
}

func (s *Server) agentStatuses(r *http.Request) (map[string]agent.UnitStatus, bool) {
	if !s.agent.Enabled() {
		return nil, false
	}
	units, err := s.agent.Status(r.Context())
	if err != nil {
		s.logger.Warn("agent status unavailable", "error", err.Error())
		return nil, false
	}
	out := make(map[string]agent.UnitStatus, len(units))
	for _, unit := range units {
		out[unit.Unit] = unit
	}
	return out, true
}

func (s *Server) agentLogs(r *http.Request, unit string, lines int) ([]string, error) {
	if unit == "" {
		return nil, errors.New("ce service n'a pas d'unité systemd associée")
	}
	result, err := s.agent.Logs(r.Context(), unit, lines)
	if err != nil {
		return nil, err
	}
	return result.Lines, nil
}

func (s *Server) agentSystem(r *http.Request) (*agent.SystemInfo, error) {
	if !s.agent.Enabled() {
		return nil, agent.ErrDisabled
	}
	info, err := s.agent.System(r.Context())
	if err != nil {
		return nil, err
	}
	return &info, nil
}
