package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

const sharedServicesConfigSection = "shared-services"

func sharedServicesConfigSectionFor(tenantUID string) string {
	tenantUID = strings.TrimSpace(tenantUID)
	if tenantUID == "" {
		return sharedServicesConfigSection
	}
	return sharedServicesConfigSection + ":" + tenantUID
}

type sharedServicesAdminState struct {
	mu               sync.Mutex
	routesRegistered bool
}

var sharedServicesAdminStates sync.Map // map[*Server]*sharedServicesAdminState

func (s *Server) sharedServicesAdminState() *sharedServicesAdminState {
	if existing, ok := sharedServicesAdminStates.Load(s); ok {
		return existing.(*sharedServicesAdminState)
	}
	state := &sharedServicesAdminState{}
	actual, _ := sharedServicesAdminStates.LoadOrStore(s, state)
	return actual.(*sharedServicesAdminState)
}

// RegisterSharedServicesAdminRoutes mounts the shared-service configuration,
// status and account resynchronisation admin API. It is idempotent.
func (s *Server) RegisterSharedServicesAdminRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	state := s.sharedServicesAdminState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.routesRegistered {
		return
	}
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/config", s.auth(s.handleSharedServicesConfigGetAll))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/shared-services/config", s.auth(s.handleSharedServicesConfigPutAll))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/shared-services/config", s.auth(s.handleSharedServicesConfigDeleteAll))
	s.mux.HandleFunc("GET /api/v1/tenants/{tenant}/shared-services/{service}/config", s.auth(s.handleSharedServicesConfigGet))
	s.mux.HandleFunc("PUT /api/v1/tenants/{tenant}/shared-services/{service}/config", s.auth(s.handleSharedServicesConfigPut))
	s.mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/shared-services/{service}/config", s.auth(s.handleSharedServicesConfigDelete))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/{service}/accounts/resync", s.auth(s.handleSharedServicesAccountsResync))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/{service}/accounts/reconcile", s.auth(s.handleSharedServicesAccountsResync))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/{service}/resync", s.auth(s.handleSharedServicesAccountsResync))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/{service}/reconcile", s.auth(s.handleSharedServicesAccountsResync))
	s.mux.HandleFunc("POST /api/v1/tenants/{tenant}/shared-services/resync", s.auth(s.handleSharedServicesResyncAll))
	s.mux.HandleFunc("GET /api/v1/platform/services/pipelines/status", s.auth(s.handlePlatformPipelinesStatus))
	s.mux.HandleFunc("GET /api/v1/platform/services/registry/status", s.auth(s.handlePlatformRegistryStatus))
	s.mux.HandleFunc("GET /api/v1/platform/services/{service}", s.auth(s.handlePlatformServiceGet))
	s.mux.HandleFunc("PUT /api/v1/platform/services/{service}", s.auth(s.handlePlatformServicePut))
	s.mux.HandleFunc("POST /api/v1/platform/services/{service}/resync", s.auth(s.handlePlatformServiceResync))
	s.mux.HandleFunc("POST /api/v1/platform/services/{service}/rotate-secret", s.auth(s.handlePlatformServiceRotateSecret))
	state.routesRegistered = true
}

func knownSharedServiceID(serviceID string) bool {
	serviceID = strings.TrimSpace(serviceID)
	for _, id := range domain.DefaultSharedServiceIDs {
		if id == serviceID {
			return true
		}
	}
	return false
}

func defaultSharedServiceConfigs() map[string]map[string]any {
	out := make(map[string]map[string]any, len(domain.DefaultSharedServiceIDs))
	for _, id := range domain.DefaultSharedServiceIDs {
		out[id] = map[string]any{"enabled": true, "autoProvision": true}
	}
	return out
}

func cloneSharedConfigValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = cloneSharedConfigValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, v := range typed {
			out[i] = cloneSharedConfigValue(v)
		}
		return out
	default:
		return value
	}
}

func cloneSharedServiceConfig(cfg map[string]any) map[string]any {
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = cloneSharedConfigValue(v)
	}
	return out
}

