package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

var notifyNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func notifyIdentityParams(params map[string]any) (recipientUID, audience string, err error) {
	recipientUID, _ = params["recipientUid"].(string)
	recipientUID = strings.TrimSpace(recipientUID)
	switch raw := params["audience"].(type) {
	case nil:
	case string:
		audience = strings.TrimSpace(raw)
	case []string:
		parts := make([]string, 0, len(raw))
		for _, value := range raw {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		audience = strings.Join(parts, ",")
	case []any:
		parts := make([]string, 0, len(raw))
		for _, value := range raw {
			text, ok := value.(string)
			if !ok {
				return "", "", fmt.Errorf("audience invalide")
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		audience = strings.Join(parts, ",")
	default:
		return "", "", fmt.Errorf("audience invalide")
	}
	for name, value := range map[string]string{"recipientUid": recipientUID, "audience": audience} {
		if value == "" {
			continue
		}
		if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
			return "", "", fmt.Errorf("%s invalide", name)
		}
	}
	return recipientUID, audience, nil
}

// notifyProvider is the native MiniCloud Notify backend. It is a control-plane
// service: channels and messages are stored in the resource outputs (SQLite),
// without any external container/binary.
type notifyProvider struct {
	sec    *secrets.Service
	st     *store.Store
	client *http.Client
}

// NewNotifyProvider exposes the native Notify backend for tests and wiring.
func NewNotifyProvider() resources.Provider { return &notifyProvider{} }

func notifyMaps(outputs map[string]any) (map[string]any, []any) {
	channels := map[string]any{}
	if existing, ok := outputs["channels"].(map[string]any); ok {
		for k, v := range existing {
			channels[k] = v
		}
	}
	messages := []any{}
	if existing, ok := outputs["messages"].([]any); ok {
		messages = append(messages, existing...)
	}
	return channels, messages
}

func notifyOutputs(r domain.Resource, channels map[string]any, messages []any) map[string]any {
	outputs := map[string]any{}
	for k, v := range r.Outputs {
		outputs[k] = v
	}
	if len(messages) > 100 {
		messages = messages[len(messages)-100:]
	}
	outputs["provider"] = "native"
	outputs["apiUrl"] = "/api/v1/notify/" + r.UID + "/messages"
	outputs["channels"] = channels
	outputs["messages"] = messages
	outputs["channelCount"] = float64(len(channels))
	outputs["messageCount"] = float64(len(messages))
	return outputs
}

func (p *notifyProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *notifyProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	channels, messages := notifyMaps(r.Outputs)
	outputs := notifyOutputs(r, channels, messages)
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
}

func (p *notifyProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	channels, messages := notifyMaps(r.Outputs)
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "put-channel":
		name, _ := params["name"].(string)
		name = strings.TrimSpace(name)
		if !notifyNameRE.MatchString(name) {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de canal invalide")
		}
		kind, _ := params["type"].(string)
		kind = strings.ToLower(strings.TrimSpace(kind))
		if kind == "" {
			kind = "inbox"
		}
		target, _ := params["target"].(string)
		target = strings.TrimSpace(target)
		tokenSecret, _ := params["tokenSecret"].(string)
		tokenSecret = strings.TrimSpace(tokenSecret)
		adminUser, _ := params["adminUser"].(string)
		adminUser = strings.TrimSpace(adminUser)
		adminSecret, _ := params["adminSecret"].(string)
		adminSecret = strings.TrimSpace(adminSecret)
		appName, _ := params["appName"].(string)
		appName = strings.TrimSpace(appName)
		recipientUID, audience, rerr := notifyIdentityParams(params)
		if rerr != nil {
			return domain.ResourceStatus{}, nil, nil, rerr
		}
		if kind == "ntfy" || kind == "webhook" {
			parsed, perr := url.Parse(target)
			if perr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("target %s invalide", kind)
			}
		}
		if kind == "gotify" {
			if _, _, err := gotifyURLs(target); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
			if tokenSecret == "" {
				return domain.ResourceStatus{}, nil, nil, errors.New("tokenSecret requis pour gotify")
			}
			if (adminUser == "") != (adminSecret == "") {
				return domain.ResourceStatus{}, nil, nil, errors.New("adminUser et adminSecret doivent être fournis ensemble")
			}
			if adminSecret != "" && !notifyNameRE.MatchString(adminSecret) {
				return domain.ResourceStatus{}, nil, nil, errors.New("adminSecret invalide")
			}
			if appName != "" && !notifyNameRE.MatchString(appName) {
				return domain.ResourceStatus{}, nil, nil, errors.New("appName invalide")
			}
		}
		channel := map[string]any{
			"name":      name,
			"type":      kind,
			"target":    target,
			"createdAt": time.Now().UTC().Format(time.RFC3339Nano),
		}
		if tokenSecret != "" {
			if !notifyNameRE.MatchString(tokenSecret) {
				return domain.ResourceStatus{}, nil, nil, errors.New("tokenSecret invalide")
			}
			channel["tokenSecret"] = tokenSecret
		}
		if adminUser != "" {
			channel["adminUser"] = adminUser
		}
		if adminSecret != "" {
			channel["adminSecret"] = adminSecret
		}
		if appName != "" {
			channel["appName"] = appName
		}
		if recipientUID != "" {
			channel["recipientUid"] = recipientUID
		}
		if audience != "" {
			channel["audience"] = audience
		}
		channels[name] = channel
		outputs := notifyOutputs(r, channels, messages)
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "delete-channel":
		name, _ := params["name"].(string)
		name = strings.TrimSpace(name)
		if _, ok := channels[name]; !ok {
			return domain.ResourceStatus{}, nil, nil, errors.New("canal introuvable")
		}
		delete(channels, name)
		outputs := notifyOutputs(r, channels, messages)
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "publish":
		message, _ := params["message"].(string)
		if strings.TrimSpace(message) == "" {
			return domain.ResourceStatus{}, nil, nil, errors.New("message requis")
		}
		title, _ := params["title"].(string)
		channel, _ := params["channel"].(string)
		channel = strings.TrimSpace(channel)
		var channelCfg map[string]any
		if channel != "" {
			raw, ok := channels[channel]
			if !ok {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("canal introuvable: %s", channel)
			}
			channelCfg, _ = raw.(map[string]any)
		}
		recipientUID, audience, rerr := notifyIdentityParams(params)
		if rerr != nil {
			return domain.ResourceStatus{}, nil, nil, rerr
		}
		if recipientUID == "" {
			recipientUID, _ = channelCfg["recipientUid"].(string)
		}
		if audience == "" {
			audience, _ = channelCfg["audience"].(string)
		}
		if channelCfg != nil {
			if err := p.deliver(ctx, &r, channelCfg, title, message); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
		uid, err := domain.NewUID()
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		entry := map[string]any{
			"uid":       uid,
			"title":     strings.TrimSpace(title),
			"message":   message,
			"channel":   channel,
			"createdAt": time.Now().UTC().Format(time.RFC3339Nano),
		}
		if recipientUID != "" {
			entry["recipientUid"] = recipientUID
		}
		if audience != "" {
			entry["audience"] = audience
		}
		if authorUID, _ := params["authorUid"].(string); strings.TrimSpace(authorUID) != "" {
			entry["authorUid"] = strings.TrimSpace(authorUID)
		}
		messages = append(messages, entry)
		outputs := notifyOutputs(r, channels, messages)
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "bootstrap-gotify":
		name, _ := params["channel"].(string)
		name = strings.TrimSpace(name)
		raw, ok := channels[name]
		if !ok {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("canal introuvable: %s", name)
		}
		channelCfg, _ := raw.(map[string]any)
		kind, _ := channelCfg["type"].(string)
		if strings.ToLower(strings.TrimSpace(kind)) != "gotify" {
			return domain.ResourceStatus{}, nil, nil, errors.New("bootstrap-gotify: canal gotify requis")
		}
		if _, err := p.bootstrapGotify(ctx, &r, channelCfg); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs := notifyOutputs(r, channels, messages)
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "clear-messages":
		messages = []any{}
		outputs := notifyOutputs(r, channels, messages)
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "restart":
		return p.Apply(ctx, op, r)
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour Notify: %s", action)
	}
}

type gotifyHTTPError struct {
	Status int
}

func (e gotifyHTTPError) Error() string {
	return fmt.Sprintf("gotify: HTTP %d", e.Status)
}

func (p *notifyProvider) httpClient() *http.Client {
	if p.client != nil {
		return p.client
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// gotifyURLs accepts either the Gotify base URL or a full /message URL and
// returns the API base URL plus the message endpoint.
func gotifyURLs(raw string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", "", errors.New("target gotify invalide")
	}
	path := strings.TrimRight(u.Path, "/")
	basePath, messagePath := path, path+"/message"
	if strings.HasSuffix(path, "/message") {
		basePath = strings.TrimSuffix(path, "/message")
		messagePath = path
	}
	base := *u
	base.Path = basePath
	base.RawQuery = ""
	base.Fragment = ""
	msg := *u
	msg.Path = messagePath
	msg.RawQuery = ""
	msg.Fragment = ""
	return strings.TrimRight(base.String(), "/"), msg.String(), nil
}

func (p *notifyProvider) deliver(ctx context.Context, r *domain.Resource, channel map[string]any, title, message string) error {
	kind, _ := channel["type"].(string)
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "ntfy":
		return p.deliverNtfy(ctx, *r, channel, title, message)
	case "gotify":
		return p.deliverGotify(ctx, r, channel, title, message)
	default:
		return nil
	}
}

func (p *notifyProvider) resolveChannelToken(ctx context.Context, r domain.Resource, channel map[string]any) (string, error) {
	name, _ := channel["tokenSecret"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	return p.resolveNotifySecret(ctx, r, name)
}

func (p *notifyProvider) deliverNtfy(ctx context.Context, r domain.Resource, channel map[string]any, title, message string) error {
	target, _ := channel["target"].(string)
	if strings.TrimSpace(target) == "" {
		return errors.New("canal ntfy sans target")
	}
	token, err := p.resolveChannelToken(ctx, r, channel)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(message))
	if err != nil {
		return err
	}
	if strings.TrimSpace(title) != "" {
		req.Header.Set("Title", strings.TrimSpace(title))
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return errors.New("livraison ntfy impossible")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("livraison ntfy: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (p *notifyProvider) deliverGotify(ctx context.Context, r *domain.Resource, channel map[string]any, title, message string) error {
	target, _ := channel["target"].(string)
	_, messageURL, err := gotifyURLs(target)
	if err != nil {
		return err
	}
	tokenName, _ := channel["tokenSecret"].(string)
	if strings.TrimSpace(tokenName) == "" {
		return errors.New("canal gotify sans tokenSecret")
	}
	token, resolveErr := p.resolveNotifySecret(ctx, *r, strings.TrimSpace(tokenName))
	if resolveErr != nil || strings.TrimSpace(token) == "" {
		if !gotifyBootstrapConfigured(channel) {
			if resolveErr != nil {
				return resolveErr
			}
			return errors.New("notify: jeton gotify vide")
		}
		token, err = p.bootstrapGotify(ctx, r, channel)
		if err != nil {
			return err
		}
	}
	err = p.postGotify(ctx, messageURL, token, title, message)
	var he gotifyHTTPError
	if err != nil && errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden) && gotifyBootstrapConfigured(channel) {
		token, berr := p.bootstrapGotify(ctx, r, channel)
		if berr != nil {
			return berr
		}
		return p.postGotify(ctx, messageURL, token, title, message)
	}
	return err
}

func gotifyBootstrapConfigured(channel map[string]any) bool {
	adminUser, _ := channel["adminUser"].(string)
	adminSecret, _ := channel["adminSecret"].(string)
	return strings.TrimSpace(adminUser) != "" && strings.TrimSpace(adminSecret) != ""
}

func (p *notifyProvider) postGotify(ctx context.Context, messageURL, token, title, message string) error {
	payload, err := json.Marshal(map[string]any{"title": strings.TrimSpace(title), "message": message})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, messageURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gotify-Key", token)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return errors.New("livraison gotify impossible")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gotifyHTTPError{Status: resp.StatusCode}
	}
	return nil
}

func (p *notifyProvider) bootstrapGotify(ctx context.Context, r *domain.Resource, channel map[string]any) (string, error) {
	adminUser, _ := channel["adminUser"].(string)
	adminSecret, _ := channel["adminSecret"].(string)
	if strings.TrimSpace(adminUser) == "" || strings.TrimSpace(adminSecret) == "" {
		return "", errors.New("canal gotify: adminUser/adminSecret requis")
	}
	tokenName, _ := channel["tokenSecret"].(string)
	tokenName = strings.TrimSpace(tokenName)
	if tokenName == "" {
		return "", errors.New("canal gotify sans tokenSecret")
	}
	if p.sec == nil || p.st == nil {
		return "", errors.New("notify: résolution de secret indisponible")
	}
	password, err := p.resolveNotifySecret(ctx, *r, strings.TrimSpace(adminSecret))
	if err != nil {
		return "", err
	}
	target, _ := channel["target"].(string)
	baseURL, _, err := gotifyURLs(target)
	if err != nil {
		return "", err
	}
	appName, _ := channel["appName"].(string)
	appName = strings.TrimSpace(appName)
	if appName == "" {
		appName = "minicloud"
	}
	do := func(method, path string, body any, out any) error {
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				return err
			}
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, baseURL+path, reader)
		if err != nil {
			return err
		}
		req.SetBasicAuth(strings.TrimSpace(adminUser), password)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := p.httpClient().Do(req)
		if err != nil {
			return errors.New("gotify admin API inaccessible")
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("gotify admin API: HTTP %d", resp.StatusCode)
		}
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("gotify admin réponse invalide: %w", err)
			}
		}
		return nil
	}
	var apps []struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
	}
	if err := do(http.MethodGet, "/application", nil, &apps); err != nil {
		return "", err
	}
	var appID uint
	for _, app := range apps {
		if app.Name == appName {
			appID = app.ID
			break
		}
	}
	var appToken string
	if appID != 0 {
		var resp struct {
			RegenerateToken struct {
				Token string `json:"token"`
			} `json:"regenerateToken"`
		}
		if err := do(http.MethodPut, fmt.Sprintf("/application/%d/security", appID), map[string]any{"regenerateToken": true}, &resp); err != nil {
			return "", err
		}
		appToken = strings.TrimSpace(resp.RegenerateToken.Token)
	} else {
		var resp struct {
			Token string `json:"token"`
		}
		if err := do(http.MethodPost, "/application", map[string]any{"name": appName, "description": "MiniCloud Notify"}, &resp); err != nil {
			return "", err
		}
		appToken = strings.TrimSpace(resp.Token)
	}
	if appToken == "" {
		return "", errors.New("gotify: jeton d'application vide")
	}
	if _, err := p.storeNotifySecret(ctx, r, tokenName, appToken); err != nil {
		return "", err
	}
	return appToken, nil
}

