package server

import (
	"net/http"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
)

func (s *Server) notifyResourceForRequest(w http.ResponseWriter, r *http.Request, action rbac.Action) (domain.Resource, bool) {
	p, _ := s.principal(r)
	res, err := s.deps.Store.GetResource(r.Context(), r.PathValue("uid"))
	if err != nil || res.TenantUID != p.TenantUID || res.Provider != "notify" {
		writeErr(w, 404, "not_found", "service Notify introuvable", nil)
		return domain.Resource{}, false
	}
	if s.forbid(w, p, action, resourceRBACScope(res)) {
		return domain.Resource{}, false
	}
	return res, true
}

func (s *Server) handleNotifyMessagesList(w http.ResponseWriter, r *http.Request) {
	res, ok := s.notifyResourceForRequest(w, r, rbac.ActionResourcesRead)
	if !ok {
		return
	}
	messages, _ := res.Outputs["messages"].([]any)
	if messages == nil {
		messages = []any{}
	}
	channels, _ := res.Outputs["channels"].(map[string]any)
	if channels == nil {
		channels = map[string]any{}
	}
	writeJSON(w, 200, map[string]any{
		"resourceUid":  res.UID,
		"apiUrl":       res.Outputs["apiUrl"],
		"channels":     channels,
		"messages":     messages,
		"channelCount": len(channels),
		"messageCount": len(messages),
	})
}

func (s *Server) handleNotifyMessagePublish(w http.ResponseWriter, r *http.Request) {
	res, ok := s.notifyResourceForRequest(w, r, rbac.ActionResourcesAction)
	if !ok {
		return
	}
	var body struct {
		Title   string `json:"title"`
		Message string `json:"message"`
		Channel string `json:"channel"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid_json", "JSON invalide", nil)
		return
	}
	if strings.TrimSpace(body.Message) == "" {
		writeErr(w, 422, "validation_error", "message requis", nil)
		return
	}
	params := map[string]any{"title": body.Title, "message": body.Message}
	if strings.TrimSpace(body.Channel) != "" {
		params["channel"] = body.Channel
	}
	p, _ := s.principal(r)
	op, err := s.deps.Resources.ActionWithParams(r.Context(), p.UID, res, "publish", params, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	updated, err := s.deps.Store.GetResource(r.Context(), res.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	messages, _ := updated.Outputs["messages"].([]any)
	var published any = map[string]any{}
	if len(messages) > 0 {
		published = messages[len(messages)-1]
	}
	writeJSON(w, 201, map[string]any{"message": published, "operation": op})
}
