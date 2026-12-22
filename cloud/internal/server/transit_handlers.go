package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
	"github.com/philipota/arp-homelab/cloud/internal/store"
	"github.com/philipota/arp-homelab/cloud/internal/transit"
)

func (s *Server) transitRequest(w http.ResponseWriter, r *http.Request, action rbac.Action) (domain.Tenant, auth.Principal, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	if s.deps.Transit == nil {
		writeErr(w, 503, "unavailable", "transit indisponible", nil)
		return domain.Tenant{}, auth.Principal{}, false
	}
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return domain.Tenant{}, auth.Principal{}, false
	}
	return ten, p, true
}

func writeTransitError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "not_found", "clé transit introuvable", nil)
	case errors.Is(err, store.ErrConflict):
		writeErr(w, 409, "conflict", "clé transit déjà existante", nil)
	case errors.Is(err, transit.ErrVersionConflict), errors.Is(err, store.ErrStaleGeneration):
		writeErr(w, 409, "precondition_failed", "version de clé transit obsolète", nil)
	case errors.Is(err, transit.ErrInvalid):
		writeErr(w, 422, "validation_error", err.Error(), nil)
	case errors.Is(err, transit.ErrAuthentication):
		writeErr(w, 400, "transit_authentication_failed", "authentification transit échouée", nil)
	default:
		writeErr(w, 500, "internal_error", "erreur interne transit", nil)
	}
}

func setTransitETag(w http.ResponseWriter, latestVersion int) {
	w.Header().Set("ETag", `"`+strconv.Itoa(latestVersion)+`"`)
}

func (s *Server) handleTransitList(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.transitRequest(w, r, rbac.ActionTransitRead)
	if !ok {
		return
	}
	keys, err := s.deps.Transit.ListKeys(r.Context(), ten.UID)
	if err != nil {
		writeTransitError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": keys})
}

func (s *Server) handleTransitCreate(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitWrite)
	if !ok {
		return
	}
	var body struct {
		Name       string `json:"name"`
		Type       string `json:"type"`
		Derived    bool   `json:"derived"`
		Convergent bool   `json:"convergent"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	key, err := s.deps.Transit.CreateKey(r.Context(), ten.UID, p.UID, body.Name, transit.CreateKeyOptions{Type: body.Type, Derived: body.Derived, Convergent: body.Convergent})
	if err != nil {
		writeTransitError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "transit.key.create", key.Name, "transit_key", "Succeeded", map[string]any{"name": key.Name, "type": key.Type, "derived": key.Derived, "convergent": key.Convergent, "latestVersion": key.LatestVersion})
	setTransitETag(w, key.LatestVersion)
	writeJSON(w, 201, key)
}

func (s *Server) handleTransitGet(w http.ResponseWriter, r *http.Request) {
	ten, _, ok := s.transitRequest(w, r, rbac.ActionTransitRead)
	if !ok {
		return
	}
	detail, err := s.deps.Transit.GetKey(r.Context(), ten.UID, r.PathValue("name"))
	if err != nil {
		writeTransitError(w, err)
		return
	}
	setTransitETag(w, detail.LatestVersion)
	writeJSON(w, 200, detail)
}

func (s *Server) handleTransitRotate(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitWrite)
	if !ok {
		return
	}
	expected, err := expectedVaultVersion(r)
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error(), nil)
		return
	}
	var body struct {
		MinEncryptionVersion int `json:"minEncryptionVersion"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, 422, "validation_error", "JSON invalide", nil)
			return
		}
	}
	key, err := s.deps.Transit.RotateKey(r.Context(), ten.UID, p.UID, r.PathValue("name"), expected, body.MinEncryptionVersion)
	if err != nil {
		writeTransitError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "transit.key.rotate", key.Name, "transit_key", "Succeeded", map[string]any{"name": key.Name, "latestVersion": key.LatestVersion, "minEncryptionVersion": key.MinEncryptionVersion})
	setTransitETag(w, key.LatestVersion)
	writeJSON(w, 200, key)
}

