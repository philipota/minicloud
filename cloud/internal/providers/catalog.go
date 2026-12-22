package providers

import (
	"encoding/json"

	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func RegisterAll(cat *catalog.Registry, res *resources.Service, rt cloudruntime.Runtime, sec *secrets.Service, st *store.Store) error {
	spec := schema(map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer", "minimum": 1}, "exposure": map[string]any{"type": "string"}})
	defs := []*simpleProvider{
		{rt: rt, sec: sec, image: "docker.io/library/postgres:17", port: cloudruntime.Port{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/postgresql/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secretEnvNames: map[string]string{"password": "POSTGRES_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"POSTGRES_DB": r.Name, "POSTGRES_USER": "app"}
		}, extra: func(r domain.Resource) map[string]any { return map[string]any{"database": r.Name, "username": "app"} }},
		{rt: rt, sec: sec, image: "docker.io/valkey/valkey:8", command: []string{"/bin/sh", "-c", "exec valkey-server --requirepass \"$REDIS_PASSWORD\" --appendonly yes"}, port: cloudruntime.Port{Name: "redis", ContainerPort: 6379, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}}, secretEnvNames: map[string]string{"password": "REDIS_PASSWORD"}},
		{rt: rt, sec: sec, image: "docker.io/library/eclipse-mosquitto:2", port: cloudruntime.Port{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/mosquitto/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}, secretEnvNames: map[string]string{"password": "MQTT_PASSWORD"}},
		{rt: rt, sec: sec, image: "docker.io/minio/minio:RELEASE.2025-09-07T16-13-09Z", command: []string{"minio", "server", "/data", "--console-address", ":9001"}, port: cloudruntime.Port{Name: "s3", ContainerPort: 9000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 256, StorageGB: 50}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 250}}, secretEnvNames: map[string]string{"password": "MINIO_ROOT_PASSWORD"}, env: func(r domain.Resource) map[string]string { return map[string]string{"MINIO_ROOT_USER": "app"} }, extra: func(r domain.Resource) map[string]any { return map[string]any{"accessKey": "app"} }},
	}
	meta := []struct {
		provider, kind, name string
		actions              []string
	}{
		{"db", "postgresql", "PostgreSQL", []string{"backup", "restore", "rotate-secret", "restart"}},
		{"db", "redis", "MiniCloud Redis (Valkey)", []string{"flush", "rotate-secret", "restart"}},
		{"messaging", "mqtt", "MiniCloud MQTT (Mosquitto prototype)", []string{"rotate-secret", "restart"}},
		{"storage", "s3", "S3", []string{"rotate-secret"}},
	}
	// Service verticals: SQL, S3 (existing storage), EventBroker, Drive, Container App, DNS.
	newDefs := []struct {
		provider, kind, name, image string
		command                     []string
		port                        cloudruntime.Port
		volume                      cloudruntime.Volume
		plans                       []catalog.Plan
		secrets                     map[string]string
		env                         func(r domain.Resource) map[string]string
		extra                       func(r domain.Resource) map[string]any
		actions                     []string
		specProps                   map[string]any
		imageFn                     func(r domain.Resource) string
		portFn                      func(r domain.Resource) cloudruntime.Port
	}{
		{provider: "sql", kind: "postgresql", name: "MiniCloud SQL PostgreSQL", image: "docker.io/library/postgres:17", port: cloudruntime.Port{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/postgresql/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secrets: map[string]string{"password": "POSTGRES_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"POSTGRES_DB": r.Name, "POSTGRES_USER": "app"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "postgresql", "database": r.Name, "username": "app"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}}},
		{provider: "sql", kind: "mysql", name: "MiniCloud SQL MySQL", image: "docker.io/library/mysql:8.4", port: cloudruntime.Port{Name: "mysql", ContainerPort: 3306, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/mysql"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secrets: map[string]string{"password": "MYSQL_ROOT_PASSWORD"}, env: func(r domain.Resource) map[string]string { return map[string]string{"MYSQL_DATABASE": r.Name} }, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "mysql", "database": r.Name, "username": "root"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer"}}},
		{provider: "messaging", kind: "eventbroker", name: "MiniCloud EventBroker (NATS JetStream)", image: "docker.io/library/nats:2.11", command: []string{"/bin/sh", "-c", "exec nats-server -js -sd /data --auth \"$NATS_TOKEN\""}, port: cloudruntime.Port{Name: "nats", ContainerPort: 4222, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}, {Name: "large", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 50}}, secrets: map[string]string{"token": "NATS_TOKEN"}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "nats-jetstream", "namespace": r.Name, "protocol": "nats"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "retention": map[string]any{"type": "string"}, "exposure": map[string]any{"type": "string"}}},
		{provider: "storage", kind: "drive", name: "MiniCloud Drive (Sync-in, Google Drive / OneDrive)", image: "docker.io/syncin/sync-in:latest", port: cloudruntime.Port{Name: "http", ContainerPort: 3000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}, {Name: "medium", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}, {Name: "large", CPUMillicores: 2000, MemoryMB: 2048, StorageGB: 500}}, secrets: map[string]string{"token": "SYNCIN_JWT_SECRET"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"SYNCIN_PORT": "3000", "SYNCIN_URL": "http://127.0.0.1:3000", "SYNCIN_DATA_DIR": "/data"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "sync-in", "docsUrl": "/", "webdavUrl": "/dav", "driveName": r.Name}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}}},
	}
	newDefs = append(newDefs,
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "dev", kind: "git", name: "MiniCloud Git (Forgejo)", image: "codeberg.org/forgejo/forgejo:13",
			port: cloudruntime.Port{Name: "http", ContainerPort: 3000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}, {Name: "medium", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}, {Name: "large", CPUMillicores: 2000, MemoryMB: 2048, StorageGB: 500}},
			secrets: map[string]string{"secretKey": "FORGEJO__security__SECRET_KEY"},
			env: func(r domain.Resource) map[string]string {
				return map[string]string{"FORGEJO__server__HTTP_PORT": "3000", "FORGEJO__database__DB_TYPE": "sqlite3", "FORGEJO__security__INSTALL_LOCK": "true", "FORGEJO__server__ROOT_URL": "http://127.0.0.1:3000/"}
			},
			extra: func(r domain.Resource) map[string]any {
				return map[string]any{"engine": "forgejo", "docsUrl": "/", "gitUrl": "/"}
			},
			actions:   []string{"backup", "restore", "rotate-secret", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "notify", kind: "gotify", name: "MiniCloud Notify (Gotify)", image: "docker.io/gotify/server:3.0",
			port: cloudruntime.Port{Name: "http", ContainerPort: 8080, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/app/data"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}},
			secrets: map[string]string{"password": "GOTIFY_DEFAULTUSER_PASS"},
			env: func(r domain.Resource) map[string]string {
				return map[string]string{"GOTIFY_DEFAULTUSER_NAME": "admin"}
			},
			extra: func(r domain.Resource) map[string]any {
				return map[string]any{"engine": "gotify", "docsUrl": "/", "apiUrl": "/message"}
			},
			actions:   []string{"backup", "restore", "rotate-secret", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "web", kind: "static", name: "MiniCloud Web Static", image: "docker.io/library/nginx:1.29-alpine",
			port: cloudruntime.Port{Name: "http", ContainerPort: 80, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/usr/share/nginx/html"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}, {Name: "medium", CPUMillicores: 100, MemoryMB: 128, StorageGB: 5}},
			secrets: map[string]string{}, env: nil,
			extra: func(r domain.Resource) map[string]any {
				return map[string]any{"engine": "nginx-static", "docsUrl": "/"}
			},
			actions:   []string{"backup", "restore", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "messaging", kind: "artemis", name: "MiniCloud MQTT / EventBroker (ActiveMQ Artemis)", image: "docker.io/apache/artemis:2.57.0",
			port: cloudruntime.Port{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/artemis-instance"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 2048, StorageGB: 100}},
			secrets: map[string]string{"password": "ARTEMIS_PASSWORD"},
			env: func(r domain.Resource) map[string]string {
				return map[string]string{"ARTEMIS_USER": "admin", "ARTEMIS_ANONYMOUS_LOGIN": "false"}
			},
			extra: func(r domain.Resource) map[string]any {
				return map[string]any{"engine": "activemq-artemis", "protocols": "mqtt5,amqp,core", "consoleUrl": "/console"}
			},
			actions:   []string{"backup", "restore", "rotate-secret", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "network", kind: "vpn", name: "MiniCloud VPN (wg-easy)", image: "ghcr.io/wg-easy/wg-easy:15",
			port: cloudruntime.Port{Name: "http", ContainerPort: 51821, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/etc/wireguard"},
			plans:     []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 1}, {Name: "medium", CPUMillicores: 250, MemoryMB: 256, StorageGB: 5}},
			secrets:   map[string]string{"password": "PASSWORD"},
			extra:     func(r domain.Resource) map[string]any { return map[string]any{"engine": "wg-easy", "docsUrl": "/"} },
			actions:   []string{"backup", "restore", "rotate-secret", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
	)
	for _, d := range newDefs {
		sp := &simpleProvider{rt: rt, sec: sec, image: d.image, command: d.command, port: d.port, volume: d.volume, plans: d.plans, secretEnvNames: d.secrets, env: d.env, extra: d.extra, imageFn: d.imageFn, portFn: d.portFn}
		secretNames := make([]string, 0, len(d.secrets))
		for n := range d.secrets {
			secretNames = append(secretNames, n)
		}
		rtType := catalog.ResourceType{Provider: d.provider, Kind: d.kind, Name: d.name, Versions: []string{"v1"}, SpecSchema: schema(d.specProps), Plans: d.plans, SecretNames: secretNames, Actions: d.actions}
		if err := cat.Register(rtType); err != nil {
			return err
		}
		sp.typ = rtType
		res.RegisterProvider(d.provider, d.kind, sp)
	}
	dnsZone := &dnsZoneProvider{}
	if err := cat.Register(catalog.ResourceType{Provider: "network", Kind: "dns-zone", Name: "MiniCloud DNS Zone", Versions: []string{"v1"}, SpecSchema: schema(map[string]any{"domain": map[string]any{"type": "string"}}), Plans: []catalog.Plan{{Name: "standard", CPUMillicores: 0, MemoryMB: 0, StorageGB: 0}}, Actions: []string{"put-record", "delete-record"}}); err != nil {
		return err
	}
	res.RegisterProvider("network", "dns-zone", dnsZone)

	ca := &containerAppProvider{rt: rt, sec: sec, st: st}
	caType := catalog.ResourceType{Provider: "compute", Kind: "container-app", Name: "MiniCloud Container App", Versions: []string{"v1"},
		SpecSchema: schema(map[string]any{
			"image":      map[string]any{"type": "string"},
			"port":       map[string]any{"type": "integer"},
			"command":    map[string]any{"type": "array"},
			"args":       map[string]any{"type": "array"},
			"env":        map[string]any{"type": "object"},
			"workingDir": map[string]any{"type": "string"},
			"user":       map[string]any{"type": "string"},
			"vault":      map[string]any{"type": "string"},
			"secrets":    map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "env": map[string]any{"type": "string"}, "path": map[string]any{"type": "string"}, "mode": map[string]any{"type": "integer"}}}},
			"probes":     map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}},
			"storageGb":  map[string]any{"type": "integer"},
			"exposure":   map[string]any{"type": "string"},
		}),
		Plans:   []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 1}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 5}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 20}},
		Actions: []string{"restart", "backup", "restore", "rotate-secret"},
	}
	if err := cat.Register(caType); err != nil {
		return err
	}
	res.RegisterProvider("compute", "container-app", ca)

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

func specString(r domain.Resource, key string) string {
	var m map[string]any
	_ = json.Unmarshal(r.Spec, &m)
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