func (s *Server) loadSharedServiceConfigs(ctx context.Context, tenantUID string) (map[string]map[string]any, int64, error) {
	stored := map[string]map[string]any{}
	version := int64(0)
	if s.deps.Store == nil {
		return nil, 0, errors.New("store indisponible")
	}
	section := sharedServicesConfigSectionFor(tenantUID)
	fallback := false
	st, err := s.deps.Store.GetSetting(ctx, section)
	if errors.Is(err, store.ErrNotFound) && section != sharedServicesConfigSection {
		// Backward compatibility: inherit a previous global configuration, but
		// expose version 0 so the first tenant write persists its own setting.
		if legacy, lerr := s.deps.Store.GetSetting(ctx, sharedServicesConfigSection); lerr == nil {
			st, err = legacy, nil
			fallback = true
		}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, 0, err
	}
	if err == nil {
		if !fallback {
			version = st.Version
		}
		if len(bytes.TrimSpace(st.Value)) > 0 {
			if err := json.Unmarshal(st.Value, &stored); err != nil {
				return nil, 0, err
			}
		}
	}
	out := defaultSharedServiceConfigs()
	for _, id := range domain.DefaultSharedServiceIDs {
		if cfg, ok := stored[id]; ok {
			for k, v := range cfg {
				out[id][k] = cloneSharedConfigValue(v)
			}
		}
	}
	return out, version, nil
}

func (s *Server) saveSharedServiceConfigs(ctx context.Context, tenantUID string, configs map[string]map[string]any, expectVersion int64, actor string) (int64, error) {
	if s.deps.Store == nil {
		return 0, errors.New("store indisponible")
	}
	raw, err := json.Marshal(configs)
	if err != nil {
		return 0, err
	}
	section := sharedServicesConfigSectionFor(tenantUID)
	set := domain.Setting{Section: section, Value: raw, UpdatedBy: actor}
	if expectVersion < 0 {
		expectVersion = 0
	}
	// A legacy global fallback reports version 0, but if a tenant row already
	// exists concurrently, UpdateSettingIfVersion returns a conflict.
	if err := s.deps.Store.UpdateSettingIfVersion(ctx, set, expectVersion); err != nil {
		return 0, err
	}
	st, err := s.deps.Store.GetSetting(ctx, section)
	if err != nil {
		return 0, err
	}
	return st.Version, nil
}

func sensitiveSharedConfigKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.TrimSpace(key)))
	if normalized == "" {
		return true
	}
	for _, fragment := range []string{
		"secret", "password", "passwd", "token", "private", "credential", "bearer",
		"apikey", "jwt", "authorization", "cookie", "session", "signingkey", "encryptionkey",
	} {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return normalized == "key" || strings.HasSuffix(normalized, "privatekey") ||
		strings.HasSuffix(normalized, "secretkey") || strings.HasSuffix(normalized, "signingkey") ||
		strings.HasSuffix(normalized, "encryptionkey") || strings.HasSuffix(normalized, "accesskey")
}

func validateSharedConfigValue(path string, value any) error {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) > 64 {
			return errors.New("configuration trop volumineuse")
		}
		for key, child := range typed {
			if len(key) > 128 || sensitiveSharedConfigKey(key) {
				return fmt.Errorf("champ de configuration refusé: %s", path+key)
			}
			if err := validateSharedConfigValue(path+key+".", child); err != nil {
				return err
			}
		}
	case []any:
		if len(typed) > 128 {
			return errors.New("configuration trop volumineuse")
		}
		for _, child := range typed {
			if err := validateSharedConfigValue(path, child); err != nil {
				return err
			}
		}
	case string:
		if len(typed) > 1024 || strings.ContainsAny(typed, "\r\n\x00") {
			return fmt.Errorf("valeur de configuration invalide: %s", strings.TrimSuffix(path, "."))
		}
	case bool, float64, nil:
	default:
		return errors.New("type de configuration invalide")
	}
	return nil
}

