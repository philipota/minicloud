package server

import (
	"errors"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/agent"
	"github.com/philipota/arp-homelab/portal/internal/catalog"
	assets "github.com/philipota/arp-homelab/portal/web"
)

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

type ServiceView struct {
	catalog.Service
	HealthLabel   string
	HealthClass   string
	UnitLabel     string
	UnitClass     string
	UnitActive    bool
	UnitProtected bool
}

type ServiceForm struct {
	ID          string
	Name        string
	Description string
	Category    string
	URLPublic   string
	URLInternal string
	HealthURL   string
	Unit        string
	Tags        string
	Version     int64
}

type PageData struct {
	Title        string
	ActiveNav    string
	User         *User
	CSRF         string
	AgentEnabled bool
	Flash        string
	Error        string
	ErrorTitle   string
	ErrorMessage string

	Services      []ServiceView
	Categories    []string
	Query         string
	Category      string
	Total         int
	UpCount       int
	DownCount     int
	UnknownCount  int
	LastCheckedAt time.Time

	Service   *ServiceView
	Logs      []string
	LogsError string

	Form   ServiceForm
	Errors map[string]string
	IsNew  bool
}

func (s *Server) basePage(r *http.Request) (PageData, *Session, bool) {
	sess, ok := s.currentSession(r)
	if !ok {
		return PageData{}, nil, false
	}
	return PageData{
		User:         &sess.User,
		CSRF:         sess.CSRF,
		AgentEnabled: s.agent.Enabled(),
	}, sess, true
}

func (s *Server) renderPage(w http.ResponseWriter, status int, page string, data PageData) {
	tmpl, err := template.New("layout").ParseFS(assets.FS, "templates/layout.html", "templates/"+page)
	if err != nil {
		s.logger.Error("template parse", "page", page, "error", err)
		http.Error(w, "erreur interne", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		s.logger.Error("template execute", "page", page, "error", err)
	}
}

func (s *Server) renderErrorPage(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	data := PageData{Title: title, ErrorTitle: title, ErrorMessage: message}
	if sess, ok := s.currentSession(r); ok {
		data.User = &sess.User
		data.CSRF = sess.CSRF
	}
	s.renderPage(w, status, "error.html", data)
}

func (s *Server) requirePageAuth(w http.ResponseWriter, r *http.Request) (*Session, bool) {
	sess, ok := s.currentSession(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return nil, false
	}
	return sess, true
}

func (s *Server) requirePageAdmin(w http.ResponseWriter, r *http.Request) (*Session, bool) {
	sess, ok := s.requirePageAuth(w, r)
	if !ok {
		return nil, false
	}
	if !sess.User.IsAdmin {
		s.renderErrorPage(w, r, http.StatusForbidden, "Accès refusé", "Cette action requiert le groupe administrateur.")
		return nil, false
	}
	return sess, true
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

func (s *Server) decorateService(svc catalog.Service, health map[string]StatusResult, units map[string]agent.UnitStatus, agentOK bool) ServiceView {
	hs := health[svc.ID].Status
	healthLabel, healthClass := healthPresentation(hs)
	var active, sub string
	known := false
	if agentOK {
		if us, ok := units[svc.Unit]; ok {
			active, sub, known = us.ActiveState, us.SubState, true
		}
	}
	unitLabel, unitClass, isActive := unitPresentation(svc.Unit, active, sub, known)
	return ServiceView{
		Service:       svc,
		HealthLabel:   healthLabel,
		HealthClass:   healthClass,
		UnitLabel:     unitLabel,
		UnitClass:     unitClass,
		UnitActive:    isActive,
		UnitProtected: protectedUnits[svc.Unit],
	}
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	data, _, ok := s.basePage(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return
	}
	data.Title = "Tableau de bord"
	data.ActiveNav = "dashboard"
	data.Query = strings.TrimSpace(r.URL.Query().Get("q"))
	data.Category = strings.TrimSpace(r.URL.Query().Get("category"))
	allServices, _ := s.store.List(catalog.ListFilter{})
	categorySet := map[string]struct{}{}
	for _, svc := range allServices {
		if svc.Category != "" {
			categorySet[svc.Category] = struct{}{}
		}
	}
	for cat := range categorySet {
		data.Categories = append(data.Categories, cat)
	}
	sort.Strings(data.Categories)

	snap := s.status.snapshot(r.Context(), false)
	data.LastCheckedAt = snap.CheckedAt
	units, agentOK := s.agentStatuses(r)
	data.AgentEnabled = agentOK || s.agent.Enabled()
	services, total := s.store.List(catalog.ListFilter{Query: data.Query, Category: data.Category})
	data.Total = total
	for _, svc := range services {
		view := s.decorateService(svc, snap.ByID, units, agentOK)
		data.Services = append(data.Services, view)
		switch snap.ByID[svc.ID].Status {
		case "up":
			data.UpCount++
		case "down":
			data.DownCount++
		default:
			data.UnknownCount++
		}
	}
	s.renderPage(w, http.StatusOK, "dashboard.html", data)
}

func (s *Server) handleNewServicePage(w http.ResponseWriter, r *http.Request) {
	data, _, ok := s.basePage(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return
	}
	if !data.User.IsAdmin {
		s.renderErrorPage(w, r, http.StatusForbidden, "Accès refusé", "Cette action requiert le groupe administrateur.")
		return
	}
	data.Title = "Nouveau service"
	data.ActiveNav = "new"
	data.IsNew = true
	s.renderPage(w, http.StatusOK, "service_form.html", data)
}

func formServiceInput(r *http.Request) (catalog.ServiceInput, ServiceForm) {
	rawTags := r.PostFormValue("tags")
	parts := strings.Split(rawTags, ",")
	tags := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			tags = append(tags, t)
		}
	}
	version, _ := strconv.ParseInt(r.PostFormValue("version"), 10, 64)
	input := catalog.ServiceInput{
		ID:          strings.TrimSpace(r.PostFormValue("id")),
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Description: strings.TrimSpace(r.PostFormValue("description")),
		Category:    strings.TrimSpace(r.PostFormValue("category")),
		URLPublic:   strings.TrimSpace(r.PostFormValue("url_public")),
		URLInternal: strings.TrimSpace(r.PostFormValue("url_internal")),
		HealthURL:   strings.TrimSpace(r.PostFormValue("health_url")),
		Unit:        strings.TrimSpace(r.PostFormValue("unit")),
		Tags:        tags,
	}
	form := ServiceForm{
		ID: input.ID, Name: input.Name, Description: input.Description, Category: input.Category,
		URLPublic: input.URLPublic, URLInternal: input.URLInternal, HealthURL: input.HealthURL,
		Unit: input.Unit, Tags: rawTags, Version: version,
	}
	return input, form
}

