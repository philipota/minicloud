package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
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

func sanitizeNotifyChannels(channels map[string]any) map[string]any {
	out := make(map[string]any, len(channels))
	for name, raw := range channels {
		channel, ok := raw.(map[string]any)
		if !ok {
			out[name] = raw
			continue
		}
		clean := make(map[string]any, len(channel))
		for key, value := range channel {
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "tokensecret", "adminsecret", "adminuser":
				continue
			}
			clean[key] = value
		}
		out[name] = clean
	}
	return out
}

func (s *Server) notifyUserGroups(ctx context.Context, p auth.Principal) []string {
	if s.deps.Store != nil {
		if groups, err := s.deps.Store.EffectiveGroups(ctx, p.TenantUID, p.UID); err == nil {
			return groups
		}
	}
	return p.Groups
}

func notifyAudienceMatches(audience string, p auth.Principal, groups []string) bool {
	for _, raw := range strings.Split(audience, ",") {
		token := strings.TrimSpace(raw)
		if token == "" {
			continue
		}
		lower := strings.ToLower(token)
		switch lower {
		case "*", "all", "everyone", "public":
			return true
		}
		if strings.HasPrefix(lower, "user:") || strings.HasPrefix(lower, "uid:") {
			value := strings.TrimSpace(token[strings.IndexByte(token, ':')+1:])
			if value == p.UID {
				return true
			}
			continue
		}
		if strings.HasPrefix(lower, "group:") {
			group := strings.TrimSpace(token[strings.IndexByte(token, ':')+1:])
			for _, member := range groups {
				if strings.EqualFold(strings.TrimSpace(member), group) {
					return true
				}
			}
			continue
		}
		if token == p.UID {
			return true
		}
		for _, member := range groups {
			if strings.EqualFold(strings.TrimSpace(member), token) {
				return true
			}
		}
	}
	return false
}

func (s *Server) notifyMessageVisibleToUser(ctx context.Context, p auth.Principal, groups []string, message map[string]any) bool {
	if recipient, _ := message["recipientUid"].(string); strings.TrimSpace(recipient) != "" && strings.TrimSpace(recipient) != p.UID {
		return false
	}
	if audience, _ := message["audience"].(string); strings.TrimSpace(audience) != "" && !notifyAudienceMatches(audience, p, groups) {
		return false
	}
	return true
}

func (s *Server) filterNotifyMessagesForUser(ctx context.Context, p auth.Principal, groups []string, messages []any) []any {
	filtered := make([]any, 0, len(messages))
	for _, raw := range messages {
		message, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if s.notifyMessageVisibleToUser(ctx, p, groups, message) {
			filtered = append(filtered, message)
		}
	}
	return filtered
}

func (s *Server) handleNotifyMessagesList(w http.ResponseWriter, r *http.Request) {
	res, ok := s.notifyResourceForRequest(w, r, rbac.ActionResourcesRead)
	if !ok {
		return
	}
	p, _ := s.principal(r)
	messages, _ := res.Outputs["messages"].([]any)
	if messages == nil {
		messages = []any{}
	}
	groups := s.notifyUserGroups(r.Context(), p)
	messages = s.filterNotifyMessagesForUser(r.Context(), p, groups, messages)
	channels, _ := res.Outputs["channels"].(map[string]any)
	if channels == nil {
		channels = map[string]any{}
	}
	cleanChannels := sanitizeNotifyChannels(channels)
	writeJSON(w, 200, map[string]any{
		"resourceUid":  res.UID,
		"apiUrl":       res.Outputs["apiUrl"],
		"channels":     cleanChannels,
		"messages":     messages,
		"channelCount": len(cleanChannels),
		"messageCount": len(messages),
	})
}

func (s *Server) handleNotifyMessagePublish(w http.ResponseWriter, r *http.Request) {
	res, ok := s.notifyResourceForRequest(w, r, rbac.ActionResourcesAction)
	if !ok {
		return
	}
	var body struct {
		Title        string `json:"title"`
		Message      string `json:"message"`
		Channel      string `json:"channel"`
		RecipientUID string `json:"recipientUid"`
		Audience     string `json:"audience"`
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
	if strings.TrimSpace(body.RecipientUID) != "" {
		params["recipientUid"] = strings.TrimSpace(body.RecipientUID)
	}
	if strings.TrimSpace(body.Audience) != "" {
		params["audience"] = strings.TrimSpace(body.Audience)
	}
	p, _ := s.principal(r)
	params["authorUid"] = p.UID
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

// handleTenantNotifyInbox aggregates targeted and broadcast native Notify
// messages visible to the authenticated user across the tenant's Notify
// resources the user is allowed to read.
func (s *Server) handleTenantNotifyInbox(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, http.StatusForbidden, "forbidden", "seuls les utilisateurs actifs disposent d'une boîte de notifications", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, http.StatusNotFound, "not_found", "tenant introuvable", nil)
		return
	}
	resources, err := s.deps.Store.ListResources(r.Context(), ten.UID, "", "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "lecture des notifications impossible", nil)
		return
	}
	groups := s.notifyUserGroups(r.Context(), p)
	items := make([]map[string]any, 0)
	for _, res := range resources {
		if res.Provider != "notify" {
			continue
		}
		if !s.allowed(p, rbac.ActionResourcesRead, resourceRBACScope(res)) {
			continue
		}
		messages, _ := res.Outputs["messages"].([]any)
		for _, raw := range messages {
			message, ok := raw.(map[string]any)
			if !ok || !s.notifyMessageVisibleToUser(r.Context(), p, groups, message) {
				continue
			}
			item := make(map[string]any, len(message)+2)
			for key, value := range message {
				item[key] = value
			}
			item["resourceUid"] = res.UID
			item["resourceName"] = res.Name
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tenantUid":    ten.UID,
		"principalUid": p.UID,
		"items":        items,
		"messageCount": len(items),
	})
}
