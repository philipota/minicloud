package catalog

import (
	"encoding/json"
	"errors"
)

type Plan struct {
	Name          string `json:"name"`
	CPUMillicores int    `json:"cpuMillicores"`
	MemoryMB      int    `json:"memoryMB"`
	StorageGB     int    `json:"storageGB"`
	Description   string `json:"description,omitempty"`
}
type ResourceType struct {
	Provider      string            `json:"provider"`
	Kind          string            `json:"kind"`
	Name          string            `json:"name"`
	Versions      []string          `json:"versions"`
	SpecSchema    json.RawMessage   `json:"specSchema"`
	Plans         []Plan            `json:"plans"`
	OutputsSchema json.RawMessage   `json:"outputsSchema,omitempty"`
	SecretNames   []string          `json:"secretNames,omitempty"`
	Actions       []string          `json:"actions,omitempty"`
	UpdatePolicy  map[string]string `json:"updatePolicy,omitempty"`
}
type Registry struct{ items map[string]ResourceType }

func NewRegistry() *Registry           { return &Registry{items: map[string]ResourceType{}} }
func key(provider, kind string) string { return provider + "/" + kind }
func (r *Registry) Register(rt ResourceType) error {
	if rt.Provider == "" || rt.Kind == "" || rt.Name == "" {
		return errors.New("provider, kind and name required")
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
		out = append(out, v)
	}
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