func validateSharedServiceConfig(cfg map[string]any) error {
	if err := validateSharedConfigValue("", cfg); err != nil {
		return err
	}
	for _, key := range []string{"enabled", "autoProvision", "lobby"} {
		if value, ok := cfg[key]; ok {
			if _, valid := value.(bool); !valid {
				return fmt.Errorf("%s doit être un booléen", key)
			}
		}
	}
	for _, key := range []string{"maxParticipants", "defaultQuota", "quota"} {
		if value, ok := cfg[key]; ok {
			number, valid := value.(float64)
			if !valid || number < 0 {
				return fmt.Errorf("%s doit être un nombre positif", key)
			}
		}
	}
	if value, ok := cfg["endpoint"]; ok {
		raw, valid := value.(string)
		if !valid {
			return errors.New("endpoint doit être une chaîne")
		}
		if trimmed := strings.TrimSpace(raw); trimmed != "" && !validSharedServiceEndpoint(trimmed) {
			return errors.New("endpoint doit être une URL http(s) sans identifiants, requête ni fragment")
		}
	}
	return nil
}

func decodeSharedAdminJSON(r *http.Request) (map[string]any, error) {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return nil, errors.New("application/json requis")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&payload); err != nil || payload == nil {
		return nil, errors.New("JSON invalide")
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("données excédentaires")
	}
	return payload, nil
}

func (s *Server) sharedServiceAdapterConfigured(serviceID string) bool {
	rt := s.SharedServicesRuntime()
	if rt == nil {
		return false
	}
	_, ok := rt.Adapter(serviceID)
	return ok
}

func (s *Server) sharedServiceConfigView(serviceID string, cfg map[string]any, version int64) map[string]any {
	view := cloneSharedServiceConfig(cfg)
	view["service"] = serviceID
	view["id"] = serviceID
	view["config"] = cloneSharedServiceConfig(cfg)
	view["version"] = version
	view["adapterConfigured"] = s.sharedServiceAdapterConfigured(serviceID)
	view["runtimeConfigured"] = view["adapterConfigured"]
	return view
}

func (s *Server) sharedServicesConfigAllView(configs map[string]map[string]any, version int64) map[string]any {
	services := make(map[string]map[string]any, len(configs))
	items := make([]map[string]any, 0, len(configs))
	for _, id := range domain.DefaultSharedServiceIDs {
		cfg := configs[id]
		if cfg == nil {
			continue
		}
		services[id] = cloneSharedServiceConfig(cfg)
		items = append(items, s.sharedServiceConfigView(id, cfg, version))
	}
	view := map[string]any{
		"services": services,
		"config":   services,
		"items":    items,
		"version":  version,
	}
	for id, cfg := range services {
		view[id] = cfg
	}
	return view
}

func (s *Server) sharedAdminTenant(w http.ResponseWriter, r *http.Request, action rbac.Action) (auth.Principal, domain.Tenant, bool) {
	p, _ := s.principal(r)
	ten, err := s.deps.Store.GetTenant(r.Context(), r.PathValue("tenant"))
	if err != nil || ten.UID != p.TenantUID {
		writeErr(w, 404, "not_found", "tenant introuvable", nil)
		return auth.Principal{}, domain.Tenant{}, false
	}
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: ten.UID}) {
		return auth.Principal{}, domain.Tenant{}, false
	}
	return p, ten, true
}

func (s *Server) sharedAdminPrincipal(w http.ResponseWriter, r *http.Request, action rbac.Action) (auth.Principal, bool) {
	p, _ := s.principal(r)
	if s.forbid(w, p, action, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return auth.Principal{}, false
	}
	return p, true
}

func sharedServicePathID(r *http.Request) string {
	return strings.TrimSpace(r.PathValue("service"))
}

func (s *Server) handleSharedServicesConfigGetAll(w http.ResponseWriter, r *http.Request) {
	_, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	configs, version, err := s.loadSharedServiceConfigs(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, s.sharedServicesConfigAllView(configs, version))
}

func (s *Server) handleSharedServicesConfigGet(w http.ResponseWriter, r *http.Request) {
	_, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	configs, version, err := s.loadSharedServiceConfigs(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, s.sharedServiceConfigView(serviceID, configs[serviceID], version))
}

