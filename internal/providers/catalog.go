package providers

import (
	"encoding/json"
	"strings"

	"path/filepath"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func anyOfProp(options ...map[string]any) map[string]any {
	opts := make([]any, 0, len(options))
	for _, o := range options {
		opts = append(opts, o)
	}
	return map[string]any{"anyOf": opts}
}

func stringArrayProp() map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
}

// credentialModeProp declares the credentialMode policy enum shared by the SQL,
// messaging and storage spec schemas. "static" (default) keeps a long-lived
// generated password; "lease" prefers a short-lived broker lease or MSI token
// gateway. The provider parser still rejects "lease" where it cannot reconcile.
func credentialModeProp() map[string]any {
	return map[string]any{"type": "string", "enum": []any{"static", "lease"}}
}

func permissionProp() map[string]any {
	return anyOfProp(
		map[string]any{"type": "string"},
		stringArrayProp(),
		map[string]any{"type": "object", "additionalProperties": map[string]any{"anyOf": []any{map[string]any{"type": "string"}, stringArrayProp()}}},
	)
}

func adminSpecProp() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"username":       map[string]any{"type": "string"},
			"name":           map[string]any{"type": "string"},
			"email":          map[string]any{"type": "string"},
			"passwordSecret": map[string]any{"type": "string"},
		},
	}
}

func oidcSpecProp() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"name":               map[string]any{"type": "string"},
			"issuer":             map[string]any{"type": "string"},
			"clientId":           map[string]any{"type": "string"},
			"clientSecretSecret": map[string]any{"type": "string"},
			"scopes":             stringArrayProp(),
			"enabled":            map[string]any{"type": "boolean"},
		},
	}
}

func userSpecProp() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"name":           map[string]any{"type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_-]{0,62}$"},
				"username":       map[string]any{"type": "string"},
				"databases":      stringArrayProp(),
				"privileges":     permissionProp(),
				"permissions":    permissionProp(),
				"passwordSecret": map[string]any{"type": "string"},
				"credentialMode": credentialModeProp(),
				"addresses":      stringArrayProp(),
				"queues":         stringArrayProp(),
				"topics":         stringArrayProp(),
			},
		},
	}
}

func clientSpecProp() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"name":           map[string]any{"type": "string"},
				"username":       map[string]any{"type": "string"},
				"clientId":       map[string]any{"type": "string"},
				"passwordSecret": map[string]any{"type": "string"},
				"credentialMode": credentialModeProp(),
				"permissions":    permissionProp(),
				"addresses":      stringArrayProp(),
				"queues":         stringArrayProp(),
				"topics":         stringArrayProp(),
			},
		},
	}
}

func namedObjectListProp(itemProps map[string]any) map[string]any {
	if _, ok := itemProps["name"]; !ok {
		itemProps["name"] = map[string]any{"type": "string"}
	}
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": itemProps,
		},
	}
}

func messagingAddressesProp() map[string]any {
	item := map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"name":        map[string]any{"type": "string"},
			"permissions": permissionProp(),
			"durable":     map[string]any{"type": "boolean"},
			"address":     map[string]any{"type": "string"},
			"queue":       map[string]any{"type": "string"},
			"topic":       map[string]any{"type": "string"},
		},
	}
	return anyOfProp(
		map[string]any{"type": "array", "items": anyOfProp(map[string]any{"type": "string"}, item)},
		map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
	)
}

func filesSpecProp() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": anyOfProp(
			map[string]any{"type": "string"},
			map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"content": map[string]any{"type": "string"},
					"mode":    map[string]any{"type": "integer"},
				},
			},
		),
	}
}

func edgeSpecProp() map[string]any {
	categories := make([]any, 0, 9)
	for _, c := range []string{"traversal", "dotfile", "scanner", "sqli", "xss", "lfi", "php-cgi", "php-code", "log4shell"} {
		categories = append(categories, c)
	}
	profiles := make([]any, 0, 6)
	for _, p := range []string{"browser", "api", "service", "upload", "streaming", "static"} {
		profiles = append(profiles, p)
	}
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"profile":            map[string]any{"type": "string", "enum": profiles},
			"rateLimitPerMinute": map[string]any{"type": "integer", "minimum": 1, "maximum": 100000},
			"maxUploadMb":        map[string]any{"type": "integer", "minimum": 1, "maximum": 2048},
			"exceptions": map[string]any{
				"type": "array", "maxItems": 20,
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"category": map[string]any{"type": "string", "enum": categories},
						"path":     map[string]any{"type": "string", "minLength": 1, "maxLength": 200, "pattern": `^/[A-Za-z0-9._~/-]+$`},
					},
					"required": []string{"category", "path"},
				},
			},
		},
	}
}

