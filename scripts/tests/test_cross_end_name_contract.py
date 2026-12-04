"""Cross-end name contract guard for A-T06 (and the T07 PWA alignment).

A-T06 settled the three-end naming isomorphism (contract
docs/iterate/contracts/A-T06.md, option 2): the Android launcher label and
the PWA short name stay the short product name ``GazeDrop``, while the store
field (``android/vibelab.yaml``) and the PWA ``name`` carry the full store
name ``GazeDrop XR``. T05 (zone E, awaiting the user's final brand decision)
will perform the mechanical rename as one separate group; until then this
test pins the current contract so the three ends cannot drift silently.
"""

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(rel: str) -> str:
    return (ROOT / rel).read_text(encoding="utf-8")


def app_name_from_strings(rel: str) -> str:
    text = read(rel)
    match = re.search(r'<string\s+name="app_name"[^>]*>(.*?)</string>', text, re.S)
    assert match, f"app_name string missing in {rel}"
    return match.group(1).strip()


class CrossEndNameContractTest(unittest.TestCase):
    def test_android_launcher_name_is_the_short_name_in_both_locales(self):
        default_name = app_name_from_strings("android/app/src/main/res/values/strings.xml")
        zh_name = app_name_from_strings("android/app/src/main/res/values-zh-rCN/strings.xml")
        self.assertEqual("GazeDrop", default_name)
        self.assertEqual(default_name, zh_name, "zh-rCN app_name must not drift from the default")

        manifest = read("android/app/src/main/AndroidManifest.xml")
        application = re.search(r"<application\b[^>]*>", manifest, re.S)
        self.assertIsNotNone(application, "AndroidManifest <application> tag missing")
        self.assertIn('android:label="@string/app_name"', application.group(0))

    def test_store_field_and_pwa_full_name_match(self):
        vibelab = read("android/vibelab.yaml")
        store_match = re.search(r"^app:\s*\n\s+name:\s*(\S+.*?)\s*$", vibelab, re.M)
        self.assertIsNotNone(store_match, "android/vibelab.yaml app.name missing")
        store_name = store_match.group(1).strip()
        self.assertEqual("GazeDrop XR", store_name)

        manifest = json.loads(read("web/public/app.webmanifest"))
        self.assertEqual("GazeDrop XR", manifest["name"])
        self.assertEqual("GazeDrop", manifest["short_name"])

    def test_three_end_full_and_short_names_are_isomorphic(self):
        # Short launcher label == PWA short_name; full store name == PWA name.
        launcher = app_name_from_strings("android/app/src/main/res/values/strings.xml")
        web_manifest = json.loads(read("web/public/app.webmanifest"))
        self.assertEqual(launcher, web_manifest["short_name"])
        self.assertTrue(web_manifest["name"].startswith(launcher))
        self.assertNotEqual(web_manifest["name"], launcher)

        # The Android brand contract test that locks this on the JVM side exists.
        brand_test = ROOT / "android/app/src/test/kotlin/dev/gazedrop/xr/brand/AppNameContractTest.kt"
        self.assertTrue(brand_test.is_file(), "AppNameContractTest.kt should lock the Android name contract")


if __name__ == "__main__":
    unittest.main()