func (s *Server) applySharedServiceConfigUpdate(w http.ResponseWriter, r *http.Request, p auth.Principal, tenantUID, serviceID string) (map[string]any, bool) {
	payload, err := decodeSharedAdminJSON(r)
	if err != nil {
		writeErr(w, 400, "invalid_json", err.Error(), nil)
		return nil, false
	}
	if inner, ok := payload["config"].(map[string]any); ok {
		payload = inner
	}
	delete(payload, "service")
	delete(payload, "id")
	delete(payload, "version")
	if err := validateSharedServiceConfig(payload); err != nil {
		writeErr(w, 422, "validation_error", err.Error(), nil)
		return nil, false
	}
	ifMatch := strings.Trim(r.Header.Get("If-Match"), `"`)
	var target map[string]any
	var version int64
	var saveErr error
	for attempt := 0; attempt < 5; attempt++ {
		configs, currentVersion, loadErr := s.loadSharedServiceConfigs(r.Context(), tenantUID)
		if loadErr != nil {
			writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
			return nil, false
		}
		target = cloneSharedServiceConfig(configs[serviceID])
		for key, value := range payload {
			target[key] = cloneSharedConfigValue(value)
		}
		if serviceID == sharedservices.ServiceMeet {
			if err := s.validateMeetConfigParticipants(target); err != nil {
				writeErr(w, 422, "validation_error", err.Error(), nil)
				return nil, false
			}
		}
		configs[serviceID] = target
		expectVersion := currentVersion
		if ifMatch != "" {
			expectVersion = parseInt(ifMatch)
		}
		version, saveErr = s.saveSharedServiceConfigs(r.Context(), tenantUID, configs, expectVersion, p.UID)
		if saveErr == nil {
			break
		}
		if ifMatch == "" && (errors.Is(saveErr, store.ErrStaleGeneration) || errors.Is(saveErr, store.ErrConflict)) {
			continue
		}
		break
	}
	if errors.Is(saveErr, store.ErrStaleGeneration) || errors.Is(saveErr, store.ErrConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return nil, false
	}
	if saveErr != nil {
		writeErr(w, 500, "internal_error", "enregistrement de la configuration impossible", nil)
		return nil, false
	}
	keys := make([]string, 0, len(payload))
	for key := range payload {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	s.record(r, p, tenantUID, "", "shared.services.config.update", serviceID, "shared_service", "Succeeded", map[string]any{
		"service": serviceID, "fields": keys,
	})
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	return s.sharedServiceConfigView(serviceID, target, version), true
}

func (s *Server) handleSharedServicesConfigPut(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	view, ok := s.applySharedServiceConfigUpdate(w, r, p, ten.UID, serviceID)
	if !ok {
		return
	}
	writeJSON(w, 200, view)
}

func (s *Server) handleSharedServicesConfigPutAll(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	payload, err := decodeSharedAdminJSON(r)
	if err != nil {
		writeErr(w, 400, "invalid_json", err.Error(), nil)
		return
	}
	servicePayload := payload
	if inner, ok := payload["services"].(map[string]any); ok {
		servicePayload = inner
	} else if inner, ok := payload["config"].(map[string]any); ok {
		servicePayload = inner
	}
	if len(servicePayload) == 0 {
		writeErr(w, 422, "validation_error", "configuration des services requise", nil)
		return
	}
	configs, currentVersion, err := s.loadSharedServiceConfigs(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	updated := make([]string, 0, len(servicePayload))
	for rawID, rawConfig := range servicePayload {
		serviceID := strings.TrimSpace(rawID)
		if !knownSharedServiceID(serviceID) {
			writeErr(w, 404, "not_found", "service partagé introuvable", nil)
			return
		}
		update, ok := rawConfig.(map[string]any)
		if !ok {
			writeErr(w, 422, "validation_error", "configuration de service invalide", nil)
			return
		}
		if err := validateSharedServiceConfig(update); err != nil {
			writeErr(w, 422, "validation_error", err.Error(), nil)
			return
		}
		target := cloneSharedServiceConfig(configs[serviceID])
		for key, value := range update {
			target[key] = cloneSharedConfigValue(value)
		}
		if serviceID == sharedservices.ServiceMeet {
			if err := s.validateMeetConfigParticipants(target); err != nil {
				writeErr(w, 422, "validation_error", err.Error(), nil)
				return
			}
		}
		configs[serviceID] = target
		updated = append(updated, serviceID)
	}
	sort.Strings(updated)
	expectVersion := currentVersion
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		expectVersion = parseInt(tag)
	}
	version, err := s.saveSharedServiceConfigs(r.Context(), ten.UID, configs, expectVersion, p.UID)
	if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", "enregistrement de la configuration impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "shared.services.config.update", "all", "shared_service", "Succeeded", map[string]any{
		"services": updated,
	})
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, s.sharedServicesConfigAllView(configs, version))
}

