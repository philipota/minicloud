import os
import stat
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent


def make_env_file(tmp: Path) -> Path:
    lines = (REPO / ".env.example").read_text().splitlines()
    overrides = {
        "HOMELAB_CONFIG_DIR": str(tmp / "config"),
        "HOMELAB_DATA_DIR": str(tmp / "data"),
        "HOMELAB_QUADLET_DIR": str(tmp / "quadlet"),
        "HOMELAB_SECRETS_DIR": str(tmp / "config" / "secrets"),
        "HOMELAB_SYSTEMD_USER_DIR": str(tmp / "systemd"),
        "HOMELAB_STATE_DIR": str(tmp / "state"),
        "HOMELAB_GITHUB_REPO": "owner/arp-homelab",
    }
    out = []
    for line in lines:
        key = line.split("=", 1)[0] if "=" in line and not line.startswith("#") else None
        if key in overrides:
            out.append(f"{key}={overrides[key]}")
        else:
            out.append(line)
    path = tmp / "install.env"
    path.write_text("\n".join(out) + "\n")
    return path


class TestInstallIntegration(unittest.TestCase):
    def test_dry_run_writes_nothing(self):
        with tempfile.TemporaryDirectory() as d:
            tmp = Path(d)
            env_file = make_env_file(tmp)
            res = subprocess.run(
                ["python3", str(REPO / "scripts/bootstrap.py"), "--repo", str(REPO),
                 "--env-file", str(env_file), "--dry-run", "--skip-host", "--skip-systemd"],
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            self.assertFalse((tmp / "config").exists())
            self.assertFalse((tmp / "quadlet").exists())
            self.assertFalse((tmp / "systemd").exists())

    def test_install_then_update_renders_configs_idempotently_without_touching_secrets(self):
        with tempfile.TemporaryDirectory() as d:
            tmp = Path(d)
            env_file = make_env_file(tmp)
            cmd = ["python3", str(REPO / "scripts/bootstrap.py"), "--repo", str(REPO),
                   "--env-file", str(env_file), "--skip-host", "--skip-systemd"]
            r1 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r1.returncode, 0, r1.stdout + r1.stderr)
            caddyfile = tmp / "config/caddy/Caddyfile"
            self.assertTrue(caddyfile.exists())
            self.assertNotIn("${", caddyfile.read_text())
            self.assertIn("home.lab", caddyfile.read_text())
            containers = list((tmp / "quadlet").glob("*.container"))
            self.assertEqual(len(containers), 18)
            caddy_unit = (tmp / "quadlet/caddy.container").read_text()
            self.assertIn("PublishPort=4430:443", caddy_unit)
            self.assertIn("AutoUpdate=local", caddy_unit)
            self.assertTrue((tmp / "systemd/arp-homelab-cert-renew.timer").exists())
            self.assertTrue((tmp / "systemd/podman-auto-update.timer.d/override.conf").exists())
            secret = tmp / "config/secrets/postgres_admin_password"
            self.assertEqual(stat.S_IMODE(secret.stat().st_mode), 0o600)
            secret_before = secret.read_text()

            # 2e exécution idempotente : aucun changement de secret
            r2 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r2.returncode, 0, r2.stdout + r2.stderr)
            self.assertEqual(secret.read_text(), secret_before)

            # Mise à jour de configuration : domaine + port Caddy
            text = env_file.read_text()
            text = text.replace("INTERNAL_DOMAIN=home.lab", "INTERNAL_DOMAIN=lab.test")
            text = text.replace("CADDY_HTTPS_PORT=4430", "CADDY_HTTPS_PORT=4443")
            env_file.write_text(text)
            r3 = subprocess.run(cmd, capture_output=True, text=True)
            self.assertEqual(r3.returncode, 0, r3.stdout + r3.stderr)
            self.assertIn("lab.test", caddyfile.read_text())
            self.assertIn("PublishPort=4443:443", (tmp / "quadlet/caddy.container").read_text())
            self.assertEqual(secret.read_text(), secret_before)

    def test_optional_data_network_segmentation_injection(self):
        from scripts.install_quadlets import install_quadlets
        from scripts.lib.render import build_env
        env = build_env(REPO / ".env.example")
        env["HOMELAB_ENABLE_DATA_NETWORK"] = "true"
        env["HOMELAB_DATA_NETWORK"] = "homelab-data"
        with tempfile.TemporaryDirectory() as d:
            env["HOMELAB_QUADLET_DIR"] = str(Path(d) / "quadlet")
            env["HOMELAB_SYSTEMD_USER_DIR"] = str(Path(d) / "systemd")
            env["HOMELAB_CONFIG_DIR"] = str(Path(d) / "config")
            env["HOMELAB_DATA_DIR"] = str(Path(d) / "data")
            install_quadlets(REPO, env, dry_run=False, skip_systemd=True, inspect_images=False)
            forgejo = (Path(d) / "quadlet/forgejo.container").read_text()
            self.assertIn("Network=homelab-data", forgejo)
            self.assertNotIn("Network=homelab-net", forgejo)
            caddy = (Path(d) / "quadlet/caddy.container").read_text()
            self.assertIn("Network=homelab-net", caddy)
            self.assertNotIn("Network=homelab-data", caddy)
            stepca = (Path(d) / "quadlet/step-ca.container").read_text()
            self.assertIn("Network=homelab-net", stepca)
            self.assertIn("Network=homelab-data", stepca)
            self.assertTrue((Path(d) / "quadlet/homelab-data.network").exists())

    def test_healthchecks_present_for_more_services(self):
        for rel in ("quadlet/02-ingress/internal-tls.container", "quadlet/05-identity/authelia.container", "quadlet/07-applications/forgejo.container", "quadlet/07-applications/silo.container"):
            self.assertIn("HealthCmd=", (REPO / rel).read_text(), rel)
            self.assertIn("Notify=healthy", (REPO / rel).read_text(), rel)

    def test_all_templates_and_quadlets_render_with_alternate_env(self):
        env = build_env(REPO / ".env.example")
        env.update({
            "INTERNAL_DOMAIN": "example.internal",
            "PUBLIC_DOMAIN": "example.org",
            "CADDY_HTTP_PORT": "8080",
            "CADDY_HTTPS_PORT": "8443",
            "POSTGRES_PORT": "55432",
        })
        for p in sorted((REPO / "config").rglob("*")):
            if p.is_file() and p.name != "README.md" and p.name.endswith(".tpl"):
                rendered = render_template(p.read_text(), env)
                self.assertNotIn("${", rendered, str(p))
        for p in sorted((REPO / "quadlet").rglob("*")):
            if p.is_file():
                rendered = render_template(p.read_text(), env)
                self.assertNotIn("${", rendered, str(p))
        caddy_unit = render_template((REPO / "quadlet/02-ingress/caddy.container").read_text(), env)
        self.assertIn("PublishPort=8080:80", caddy_unit)
        self.assertIn("PublishPort=8443:443", caddy_unit)

    def test_bootstrap_starts_step_ca_and_issues_certs_before_other_services(self):
        from scripts import bootstrap as bootstrap_mod
        with tempfile.TemporaryDirectory() as d:
            tmp = Path(d)
            env_file = make_env_file(tmp)
            calls: list = []

            def fake_run(cmd, **kwargs):
                calls.append(cmd)
                return SimpleNamespace(returncode=0, stdout="", stderr="")

            def fake_install(repo, env, **kwargs):
                calls.append(("install_quadlets", kwargs))
                return []

            with mock.patch.object(bootstrap_mod, "ensure_data_dirs"), \
                 mock.patch.object(bootstrap_mod, "apply_host_config"), \
                 mock.patch.object(bootstrap_mod, "generate_secrets"), \
                 mock.patch.object(bootstrap_mod, "render_tree"), \
                 mock.patch.object(bootstrap_mod, "install_quadlets", side_effect=fake_install), \
                 mock.patch.object(bootstrap_mod, "start_installed_services",
                                   side_effect=lambda repo: calls.append(["start_installed_services", str(repo)])), \
                 mock.patch.object(bootstrap_mod, "verify_repo", return_value=[]), \
                 mock.patch.object(bootstrap_mod, "check_data_ownership", return_value=[]), \
                 mock.patch.object(bootstrap_mod.subprocess, "run", side_effect=fake_run), \
                 mock.patch.object(sys, "argv", [
                     "bootstrap.py", "--repo", str(REPO), "--env-file", str(env_file), "--skip-host",
                 ]):
                with __import__("contextlib").redirect_stdout(__import__("io").StringIO()):
                    rc = bootstrap_mod.main()
            self.assertEqual(rc, 0)
            install_index = next(i for i, c in enumerate(calls)
                                 if isinstance(c, tuple) and c[0] == "install_quadlets")
            self.assertFalse(calls[install_index][1].get("start_units", True))
            stepca_index = next(i for i, c in enumerate(calls)
                                if isinstance(c, list) and c[:4] == ["systemctl", "--user", "enable", "--now"]
                                and c[4] == "step-ca.service")
            cert_boot_index = next(i for i, c in enumerate(calls)
                                   if isinstance(c, list) and len(c) >= 2
                                   and str(c[0]).endswith("bash") and str(c[1]).endswith("cert_bootstrap.sh"))
            start_index = next(i for i, c in enumerate(calls)
                               if isinstance(c, list) and c[0] == "start_installed_services")
            self.assertLess(install_index, stepca_index)
            self.assertLess(stepca_index, cert_boot_index)
            self.assertLess(cert_boot_index, start_index)


if __name__ == "__main__":
    unittest.main()
