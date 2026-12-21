package quota

import (
	"context"
	"errors"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

var ErrQuotaExceeded = errors.New("quota exceeded")

type Service struct{ store *store.Store }

func NewService(st *store.Store) *Service { return &Service{store: st} }
func (s *Service) CheckResource(ctx context.Context, projectUID, provider, kind, plan string, rt catalog.ResourceType) error {
	p, ok := rt.Plan(plan)
	if !ok {
		return errors.New("unknown plan")
	}
	list, err := s.store.ListResources(ctx, "", projectUID, "")
	if err != nil {
		return err
	}
	if len(list)+1 > 100 {
		return ErrQuotaExceeded
	}
	var cpu, mem, storage int
	for _, r := range list {
		if t, err := rtFor(r.Provider, r.Type); err == nil {
			if rp, ok := t.Plan(r.Plan); ok {
				cpu += rp.CPUMillicores
				mem += rp.MemoryMB
				storage += rp.StorageGB
			}
		}
	}
	if cpu+p.CPUMillicores > 4000 || mem+p.MemoryMB > 8192 || storage+p.StorageGB > 500 {
		return ErrQuotaExceeded
	}
	return nil
}
func rtFor(provider, kind string) (catalog.ResourceType, error) { // simple builtin defaults for known types
	switch strings.ToLower(provider + "/" + kind) {
	case "db/postgresql":
		return catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}}}, nil
	case "db/redis":
		return catalog.ResourceType{Provider: "db", Kind: "redis", Name: "Redis", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}}}, nil
	case "messaging/mqtt":
		return catalog.ResourceType{Provider: "messaging", Kind: "mqtt", Name: "MQTT", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}}}, nil
	case "storage/s3":
		return catalog.ResourceType{Provider: "storage", Kind: "s3", Name: "S3", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 50}}}, nil
	case "security/keyvault":
		return catalog.ResourceType{Provider: "security", Kind: "keyvault", Name: "KeyVault", Plans: []catalog.Plan{{Name: "standard", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}}}, nil
	}
	return catalog.ResourceType{}, errors.New("unknown type")
}