func (s *Server) handleSharedServicesConfigDelete(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	configs, currentVersion, err := s.loadSharedServiceConfigs(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	configs[serviceID] = defaultSharedServiceConfigs()[serviceID]
	expectVersion := currentVersion
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		expectVersion = parseInt(tag)
	}
	version, err := s.saveSharedServiceConfigs(r.Context(), ten.UID, configs, expectVersion, p.UID)
	if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", "enregistrement de la configuration impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "shared.services.config.delete", serviceID, "shared_service", "Succeeded", map[string]any{
		"service": serviceID, "reset": true,
	})
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, s.sharedServiceConfigView(serviceID, configs[serviceID], version))
}

func (s *Server) handleSharedServicesConfigDeleteAll(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	_, currentVersion, err := s.loadSharedServiceConfigs(r.Context(), ten.UID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	configs := defaultSharedServiceConfigs()
	expectVersion := currentVersion
	if tag := strings.Trim(r.Header.Get("If-Match"), `"`); tag != "" {
		expectVersion = parseInt(tag)
	}
	version, err := s.saveSharedServiceConfigs(r.Context(), ten.UID, configs, expectVersion, p.UID)
	if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "conflict", "version obsolète", nil)
		return
	}
	if err != nil {
		writeErr(w, 500, "internal_error", "enregistrement de la configuration impossible", nil)
		return
	}
	s.record(r, p, ten.UID, "", "shared.services.config.delete", "all", "shared_service", "Succeeded", map[string]any{
		"services": domain.DefaultSharedServiceIDs, "reset": true,
	})
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, s.sharedServicesConfigAllView(configs, version))
}

func (s *Server) resyncSharedService(ctx context.Context, tenantUID, serviceID string) (map[string]any, bool, error) {
	accounts, err := s.deps.Store.ListSharedServiceAccounts(ctx, tenantUID, serviceID)
	if err != nil {
		return nil, false, err
	}
	result := map[string]any{
		"service":    serviceID,
		"accounts":   len(accounts),
		"total":      len(accounts),
		"synced":     0,
		"resynced":   0,
		"failed":     0,
		"status":     "not_configured",
		"reconciled": false,
	}
	rt := s.SharedServicesRuntime()
	result["runtimeConfigured"] = rt != nil
	if rt == nil {
		return result, true, nil
	}
	if _, ok := rt.Adapter(serviceID); !ok {
		return result, true, nil
	}
	synced, failed := 0, 0
	for _, account := range accounts {
		if err := rt.Sync(ctx, account); err != nil {
			failed++
		} else {
			synced++
		}
	}
	reconcileErr := rt.ReconcileService(ctx, serviceID)
	result["synced"] = synced
	result["resynced"] = synced
	result["failed"] = failed
	result["reconciled"] = reconcileErr == nil
	if failed > 0 {
		result["status"] = "Degraded"
		return result, false, nil
	}
	result["status"] = "Succeeded"
	return result, true, nil
}

func (s *Server) handleSharedServicesAccountsResync(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	s.handleSharedServiceResyncResult(w, r, p, ten.UID, sharedServicePathID(r))
}

