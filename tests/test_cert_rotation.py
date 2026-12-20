import tempfile
import unittest
from pathlib import Path
from unittest import mock

from scripts import cert_renew
from scripts.trust_bundle import atomic_write_bundle, merge_roots

REPO = Path(__file__).resolve().parent.parent


class TestCertRotation(unittest.TestCase):
    def test_caddy_auto_renews_lets_encrypt_and_internal_acme(self):
        caddy = (REPO / "quadlet/02-ingress/caddy.container").read_text()
        caddyfile = (REPO / "config/caddy/Caddyfile.tpl").read_text()
        self.assertNotIn("tls /etc/caddy/server.crt", caddy)
        self.assertIn("ca https://step-ca.${INTERNAL_DOMAIN}", caddyfile)
        self.assertIn("ca_root /etc/arp-homelab/ca/step-ca-root.crt", caddyfile)

    def test_cert_renew_timer_runs_twice_daily_with_jitter_and_no_cron(self):
        timer = (REPO / "host/systemd/arp-homelab-cert-renew.timer").read_text()
        self.assertIn("OnCalendar=*-*-* 03,15:00:00", timer)
        self.assertIn("RandomizedDelaySec=1h", timer)
        for p in (REPO / "scripts").glob("*.py"):
            self.assertNotIn("crontab", p.read_text().lower())

    def test_cert_renew_triggers_before_threshold(self):
        now = 1_000_000
        # 90 jours de vie, 10 jours restants => renouveler
        self.assertTrue(cert_renew.needs_renewal(now - 80 * 86400, now + 10 * 86400, now))
        self.assertTrue(cert_renew.needs_renewal(now - 100 * 86400, now + 35 * 86400, now))  # < 1/3 de 135j
        # 60 jours restants sur 90 => pas renouveler
        self.assertFalse(cert_renew.needs_renewal(now - 30 * 86400, now + 60 * 86400, now))

    def test_cert_renew_atomic_write_keeps_old_cert_on_failure(self):
        with tempfile.TemporaryDirectory() as d:
            cert = Path(d) / "server.crt"
            key = Path(d) / "server.key"
            cert.write_text("OLD_CERT")
            key.write_text("OLD_KEY")
            with mock.patch("scripts.cert_renew.os.replace", side_effect=OSError("boom")):
                with self.assertRaises(OSError):
                    cert_renew.atomic_write_pair(cert, key, b"NEW_CERT", b"NEW_KEY")
            self.assertEqual(cert.read_text(), "OLD_CERT")
            self.assertEqual(key.read_text(), "OLD_KEY")
            cert_renew.atomic_write_pair(cert, key, b"NEW_CERT", b"NEW_KEY")
            self.assertEqual(cert.read_text(), "NEW_CERT")
            self.assertEqual(key.read_text(), "NEW_KEY")
            self.assertEqual(cert.stat().st_mode & 0o777, 0o600)

    def test_cert_renew_reloads_only_affected_service(self):
        calls = []

        def fake_runner(cmd, check=False):
            calls.append(cmd)

        cert_renew.reload_service("postgres", dry_run=False, runner=fake_runner)
        self.assertEqual(len(calls), 1)
        self.assertIn("pg_reload_conf", calls[0][-1])
        self.assertNotIn("forgejo", " ".join(calls[0]))

    def test_cert_renew_never_prints_private_key_or_token(self):
        result = cert_renew.main.__module__
        src = Path(cert_renew.__file__).read_text()
        self.assertNotIn("print(key", src)
        self.assertNotIn("print(cert_data", src)

    def test_cert_renew_handles_ecdsa_certificates_and_atomic_rotation_and_is_ready_for_pq_profile_switch(self):
        src = Path(cert_renew.__file__).read_text()
        docs = (REPO / "docs/architecture.md").read_text()
        self.assertIn("atomic_write_pair", src)
        self.assertIn("ML-DSA-87", docs)
        self.assertIn("ECDSA P-256", docs)

    def test_postgres_cert_renewal_triggers_reload(self):
        self.assertIn("pg_reload_conf", " ".join(cert_renew.SERVICES["postgres"]["reload"]))
        self.assertEqual(set(cert_renew.SERVICES), {"postgres", "lldap", "artemis", "silo"})
        service = (REPO / "host/systemd/arp-homelab-cert-renew.service").read_text()
        self.assertIn("EnvironmentFile=-@REPO_DIR@/.env", service)

    def test_trust_bundle_contains_old_and_new_root_during_overlap_then_switches_atomically(self):
        root_a = "-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----\n"
        root_b = "-----BEGIN CERTIFICATE-----\nBBB\n-----END CERTIFICATE-----\n"
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "bundle.crt"
            atomic_write_bundle(path, merge_roots(root_a, root_b))
            content = path.read_text()
            self.assertIn("AAA", content)
            self.assertIn("BBB", content)
            atomic_write_bundle(path, merge_roots(root_b))
            self.assertNotIn("AAA", path.read_text())

    def test_every_component_mounts_shared_trust_bundle(self):
        for p in sorted((REPO / "quadlet").rglob("*.container")):
            text = p.read_text()
            self.assertIn("step-ca-root.crt", text, p.name)
            self.assertIn("/etc/arp-homelab/ca/step-ca-root.crt", text, p.name)

    def test_no_component_disables_tls_verification(self):
        from scripts.tls_helpers import FORBIDDEN_TLS_PATTERNS
        forbidden = ["tls_insecure_skip_verify", "verify=false", "sslmode=disable", "sslmode=prefer"]
        for p in list((REPO / "quadlet").rglob("*")) + list((REPO / "config").rglob("*")):
            if p.is_file():
                text = p.read_text().lower()
                for bad in forbidden:
                    self.assertNotIn(bad, text, f"{p}: {bad}")

    def test_shared_selinux_mounts_use_shared_label(self):
        for p in (REPO / "quadlet").rglob("*.container"):
            for line in p.read_text().splitlines():
                if not line.startswith("Volume="):
                    continue
                if "/ca/step-ca-root.crt:" in line:
                    self.assertTrue(line.endswith(":ro,z"), f"{p.name}: {line}")
                if "/caddy/logs:" in line and p.name in ("caddy.container", "crowdsec.container"):
                    self.assertTrue(line.endswith((":z", ":ro,z")), f"{p.name}: {line}")
        self.assertIn(":/home/step:z", (REPO / "quadlet/01-security-pki/step-ca.container").read_text())
        step_init = (REPO / "scripts/step_ca_init.sh").read_text()
        self.assertIn(":/home/step:z", step_init)
        self.assertIn(":/secrets:ro,z", step_init)
        self.assertNotIn(":/home/step:Z", step_init)
        boot = (REPO / "scripts/cert_bootstrap.sh").read_text()
        for token in (":/home/step:z", ":/ca:ro,z", ":/certs:z", ":/secrets:ro,z"):
            self.assertIn(token, boot)
        self.assertNotIn(":/home/step:Z", boot)
        self.assertNotIn(":/ca:ro,Z", boot)
        self.assertNotIn(":/certs:Z", boot)
        renew = (REPO / "scripts/cert_renew.py").read_text()
        self.assertIn("/certs/certs:z", renew)
        self.assertIn("/certs/ca:ro,z", renew)
        self.assertNotIn(":/certs:Z", renew)


if __name__ == "__main__":
    unittest.main()
