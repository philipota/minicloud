package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type PortAllocator struct {
	path string
	mu   sync.Mutex
}

type portState struct {
	Next  int            `json:"next"`
	Ports map[string]int `json:"ports"`
}

func NewPortAllocator(path string) *PortAllocator { return &PortAllocator{path: path} }

func (a *PortAllocator) load() portState {
	st := portState{Next: 15000, Ports: map[string]int{}}
	if raw, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if st.Next < 15000 {
		st.Next = 15000
	}
	if st.Ports == nil {
		st.Ports = map[string]int{}
	}
	return st
}
func (a *PortAllocator) save(st portState) error {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(st, "", "  ")
	tmp := a.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.path)
}
func (a *PortAllocator) Allocate(resourceUID, portName string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.load()
	key := resourceUID + "/" + portName
	if p, ok := st.Ports[key]; ok {
		return p, nil
	}
	p := st.Next
	st.Next++
	st.Ports[key] = p
	if err := a.save(st); err != nil {
		return 0, err
	}
	return p, nil
}
func (a *PortAllocator) Release(resourceUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.load()
	prefix := resourceUID + "/"
	for k := range st.Ports {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(st.Ports, k)
		}
	}
	return a.save(st)
}
