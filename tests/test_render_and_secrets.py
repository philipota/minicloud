import contextlib
import io
import os
import stat
import tempfile
import unittest
from pathlib import Path

from scripts.lib.render import SECRET_NAMES, build_env, render_template
from scripts.secrets_init import generate_secrets

REPO = Path(__file__).resolve().parent.parent


class TestRenderAndSecrets(unittest.TestCase):
    def test_render_substitutes_non_secret_variables_only(self):
        env = build_env(REPO / ".env.example")
        self.assertEqual(
            render_template("domain=${INTERNAL_DOMAIN}", env),
            "domain=home.lab",
        )
        with self.assertRaises(ValueError):
            render_template("x=${postgres_admin_password}", env)
        with self.assertRaises(ValueError):
            render_template("x=${UNKNOWN_VAR}", env)

    def test_render_never_writes_secret_values(self):
        env = build_env(REPO / ".env.example")
        for name in SECRET_NAMES:
            with self.assertRaises(ValueError):
                render_template(f"v=${{{name}}}", env)

    def test_secrets_init_creates_mode_600_files_without_printing_values(self):
        with tempfile.TemporaryDirectory() as d:
            sdir = Path(d) / "secrets"
            buf = io.StringIO()
            with contextlib.redirect_stdout(buf):
                created = generate_secrets(sdir, dry_run=False, podman=False)
            self.assertTrue(created)
            for name in SECRET_NAMES:
                p = sdir / name
                self.assertTrue(p.exists())
                self.assertEqual(stat.S_IMODE(p.stat().st_mode), 0o600)
                self.assertGreaterEqual(len(p.read_text()), 80)
                self.assertNotIn(p.read_text(), buf.getvalue())
                if name.endswith("_hash"):
                    self.assertTrue(p.read_text().startswith("$pbkdf2-sha512$310000$"))

    def test_secrets_init_is_idempotent(self):
        with tempfile.TemporaryDirectory() as d:
            sdir = Path(d) / "secrets"
            with contextlib.redirect_stdout(io.StringIO()):
                generate_secrets(sdir, dry_run=False)
            before = (sdir / SECRET_NAMES[0]).read_text()
            with contextlib.redirect_stdout(io.StringIO()):
                generate_secrets(sdir, dry_run=False)
            self.assertEqual((sdir / SECRET_NAMES[0]).read_text(), before)

    def test_secrets_init_dry_run_writes_nothing(self):
        with tempfile.TemporaryDirectory() as d:
            sdir = Path(d) / "secrets"
            buf = io.StringIO()
            with contextlib.redirect_stdout(buf):
                generate_secrets(sdir, dry_run=True)
            self.assertFalse(sdir.exists())


if __name__ == "__main__":
    unittest.main()
