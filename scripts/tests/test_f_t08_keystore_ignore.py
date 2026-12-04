"""F-T08 integration seam guard: real signing material never enters git.

F-T08 wired the release signing chain (Gradle reads android/keystore.properties
or GAZEDROP_KEYSTORE_* env, debug fallback otherwise) and left one
out-of-zone hardening item to the integration branch: a root .gitignore pattern
``keystore.properties`` (no leading slash, so it matches both
``android/keystore.properties`` and a repository-root copy) while still
allowing ``keystore.properties.example``. The CI audit additionally rejects
tracked keystore.properties; this test pins the ignore behavior locally.
No real keystore or password is ever created or referenced here.
"""

import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


class FT08KeystoreIgnoreContractTest(unittest.TestCase):
    def test_gitignore_has_unanchored_keystore_properties_pattern(self):
        gitignore = (ROOT / ".gitignore").read_text(encoding="utf-8")
        patterns = [line.strip() for line in gitignore.splitlines()
                    if line.strip() and not line.strip().startswith("#")]
        self.assertIn("keystore.properties", patterns)
        # The example template must remain committable.
        self.assertTrue((ROOT / "android/keystore.properties.example").is_file())

    def test_git_check_ignore_covers_real_properties_but_not_example(self):
        def check_ignore(path: str) -> int:
            result = subprocess.run(
                ["git", "-C", str(ROOT), "check-ignore", path],
                capture_output=True, text=True,
            )
            return result.returncode

        # returncode 0 = path is ignored.
        self.assertEqual(0, check_ignore("android/keystore.properties"))
        self.assertEqual(0, check_ignore("keystore.properties"))
        # The example template is not ignored (returncode 1 = no match).
        self.assertEqual(1, check_ignore("android/keystore.properties.example"))

    def test_no_keystore_properties_is_tracked(self):
        result = subprocess.run(
            ["git", "-C", str(ROOT), "ls-files", "*keystore.properties"],
            capture_output=True, text=True,
        )
        tracked = [line for line in result.stdout.splitlines()
                   if line.endswith("keystore.properties")]
        self.assertEqual([], tracked)
        # The example may be tracked (and is, by the F-T08 commit).
        self.assertIn("android/keystore.properties.example",
                      subprocess.run(["git", "-C", str(ROOT), "ls-files",
                                      "android/keystore.properties.example"],
                                     capture_output=True, text=True).stdout.split())


if __name__ == "__main__":
    unittest.main()
