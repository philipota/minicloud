package catalog

import (
	"encoding/json"
	"errors"
	"sort"
)

type Plan struct {
	Name          string `json:"name"`
	CPUMillicores int    `json:"cpuMillicores"`
	MemoryMB      int    `json:"memoryMB"`
	StorageGB     int    `json:"storageGB"`
	Description   string `json:"description,omitempty"`
}
type ResourceType struct {
	Provider       string            `json:"provider"`
	Kind           string            `json:"kind"`
	Service        string            `json:"service,omitempty"`
	ServiceVersion string            `json:"serviceVersion,omitempty"`
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
	Versions       []string          `json:"versions"`
	SpecSchema     json.RawMessage   `json:"specSchema"`
	Plans          []Plan            `json:"plans"`
	OutputsSchema  json.RawMessage   `json:"outputsSchema,omitempty"`
	SecretNames    []string          `json:"secretNames,omitempty"`
	Actions        []string          `json:"actions,omitempty"`
	UpdatePolicy   map[string]string `json:"updatePolicy,omitempty"`
	// Backend metadata is internal and never exposed by the public catalog.
	Backend        string `json:"-"`
	BackendVersion string `json:"-"`
	Hidden         bool   `json:"-"`
}

type Service struct {
	Service        string         `json:"service"`
	ServiceVersion string         `json:"serviceVersion"`
	Scope          string         `json:"scope"`
	Description    string         `json:"description,omitempty"`
	Capabilities   []string       `json:"capabilities,omitempty"`
	Variants       []ResourceType `json:"variants"`
}
type Registry struct{ items map[string]ResourceType }

func NewRegistry() *Registry           { return &Registry{items: map[string]ResourceType{}} }
func key(provider, kind string) string { return provider + "/" + kind }
func (r *Registry) Register(rt ResourceType) error {
	if rt.Provider == "" || rt.Kind == "" || rt.Name == "" {
		return errors.New("provider, kind and name required")
	}
	if rt.Service == "" {
		rt.Service = rt.Provider
	}
	if rt.ServiceVersion == "" {
		if len(rt.Versions) > 0 {
			rt.ServiceVersion = rt.Versions[0]
		} else {
			rt.ServiceVersion = "v1"
		}
	}
	k := key(rt.Provider, rt.Kind)
	if _, ok := r.items[k]; ok {
		return errors.New("already registered")
	}
	r.items[k] = rt
	return nil
}
func (r *Registry) List() []ResourceType {
	out := []ResourceType{}
	for _, v := range r.items {
		if v.Hidden {
			continue
		}
		out = append(out, v)
	}
	return out
}

// All returns every registered type including legacy/hidden aliases.
func (r *Registry) All() []ResourceType {
	out := []ResourceType{}
	for _, v := range r.items {
		out = append(out, v)
	}
	return out
}

// Services returns the public, user-facing service contracts grouped by
// service and version. Internal backend metadata is never included.
func (r *Registry) Services() []Service {
	grouped := map[string]*Service{}
	for _, item := range r.items {
		if item.Hidden {
			continue
		}
		service := item.Service
		if service == "" {
			service = item.Provider
		}
		version := item.ServiceVersion
		if version == "" {
			version = "v1"
		}
		k := service + "@" + version
		svc := grouped[k]
		if svc == nil {
			svc = &Service{Service: service, ServiceVersion: version, Scope: "subscription"}
			grouped[k] = svc
		}
		if svc.Description == "" && item.Description != "" {
			svc.Description = item.Description
		}
		for _, cap := range item.Capabilities {
			found := false
			for _, existing := range svc.Capabilities {
				if existing == cap {
					found = true
					break
				}
			}
			if !found {
				svc.Capabilities = append(svc.Capabilities, cap)
			}
		}
		variant := item
		variant.Backend = ""
		variant.BackendVersion = ""
		variant.Hidden = false
		svc.Variants = append(svc.Variants, variant)
	}
	out := make([]Service, 0, len(grouped))
	for _, svc := range grouped {
		sort.Slice(svc.Variants, func(i, j int) bool {
			if svc.Variants[i].Name != svc.Variants[j].Name {
				return svc.Variants[i].Name < svc.Variants[j].Name
			}
			return svc.Variants[i].Provider+"/"+svc.Variants[i].Kind < svc.Variants[j].Provider+"/"+svc.Variants[j].Kind
		})
		out = append(out, *svc)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].ServiceVersion < out[j].ServiceVersion
	})
	return out
}
func (r *Registry) Get(provider, kind string) (ResourceType, error) {
	rt, ok := r.items[key(provider, kind)]
	if !ok {
		return ResourceType{}, errors.New("unknown resource type")
	}
	return rt, nil
}
func (rt ResourceType) Plan(name string) (Plan, bool) {
	for _, p := range rt.Plans {
		if p.Name == name {
			return p, true
		}
	}
	return Plan{}, false
}
