import json
import unittest
from pathlib import Path

from scripts.lib.render import SECRET_NAMES, build_env, render_env_example, render_template
from scripts.secrets_init import OIDC_SECRET_HASHES

REPO = Path(__file__).resolve().parent.parent


class TestPortal(unittest.TestCase):
    def test_env_example_has_portal_domain_image_and_hosts(self):
        env = build_env(REPO / ".env.example")
        self.assertEqual(env["PORTAL_DOMAIN"], "portal.ar-philipot.fr")
        self.assertEqual(env["PORTAL_PORT"], "8080")
        self.assertEqual(env["IMAGE_PORTAL"], "localhost/arp-portal:0.1.0")
        self.assertIn("portal", env["PUBLIC_HOSTS"].split(","))
        self.assertIn("portal", env["INTERNAL_HOSTS"].split(","))

    def test_portal_quadlet_is_rootless_hardened_and_uses_agent_socket(self):
        unit = (REPO / "quadlet/07-applications/portal.container").read_text()
        for needle in (
            "Image=${IMAGE_PORTAL}",
            "AutoUpdate=local",
            'HealthCmd=["CMD","/portal","healthcheck"]',
            "Notify=healthy",
            "LogDriver=journald",
            "ReadOnly=true",
            "DropCapability=ALL",
            "NoNewPrivileges=true",
            "Network=${HOMELAB_NETWORK}",
            "Wants=arp-homelab-portal-agent.service",
            "Secret=oidc_client_secret_portal,type=mount,target=/run/secrets/oidc_client_secret_portal,mode=0444",
            "Secret=portal_session_secret,type=mount,target=/run/secrets/portal_session_secret,mode=0444",
            "Secret=portal_agent_token,type=mount,target=/run/secrets/portal_agent_token,mode=0444",
            "EnvironmentFile=${HOMELAB_CONFIG_DIR}/portal/portal.env",
            "Volume=${HOMELAB_DATA_DIR}/portal:/data:Z",
            "Volume=${HOMELAB_DATA_DIR}/portal-agent:/run/portal-agent:z",
            "Volume=${HOMELAB_CONFIG_DIR}/portal:/config:ro,Z",
            "/etc/arp-homelab/ca/step-ca-root.crt",
            "Restart=always",
        ):
            self.assertIn(needle, unit)
        self.assertNotIn("PublishPort=", unit)
        self.assertNotIn("Network=host", unit)
        self.assertNotIn("podman.sock", unit)
        self.assertNotIn("/run/user", unit)

    def test_portal_env_uses_public_authelia_issuer_and_agent(self):
        env = build_env(REPO / ".env.example")
        rendered = render_env_example(
            (REPO / "config/portal/portal.env.example").read_text(), env,
            {"oidc_client_secret_portal": "test-oidc-value", "portal_session_secret": "test-session-value"},
        )
        for needle in (
            "PORTAL_LISTEN_ADDR=0.0.0.0:8080",
            "PORTAL_PUBLIC_URL=https://portal.ar-philipot.fr",
            "PORTAL_ALLOWED_ORIGINS=https://portal.ar-philipot.fr,https://portal.home.lab",
            "PORTAL_OIDC_ISSUER=https://auth.ar-philipot.fr",
            "PORTAL_OIDC_CLIENT_ID=portal",
            "PORTAL_OIDC_CLIENT_SECRET_FILE=/run/secrets/oidc_client_secret_portal",
            "PORTAL_SESSION_SECRET_FILE=/run/secrets/portal_session_secret",
            "PORTAL_AGENT_SOCKET=/run/portal-agent/agent.sock",
            "PORTAL_AGENT_TOKEN_FILE=/run/secrets/portal_agent_token",
            "PORTAL_COOKIE_SECURE=true",
            "PORTAL_DATA_FILE=/data/portal.json",
            "PORTAL_SEED_FILE=/config/catalog.json",
            "PORTAL_CA_FILE=/etc/arp-homelab/ca/step-ca-root.crt",
        ):
            self.assertIn(needle, rendered)

    def test_catalog_template_is_valid_json_with_units_and_health_urls(self):
        env = build_env(REPO / ".env.example")
        rendered = render_template((REPO / "config/portal/catalog.json.tpl").read_text(), env)
        data = json.loads(rendered)
        services = data["services"]
        self.assertGreaterEqual(len(services), 10)
        ids = {s["id"] for s in services}
        for required in ("auth", "passwords", "git", "files", "notify", "vpn", "dns", "broker", "storage", "s3", "directory", "secrets", "security"):
            self.assertIn(required, ids)
        for svc in services:
            for tag in svc.get("tags", []):
                self.assertRegex(tag, r"^[a-z0-9][a-z0-9._-]{0,31}$", (svc["id"], tag))
            if svc.get("unit"):
                self.assertRegex(svc["unit"], r"^[a-z0-9][a-z0-9@._-]{0,63}\.service$")
            for key in ("url_public", "url_internal", "health_url"):
                if svc.get(key):
                    self.assertTrue(svc[key].startswith("https://"), (svc["id"], key))
        by_id = {s["id"]: s for s in services}
        self.assertEqual(by_id["git"]["unit"], "forgejo.service")
        self.assertEqual(by_id["storage"]["unit"], "silo.service")
        self.assertEqual(by_id["notify"]["unit"], "gotify.service")

    def test_authelia_has_portal_client_with_pkce_and_mfa(self):
        cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        start = cfg.index("      - client_id: portal\n")
        end = cfg.index("      - client_id: silo\n", start)
        block = cfg[start:end]
        for needle in (
            "authorization_policy: two_factor",
            "claims_policy: 'directory_claims'",
            'client_secret: {{ secret "/run/secrets/oidc_client_secret_portal_hash" }}',
            "public: false",
            "require_pkce: true",
            "pkce_challenge_method: 'S256'",
            "https://${PORTAL_DOMAIN}/auth/callback",
            "https://portal.${INTERNAL_DOMAIN}/auth/callback",
            "scopes: [openid, profile, email, groups]",
            "token_endpoint_auth_method: 'client_secret_basic'",
        ):
            self.assertIn(needle, block)
        authelia_unit = (REPO / "quadlet/05-identity/authelia.container").read_text()
        self.assertIn("Secret=oidc_client_secret_portal_hash,type=mount,target=/run/secrets/oidc_client_secret_portal_hash,mode=0444", authelia_unit)

    def test_portal_secrets_are_registered_and_hashed(self):
        for name in ("oidc_client_secret_portal", "oidc_client_secret_portal_hash", "portal_session_secret", "portal_agent_token"):
            self.assertIn(name, SECRET_NAMES)
        self.assertEqual(OIDC_SECRET_HASHES["oidc_client_secret_portal_hash"], "oidc_client_secret_portal")

    def test_caddy_routes_portal_public_internal_with_native_oidc(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        for header in ("${PORTAL_DOMAIN} {", "portal.${INTERNAL_DOMAIN} {"):
            start = caddy.index(header)
            end = caddy.find("\n}", start)
            block = caddy[start:end]
            self.assertNotIn("import forward_auth", block)
            self.assertIn("https://internal-tls.${INTERNAL_DOMAIN}:443", block)
            self.assertIn('import upstream "portal.${INTERNAL_DOMAIN}"', block)
        internal = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertIn("portal.${INTERNAL_DOMAIN} {\n\timport tls_step_ca\n\treverse_proxy http://portal:${PORTAL_PORT}\n}", internal)
        internal_unit = (REPO / "quadlet/02-ingress/internal-tls.container").read_text()
        self.assertIn("NetworkAlias=portal.${INTERNAL_DOMAIN}", internal_unit)
        self.assertIn("NetworkAlias=auth.${PUBLIC_DOMAIN}", internal_unit)
        caddy_unit = (REPO / "quadlet/02-ingress/caddy.container").read_text()
        self.assertNotIn("NetworkAlias=auth.${PUBLIC_DOMAIN}", caddy_unit)

    def test_agent_host_service_build_script_and_bootstrap_wiring(self):
        unit = (REPO / "host/systemd/arp-homelab-portal-agent.service").read_text()
        self.assertIn("scripts/portal_agent.py", unit)
        self.assertIn("EnvironmentFile=-@REPO_DIR@/.env", unit)
        self.assertIn("Restart=always", unit)
        script = (REPO / "scripts/portal_agent.py").read_text()
        for needle in ("DEFAULT_UNITS", "DEFAULT_PROTECTED", "unit_protected", "journalctl", "socketserver.ThreadingUnixStreamServer", "hmac.compare_digest"):
            self.assertIn(needle, script)
        self.assertIn("build_portal.sh", (REPO / "scripts/bootstrap.py").read_text())
        self.assertIn("arp-homelab-portal-agent.service", (REPO / "scripts/install_quadlets.py").read_text())
        self.assertIn("portal.service", (REPO / "scripts/status.py").read_text())
        self.assertTrue((REPO / "portal/Containerfile").exists())
        containerfile = (REPO / "portal/Containerfile").read_text()
        self.assertIn("CGO_ENABLED=0", containerfile)
        self.assertIn("distroless", containerfile)
        self.assertIn("USER 65532:65532", containerfile)
        self.assertIn("FROM node:22-bookworm-slim AS frontend", containerfile)
        self.assertIn("npm ci", containerfile)
        self.assertIn("npm run build", containerfile)
        self.assertIn("COPY --from=frontend /src/web/build ./web/build", containerfile)
        build = (REPO / "scripts/build_portal.sh").read_text()
        self.assertIn("podman build", build)

    def test_portal_frontend_is_sveltekit_typescript_tailwind_embedded(self):
        web = REPO / "portal/web"
        package = json.loads((web / "package.json").read_text())
        self.assertTrue((web / "package-lock.json").exists())
        for dep in ("@sveltejs/kit", "@sveltejs/adapter-static", "svelte", "typescript", "tailwindcss", "@tailwindcss/vite", "vitest"):
            self.assertIn(dep, package["devDependencies"], dep)
        for script in ("build", "check", "test"):
            self.assertIn(script, package["scripts"], script)
        vite = (web / "vite.config.ts").read_text()
        self.assertIn("sveltekit", vite)
        self.assertIn("tailwindcss", vite)
        self.assertIn("@import \"tailwindcss\"", (web / "src/app.css").read_text())
        for route in (
            "src/routes/+layout.svelte", "src/routes/+page.svelte", "src/routes/+error.svelte",
            "src/routes/services/+page.svelte", "src/routes/services/[id]/+page.svelte",
            "src/routes/architecture/+page.svelte", "src/routes/account/+page.svelte",
        ):
            self.assertTrue((web / route).exists(), route)
        embed = (web / "embed.go").read_text()
        self.assertIn("//go:embed all:build error.html", embed)
        self.assertFalse((web / "templates").exists())
        for removed in ("app.css", "app.js", "pico.min.css", "PICO-LICENSE.md"):
            self.assertFalse((web / "static" / removed).exists(), removed)
        self.assertTrue((web / "static/architecture-archify.html").exists())
        self.assertTrue((web / "static/error.css").exists())
        makefile = (REPO / "Makefile").read_text()
        for target in ("web-install:", "web-check:", "web-test:", "web-build:"):
            self.assertIn(target, makefile)
        ci = (REPO / "scripts/ci_local.sh").read_text()
        self.assertIn("npm ci", ci)
        self.assertIn("npm run check", ci)
        self.assertIn("npm test", ci)
        self.assertIn("npm run build", ci)
        workflow = (REPO / ".github/workflows/ci.yml").read_text()
        self.assertRegex(workflow, r"actions/setup-node@[0-9a-f]{40} # v7")
        self.assertIn("portal/web/package-lock.json", workflow)

    def test_portal_architecture_and_docs_describe_sveltekit_ui(self):
        arch = (REPO / "portal/internal/server/architecture.go").read_text()
        self.assertIn("SvelteKit UI", arch)
        self.assertIn("frontend SvelteKit/TypeScript/Tailwind", arch)
        docs = (REPO / "docs/architecture.md").read_text()
        self.assertIn("SvelteKit", docs)
        self.assertIn("Tailwind", docs)
        portal_readme = (REPO / "portal/README.md").read_text()
        self.assertIn("portal/web/build", portal_readme)
        self.assertIn("portal-mobile.png", portal_readme)
        self.assertIn("portal-identity.png", portal_readme)
        self.assertIn("portal-api-docs.png", portal_readme)
        self.assertIn("portal-architecture-archify", portal_readme)
        self.assertIn("Huma", portal_readme)
        self.assertIn("/api/docs", portal_readme)
        self.assertIn("GraphQL", portal_readme)
        self.assertIn("/identity", portal_readme)

    def test_portal_api_uses_huma_and_local_swagger_ui(self):
        gomod = (REPO / "portal/go.mod").read_text()
        self.assertIn("github.com/danielgtaylor/huma/v2 v2.41.0", gomod)
        self.assertIn("github.com/graphql-go/graphql v0.8.1", gomod)
        huma = (REPO / "portal/internal/server/huma.go").read_text()
        for needle in (
            "huma.DefaultConfig", "humago.New", '"/api/v1/openapi"',
            "unitAction", "cookieAuth", "X-CSRF-Token", "apiEnvelopeError",
            '"/api/v1/identity"', '"/api/v1/directory/users"', '"/api/v1/directory/groups"',
        ):
            self.assertIn(needle, huma, needle)
        graphql = (REPO / "portal/internal/server/graphql.go").read_text()
        for needle in (
            "graphql.NewSchema", "resolveGraphQLUnitAction",
            "unitAction", "directoryUsers", "directoryGroups", "identity",
            "apiCSRFValid", "graphQLOperationType", "graphQLMaxDepth",
        ):
            self.assertIn(needle, graphql, needle)
        server_go = (REPO / "portal/internal/server/server.go").read_text()
        self.assertIn('POST /api/v1/graphql', server_go)
        directory = (REPO / "portal/internal/server/directory.go").read_text()
        for needle in ("DirectoryUsers", "DirectoryGroups", "newDirectoryClient", "/auth/simple/login", "/api/graphql"):
            self.assertIn(needle, directory, needle)
        frontend = (REPO / "portal/internal/server/frontend.go").read_text()
        self.assertIn('path == "api/docs"', frontend)
        swagger_page = (REPO / "portal/web/src/routes/api/docs/+page.svelte").read_text()
        for needle in ("SwaggerUIBundle", "/api/v1/openapi.json", "X-CSRF-Token", "/swagger-ui/swagger-ui-bundle.js", "/api/v1/graphql"):
            self.assertIn(needle, swagger_page, needle)
        sidebar = (REPO / "portal/web/src/lib/components/AppSidebar.svelte").read_text()
        self.assertIn('href="/api/docs"', sidebar)
        self.assertIn("API &amp; Swagger", sidebar)
        self.assertIn('href="/identity"', sidebar)
        self.assertIn("Identité &amp; groupes", sidebar)
        account = (REPO / "portal/web/src/routes/account/+page.svelte").read_text()
        self.assertIn('href="/api/docs"', account)
        self.assertIn("/api/v1/graphql", account)
        layout = (REPO / "portal/web/src/routes/+layout.svelte").read_text()
        self.assertIn('href="/api/docs"', layout)
        identity_page = (REPO / "portal/web/src/routes/identity/+page.svelte").read_text()
        for needle in ("/api/v1/identity", "/api/v1/directory/users", "/api/v1/directory/groups", "Identité centralisée", "Équivalent AD group", "Passkeys &amp; MFA"):
            self.assertIn(needle, identity_page, needle)
        swagger_dir = REPO / "portal/web/static/swagger-ui"
        for asset in ("swagger-ui-bundle.js", "swagger-ui.css", "swagger-portal.css", "LICENSE", "VERSION"):
            path = swagger_dir / asset
            self.assertTrue(path.exists(), asset)
            self.assertGreater(path.stat().st_size, 50, asset)
        self.assertIn("5.34.0", (swagger_dir / "VERSION").read_text())
        self.assertIn("Apache License", (swagger_dir / "LICENSE").read_text())
        self.assertFalse((REPO / "portal/web/static/openapi.yaml").exists())
        env = (REPO / "config/portal/portal.env.example").read_text()
        for needle in ("PORTAL_LLDAP_UPSTREAM_URL=", "PORTAL_LLDAP_ADMIN_USER=", "PORTAL_LLDAP_ADMIN_PASSWORD_FILE="):
            self.assertIn(needle, env)

    def test_portal_screenshots_are_present_and_not_stale(self):
        shots = REPO / "docs/screenshots"
        required = (
            "portal-overview.png", "portal-services.png", "portal-service-detail.png",
            "portal-service-detail-logs.png", "portal-service-detail-operations.png",
            "portal-service-detail-viewer.png", "portal-architecture.png",
            "portal-account.png", "portal-identity.png", "portal-api-docs.png", "portal-error.png", "portal-mobile.png",
            "portal-mobile-services.png", "portal-light.png",
            "portal-architecture-archify-context.png",
            "portal-architecture-archify-logical.png",
            "portal-architecture-archify-deployment.png",
            "portal-architecture-archify-sso.png",
        )
        for name in required:
            path = shots / name
            self.assertTrue(path.exists(), name)
            self.assertGreater(path.stat().st_size, 10_000, name)
        for stale in ("portal-dashboard.png", "portal-service-form.png", "portal-architecture-levels.png"):
            self.assertFalse((shots / stale).exists(), stale)


if __name__ == "__main__":
    unittest.main()