func serviceSpecSchema(provider, kind string, extra map[string]any) json.RawMessage {
	props := map[string]any{
		"image":     map[string]any{"type": "string", "pattern": `^[A-Za-z0-9][A-Za-z0-9._/:+-]*@sha256:[0-9a-fA-F]{64}$`},
		"edge":      edgeSpecProp(),
		"version":   map[string]any{"type": "string"},
		"exposure":  map[string]any{"type": "string"},
		"host":      map[string]any{"type": "string"},
		"storageGb": map[string]any{"type": "integer", "minimum": 1},
		"tls": anyOfProp(
			map[string]any{"type": "boolean"},
			map[string]any{"type": "object", "additionalProperties": map[string]any{"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "boolean"}}}},
		),
		"vault":           map[string]any{"type": "string"},
		"imagePullSecret": map[string]any{"type": "string"},
		"release": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"forge":      map[string]any{"type": "string", "minLength": 1},
				"repository": map[string]any{"type": "string", "minLength": 1},
				"asset":      map[string]any{"type": "string"},
				"track":      map[string]any{"type": "string", "enum": []any{"stable", ""}},
			},
			"required": []string{"forge", "repository"},
		},
		"serviceConnectors": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"name":     map[string]any{"type": "string", "minLength": 1},
					"resource": map[string]any{"type": "string", "minLength": 1},
				},
				"required": []string{"name", "resource"},
			},
		},
		"secrets": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
					"env":  map[string]any{"type": "string"},
					"path": map[string]any{"type": "string"},
					"mode": map[string]any{"type": "integer"},
				},
			},
		},
	}
	for k, v := range extra {
		if _, exists := props[k]; !exists {
			props[k] = v
		}
	}
	switch provider + "/" + kind {
	case "dev/git":
		props["admin"] = adminSpecProp()
		props["oidc"] = oidcSpecProp()
	case "sql/postgresql", "sql/mariadb", "sql/mysql", "db/postgresql":
		props["databases"] = namedObjectListProp(map[string]any{
			"name":      map[string]any{"type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_-]{0,62}$"},
			"owner":     map[string]any{"type": "string"},
			"encoding":  map[string]any{"type": "string"},
			"collation": map[string]any{"type": "string"},
			"charset":   map[string]any{"type": "string"},
		})
		props["users"] = userSpecProp()
	case "storage/s3", "storage/object":
		props["buckets"] = namedObjectListProp(map[string]any{
			"name":       map[string]any{"type": "string", "pattern": "^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$"},
			"versioning": anyOfProp(map[string]any{"type": "boolean"}, map[string]any{"type": "string"}),
		})
		props["credentialMode"] = credentialModeProp()
	case "storage/drive":
		props["admin"] = adminSpecProp()
		props["oidc"] = oidcSpecProp()
		props["editors"] = map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"eurooffice": map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"externalServer": map[string]any{"type": "string"},
						"secretSecret":   map[string]any{"type": "string"},
						"verifySSL":      map[string]any{"type": "boolean"},
					},
				},
				"drawio": map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"externalServer": map[string]any{"type": "string"},
					},
				},
			},
		}
		props["drive"] = map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"name":    map[string]any{"type": "string"},
				"quotaGb": map[string]any{"type": "integer"},
				"quotaMb": map[string]any{"type": "integer"},
			},
		}
		props["quotaGb"] = map[string]any{"type": "integer"}
		props["quotaMb"] = map[string]any{"type": "integer"}
		props["driveName"] = map[string]any{"type": "string"}
	case "office/eurooffice":
		// Office document servers use standard secrets/file mounts and fixed
		// runtime settings; no additional spec fields are accepted.
	case "messaging/broker", "messaging/eventbroker", "messaging/mqtt":
		props["users"] = userSpecProp()
		props["clients"] = clientSpecProp()
		props["addresses"] = messagingAddressesProp()
		props["queues"] = messagingAddressesProp()
		props["topics"] = messagingAddressesProp()
		props["permissions"] = permissionProp()
	case "network/vpn":
		props["peers"] = namedObjectListProp(map[string]any{
			"addresses":   stringArrayProp(),
			"address":     map[string]any{"type": "string"},
			"allowedIPs":  stringArrayProp(),
			"enabled":     map[string]any{"type": "boolean"},
			"description": map[string]any{"type": "string"},
		})
		props["server"] = map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"port":    map[string]any{"type": "integer"},
				"network": map[string]any{"type": "string"},
				"dns":     anyOfProp(map[string]any{"type": "string"}, stringArrayProp()),
			},
		}
		props["port"] = map[string]any{"type": "integer"}
		props["network"] = map[string]any{"type": "string"}
		props["dns"] = anyOfProp(map[string]any{"type": "string"}, stringArrayProp())
	case "web/static":
		props["files"] = filesSpecProp()
	case "compute/container-app":
		props["port"] = map[string]any{"type": "integer"}
		props["command"] = stringArrayProp()
		props["args"] = stringArrayProp()
		props["env"] = map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}
		props["workingDir"] = map[string]any{"type": "string"}
		props["user"] = map[string]any{"type": "string"}
		probeObj := map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"path": map[string]any{"type": "string"}, "port": map[string]any{"type": "integer"},
				"initialDelaySeconds": map[string]any{"type": "integer", "minimum": 0},
				"periodSeconds":       map[string]any{"type": "integer", "minimum": 0},
				"timeoutSeconds":      map[string]any{"type": "integer", "minimum": 0},
				"failureThreshold":    map[string]any{"type": "integer", "minimum": 0},
			},
		}
		props["probes"] = map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"path": map[string]any{"type": "string"}, "port": map[string]any{"type": "integer"},
				"initialDelaySeconds": map[string]any{"type": "integer", "minimum": 0},
				"periodSeconds":       map[string]any{"type": "integer", "minimum": 0},
				"timeoutSeconds":      map[string]any{"type": "integer", "minimum": 0},
				"failureThreshold":    map[string]any{"type": "integer", "minimum": 0},
				"readiness":           probeObj, "liveness": probeObj, "startup": probeObj,
			},
		}
		props["files"] = filesSpecProp()
		props["sidecars"] = map[string]any{
			"type": "array", "maxItems": 8,
			"items": map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "pattern": "^[a-z][a-z0-9-]{0,30}$"},
					"image":         map[string]any{"type": "string", "minLength": 1},
					"command":       stringArrayProp(),
					"args":          stringArrayProp(),
					"env":           map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"user":          map[string]any{"type": "string"},
					"files":         filesSpecProp(),
					"capabilities":  stringArrayProp(),
					"cpuMillicores": map[string]any{"type": "integer"},
					"memoryMb":      map[string]any{"type": "integer"},
				},
				"required": []string{"name", "image"},
			},
		}
	}
	return schema(props)
}