func (p *notifyProvider) resolveNotifySecret(ctx context.Context, r domain.Resource, name string) (string, error) {
	if p.sec == nil {
		return "", errors.New("notify: résolution de secret indisponible")
	}
	if r.SecretRefs != nil {
		if ref := r.SecretRefs[name]; ref != "" {
			plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
			if err != nil {
				return "", fmt.Errorf("notify: secret %q illisible", name)
			}
			return string(plain), nil
		}
	}
	return p.resolveChannelSecret(ctx, r, name)
}

func (p *notifyProvider) storeNotifySecret(ctx context.Context, r *domain.Resource, name, value string) (string, error) {
	if p.sec == nil {
		return "", errors.New("notify: stockage de secret indisponible")
	}
	if r.SecretRefs == nil {
		r.SecretRefs = map[string]string{}
	}
	ref := r.SecretRefs[name]
	if ref == "" {
		ref = "secret://" + r.UID + "/" + name
		if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte(value)); err != nil {
			return "", err
		}
	} else if _, err := p.sec.Rotate(ctx, r.TenantUID, ref, []byte(value)); err != nil {
		return "", err
	}
	r.SecretRefs[name] = ref
	return ref, nil
}

func (p *notifyProvider) resolveChannelSecret(ctx context.Context, r domain.Resource, name string) (string, error) {
	if p.sec == nil || p.st == nil {
		return "", errors.New("notify: résolution de secret indisponible")
	}
	var spec struct {
		Vault string `json:"vault"`
	}
	if len(r.Spec) > 0 {
		_ = json.Unmarshal(r.Spec, &spec)
	}
	list, err := p.st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return "", err
	}
	var vault *domain.Resource
	for i := range list {
		if list[i].Provider == "security" && list[i].Type == "keyvault" && (strings.TrimSpace(spec.Vault) == "" || list[i].Name == strings.TrimSpace(spec.Vault)) {
			if vault != nil && strings.TrimSpace(spec.Vault) == "" {
				return "", errors.New("notify: plusieurs KeyVault, préciser spec.vault")
			}
			vault = &list[i]
		}
	}
	if vault == nil {
		return "", fmt.Errorf("notify: KeyVault introuvable pour %s", name)
	}
	ref := vault.SecretRefs[name]
	if ref == "" {
		return "", fmt.Errorf("notify: secret %q introuvable", name)
	}
	plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
	if err != nil {
		return "", fmt.Errorf("notify: secret %q illisible", name)
	}
	return string(plain), nil
}
