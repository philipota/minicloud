import json
import unittest
from pathlib import Path

from scripts.lib.render import SECRET_NAMES, build_env, render_env_example
from scripts.secrets_init import OIDC_SECRET_HASHES

REPO = Path(__file__).resolve().parent.parent


class TestSilo(unittest.TestCase):
    def test_env_example_pins_silo_and_public_internal_hosts(self):
        env = build_env(REPO / ".env.example")
        self.assertEqual(env["IMAGE_SILO"], "docker.io/pgsty/silo:RELEASE.2026-12-16T00-00-00Z")
        self.assertEqual(env["SILO_DOMAIN"], "silo.ar-philipot.fr")
        self.assertEqual(env["S3_DOMAIN"], "s3.ar-philipot.fr")
        self.assertIn("silo", env["PUBLIC_HOSTS"].split(","))
        self.assertIn("s3", env["PUBLIC_HOSTS"].split(","))
        self.assertIn("silo", env["INTERNAL_HOSTS"].split(","))
        self.assertIn("s3", env["INTERNAL_HOSTS"].split(","))

    def test_silo_quadlet_follows_rootless_and_observability_rules(self):
        unit = (REPO / "quadlet/07-applications/silo.container").read_text()
        for needle in (
            "Image=${IMAGE_SILO}",
            "AutoUpdate=registry",
            "HealthCmd=/usr/bin/silo --certs-dir /certs healthcheck ready",
            "Notify=healthy",
            "LogDriver=journald",
            "Network=${HOMELAB_NETWORK}",
            "Environment=SILO_INTERNAL_HOST=silo.${INTERNAL_DOMAIN}",
            "Secret=silo_root_password,type=mount,target=/run/secrets/silo_root_password,mode=0444",
            "EnvironmentFile=${HOMELAB_CONFIG_DIR}/silo/silo.env",
            "Exec=silo server /data --certs-dir /certs --address :${SILO_API_PORT} --console-address :${SILO_CONSOLE_PORT}",
            "Volume=${HOMELAB_DATA_DIR}/silo:/data:Z",
            "Volume=${HOMELAB_CONFIG_DIR}/certs/silo:/certs:ro,z",
            "/etc/arp-homelab/ca/step-ca-root.crt",
            "Restart=always",
        ):
            self.assertIn(needle, unit)
        self.assertNotIn("PublishPort=", unit)
        self.assertNotIn("Network=host", unit)

    def test_silo_env_example_uses_native_oidc_authelia_and_podman_secret_root_password(self):
        env_text = (REPO / "config/silo/silo.env.example").read_text()
        self.assertIn("MINIO_ROOT_PASSWORD_FILE=/run/secrets/silo_root_password", env_text)
        self.assertNotIn("MINIO_ROOT_PASSWORD=", env_text)
        for needle in (
            "MINIO_BROWSER_REDIRECT_URL=https://${SILO_DOMAIN}",
            "MINIO_IDENTITY_OPENID_CONFIG_URL=https://authelia.${INTERNAL_DOMAIN}/.well-known/openid-configuration",
            "MINIO_IDENTITY_OPENID_CLIENT_ID=silo",
            "MINIO_IDENTITY_OPENID_CLIENT_SECRET=${oidc_client_secret_silo}",
            "MINIO_IDENTITY_OPENID_CLAIM_NAME=groups",
            "MINIO_IDENTITY_OPENID_SCOPES=openid,profile,email,groups",
        ):
            self.assertIn(needle, env_text)
        rendered = render_env_example(
            env_text, build_env(REPO / ".env.example"), {"oidc_client_secret_silo": "test-only-secret"},
        )
        self.assertIn("https://silo.ar-philipot.fr", rendered)
        self.assertIn("https://authelia.home.lab/.well-known/openid-configuration", rendered)
        self.assertIn("MINIO_IDENTITY_OPENID_CLIENT_SECRET=test-only-secret", rendered)

    def test_authelia_has_silo_client_restricted_to_admins_mfa_and_public_callback(self):
        cfg = (REPO / "config/authelia/configuration.yml.tpl").read_text()
        start = cfg.index("      - client_id: silo\n")
        end = cfg.index("      - client_id: wg-easy\n", start)
        block = cfg[start:end]
        for needle in (
            "client_secret: {{ secret \"/run/secrets/oidc_client_secret_silo_hash\" }}",
            "authorization_policy: 'admins'",
            "claims_policy: 'directory_claims'",
            "public: false",
            "require_pkce: false",
            "https://${SILO_DOMAIN}/oauth_callback",
            "https://silo.${INTERNAL_DOMAIN}/oauth_callback",
            "scopes: [openid, profile, email, groups]",
            "response_types: [code]",
            "grant_types: [authorization_code]",
            "token_endpoint_auth_method: 'client_secret_basic'",
        ):
            self.assertIn(needle, block)
        self.assertIn("'${SILO_DOMAIN}'", cfg)
        self.assertIn("'silo.${INTERNAL_DOMAIN}'", cfg)
        authelia_unit = (REPO / "quadlet/05-identity/authelia.container").read_text()
        self.assertIn("Secret=oidc_client_secret_silo_hash,type=mount,target=/run/secrets/oidc_client_secret_silo_hash,mode=0444", authelia_unit)

    def test_silo_secrets_are_registered_with_hashed_oidc_secret(self):
        self.assertIn("silo_root_password", SECRET_NAMES)
        self.assertIn("oidc_client_secret_silo", SECRET_NAMES)
        self.assertIn("oidc_client_secret_silo_hash", SECRET_NAMES)
        self.assertEqual(OIDC_SECRET_HASHES["oidc_client_secret_silo_hash"], "oidc_client_secret_silo")

    def test_caddy_exposes_public_console_and_public_internal_s3_api_without_forward_auth(self):
        caddy = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertIn("header_up Host {args[0]}", caddy)
        self.assertIn("(silo_upstream)", caddy)
        for header in (
            "${SILO_DOMAIN} {", "${S3_DOMAIN} {",
            "silo.${INTERNAL_DOMAIN} {", "s3.${INTERNAL_DOMAIN} {",
        ):
            self.assertIn(header, caddy)
        for header in ("${SILO_DOMAIN} {", "${S3_DOMAIN} {", "silo.${INTERNAL_DOMAIN} {", "s3.${INTERNAL_DOMAIN} {"):
            start = caddy.index(header)
            end = caddy.find("\n}", start)
            block = caddy[start:end]
            self.assertNotIn("import forward_auth", block)
            self.assertIn("reverse_proxy https://silo:${SILO_", block)
            self.assertIn('import silo_upstream "', block)
        # Le Host public/internal est conservé pour les signatures S3 SigV4.
        self.assertNotIn("header_up Host", caddy[caddy.index("(silo_upstream)"):caddy.index("(forward_auth)")])
        self.assertIn('import silo_upstream "s3.${INTERNAL_DOMAIN}"', caddy)
        internal = (REPO / "config/internal-tls/Caddyfile.tpl").read_text()
        self.assertNotIn("silo.${INTERNAL_DOMAIN}", internal)
        self.assertNotIn("s3.${INTERNAL_DOMAIN}", internal)
        unit = (REPO / "quadlet/02-ingress/internal-tls.container").read_text()
        self.assertNotIn("NetworkAlias=silo.${INTERNAL_DOMAIN}", unit)
        self.assertNotIn("NetworkAlias=s3.${INTERNAL_DOMAIN}", unit)

    def test_silo_uses_direct_step_ca_cert_with_silo_and_s3_sans(self):
        boot = (REPO / "scripts/cert_bootstrap.sh").read_text()
        self.assertIn('issue_if_missing silo "silo.${INTERNAL_DOMAIN:-home.lab}" "s3.${INTERNAL_DOMAIN:-home.lab}"', boot)
        self.assertIn('ln -sfn server.crt "$CONFIG_DIR/certs/silo/public.crt"', boot)
        self.assertIn('ln -sfn server.key "$CONFIG_DIR/certs/silo/private.key"', boot)
        self.assertIn('local extra=(--san "$name")', boot)
        self.assertIn("for san in \"$@\"; do extra+=(--san \"$san\"); done", boot)
        renew = (REPO / "scripts/cert_renew.py").read_text()
        self.assertIn('"silo"', renew)
        self.assertIn("silo.service", renew)

    def test_admins_policy_matches_console_admin_capabilities(self):
        policy = json.loads((REPO / "config/silo/admins-policy.json").read_text())
        self.assertEqual(policy["Version"], "2012-10-17")
        statements = policy["Statement"]
        actions = []
        for statement in statements:
            self.assertEqual(statement["Effect"], "Allow")
            self.assertEqual(len(statement["Action"]), 1, "Silo refuse de mélanger les types d'actions")
            actions.extend(statement["Action"])
        self.assertEqual(set(actions), {"admin:*", "kms:*", "s3:*", "s3tables:*"})

    def test_silo_init_is_wired_in_bootstrap_and_idempotent(self):
        script = (REPO / "scripts/silo_init.sh").read_text()
        self.assertIn('admin policy info silo admins', script)
        self.assertIn('admin policy create silo admins', script)
        self.assertIn("--certs-dir /certs healthcheck ready", script)
        self.assertIn("--resolve", script)
        self.assertIn("https://${MINIO_ROOT_USER}", script)
        self.assertIn("/run/secrets/silo_root_password", script)
        self.assertNotIn("MINIO_ROOT_PASSWORD=", script)
        self.assertIn("silo_init.sh", (REPO / "scripts/bootstrap.py").read_text())
        self.assertIn("silo.service", (REPO / "scripts/status.py").read_text())
        self.assertIn('"silo.container"', (REPO / "scripts/validate.py").read_text())

    def test_backup_excludes_silo_volume_when_restic_repository_is_hosted_by_silo(self):
        backup = (REPO / "scripts/backup.sh").read_text()
        self.assertIn("s3.${INTERNAL_DOMAIN", backup)
        self.assertIn('--exclude "$DATA_DIR/silo"', backup)
        env_example = (REPO / "host/backup/backup.env.example").read_text()
        self.assertIn("s3:https://s3.home.lab/arp-homelab", env_example)
        self.assertIn("SSL_CERT_FILE", env_example)


if __name__ == "__main__":
    unittest.main()