func (s *Server) handlePlatformServiceResync(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sharedAdminPrincipal(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	s.handleSharedServiceResyncResult(w, r, p, p.TenantUID, sharedServicePathID(r))
}

func (s *Server) handleSharedServiceResyncResult(w http.ResponseWriter, r *http.Request, p auth.Principal, tenantUID, serviceID string) {
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	result, success, err := s.resyncSharedService(r.Context(), tenantUID, serviceID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture des comptes partagés impossible", nil)
		return
	}
	auditResult := "Succeeded"
	if !success {
		auditResult = "Failed"
	}
	s.record(r, p, tenantUID, "", "shared.services.resync", serviceID, "shared_service", auditResult, map[string]any{
		"service": serviceID, "accounts": result["accounts"], "synced": result["synced"], "failed": result["failed"],
		"status": result["status"],
	})
	if !success {
		writeErr(w, 502, "upstream_error", "resynchronisation partielle des comptes partagés", nil)
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) handleSharedServicesResyncAll(w http.ResponseWriter, r *http.Request) {
	p, ten, ok := s.sharedAdminTenant(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	items := make([]map[string]any, 0, len(domain.DefaultSharedServiceIDs))
	totalSynced, totalFailed := 0, 0
	allOK := true
	for _, serviceID := range domain.DefaultSharedServiceIDs {
		result, success, err := s.resyncSharedService(r.Context(), ten.UID, serviceID)
		if err != nil {
			writeErr(w, 500, "internal_error", "lecture des comptes partagés impossible", nil)
			return
		}
		items = append(items, result)
		if synced, ok := result["synced"].(int); ok {
			totalSynced += synced
		}
		if failed, ok := result["failed"].(int); ok {
			totalFailed += failed
		}
		if !success {
			allOK = false
		}
	}
	status := "Succeeded"
	if !allOK {
		status = "Degraded"
	}
	s.record(r, p, ten.UID, "", "shared.services.resync", "all", "shared_service", status, map[string]any{
		"services": domain.DefaultSharedServiceIDs, "synced": totalSynced, "failed": totalFailed, "status": status,
	})
	writeJSON(w, 200, map[string]any{
		"items": items, "services": domain.DefaultSharedServiceIDs,
		"synced": totalSynced, "resynced": totalSynced, "failed": totalFailed, "status": status,
	})
}

func platformServiceByID(serviceID string) (platformServiceInfo, bool) {
	for _, info := range platformServices() {
		if info.ID == serviceID {
			return info, true
		}
	}
	return platformServiceInfo{}, false
}

func platformServiceView(info platformServiceInfo, configView map[string]any) map[string]any {
	view := map[string]any{
		"id": info.ID, "name": info.Name, "category": info.Category, "description": info.Description,
		"scope": info.Scope, "shared": info.Shared, "alwaysOn": info.AlwaysOn,
		"capabilities": info.Capabilities, "endpoints": info.Endpoints,
		"service": info.ID, "config": configView["config"], "version": configView["version"],
		"adapterConfigured": configView["adapterConfigured"], "runtimeConfigured": configView["runtimeConfigured"],
	}
	if len(info.AlternativeEndpoints) > 0 {
		view["alternativeEndpoints"] = info.AlternativeEndpoints
	}
	if info.AutoEndpoint != "" {
		view["autoEndpoint"] = info.AutoEndpoint
	}
	if info.TenantEndpoint != "" {
		view["tenantEndpoint"] = info.TenantEndpoint
	}
	if info.EndpointSource != "" {
		view["endpointSource"] = info.EndpointSource
	}
	if cfg, ok := configView["config"].(map[string]any); ok {
		for key, value := range cfg {
			if _, exists := view[key]; !exists {
				view[key] = value
			}
		}
	}
	return view
}

func (s *Server) handlePlatformServiceGet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sharedAdminPrincipal(w, r, rbac.ActionSettingsRead)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	configs, version, err := s.loadSharedServiceConfigs(r.Context(), p.TenantUID)
	if err != nil {
		writeErr(w, 500, "internal_error", "lecture de la configuration impossible", nil)
		return
	}
	info, found := s.resolvedPlatformServiceByID(r.Context(), p.TenantUID, serviceID, configs[serviceID])
	if !found {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	w.Header().Set("ETag", `"`+itoa(version)+`"`)
	writeJSON(w, 200, platformServiceView(info, s.sharedServiceConfigView(serviceID, configs[serviceID], version)))
}

func (s *Server) handlePlatformServicePut(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sharedAdminPrincipal(w, r, rbac.ActionSettingsManage)
	if !ok {
		return
	}
	serviceID := sharedServicePathID(r)
	if !knownSharedServiceID(serviceID) {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	view, ok := s.applySharedServiceConfigUpdate(w, r, p, p.TenantUID, serviceID)
	if !ok {
		return
	}
	cfg, _ := view["config"].(map[string]any)
	info, found := s.resolvedPlatformServiceByID(r.Context(), p.TenantUID, serviceID, cfg)
	if !found {
		writeErr(w, 404, "not_found", "service partagé introuvable", nil)
		return
	}
	writeJSON(w, 200, platformServiceView(info, view))
}
