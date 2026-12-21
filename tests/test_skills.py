import re
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
SKILLS = REPO / ".opencode/skills"


class TestProjectSkills(unittest.TestCase):
    SKILL_EXPECTATIONS = {
        "designing-web-interfaces": (
            "Use when designing, redesigning, or polishing any web page",
            ("design direction", "Never invent endpoints", "verifying-web-ui-visually"),
        ),
        "designing-cloud-console-ux": (
            "Use when designing or improving a cloud console",
            ("HTTP health", "systemd", "admin-only", "Never optimistically flip"),
        ),
        "verifying-web-ui-visually": (
            "Use when finishing, reviewing, or claiming completion of a web UI change",
            ("screenshots", "console", "CSP", "390×844", "not confirmed"),
        ),
    }

    def _frontmatter(self, text):
        self.assertTrue(text.startswith("---\n"), "frontmatter manquant")
        end = text.find("\n---\n", 4)
        self.assertNotEqual(end, -1, "frontmatter non fermé")
        return text[4:end]

    def test_web_design_skills_have_valid_frontmatter_and_size_limits(self):
        for name, (description_prefix, keywords) in self.SKILL_EXPECTATIONS.items():
            path = SKILLS / name / "SKILL.md"
            self.assertTrue(path.exists(), f"skill manquante: {path}")
            raw = path.read_bytes()
            self.assertLessEqual(len(raw), 20_000, f"{name} dépasse 20 000 octets")
            text = raw.decode("utf-8")
            frontmatter = self._frontmatter(text)
            self.assertRegex(frontmatter, rf"(?m)^name: {re.escape(name)}$")
            desc_match = re.search(r"(?m)^description: (.+)$", frontmatter)
            self.assertIsNotNone(desc_match, f"{name}: description manquante")
            description = desc_match.group(1)
            self.assertTrue(description.startswith(description_prefix), f"{name}: description inattendue")
            self.assertLessEqual(len(description), 1024)
            for keyword in keywords:
                self.assertIn(keyword, text, f"{name}: mot-clé manquant {keyword!r}")

    def test_empty_skills_directory_does_not_hide_literal_web_skills(self):
        self.assertEqual(
            set(self.SKILL_EXPECTATIONS),
            {p.parent.name for p in SKILLS.glob("*/SKILL.md") if p.parent.name != "graphify"},
        )


if __name__ == "__main__":
    unittest.main()