func (s *Server) handleTransitDelete(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitWrite)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.deps.Transit.DeleteKey(r.Context(), ten.UID, name); err != nil {
		writeTransitError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "transit.key.delete", name, "transit_key", "Succeeded", nil)
	w.WriteHeader(http.StatusNoContent)
}

func decodeBase64Field(value string) ([]byte, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *Server) handleTransitEncrypt(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitEncrypt)
	if !ok {
		return
	}
	var body struct {
		Name           string `json:"name"`
		Plaintext      string `json:"plaintext"`
		Context        string `json:"context"`
		AssociatedData string `json:"associatedData"`
		KeyVersion     int    `json:"keyVersion"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return
	}
	plaintext, err := base64.StdEncoding.DecodeString(body.Plaintext)
	if err != nil {
		writeErr(w, 422, "validation_error", "plaintext base64 invalide", nil)
		return
	}
	defer clear(plaintext)
	contextBytes, err := decodeBase64Field(body.Context)
	if err != nil {
		writeErr(w, 422, "validation_error", "context base64 invalide", nil)
		return
	}
	aad, err := decodeBase64Field(body.AssociatedData)
	if err != nil {
		writeErr(w, 422, "validation_error", "associatedData base64 invalide", nil)
		return
	}
	result, err := s.deps.Transit.Encrypt(r.Context(), ten.UID, p.UID, transit.EncryptRequest{
		Name: body.Name, Plaintext: plaintext, Context: contextBytes, AssociatedData: aad, KeyVersion: body.KeyVersion,
	})
	if err != nil {
		writeTransitError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "transit.encrypt", body.Name, "transit_key", "Succeeded", map[string]any{"name": body.Name, "keyVersion": result.KeyVersion})
	writeJSON(w, 200, result)
}

func (s *Server) decodeTransitDecryptBody(w http.ResponseWriter, r *http.Request) (transit.DecryptRequest, bool) {
	var body struct {
		Name           string `json:"name"`
		Ciphertext     string `json:"ciphertext"`
		Context        string `json:"context"`
		AssociatedData string `json:"associatedData"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return transit.DecryptRequest{}, false
	}
	contextBytes, err := decodeBase64Field(body.Context)
	if err != nil {
		writeErr(w, 422, "validation_error", "context base64 invalide", nil)
		return transit.DecryptRequest{}, false
	}
	aad, err := decodeBase64Field(body.AssociatedData)
	if err != nil {
		writeErr(w, 422, "validation_error", "associatedData base64 invalide", nil)
		return transit.DecryptRequest{}, false
	}
	return transit.DecryptRequest{Name: body.Name, Ciphertext: body.Ciphertext, Context: contextBytes, AssociatedData: aad}, true
}

func (s *Server) handleTransitDecrypt(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitDecrypt)
	if !ok {
		return
	}
	req, ok := s.decodeTransitDecryptBody(w, r)
	if !ok {
		return
	}
	result, err := s.deps.Transit.Decrypt(r.Context(), ten.UID, p.UID, req)
	if err != nil {
		writeTransitError(w, err)
		return
	}
	defer clear(result.Plaintext)
	s.record(r, p, ten.UID, "", "transit.decrypt", req.Name, "transit_key", "Succeeded", map[string]any{"name": req.Name, "keyVersion": result.KeyVersion})
	writeJSON(w, 200, map[string]any{"plaintext": base64.StdEncoding.EncodeToString(result.Plaintext), "keyVersion": result.KeyVersion})
}

func (s *Server) handleTransitRewrap(w http.ResponseWriter, r *http.Request) {
	ten, p, ok := s.transitRequest(w, r, rbac.ActionTransitDecrypt)
	if !ok {
		return
	}
	req, ok := s.decodeTransitDecryptBody(w, r)
	if !ok {
		return
	}
	result, err := s.deps.Transit.Rewrap(r.Context(), ten.UID, p.UID, req)
	if err != nil {
		writeTransitError(w, err)
		return
	}
	s.record(r, p, ten.UID, "", "transit.rewrap", req.Name, "transit_key", "Succeeded", map[string]any{"name": req.Name, "keyVersion": result.KeyVersion})
	writeJSON(w, 200, result)
}
