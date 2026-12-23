package server

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func sharedInternalDomain() string {
	if d := strings.TrimSpace(os.Getenv("MINICLOUD_INTERNAL_DOMAIN")); d != "" {
		return d
	}
	return "home.lab"
}

func meetJoinURL(tenantName, room string) string {
	return "https://meet." + strings.ToLower(tenantName) + "." + sharedInternalDomain() + "/" + room
}

func (s *Server) handleSharedMeetCreate(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if p.Kind != "user" {
		writeErr(w, 403, "forbidden", "seuls les utilisateurs actifs peuvent créer une réunion", nil)
		return
	}
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSharedMeetCreate, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	var req struct {
		Title            string `json:"title"`
		Lobby            *bool  `json:"lobby"`
		Password         string `json:"password"`
		ExpiresInMinutes int    `json:"expiresInMinutes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 255 {
		writeErr(w, 422, "validation_error", "titre de réunion requis", nil)
		return
	}
	if req.ExpiresInMinutes == 0 {
		req.ExpiresInMinutes = 60
	}
	if req.ExpiresInMinutes < 5 || req.ExpiresInMinutes > 480 {
		writeErr(w, 422, "validation_error", "durée de réunion entre 5 et 480 minutes", nil)
		return
	}
	lobby := true
	if req.Lobby != nil {
		lobby = *req.Lobby
	}
	passwordHash := ""
	if strings.TrimSpace(req.Password) != "" {
		hash, err := auth.HashSecret(req.Password)
		if err != nil {
			writeErr(w, 500, "internal_error", err.Error(), nil)
			return
		}
		passwordHash = hash
	}
	uid, err := domain.NewUID()
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	random, err := auth.NewRandomToken(12)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	room := "mc-" + strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(random))
	now := time.Now().UTC()
	meeting := domain.SharedMeeting{
		UID: uid, TenantUID: ten.UID, OwnerPrincipalUID: p.UID,
		Room: room, Title: req.Title, Lobby: lobby, PasswordHash: passwordHash,
		ExpiresAt: now.Add(time.Duration(req.ExpiresInMinutes) * time.Minute), CreatedAt: now,
	}
	saved, err := s.deps.Store.CreateSharedMeeting(r.Context(), meeting)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	saved.JoinURL = meetJoinURL(ten.Name, saved.Room)
	s.record(r, p, ten.UID, "", "shared.meet.meeting.create", saved.UID, "meeting", "Succeeded", map[string]any{
		"room": saved.Room, "lobby": saved.Lobby, "hasPassword": saved.HasPassword,
	})
	writeJSON(w, 201, saved)
}

func (s *Server) handleSharedMeetList(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return
	}
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return
	}
	items, err := s.deps.Store.ListSharedMeetings(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error(), nil)
		return
	}
	for i := range items {
		items[i].JoinURL = meetJoinURL(ten.Name, items[i].Room)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
