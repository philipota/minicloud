package providers

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
)

var notifyNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// notifyProvider is the native MiniCloud Notify backend. It is a control-plane
// service: channels and messages are stored in the resource outputs (SQLite),
// without any external container/binary.
type notifyProvider struct{}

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
		channels[name] = map[string]any{
			"name":      name,
			"type":      kind,
			"target":    strings.TrimSpace(target),
			"createdAt": time.Now().UTC().Format(time.RFC3339Nano),
		}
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
		if channel != "" {
			if _, ok := channels[channel]; !ok {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("canal introuvable: %s", channel)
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
