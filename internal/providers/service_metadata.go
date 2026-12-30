package providers

import "github.com/philipota/minicloud/internal/catalog"

type serviceMetadata struct {
	Service        string
	ServiceVersion string
	Name           string
	Description    string
	Capabilities   []string
	Backend        string
	BackendVersion string
	Hidden         bool
}

const serviceVersion2026 = "2026.1"

var serviceMetadataByType = map[string]serviceMetadata{
	"sql/postgresql": {
		Service: "sql", ServiceVersion: serviceVersion2026, Name: "MiniCloud SQL PostgreSQL",
		Description:  "Base de données relationnelle managée avec sauvegardes et secrets générés.",
		Capabilities: []string{"sql", "backup", "restore", "tls", "secrets"},
		Backend:      "postgresql", BackendVersion: "17",
	},
	"sql/mariadb": {
		Service: "sql", ServiceVersion: serviceVersion2026, Name: "MiniCloud SQL MariaDB",
		Description:  "Base de données relationnelle MariaDB managée derrière le contrat SQL MiniCloud.",
		Capabilities: []string{"sql", "backup", "restore", "tls", "secrets"},
		Backend:      "mariadb", BackendVersion: "11.4",
	},
	"sql/mysql": {
		Service: "sql", ServiceVersion: serviceVersion2026, Name: "MiniCloud SQL MySQL (legacy)",
		Description:  "Alias legacy redirigé vers MariaDB ; MySQL n'est plus déployé.",
		Capabilities: []string{"sql", "backup", "restore", "tls", "secrets"},
		Backend:      "mariadb", BackendVersion: "11.4", Hidden: true,
	},
	"db/postgresql": {
		Service: "sql", ServiceVersion: "2025.1", Name: "PostgreSQL (legacy)",
		Description:  "Ancien type prototype conservé pour compatibilité interne.",
		Capabilities: []string{"sql", "backup", "restore"},
		Backend:      "postgresql", BackendVersion: "17", Hidden: true,
	},
	"cache/valkey": {
		Service: "cache", ServiceVersion: serviceVersion2026, Name: "MiniCloud Cache Valkey",
		Description:  "Cache clé/valeur persistant Valkey avec mot de passe généré et sauvegardes.",
		Capabilities: []string{"cache", "valkey", "persistence", "secrets", "tls", "backup"},
		Backend:      "valkey", BackendVersion: "8",
	},
	"cache/memcached": {
		Service: "cache", ServiceVersion: serviceVersion2026, Name: "MiniCloud Memcached",
		Description:  "Cache mémoire éphémère Memcached exposé uniquement via TLS interne.",
		Capabilities: []string{"cache", "memcached", "ephemeral", "tls"},
		Backend:      "memcached", BackendVersion: "1.6",
	},
	"db/redis": {
		Service: "cache", ServiceVersion: "2025.1", Name: "MiniCloud Cache (legacy)",
		Description:  "Ancien alias Redis redirigé vers Valkey, masqué du catalogue public.",
		Capabilities: []string{"cache", "persistence"},
		Backend:      "valkey", BackendVersion: "8", Hidden: true,
	},
	"storage/object": {
		Service: "s3", ServiceVersion: serviceVersion2026, Name: "MiniCloud Object Storage",
		Description:  "Stockage objet unifié MinIO exposant S3 et Blob REST sur les mêmes buckets.",
		Capabilities: []string{"object-storage", "s3", "blob-rest", "tls", "secrets", "backup"},
		Backend:      "minio", BackendVersion: "RELEASE.2025-09-07",
	},
	"storage/s3": {
		Service: "s3", ServiceVersion: "2025.1", Name: "MiniCloud S3 (legacy)",
		Description:  "Ancien alias S3 conservé pour compatibilité vers MiniCloud Object Storage.",
		Capabilities: []string{"object-storage", "s3"},
		Backend:      "minio", BackendVersion: "RELEASE.2025-09-07", Hidden: true,
	},
	"storage/drive": {
		Service: "drive", ServiceVersion: serviceVersion2026, Name: "MiniCloud Drive",
		Description:  "Espace de fichiers synchronisé avec API documentaire et WebDAV.",
		Capabilities: []string{"files", "webdav", "sync", "backup"},
		Backend:      "sync-in", BackendVersion: "2.7.1",
	},
	"office/documentserver": {
		Service: "office", ServiceVersion: serviceVersion2026, Name: "MiniCloud Office Document Server",
		Description:  "Serveur d'édition de documents bureautiques pour le Drive, avec secrets et stockage persistant.",
		Capabilities: []string{"documents", "office", "editors", "secrets", "backup"},
		Backend:      "onlyoffice", BackendVersion: "10.0.0.1",
	},
	"office/eurooffice": {
		Service: "office", ServiceVersion: serviceVersion2026, Name: "MiniCloud Euro-Office Document Server",
		Description:  "Serveur d'édition de documents bureautiques Euro-Office (fork FOSS d'OnlyOffice) pour le Drive, avec secrets et stockage persistant.",
		Capabilities: []string{"documents", "office", "editors", "secrets", "backup"},
		Backend:      "eurooffice", BackendVersion: "9.3.1",
	},
	"messaging/broker": {
		Service: "messaging", ServiceVersion: serviceVersion2026, Name: "MiniCloud Messaging",
		Description:  "Courtier de messages managé pour files, événements et MQTT.",
		Capabilities: []string{"mqtt5", "amqp", "queues", "events", "tls", "backup"},
		Backend:      "activemq-artemis", BackendVersion: "2.57.0",
	},
	"messaging/artemis": {
		Service: "messaging", ServiceVersion: "2025.1", Name: "MiniCloud Messaging (legacy)",
		Description:  "Ancien alias Artemis conservé pour compatibilité interne.",
		Capabilities: []string{"mqtt5", "amqp", "queues", "events"},
		Backend:      "activemq-artemis", BackendVersion: "2.57.0", Hidden: true,
	},
	"messaging/eventbroker": {
		Service: "messaging", ServiceVersion: "2025.1", Name: "MiniCloud Messaging (legacy)",
		Description:  "Ancien alias événements redirigé vers ActiveMQ Artemis, masqué du catalogue public.",
		Capabilities: []string{"events", "amqp", "mqtt5"},
		Backend:      "activemq-artemis", BackendVersion: "2.57.0", Hidden: true,
	},
	"messaging/mqtt": {
		Service: "messaging", ServiceVersion: "2025.1", Name: "MiniCloud Messaging (legacy)",
		Description:  "Ancien alias MQTT redirigé vers ActiveMQ Artemis, masqué du catalogue public.",
		Capabilities: []string{"mqtt5", "amqp"},
		Backend:      "activemq-artemis", BackendVersion: "2.57.0", Hidden: true,
	},
	"compute/container-app": {
		Service: "container-app", ServiceVersion: serviceVersion2026, Name: "MiniCloud Container App",
		Description:  "Application conteneurisée managée avec secrets, sondes et identité système.",
		Capabilities: []string{"containers", "secrets", "probes", "identity", "backup"},
		Backend:      "oci", BackendVersion: "1.0",
	},
	"network/dns-zone": {
		Service: "dns", ServiceVersion: serviceVersion2026, Name: "MiniCloud DNS",
		Description:  "Zone DNS autoritaire managée par le control plane, sans composant externe.",
		Capabilities: []string{"authoritative-dns", "records", "a", "aaaa", "cname", "mx", "txt"},
		Backend:      "native", BackendVersion: "1",
	},
	"network/vpn": {
		Service: "vpn", ServiceVersion: serviceVersion2026, Name: "MiniCloud VPN",
		Description:  "Passerelle VPN managée pour l'accès privé au tenant.",
		Capabilities: []string{"wireguard", "secrets", "backup"},
		Backend:      "wg-easy", BackendVersion: "15",
	},
	"security/keyvault": {
		Service: "vault", ServiceVersion: serviceVersion2026, Name: "MiniCloud KeyVault",
		Description:  "Coffre de secrets natif MiniCloud avec chiffrement AES-GCM et rotation.",
		Capabilities: []string{"secrets", "versions", "rotation", "audit"},
		Backend:      "native", BackendVersion: "1",
	},
	"dev/git": {
		Service: "git", ServiceVersion: serviceVersion2026, Name: "MiniCloud Git",
		Description:  "Forge Git managée avec dépôts, revues et interface web.",
		Capabilities: []string{"git", "web", "secrets", "backup"},
		Backend:      "forgejo", BackendVersion: "13",
	},
	"notify/notify": {
		Service: "notify", ServiceVersion: serviceVersion2026, Name: "MiniCloud Notify",
		Description:  "Service de notifications natif MiniCloud : canaux et messages gérés par le control plane.",
		Capabilities: []string{"channels", "messages", "api", "audit"},
		Backend:      "native", BackendVersion: "1",
	},
	"notify/gotify": {
		Service: "notify", ServiceVersion: "2025.1", Name: "MiniCloud Notify (legacy)",
		Description:  "Ancien alias Gotify conservé pour compatibilité interne.",
		Capabilities: []string{"channels", "messages"},
		Backend:      "native", BackendVersion: "1", Hidden: true,
	},
	"web/static": {
		Service: "web", ServiceVersion: serviceVersion2026, Name: "MiniCloud Web",
		Description:  "Site statique managé derrière le contrat Web MiniCloud.",
		Capabilities: []string{"static-http", "backup"},
		Backend:      "caddy", BackendVersion: "2.10",
	},
	"dbstudio/studio": {
		Service: "dbstudio", ServiceVersion: serviceVersion2026, Name: "MiniCloud Database Studio",
		Description:  "LibreDB Studio gouvernée par MiniCloud, avec PostgreSQL de gouvernance et connexions SQL en lecture seule dérivées du RBAC.",
		Capabilities: []string{"sql-ide", "postgresql", "mariadb", "read-only", "governance", "oidc", "audit", "backup"},
		Backend:      "libredb-studio", BackendVersion: "2.5.0",
	},
}

func applyServiceMetadata(rt catalog.ResourceType) catalog.ResourceType {
	meta, ok := serviceMetadataByType[rt.Provider+"/"+rt.Kind]
	if !ok {
		meta = serviceMetadata{
			Service: rt.Provider, ServiceVersion: "2026.1", Backend: "builtin", BackendVersion: "1",
		}
	}
	if rt.Service == "" {
		rt.Service = meta.Service
	}
	if rt.ServiceVersion == "" {
		rt.ServiceVersion = meta.ServiceVersion
	}
	if meta.Name != "" {
		rt.Name = meta.Name
	}
	if rt.Description == "" {
		rt.Description = meta.Description
	}
	if len(rt.Capabilities) == 0 {
		rt.Capabilities = append([]string{}, meta.Capabilities...)
	}
	if rt.Backend == "" {
		rt.Backend = meta.Backend
	}
	if rt.BackendVersion == "" {
		rt.BackendVersion = meta.BackendVersion
	}
	if meta.Hidden {
		rt.Hidden = true
	}
	return rt
}