func validationFields(err error) map[string]string {
	var ve *catalog.ValidationError
	if errors.As(err, &ve) {
		return ve.Fields
	}
	return nil
}

func (s *Server) parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := r.ParseForm(); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.renderErrorPage(w, r, http.StatusRequestEntityTooLarge, "Formulaire trop volumineux", "Le formulaire dépasse la taille autorisée.")
		} else {
			s.renderErrorPage(w, r, http.StatusBadRequest, "Formulaire invalide", "Impossible de lire les données du formulaire.")
		}
		return false
	}
	return true
}

func (s *Server) handleCreateServiceForm(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requirePageAdmin(w, r)
	if !ok {
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Jeton CSRF invalide.")
		return
	}
	input, form := formServiceInput(r)
	data, _, _ := s.basePage(r)
	data.Title = "Nouveau service"
	data.ActiveNav = "new"
	data.IsNew = true
	data.Form = form
	svc, err := s.store.Create(input, 0)
	if err != nil {
		data.Errors = validationFields(err)
		if data.Errors == nil {
			if errors.Is(err, catalog.ErrConflict) {
				data.Errors = map[string]string{"id": "cet identifiant existe déjà"}
			} else {
				data.Errors = map[string]string{"form": "impossible d'enregistrer le service"}
			}
		}
		status := http.StatusUnprocessableEntity
		if errors.Is(err, catalog.ErrConflict) {
			status = http.StatusConflict
		}
		s.renderPage(w, status, "service_form.html", data)
		return
	}
	s.audit("service_create", sess.User.Username, map[string]any{"service": svc.ID})
	s.redirect(w, r, http.StatusSeeOther, "/services/"+svc.ID)
}

func (s *Server) handleEditServicePage(w http.ResponseWriter, r *http.Request) {
	data, _, ok := s.basePage(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return
	}
	if !data.User.IsAdmin {
		s.renderErrorPage(w, r, http.StatusForbidden, "Accès refusé", "Cette action requiert le groupe administrateur.")
		return
	}
	svc, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
		return
	}
	data.Title = "Modifier " + svc.Name
	data.ActiveNav = "dashboard"
	data.Form = ServiceForm{
		ID: svc.ID, Name: svc.Name, Description: svc.Description, Category: svc.Category,
		URLPublic: svc.URLPublic, URLInternal: svc.URLInternal, HealthURL: svc.HealthURL,
		Unit: svc.Unit, Tags: strings.Join(svc.Tags, ", "), Version: svc.Version,
	}
	s.renderPage(w, http.StatusOK, "service_form.html", data)
}

