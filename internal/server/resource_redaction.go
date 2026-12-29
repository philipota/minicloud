package server

import (
	"strings"

	"github.com/philipota/minicloud/internal/domain"
)

// sanitizeNotifyChannels returns a deep-enough copy of notify channel metadata
// with secret-bearing fields removed. Internal stored outputs keep these fields
// for delivery; only HTTP API views are redacted.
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

func redactResourceOutputsForAPI(outputs map[string]any) map[string]any {
	if outputs == nil {
		return nil
	}
	rawChannels, ok := outputs["channels"]
	if !ok {
		return outputs
	}
	channels, ok := rawChannels.(map[string]any)
	if !ok {
		return outputs
	}
	cloned := make(map[string]any, len(outputs))
	for key, value := range outputs {
		cloned[key] = value
	}
	cloned["channels"] = sanitizeNotifyChannels(channels)
	return cloned
}

// redactResourceForAPI returns an HTTP-safe copy of a resource. It never
// mutates the stored resource or its outputs.
func redactResourceForAPI(res domain.Resource) domain.Resource {
	if res.Outputs == nil {
		return res
	}
	res.Outputs = redactResourceOutputsForAPI(res.Outputs)
	return res
}

func redactResourcesForAPI(list []domain.Resource) []domain.Resource {
	if list == nil {
		return nil
	}
	out := make([]domain.Resource, len(list))
	for i := range list {
		out[i] = redactResourceForAPI(list[i])
	}
	return out
}
