import importlib.util
from pathlib import Path
import stat
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
MODULE_PATH = ROOT / "scripts" / "release_signing.py"

spec = importlib.util.spec_from_file_location("release_signing", MODULE_PATH)
release_signing = importlib.util.module_from_spec(spec)
sys.modules["release_signing"] = release_signing
assert spec.loader is not None
spec.loader.exec_module(release_signing)


DEBUG_APKSIGNER_OUTPUT = """
Verifies
Verified using v1 scheme (JAR signing): true
Verified using v2 scheme (APK Signature Scheme v2): true
Verified using v3 scheme (APK Signature Scheme v3): true
Number of signers: 1
Signer #1 certificate DN: CN=Android Debug, O=Android, C=US
Signer #1 certificate SHA-256 digest: 00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd:ee:ff
Signer #1 key algorithm: RSA
"""

RELEASE_APKSIGNER_OUTPUT = """
Verifies
Verified using v2 scheme (APK Signature Scheme v2): true
Verified using v3 scheme (APK Signature Scheme v3): true
Number of signers: 1
Signer #1 certificate DN: CN=GazeDrop Release, O=GazeDrop, C=CN
Signer #1 certificate SHA-256 digest: dead:beef:00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99
"""


class CertClassificationTest(unittest.TestCase):
    def test_debug_cert_detected(self):
        report = release_signing.parse_apksigner_output(DEBUG_APKSIGNER_OUTPUT)
        self.assertEqual(report.certificate_dns, ("CN=Android Debug, O=Android, C=US",))
        self.assertEqual(report.debug_cert_indexes, (0,))
        self.assertTrue(report.has_debug_certificate)
        self.assertTrue(release_signing.is_android_debug_certificate("CN=Android Debug, O=Android, C=US"))

    def test_release_cert_not_flagged(self):
        report = release_signing.parse_apksigner_output(RELEASE_APKSIGNER_OUTPUT)
        self.assertEqual(report.certificate_dns, ("CN=GazeDrop Release, O=GazeDrop, C=CN",))
        self.assertEqual(report.debug_cert_indexes, ())
        self.assertFalse(report.has_debug_certificate)
        self.assertFalse(release_signing.is_android_debug_certificate("CN=GazeDrop Release, O=GazeDrop, C=CN"))

    def test_empty_output(self):
        report = release_signing.parse_apksigner_output("")
        self.assertEqual(report.certificate_dns, ())
        self.assertFalse(report.has_debug_certificate)


class VerifyApkWithMockApksignerTest(unittest.TestCase):
    def _fake_sdk(self, temp: Path, fixture: str, exit_code: int = 0) -> Path:
        build_tools = temp / "build-tools" / "35.0.0"
        build_tools.mkdir(parents=True)
        mock = build_tools / "apksigner"
        mock.write_text(
            "#!/usr/bin/env bash\n"
            "echo '" + fixture.replace("'", "'\\''") + "'\n"
            f"exit {exit_code}\n"
        )
        mock.chmod(mock.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
        return temp

    def test_release_cert_passes_require_non_debug(self):
        with tempfile.TemporaryDirectory() as tmp:
            temp = Path(tmp)
            sdk = self._fake_sdk(temp, RELEASE_APKSIGNER_OUTPUT)
            apk = temp / "app-release.apk"
            apk.write_bytes(b"not a real apk")
            rc = release_signing.verify_apk(apk, require_non_debug=True, android_home=sdk)
            self.assertEqual(rc, 0)

    def test_debug_cert_fails_require_non_debug(self):
        with tempfile.TemporaryDirectory() as tmp:
            temp = Path(tmp)
            sdk = self._fake_sdk(temp, DEBUG_APKSIGNER_OUTPUT)
            apk = temp / "app-release.apk"
            apk.write_bytes(b"not a real apk")
            rc = release_signing.verify_apk(apk, require_non_debug=True, android_home=sdk)
            self.assertEqual(rc, 2)

    def test_invalid_signature_exit_propagates(self):
        with tempfile.TemporaryDirectory() as tmp:
            temp = Path(tmp)
            sdk = self._fake_sdk(temp, "ERROR: invalid APK", exit_code=1)
            apk = temp / "app-release.apk"
            apk.write_bytes(b"nope")
            rc = release_signing.verify_apk(apk, require_non_debug=False, android_home=sdk)
            self.assertEqual(rc, 1)

    def test_missing_apksigner_returns_usage_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            rc = release_signing.verify_apk(
                Path(tmp) / "missing.apk", android_home=Path(tmp)
            )
            self.assertEqual(rc, 3)


class SigningConfigContractTest(unittest.TestCase):
    def test_example_properties_match_gradle_wiring(self):
        example = (ROOT / "android" / "keystore.properties.example").read_text(encoding="utf-8")
        gradle = (ROOT / "android" / "app" / "build.gradle.kts").read_text(encoding="utf-8")

        for key in ("storeFile", "storePassword", "keyAlias", "keyPassword"):
            self.assertIn(key, example, f"example missing property {key}")
            # The property key is passed to the Properties lookup at the call site.
            self.assertIn(f'"{key}"', gradle, f"gradle does not reference property {key}")
            self.assertIn("getProperty(propertyName)", gradle)

        for env in (
            "GAZEDROP_KEYSTORE_PATH",
            "GAZEDROP_KEYSTORE_PASSWORD",
            "GAZEDROP_KEY_ALIAS",
            "GAZEDROP_KEY_PASSWORD",
        ):
            self.assertIn(env, example, f"example missing env override {env}")
            self.assertIn(f'"{env}"', gradle, f"gradle does not read env {env}")
        self.assertIn("System.getenv(envName)", gradle)

        # The example must only carry placeholders, never usable secrets.
        for line in example.splitlines():
            stripped = line.strip()
            if stripped.startswith(("storePassword=", "keyPassword=")):
                value = stripped.split("=", 1)[1]
                self.assertIn("__REPLACE", value)

        # Release must no longer hard-code the debug signing config unconditionally.
        self.assertIn('signingConfigs.getByName("release")', gradle)
        self.assertIn('signingConfigs.getByName("debug")', gradle)

    def test_verify_wrapper_is_executable(self):
        wrapper = ROOT / "scripts" / "verify-release-signature.sh"
        self.assertTrue(wrapper.is_file())
        mode = wrapper.stat().st_mode
        self.assertTrue(mode & stat.S_IXUSR, "verify-release-signature.sh must be executable")


if __name__ == "__main__":
    unittest.main()
