import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestPrekProject(unittest.TestCase):
    def test_pre_commit_config_defines_fast_hooks_and_full_pre_push_ci(self):
        config = (REPO / ".pre-commit-config.yaml").read_text()
        for snippet in (
            "default_install_hook_types:",
            "[pre-commit, pre-push]",
            "default_stages:",
            "repo: local",
            "id: scan-secrets",
            "id: shell-syntax",
            "id: python-compile",
            "id: validate",
            "id: local-ci",
            "entry: ./scripts/ci_local.sh",
            "stages: [pre-push]",
            "pass_filenames: false",
            "always_run: true",
        ):
            self.assertIn(snippet, config)

    def test_makefile_installs_prek_hooks_instead_of_legacy_hooks_path(self):
        makefile = (REPO / "Makefile").read_text()
        self.assertIn("PREK ?= prek", makefile)
        self.assertIn("$(PREK) install", makefile)
        self.assertIn("prek-run:", makefile)
        self.assertNotIn("core.hooksPath .githooks", makefile)
        self.assertFalse((REPO / ".githooks/pre-push").exists())

    def test_readme_and_github_ci_use_prek(self):
        readme = (REPO / "README.md").read_text()
        self.assertIn("prek", readme)
        self.assertIn("make hooks", readme)
        self.assertIn("prek run --all-files", readme)
        workflow = (REPO / ".github/workflows/ci.yml").read_text()
        self.assertIn("j178/prek-action@", workflow)
        self.assertIn("prek run --all-files --stage pre-commit", workflow)


if __name__ == "__main__":
    unittest.main()
