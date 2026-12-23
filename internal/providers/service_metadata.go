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
	"db/redis": {
		Service: "redis", ServiceVersion: serviceVersion2026, Name: "MiniCloud Redis",
		Description:  "Cache clé/valeur persistant avec mot de passe généré.",
		Capabilities: []string{"cache", "persistence", "secrets"},
		Backend:      "valkey", BackendVersion: "8",
	},
	"storage/s3": {
		Service: "s3", ServiceVersion: serviceVersion2026, Name: "MiniCloud S3",
		Description:  "Stockage objet compatible S3 avec credentials applicatifs.",
		Capabilities: []string{"object-storage", "s3", "tls", "secrets"},
		Backend:      "minio", BackendVersion: "RELEASE.2025-09-07",
	},
	"storage/drive": {
		Service: "drive", ServiceVersion: serviceVersion2026, Name: "MiniCloud Drive",
		Description:  "Espace de fichiers synchronisé avec API documentaire et WebDAV.",
		Capabilities: []string{"files", "webdav", "sync", "backup"},
		Backend:      "sync-in", BackendVersion: "latest",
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
		Service: "messaging", ServiceVersion: "2025.1", Name: "MiniCloud EventBroker (legacy)",
		Description:  "Ancien prototype NATS conservé pour compatibilité interne.",
		Capabilities: []string{"events"},
		Backend:      "nats-jetstream", BackendVersion: "2.11", Hidden: true,
	},
	"messaging/mqtt": {
		Service: "messaging", ServiceVersion: "2025.1", Name: "MiniCloud MQTT (legacy)",
		Description:  "Ancien prototype Mosquitto conservé pour compatibilité interne.",
		Capabilities: []string{"mqtt"},
		Backend:      "mosquitto", BackendVersion: "2", Hidden: true,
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
		Backend:      "nginx", BackendVersion: "1.29",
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
