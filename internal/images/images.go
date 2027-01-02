package images

// Pinned multi-architecture OCI image references used by MiniCloud defaults,
// managed databases and examples. Every reference keeps a readable tag and an
// immutable SHA-256 digest; runtime validation rejects tag-only references.
const (
	Postgres17          = "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57"
	Postgres17Alpine    = "docker.io/library/postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325"
	MariaDB114          = "docker.io/library/mariadb:11.4@sha256:a106fece95d9c406df814614fb6c7922df0687a04b38810c794223e12758eca0"
	Valkey8             = "docker.io/valkey/valkey:8@sha256:77155c89fcd7fd7a2c129f308630ca0807dc152b913897c7b03e5cfc29197dc0"
	Memcached16         = "docker.io/library/memcached:1.6@sha256:7556bda7586467eb8af585e31bb15d105885ca3aab93e4f60c05178e3ca733ea"
	ActiveMQArtemis2570 = "docker.io/apache/artemis:2.57.0@sha256:e9e3b52cc887c571f5966dc4b9a5c179e2b686bedde90a687290e144ce4b02bc"
	// MinIO withdrew its official Docker Hub repositories; this is the explicit
	// unmodified copy of the last community release, pinned by multi-arch digest.
	MinIO = "docker.io/dappros/minio:RELEASE.2025-09-07T16-13-09Z@sha256:624bad2fe79a8613aa3c5c9b765ebcab365080b8445cf1b05c357cc7753725f0"
	// Sync-in publishes its official server image as syncin/server.
	SyncInServer271             = "docker.io/syncin/server:2.7.1@sha256:86c2d435a64b5e3f45cd953417fce3b8c3a56e8a121eb805f47cf334afe7eb95"
	EuroOfficeDocumentserver931 = "ghcr.io/euro-office/documentserver:v9.3.1@sha256:bb7ba0a9609f395c7848f48f86c3219f187d804a28239ec949bc5e97e1e778a5"
	Drawio3309                  = "docker.io/jgraph/drawio:33.0.9@sha256:cd0eb69925067802fb74735e7730a6d5044f5d6c0405901061981c8617d51626"
	Forgejo13                   = "codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088"
	Forgejo15                   = "codeberg.org/forgejo/forgejo:15@sha256:f99c4f5a08c34f51b06f4c0ba4f31ecb684e3e723e45963c07211031dcaa99a5"
	ForgejoRunner13             = "data.forgejo.org/forgejo/runner:13@sha256:dfed1649a5ab391f3d62089314e463937f4fb8075f29b1f4bd1d2ca73186ad65"
	// PipelinesAgent is the local OCI image recipe from images/pipelines-agent:
	// Forgejo Runner plus rootless nested Podman/fuse-overlayfs.
	PipelinesAgent    = "localhost/minicloud/pipelines-agent:13@sha256:3c6635cf09fd15b1e0f66a8d4e257c771c3e79a470d095d653e2f86b88d7792b"
	WGEasy15          = "ghcr.io/wg-easy/wg-easy:15@sha256:071f79a639e9361123a5e57733107320207b844ddbbd92dfa6962f541fe8aac8"
	LibreDBStudio250  = "ghcr.io/libredb/libredb-studio:2.5.0@sha256:50ced4daf2d0f424b4a528a7f9033778fe28129ac4ff79dfe92a1f587fbd2984"
	Caddy210Alpine    = "docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"
	Registry3         = "docker.io/library/registry:3@sha256:95c869e56b878d8b286aaac5ae39772c9ce0bb4fbfff740ab105ed4e3495f78e"
	CorvusGateway1122 = "ghcr.io/corvus-gateway/gateway:1.12.2@sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550"
	// Jitsi Meet components used by the embedded MiniCloud Meet backend.
	JitsiWeb     = "docker.io/jitsi/web:web-1.0.9300-1@sha256:55da49bca20725a6d28e370d3b0fca7cb13845760ae439d5d1644ef6cfa31323"
	JitsiProsody = "docker.io/jitsi/prosody:prosody-13.0.6@sha256:8a136ac93d037239241dfc9862403be326d34362557d6ccd3656bd59f9a58b28"
	JitsiJicofo  = "docker.io/jitsi/jicofo:jicofo-1.0-1184-1@sha256:fc6e6c35a69e3d2b0d0c50fcccad3d9ad706ffd60a692670d758e0b94390bcb5"
	JitsiJVB     = "docker.io/jitsi/jvb:jvb-2.3-297-gcdc92a16b-1@sha256:aff69b924c4ba8eb24c842fce927dceaf058422e7a82149c39c8e7c78f3015ce"
	// Official Snikket stack for the embedded MiniCloud Chat backend.
	SnikketServerStable    = "docker.io/snikket/snikket-server:stable@sha256:2f09731406c18f9bedf4f147d997d0aaa6b01da6326f11e8cbd16442e916ef2d"
	SnikketWebPortalStable = "docker.io/snikket/snikket-web-portal:stable@sha256:5c83951f435a21f8e74321c9f9be6c7791c91cb2b9dc7b589ff0b1d8ed1839b0"
	SnikketWebProxyStable  = "docker.io/snikket/snikket-web-proxy:stable@sha256:71d29d0a9ba0e7aa391a39845f5fe285d10d5e8467485bb49239e6f1eacc908a"
)
