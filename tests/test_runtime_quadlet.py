import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import build_env, render_template

REPO = Path(__file__).resolve().parent.parent
GENERATOR = Path("/usr/lib/systemd/system-generators/podman-system-generator")


@unittest.skipUnless(GENERATOR.exists(), "générateur Quadlet Podman indisponible")
class TestRuntimeQuadlet(unittest.TestCase):
    def test_all_rendered_quadlets_are_accepted_by_podman_generator(self):
        base = "/tmp/opencode" if Path("/tmp/opencode").exists() else None
        with tempfile.TemporaryDirectory(dir=base) as d:
            tmp = Path(d)
            qdir = tmp / "containers" / "systemd"
            out = tmp / "out"
            qdir.mkdir(parents=True)
            out.mkdir()
            env = build_env(REPO / ".env.example")
            for p in sorted((REPO / "quadlet").rglob("*.container")):
                (qdir / p.name).write_text(render_template(p.read_text(), env))
            for p in sorted((REPO / "quadlet").rglob("*.network")):
                (qdir / p.name).write_text(render_template(p.read_text(), env))
            res = subprocess.run(
                [str(GENERATOR), "--user", str(out), str(out), str(out)],
                env={"XDG_CONFIG_HOME": str(tmp), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"},
                capture_output=True, text=True,
            )
            self.assertEqual(res.returncode, 0, res.stderr)
            self.assertNotIn("processing encountered some errors", res.stderr)
            services = {s.name for s in out.glob("*.service")}
            for expected in (
                "caddy.service", "internal-tls.service", "step-ca.service",
                "postgres.service", "forgejo.service",
                "homelab-net-network.service", "homelab-data-network.service",
            ):
                self.assertIn(expected, services)
            # Toute dépendance Requires= vers une unité locale doit exister.
            for unit_file in list((REPO / "quadlet").rglob("*.container")) + list((REPO / "quadlet").rglob("*.network")):
                for line in unit_file.read_text().splitlines():
                    if line.startswith("Requires="):
                        for dep in line.split("=", 1)[1].split():
                            if dep.endswith(".service") and "@" not in dep:
                                self.assertIn(dep, services, f"{unit_file.name}: {dep}")
            # les unités générées doivent être syntaxiquement valides pour systemd
            verify = subprocess.run(
                ["systemd-analyze", "--user", "verify", *[str(out / f) for f in sorted(services)]],
                env={"XDG_CONFIG_HOME": str(tmp), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": str(tmp)},
                capture_output=True, text=True,
            )
            # systemd-analyze peut signaler des unités absentes (network/volumes) ; on exige l'absence d'erreur de syntaxe
            self.assertNotIn("Failed to parse", verify.stderr)
            self.assertNotIn("Unknown key", verify.stderr)


if __name__ == "__main__":
    unittest.main()
