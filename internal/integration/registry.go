package integration

import (
	"fmt"
	"sort"
)

// Binding associates a service integration descriptor with the optional
// capability adapters implemented for it.
type Binding struct {
	Integration ServiceIntegration
	Directory   DirectoryApplier
	Observer    DirectoryObserver
	Probe       ProbeAdapter
}

// Registry stores integration bindings by serviceId and instanceId.
type Registry struct {
	bindings map[string]Binding
}

// NewRegistry creates an empty integration registry.
func NewRegistry() *Registry {
	return &Registry{bindings: make(map[string]Binding)}
}

func bindingKey(serviceID, instanceID string) string {
	return serviceID + "/" + instanceID
}

// Register adds a binding. It rejects invalid descriptors and duplicate keys.
func (r *Registry) Register(binding Binding) error {
	if err := binding.Integration.Validate(); err != nil {
		return err
	}
	if r.bindings == nil {
		r.bindings = make(map[string]Binding)
	}
	key := bindingKey(binding.Integration.ServiceID, binding.Integration.InstanceID)
	if _, exists := r.bindings[key]; exists {
		return fmt.Errorf("integration: duplicate binding %q", key)
	}
	r.bindings[key] = binding
	return nil
}

// Get returns the binding for the given service and instance.
func (r *Registry) Get(serviceID, instanceID string) (Binding, bool) {
	if r == nil {
		return Binding{}, false
	}
	binding, ok := r.bindings[bindingKey(serviceID, instanceID)]
	return binding, ok
}

// List returns all bindings sorted by serviceId then instanceId.
func (r *Registry) List() []Binding {
	if r == nil {
		return nil
	}
	list := make([]Binding, 0, len(r.bindings))
	for _, binding := range r.bindings {
		list = append(list, binding)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Integration.ServiceID != list[j].Integration.ServiceID {
			return list[i].Integration.ServiceID < list[j].Integration.ServiceID
		}
		return list[i].Integration.InstanceID < list[j].Integration.InstanceID
	})
	return list
}
