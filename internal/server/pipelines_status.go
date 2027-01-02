package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// handlePlatformPipelinesStatus reports the MiniCloud Pipelines SaaS shared
// agents and their runtime state. It never exposes runner tokens or UUIDs.
func (s *Server) handlePlatformPipelinesStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.sharedAdminPrincipal(w, r, rbac.ActionSettingsRead); !ok {
		return
	}
	if s.deps.PipelinesSaaS == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "pipelines", "configured": false, "available": false,
			"error": sharedservices.ErrCapabilityNotSupported.Error(), "agents": []any{},
		})
		return
	}
	status, err := s.deps.PipelinesSaaS.Status(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture du statut Pipelines impossible", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "pipelines", "configured": true, "available": true,
		"running": status.Running, "agents": status.Agents,
	})
}
