from pathlib import Path
import stat
import unittest


ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"


class ToolchainGateContractTest(unittest.TestCase):
    def test_gate_scripts_exist_and_executable(self):
        for name in ("check-toolchain.sh", "run-all-checks.sh"):
            path = SCRIPTS / name
            self.assertTrue(path.is_file(), f"missing {name}")
            self.assertTrue(path.stat().st_mode & stat.S_IXUSR, f"{name} must be executable")

    def test_check_toolchain_pins_jdk21_and_sdk_components(self):
        checker = (SCRIPTS / "check-toolchain.sh").read_text(encoding="utf-8")
        for marker in (
            "temurin-21",
            'major 21',
            "daemon/go.mod",
            "ANDROID_HOME",
            "platforms/android-35",
            "build-tools/35.0.0",
            "node",
            "python3",
        ):
            self.assertIn(marker, checker, f"check-toolchain.sh missing {marker}")

    def test_run_all_checks_matches_ci_commands(self):
        gate = (SCRIPTS / "run-all-checks.sh").read_text(encoding="utf-8")
        expected = [
            "scripts/check-toolchain.sh",
            "python3 -m unittest discover -s scripts/tests",
            "scripts/zero-leak-audit.py",
            "go vet ./...",
            "go test -race -count=1 ./...",
            "npm run typecheck",
            "npm test",
            "npm run build",
            "releaseSigningStatus",
            "testDebugUnitTest lintDebug assembleDebug",
            "--skip-go",
            "--skip-web",
            "--skip-android",
        ]
        for marker in expected:
            self.assertIn(marker, gate, f"run-all-checks.sh missing CI-parity step {marker}")
        # The gate must pin JDK 21 itself rather than inheriting an ambient JDK.
        self.assertIn("temurin-21", gate)

    def test_makefile_wires_new_targets_and_pins_jdk21(self):
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        for target in ("toolchain-check:", "check-all:", "check-scripts:"):
            self.assertIn(target, makefile, f"Makefile missing target {target}")
        self.assertIn("scripts/check-toolchain.sh", makefile)
        self.assertIn("scripts/run-all-checks.sh", makefile)
        self.assertIn("temurin-21", makefile)
        # The web test target must actually run vitest, not only the build.
        self.assertIn("npm run typecheck && npm test && npm run build", makefile)

    def test_ci_pins_jdk21_and_node22(self):
        ci = (ROOT / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")
        self.assertIn('java-version: "21"', ci)
        self.assertIn('node-version: "22"', ci)
        # T08 release job remains present.
        self.assertIn("android-release", ci)
        self.assertIn("verify-release-signature.sh", ci)


if __name__ == "__main__":
    unittest.main()