// DefaultStaticCaddyImage is pinned to the official Caddy 2.10 Alpine OCI
// index digest so static-site workloads are reproducible.
const DefaultStaticCaddyImage = images.Caddy210Alpine

func RegisterAll(cat *catalog.Registry, res *resources.Service, rt cloudruntime.Runtime, sec *secrets.Service, st *store.Store, stateDirs ...string) error {
	stateDir := ""
	if len(stateDirs) > 0 {
		stateDir = stateDirs[0]
	}
	registerType := func(rt catalog.ResourceType) error {
		return cat.Register(applyServiceMetadata(rt))
	}
	defs := []*simpleProvider{
		{rt: rt, sec: sec, image: images.Postgres17, port: cloudruntime.Port{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/postgresql/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secretEnvNames: map[string]string{"password": "POSTGRES_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"POSTGRES_DB": r.Name, "POSTGRES_USER": "app"}
		}, extra: func(r domain.Resource) map[string]any { return map[string]any{"database": r.Name, "username": "app"} }},
		{rt: rt, sec: sec, image: images.Valkey8, command: []string{"/bin/sh", "-c", "exec valkey-server --requirepass \"$VALKEY_PASSWORD\" --appendonly yes"}, port: cloudruntime.Port{Name: "valkey", ContainerPort: 6379, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}}, secretEnvNames: map[string]string{"password": "VALKEY_PASSWORD"}},
		{rt: rt, sec: sec, image: images.ActiveMQArtemis2570, port: cloudruntime.Port{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/artemis-instance"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 50}}, secretEnvNames: map[string]string{"password": "ARTEMIS_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"ARTEMIS_USER": "admin", "ARTEMIS_ANONYMOUS_LOGIN": "false"}
		}},
		{rt: rt, sec: sec, image: images.MinIO, command: []string{"minio", "server", "/data", "--console-address", ":9001"}, port: cloudruntime.Port{Name: "s3", ContainerPort: 9000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 256, StorageGB: 50}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 250}}, secretEnvNames: map[string]string{"password": "MINIO_ROOT_PASSWORD"}, env: func(r domain.Resource) map[string]string { return map[string]string{"MINIO_ROOT_USER": "app"} }, extra: func(r domain.Resource) map[string]any { return map[string]any{"accessKey": "app"} }},
	}
	meta := []struct {
		provider, kind, name string
		actions              []string
	}{
		{"db", "postgresql", "PostgreSQL", []string{"backup", "restore", "rotate-secret", "restart"}},
		{"db", "redis", "MiniCloud Cache (legacy)", []string{"rotate-secret", "restart"}},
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
		secretFileNames             map[string]secretFileDecl
		env                         func(r domain.Resource) map[string]string
		extra                       func(r domain.Resource) map[string]any
		actions                     []string
		specProps                   map[string]any
		imageFn                     func(r domain.Resource) string
		portFn                      func(r domain.Resource) cloudruntime.Port
	}{
		{provider: "cache", kind: "valkey", name: "MiniCloud Cache Valkey", image: images.Valkey8, command: []string{"/bin/sh", "-c", "exec valkey-server --requirepass \"$VALKEY_PASSWORD\" --appendonly yes"}, port: cloudruntime.Port{Name: "valkey", ContainerPort: 6379, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 128, StorageGB: 2}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}, {Name: "large", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 50}}, secrets: map[string]string{"password": "VALKEY_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"VALKEY_APPENDONLY": "yes"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "valkey", "protocol": "resp", "persistence": "aof"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}}},
		{provider: "cache", kind: "memcached", name: "MiniCloud Memcached", image: images.Memcached16, port: cloudruntime.Port{Name: "memcached", ContainerPort: 11211, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}, {Name: "medium", CPUMillicores: 100, MemoryMB: 256, StorageGB: 1}}, secrets: map[string]string{}, env: nil, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "memcached", "ephemeral": true, "tls": "sidecar"}
		}, actions: []string{"restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}}},
		{provider: "storage", kind: "object", name: "MiniCloud Object Storage", image: images.MinIO, command: []string{"minio", "server", "/data", "--console-address", ":9001"}, port: cloudruntime.Port{Name: "s3", ContainerPort: 9000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 256, StorageGB: 50}, {Name: "medium", CPUMillicores: 250, MemoryMB: 512, StorageGB: 250}}, secrets: map[string]string{}, secretFileNames: map[string]secretFileDecl{"password": {Env: "MINIO_ROOT_PASSWORD_FILE", Path: "password", Restart: true}}, env: func(r domain.Resource) map[string]string { return map[string]string{"MINIO_ROOT_USER": "app"} }, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "minio", "accessKey": "app", "protocols": []string{"s3", "blob-rest"}}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}, "protocols": stringArrayProp(), "versioning": anyOfProp(map[string]any{"type": "boolean"}, map[string]any{"type": "string"})}},
		{provider: "sql", kind: "postgresql", name: "MiniCloud SQL PostgreSQL", image: images.Postgres17, port: cloudruntime.Port{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/postgresql/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secrets: map[string]string{}, secretFileNames: map[string]secretFileDecl{"password": {Env: "POSTGRES_PASSWORD_FILE", Path: "password", Restart: true}}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"POSTGRES_DB": r.Name, "POSTGRES_USER": "app"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "postgresql", "database": r.Name, "username": "app"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}}},
		{provider: "sql", kind: "mariadb", name: "MiniCloud SQL MariaDB", image: images.MariaDB114, port: cloudruntime.Port{Name: "mariadb", ContainerPort: 3306, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/mysql"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 50}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}}, secrets: map[string]string{}, secretFileNames: map[string]secretFileDecl{"password": {Env: "MARIADB_ROOT_PASSWORD_FILE", Path: "password", Restart: true}}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"MARIADB_DATABASE": r.Name}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "mariadb", "database": r.Name, "username": "root"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"version": map[string]any{"type": "string"}, "storageGb": map[string]any{"type": "integer"}}},
		{provider: "messaging", kind: "eventbroker", name: "MiniCloud Messaging (legacy)", image: images.ActiveMQArtemis2570, port: cloudruntime.Port{Name: "amqp", ContainerPort: 5672, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/artemis-instance"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 512, StorageGB: 10}, {Name: "medium", CPUMillicores: 500, MemoryMB: 1024, StorageGB: 50}}, secrets: map[string]string{"password": "ARTEMIS_PASSWORD"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"ARTEMIS_USER": "admin", "ARTEMIS_ANONYMOUS_LOGIN": "false"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "activemq-artemis", "protocols": "amqp,jms,mqtt5"}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}}},
		{provider: "storage", kind: "drive", name: "MiniCloud Drive", image: images.SyncInServer271, command: []string{"/bin/sh", "-c", "i=0; while ! node server/infrastructure/database/scripts/check-db.js; do i=$((i+1)); [ \"$i\" -ge 180 ] && exit 1; sleep 1; done; node server/infrastructure/database/scripts/migrate.js && (node server/infrastructure/database/scripts/create-user.js --role admin --login minicloud-internal --email minicloud-internal@minicloud.local --password \"$MINICLOUD_INTERNAL_ADMIN_PASSWORD\" --permissions all || true) && exec node server/main.js"}, port: cloudruntime.Port{Name: "http", ContainerPort: 3000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/app/data"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}, {Name: "medium", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}, {Name: "large", CPUMillicores: 2000, MemoryMB: 2048, StorageGB: 500}}, secrets: map[string]string{"accessToken": "SYNCIN_AUTH_TOKEN_ACCESS_SECRET", "refreshToken": "SYNCIN_AUTH_TOKEN_REFRESH_SECRET"}, env: func(r domain.Resource) map[string]string {
			return map[string]string{"SYNCIN_SERVER_HOST": "0.0.0.0", "SYNCIN_SERVER_PORT": "3000", "SYNCIN_APPLICATIONS_FILES_DATAPATH": "/app/data"}
		}, extra: func(r domain.Resource) map[string]any {
			return map[string]any{"engine": "sync-in", "docsUrl": "/", "webdavUrl": "/dav", "driveName": r.Name}
		}, actions: []string{"backup", "restore", "rotate-secret", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}}},
		{provider: "office", kind: "eurooffice", name: "MiniCloud Euro-Office Document Server", image: images.EuroOfficeDocumentserver931, port: cloudruntime.Port{Name: "http", ContainerPort: 80, Protocol: "tcp"}, plans: []catalog.Plan{{Name: "small", CPUMillicores: 2000, MemoryMB: 4096, StorageGB: 10}}, secrets: map[string]string{}, env: nil, extra: nil, actions: []string{"backup", "restore", "restart"}, specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}}},
	}
	newDefs = append(newDefs,
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			secretFileNames             map[string]secretFileDecl
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "dev", kind: "git", name: "MiniCloud Git (Forgejo)", image: images.Forgejo13,
			// Run Forgejo directly as the mapped application UID instead of the
			// image's root s6 supervisor, which cannot write its lock files as
			// a non-root user. The wrapper creates the persistent layout and
			// applies the FORGEJO__ environment through environment-to-ini.
			command: []string{"/bin/sh", "-c", `mkdir -p /data/gitea/conf /data/gitea/log /data/git/.ssh && if [ ! -f /data/gitea/conf/app.ini ]; then APP_NAME='MiniCloud Git' RUN_MODE=prod DOMAIN=127.0.0.1 SSH_DOMAIN=127.0.0.1 HTTP_PORT=3000 ROOT_URL=http://127.0.0.1:3000/ DISABLE_SSH=true SSH_PORT=22 SSH_LISTEN_PORT=22 LFS_START_SERVER=false DB_TYPE=sqlite3 DB_HOST=localhost:3306 DB_NAME=gitea DB_USER=root DB_PASSWD='' INSTALL_LOCK=true DISABLE_REGISTRATION=true REQUIRE_SIGNIN_VIEW=true SECRET_KEY='' envsubst < /etc/templates/app.ini > /data/gitea/conf/app.ini; fi && environment-to-ini --config /data/gitea/conf/app.ini && exec /app/gitea/gitea web`},
			port:    cloudruntime.Port{Name: "http", ContainerPort: 3000, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/data"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}, {Name: "medium", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 100}, {Name: "large", CPUMillicores: 2000, MemoryMB: 2048, StorageGB: 500}},
			secrets: map[string]string{"secretKey": "FORGEJO__security__SECRET_KEY"},
			env: func(r domain.Resource) map[string]string {
				host := ""
				if len(r.Spec) > 0 {
					var sp struct {
						Host string `json:"host"`
					}
					if json.Unmarshal(r.Spec, &sp) == nil {
						host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(sp.Host)), ".")
					}
				}
				domainName := "127.0.0.1"
				rootURL := "http://127.0.0.1:3000/"
				if host != "" {
					domainName = host
					rootURL = "https://" + host + "/"
				}
				return map[string]string{
					"HOME": "/data/git", "GITEA_WORK_DIR": "/data/gitea", "GITEA_CUSTOM": "/data/gitea",
					"FORGEJO__server__HTTP_PORT": "3000", "FORGEJO__database__DB_TYPE": "sqlite3",
					"FORGEJO__actions__ENABLED":             "true",
					"FORGEJO__actions__DEFAULT_ACTIONS_URL": forgejoActionsDefaultURL(),
					"FORGEJO__security__INSTALL_LOCK":       "true", "FORGEJO__server__ROOT_URL": rootURL,
					"FORGEJO__server__DOMAIN": domainName, "FORGEJO__server__SSH_DOMAIN": domainName,
					"FORGEJO__server__DISABLE_SSH": "true", "FORGEJO__server__LANDING_PAGE": "login",
					"FORGEJO__service__DISABLE_REGISTRATION": "true",
					// Private-by-default Forgejo: anonymous users cannot view any page or API and
					// new repositories/users/organisations are private.
					"FORGEJO__service__REQUIRE_SIGNIN_VIEW":               "true",
					"FORGEJO__explore__REQUIRE_SIGNIN_VIEW":               "true",
					"FORGEJO__service_0X2E_explore__REQUIRE_SIGNIN_VIEW":  "true",
					"FORGEJO__repository__DEFAULT_PRIVATE":                "private",
					"FORGEJO__repository__FORCE_PRIVATE":                  "true",
					"FORGEJO__service__DEFAULT_USER_VISIBILITY":           "private",
					"FORGEJO__service__DEFAULT_ORG_VISIBILITY":            "private",
					"FORGEJO__service__DEFAULT_ALLOW_CREATE_ORGANIZATION": "false",
					"FORGEJO__admin__DISABLE_REGULAR_ORG_CREATION":        "true",
					"FORGEJO__oauth2_client__ENABLE_AUTO_REGISTRATION":    "true",
					"FORGEJO__oauth2_client__ACCOUNT_LINKING":             "auto",
				}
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
			secretFileNames             map[string]secretFileDecl
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "web", kind: "static", name: "MiniCloud Web Static", image: DefaultStaticCaddyImage,
			port: cloudruntime.Port{Name: "http", ContainerPort: 80, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/var/lib/minicloud-web"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}, {Name: "medium", CPUMillicores: 100, MemoryMB: 128, StorageGB: 5}},
			secrets: map[string]string{}, env: nil,
			extra: func(r domain.Resource) map[string]any {
				return map[string]any{"engine": "caddy-static", "docsUrl": "/"}
			},
			actions:   []string{"backup", "restore", "restart", "check-release"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			secretFileNames             map[string]secretFileDecl
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "messaging", kind: "broker", name: "MiniCloud MQTT / EventBroker (ActiveMQ Artemis)", image: images.ActiveMQArtemis2570,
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
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}, "tls": map[string]any{"type": "boolean"}, "consoleHost": map[string]any{"type": "string"}},
		},
		struct {
			provider, kind, name, image string
			command                     []string
			port                        cloudruntime.Port
			volume                      cloudruntime.Volume
			plans                       []catalog.Plan
			secrets                     map[string]string
			secretFileNames             map[string]secretFileDecl
			env                         func(r domain.Resource) map[string]string
			extra                       func(r domain.Resource) map[string]any
			actions                     []string
			specProps                   map[string]any
			imageFn                     func(r domain.Resource) string
			portFn                      func(r domain.Resource) cloudruntime.Port
		}{
			provider: "network", kind: "vpn", name: "MiniCloud VPN (wg-easy)", image: images.WGEasy15,
			port: cloudruntime.Port{Name: "http", ContainerPort: 51821, Protocol: "tcp"}, volume: cloudruntime.Volume{Name: "data", ContainerPath: "/etc/wireguard"},
			plans:   []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 1}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 5}},
			secrets: map[string]string{"password": "INIT_PASSWORD"},
			env: func(r domain.Resource) map[string]string {
				return map[string]string{
					// The pod-local TLS sidecar terminates TLS, so wg-easy must
					// speak plain HTTP inside the pod and mark cookies insecure.
					"INSECURE": "true", "PORT": "51821", "HOST": "0.0.0.0",
					"INIT_ENABLED": "true", "INIT_USERNAME": "admin",
					"INIT_HOST": "127.0.0.1", "INIT_PORT": "51820",
					"INIT_IPV4_CIDR": "10.8.0.0/24", "INIT_IPV6_CIDR": "fdcc:ad94:bacf:61a3::/64",
					"DISABLE_IPV6": "true",
				}
			},
			extra:     func(r domain.Resource) map[string]any { return map[string]any{"engine": "wg-easy", "docsUrl": "/"} },
			actions:   []string{"backup", "restore", "rotate-secret", "restart"},
			specProps: map[string]any{"storageGb": map[string]any{"type": "integer"}, "exposure": map[string]any{"type": "string"}},
		},
	)
	for _, d := range newDefs {
		sp := &simpleProvider{rt: rt, sec: sec, st: st, image: d.image, command: d.command, port: d.port, volume: d.volume, plans: d.plans, secretEnvNames: d.secrets, secretFileNames: d.secretFileNames, env: d.env, extra: d.extra, imageFn: d.imageFn, portFn: d.portFn}
		secretNames := make([]string, 0, len(d.secrets)+len(d.secretFileNames))
		for n := range d.secrets {
			secretNames = append(secretNames, n)
		}
		for n := range d.secretFileNames {
			secretNames = append(secretNames, n)
		}
		rtType := applyServiceMetadata(catalog.ResourceType{Provider: d.provider, Kind: d.kind, Name: d.name, Versions: []string{"v1"}, SpecSchema: serviceSpecSchema(d.provider, d.kind, d.specProps), Plans: d.plans, SecretNames: secretNames, Actions: d.actions})
		if err := cat.Register(rtType); err != nil {
			return err
		}
		sp.typ = rtType
		var registered resources.Provider = sp
		if d.provider == "dev" && d.kind == "git" {
			registered = &gitProvider{simpleProvider: sp}
		}
		sp.stateDir = stateDir
		if d.provider == "sql" && (d.kind == "postgresql" || d.kind == "mariadb") {
			root := ""
			if stateDir != "" {
				root = filepath.Join(stateDir, "pki", "trust-bundle.pem")
			}
			registered = &sqlProvider{simpleProvider: sp, postgresRootCert: root}
		}
		if d.provider == "storage" && (d.kind == "s3" || d.kind == "object") {
			registered = &s3Provider{simpleProvider: sp}
		}
		if d.provider == "storage" && d.kind == "drive" {
			configureSyncInRuntime(sp)
			registered = &driveProvider{simpleProvider: sp, adminFactory: openDriveAdmin}
		}
		if d.provider == "office" && d.kind == "eurooffice" {
			configureEuroOfficeRuntime(sp)
			registered = &officeProvider{simpleProvider: sp}
		}
		if d.provider == "messaging" {
			configureArtemisRuntime(sp)
			registered = &messagingProvider{simpleProvider: sp, adminFactory: openMessagingAdmin, declarative: true}
		}
		if d.provider == "network" && d.kind == "vpn" {
			configureVPNRuntime(sp)
			registered = &vpnProvider{simpleProvider: sp, adminFactory: openVPNAdmin}
		}
		res.RegisterProvider(d.provider, d.kind, registered)
		if d.provider == "messaging" && d.kind == "broker" {
			legacy := rtType
			legacy.Kind = "artemis"
			legacy.Name = "MiniCloud Messaging (legacy)"
			legacy = applyServiceMetadata(legacy)
			if err := cat.Register(legacy); err != nil {
				return err
			}
			res.RegisterProvider("messaging", "artemis", sp)
		}
		if d.provider == "sql" && d.kind == "mariadb" {
			legacy := rtType
			legacy.Kind = "mysql"
			legacy.Name = "MiniCloud SQL MySQL (legacy)"
			legacy = applyServiceMetadata(legacy)
			if err := cat.Register(legacy); err != nil {
				return err
			}
			res.RegisterProvider("sql", "mysql", registered)
		}
	}
	if err := registerDBStudioProvider(cat, res, rt, sec, st, stateDir); err != nil {
		return err
	}
	dnsZone := &dnsZoneProvider{}
	if err := registerType(catalog.ResourceType{Provider: "network", Kind: "dns-zone", Name: "MiniCloud DNS Zone", Versions: []string{"v1"}, SpecSchema: serviceSpecSchema("network", "dns-zone", map[string]any{"domain": map[string]any{"type": "string"}}), Plans: []catalog.Plan{{Name: "standard", CPUMillicores: 0, MemoryMB: 0, StorageGB: 0}}, Actions: []string{"put-record", "delete-record"}}); err != nil {
		return err
	}
	res.RegisterProvider("network", "dns-zone", dnsZone)

	ca := &containerAppProvider{rt: rt, sec: sec, st: st, stateDir: stateDir}
	caType := catalog.ResourceType{Provider: "compute", Kind: "container-app", Name: "MiniCloud Container App", Versions: []string{"v1"},
		SpecSchema: serviceSpecSchema("compute", "container-app", nil),
		Plans:      []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 1}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 5}, {Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 20}},
		Actions:    []string{"restart", "backup", "restore", "rotate-secret", "check-release"},
	}
	if err := registerType(caType); err != nil {
		return err
	}
	res.RegisterProvider("compute", "container-app", ca)

	agentProv := &pipelinesAgentProvider{rt: rt, sec: sec, st: st, stateDir: stateDir}
	agentType := catalog.ResourceType{
		Provider: "pipelines", Kind: "agent", Name: "MiniCloud Pipelines Agent", Versions: []string{"v1"},
		SpecSchema: serviceSpecSchema("pipelines", "agent", map[string]any{
			"git":         map[string]any{"type": "string", "minLength": 1},
			"labels":      stringArrayProp(),
			"capacity":    map[string]any{"type": "integer", "minimum": 0, "maximum": 64},
			"description": map[string]any{"type": "string"},
		}),
		Plans:   []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 5}, {Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}},
		Actions: []string{"restart"},
	}
	if err := registerType(agentType); err != nil {
		return err
	}
	res.RegisterProvider("pipelines", "agent", agentProv)

	kv := &keyVaultProvider{sec: sec, repo: keyvault.NewDBRepository(st, sec), stateDir: stateDir}
	kvType := catalog.ResourceType{Provider: "security", Kind: "keyvault", Name: "KeyVault", Versions: []string{"v1"}, SpecSchema: serviceSpecSchema("security", "keyvault", map[string]any{"tier": map[string]any{"type": "string"}}), Plans: []catalog.Plan{{Name: "standard", CPUMillicores: 50, MemoryMB: 64, StorageGB: 1}}, Actions: []string{"put-secret", "rotate-secret"}}
	if err := registerType(kvType); err != nil {
		return err
	}
	res.RegisterProvider("security", "keyvault", kv)

	notifyProv := &notifyProvider{sec: sec, st: st}
	notifyType := applyServiceMetadata(catalog.ResourceType{
		Provider: "notify", Kind: "notify", Name: "MiniCloud Notify", Versions: []string{"v1"},
		SpecSchema: serviceSpecSchema("notify", "notify", nil),
		Plans:      []catalog.Plan{{Name: "small", CPUMillicores: 0, MemoryMB: 0, StorageGB: 1}, {Name: "medium", CPUMillicores: 0, MemoryMB: 0, StorageGB: 10}},
		Actions:    []string{"put-channel", "delete-channel", "publish", "clear-messages", "restart"},
	})
	if err := cat.Register(notifyType); err != nil {
		return err
	}
	res.RegisterProvider("notify", "notify", notifyProv)
	legacyNotify := notifyType
	legacyNotify.Kind = "gotify"
	legacyNotify.Name = "MiniCloud Notify (legacy)"
	legacyNotify = applyServiceMetadata(legacyNotify)
	if err := cat.Register(legacyNotify); err != nil {
		return err
	}
	res.RegisterProvider("notify", "gotify", notifyProv)

	for i, p := range defs {
		m := meta[i]
		p.st = st
		p.stateDir = stateDir
		secretNames := make([]string, 0, len(p.secretEnvNames))
		for n := range p.secretEnvNames {
			secretNames = append(secretNames, n)
		}
		rtType := applyServiceMetadata(catalog.ResourceType{Provider: m.provider, Kind: m.kind, Name: m.name, Versions: []string{"v1"}, SpecSchema: serviceSpecSchema(m.provider, m.kind, nil), Plans: p.plans, SecretNames: secretNames, Actions: m.actions})
		if err := cat.Register(rtType); err != nil {
			return err
		}
		p.typ = rtType
		var registered resources.Provider = p
		if m.provider == "storage" && m.kind == "s3" {
			registered = &s3Provider{simpleProvider: p}
		}
		if m.provider == "messaging" {
			configureArtemisRuntime(p)
			registered = &messagingProvider{simpleProvider: p, adminFactory: openMessagingAdmin, declarative: true}
		}
		res.RegisterProvider(m.provider, m.kind, registered)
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