func (s *Server) handleUpdateServiceForm(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requirePageAdmin(w, r)
	if !ok {
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Jeton CSRF invalide.")
		return
	}
	id := r.PathValue("id")
	input, form := formServiceInput(r)
	data, _, _ := s.basePage(r)
	data.Title = "Modifier " + id
	data.ActiveNav = "dashboard"
	data.Form = form
	svc, err := s.store.Update(id, input, form.Version)
	if err != nil {
		data.Errors = validationFields(err)
		status := http.StatusUnprocessableEntity
		if errors.Is(err, catalog.ErrVersionMismatch) {
			data.Errors = map[string]string{"form": "le service a été modifié entre-temps, rechargez la page"}
			status = http.StatusConflict
		} else if errors.Is(err, catalog.ErrNotFound) {
			s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
			return
		} else if data.Errors == nil {
			data.Errors = map[string]string{"form": "impossible de mettre à jour le service"}
		}
		s.renderPage(w, status, "service_form.html", data)
		return
	}
	s.audit("service_update", sess.User.Username, map[string]any{"service": svc.ID})
	s.redirect(w, r, http.StatusSeeOther, "/services/"+svc.ID)
}

func (s *Server) handleDeleteServiceForm(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requirePageAdmin(w, r)
	if !ok {
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Jeton CSRF invalide.")
		return
	}
	id := r.PathValue("id")
	version, _ := strconv.ParseInt(r.PostFormValue("version"), 10, 64)
	if err := s.store.Delete(id, version); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
			return
		}
		if errors.Is(err, catalog.ErrVersionMismatch) {
			s.renderErrorPage(w, r, http.StatusConflict, "Conflit de version", "Le service a été modifié entre-temps, rechargez la page.")
			return
		}
		s.renderErrorPage(w, r, http.StatusInternalServerError, "Erreur", "Impossible de supprimer le service.")
		return
	}
	s.audit("service_delete", sess.User.Username, map[string]any{"service": id})
	s.redirect(w, r, http.StatusSeeOther, "/")
}

func (s *Server) flashFromQuery(r *http.Request) (flash, errMsg string) {
	switch r.URL.Query().Get("flash") {
	case "action_ok":
		flash = "Opération demandée avec succès."
	case "action_failed":
		errMsg = "L'opération a échoué. Vérifiez les logs et l'état du service."
	case "created":
		flash = "Service créé."
	case "updated":
		flash = "Service mis à jour."
	}
	return flash, errMsg
}

func (s *Server) handleServiceDetailPage(w http.ResponseWriter, r *http.Request) {
	data, sess, ok := s.basePage(r)
	if !ok {
		s.redirect(w, r, http.StatusSeeOther, "/auth/login")
		return
	}
	svc, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
		return
	}
	snap := s.status.snapshot(r.Context(), false)
	units, agentOK := s.agentStatuses(r)
	data.AgentEnabled = agentOK || s.agent.Enabled()
	view := s.decorateService(svc, snap.ByID, units, agentOK)
	data.Title = svc.Name
	data.ActiveNav = "dashboard"
	data.Service = &view
	data.LastCheckedAt = snap.CheckedAt
	data.Flash, data.Error = s.flashFromQuery(r)
	if sess.User.IsAdmin && svc.Unit != "" {
		if !s.agent.Enabled() {
			data.LogsError = "Agent d'opérations non configuré."
		} else {
			lines, err := s.agentLogs(r, svc.Unit, 120)
			if err != nil {
				var aerr *agent.AgentError
				if errors.As(err, &aerr) {
					data.LogsError = aerr.Message
				} else {
					data.LogsError = "Logs indisponibles."
				}
			} else {
				data.Logs = lines
			}
		}
	}
	s.renderPage(w, http.StatusOK, "service_detail.html", data)
}

func (s *Server) handleServiceActionForm(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requirePageAdmin(w, r)
	if !ok {
		return
	}
	if !s.parseForm(w, r) {
		return
	}
	if !s.formCSRFValid(r, sess) {
		s.renderErrorPage(w, r, http.StatusForbidden, "Requête refusée", "Jeton CSRF invalide.")
		return
	}
	id := r.PathValue("id")
	svc, err := s.store.Get(id)
	if err != nil {
		s.renderErrorPage(w, r, http.StatusNotFound, "Service introuvable", "Ce service n'existe pas dans le catalogue.")
		return
	}
	if svc.Unit == "" {
		s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_failed")
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.PostFormValue("action")))
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		s.renderErrorPage(w, r, http.StatusUnprocessableEntity, "Action invalide", "Action inconnue.")
		return
	}
	result, err := s.agent.Action(r.Context(), svc.Unit, action)
	if err != nil {
		s.audit("unit_action_failed", sess.User.Username, map[string]any{"unit": svc.Unit, "action": action, "error": err.Error()})
		s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_failed")
		return
	}
	s.audit("unit_action", sess.User.Username, map[string]any{"unit": svc.Unit, "action": action, "ok": result.OK})
	s.redirect(w, r, http.StatusSeeOther, "/services/"+id+"?flash=action_ok")
}
