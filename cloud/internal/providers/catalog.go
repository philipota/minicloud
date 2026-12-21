package providers

import (
	"encoding/json"

	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
)

func RegisterAll(cat *catalog.Registry, res *resources.Service, rt cloudruntime.Runtime, sec *secrets.Service) error {
	spec := schema(map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer", "minimum": 1}, "exposure": map[string]any{"type": "string"}})
	defs := []*simpleProvider{
		{rt: rt, sec: sec, image: "docker.io/library/postgres:17", port: cloudruntime.Port{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/postgresql/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secretEnvNames: map[string]string{"password": "POSTGRES_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"POSTGRES_DB": r.Name, "POSTGRES_USER": "app"}
		}, extra: func(r domain.Resource) map[string]any { return map[string]any{"database": r.Name, "username": "app"} }},
		{rt: rt, sec: sec, image: "docker.io/library/redis:7", command: []string{"/bin/sh", "-c", "exec redis-server --requirepass \"$REDIS_PASSWORD\" --appendonly yes"}, port: cloudruntime.Port{Name: "redis", ContainerPort: 6379, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}}, secretEnvNames: map[string]string{"password": "REDIS_PASSWORD"}},
		{rt: rt, sec: sec, image: "docker.io/library/eclipse-mosquitto:2", port: cloudruntime.Port{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/mosquitto/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}, secretEnvNames: map[string]string{"password": "MQTT_PASSWORD"}},
		{rt: rt, sec: sec, image: "docker.io/minio/minio:RELEASE.2025-09-07T16-13-09Z", command: []string{"minio", "server", "/data", "--console-address", ":9001"}, port: cloudruntime.Port{Name: "s3", ContainerPort: 9000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 256, StorageGB: 50}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 250}}, secretEnvNames: map[string]string{"password": "MINIO_ROOT_PASSWORD"}, env: func(r domain.Resource) map[string]string { return map[string]string{"MINIO_ROOT_USER": "app"} }, extra: func(r domain.Resource) map[string]any { return map[string]any{"accessKey": "app"} }},
	}
	meta := []struct {
		provider, kind, name string
		actions              []string
	}{
		{"db", "postgresql", "PostgreSQL", []string{"backup", "restore", "rotate-secret", "restart"}},
		{"db", "redis", "Redis", []string{"flush", "rotate-secret", "restart"}},
		{"messaging", "mqtt", "MQTT", []string{"rotate-secret", "restart"}},
		{"storage", "s3", "S3", []string{"rotate-secret"}},
	}
	kv := &keyVaultProvider{sec: sec}
	kvType := catalog.ResourceType{Provider: "security", Kind: "keyvault", Name: "KeyVault", Versions: []string{"v1"}, SpecSchema: schema(map[string]any{"tier": map[string]any{"type": "string"}}), Plans: []catalog.Plan{{Name: "standard", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}}, Actions: []string{"put-secret", "rotate-secret"}}
	if err := cat.Register(kvType); err != nil {
		return err
	}
	res.RegisterProvider("security", "keyvault", kv)
	for i, p := range defs {
		m := meta[i]
		secretNames := make([]string, 0, len(p.secretEnvNames))
		for n := range p.secretEnvNames {
			secretNames = append(secretNames, n)
		}
		rtType := catalog.ResourceType{Provider: m.provider, Kind: m.kind, Name: m.name, Versions: []string{"v1"}, SpecSchema: spec, Plans: p.plans, SecretNames: secretNames, Actions: m.actions}
		if err := cat.Register(rtType); err != nil {
			return err
		}
		p.typ = rtType
		res.RegisterProvider(m.provider, m.kind, p)
	}
	return nil
}

var _ = json.RawMessage{}
