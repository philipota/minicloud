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
		if kind == "ntfy" || kind == "webhook" {
			parsed, perr := url.Parse(target)
			if perr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("target %s invalide", kind)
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
		if channelCfg != nil {
			if err := p.deliver(ctx, r, channelCfg, title, message); err != nil {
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
		messages = append(messages, entry)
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

func (p *notifyProvider) deliver(ctx context.Context, r domain.Resource, channel map[string]any, title, message string) error {
	kind, _ := channel["type"].(string)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "ntfy" {
		return nil
	}
	target, _ := channel["target"].(string)
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("canal %s sans target", kind)
	}
	token := ""
	if name, _ := channel["tokenSecret"].(string); strings.TrimSpace(name) != "" {
		var err error
		token, err = p.resolveChannelSecret(ctx, r, strings.TrimSpace(name))
		if err != nil {
			return err
		}
	}
	var body []byte
	var err error
	if kind == "ntfy" {
		body = []byte(message)
	} else {
		body, err = json.Marshal(map[string]any{"title": strings.TrimSpace(title), "message": message, "channel": channel["name"]})
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if kind == "ntfy" {
		if strings.TrimSpace(title) != "" {
			req.Header.Set("Title", strings.TrimSpace(title))
		}
		req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := p.client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("livraison %s impossible", kind)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("livraison %s: HTTP %d", kind, resp.StatusCode)
	}
	return nil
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
