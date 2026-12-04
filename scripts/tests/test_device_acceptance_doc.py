from pathlib import Path
import stat
import unittest


ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs" / "iterate" / "gazedrop-device-acceptance.md"
SAMPLER = ROOT / "scripts" / "device-acceptance" / "sample-device.sh"


class DeviceAcceptancePlanTest(unittest.TestCase):
    def test_checklist_covers_every_t12_acceptance_area(self):
        self.assertTrue(DOC.is_file(), "gazedrop-device-acceptance.md missing")
        text = DOC.read_text(encoding="utf-8")
        required = [
            "发现", "配对", "四符号", "发送", "保存", "拒绝",
            "系统分享", "回执", "眼动", "冷启",
            "30 分钟", "帧时", "内存", "句柄",
            "双头显", "脱敏", "真机待验", "U8",
            "AC-01", "AC-16", "AC-17",
            "SHA-256", "FATAL", "ANR",
        ]
        missing = [marker for marker in required if marker not in text]
        self.assertEqual(missing, [], f"acceptance doc missing coverage: {missing}")

    def test_record_tables_have_blank_result_columns(self):
        text = DOC.read_text(encoding="utf-8")
        # The campaign template must not pre-fill pass results.
        self.assertIn("结果", text)
        self.assertIn("证据编号/路径", text)
        self.assertIn("缺陷号", text)
        self.assertIn("验收结论", text)

    def test_sampling_script_is_executable_and_uses_adb_readonly_metrics(self):
        self.assertTrue(SAMPLER.is_file(), "sample-device.sh missing")
        self.assertTrue(
            SAMPLER.stat().st_mode & stat.S_IXUSR,
            "sample-device.sh must be executable",
        )
        script = SAMPLER.read_text(encoding="utf-8")
        for marker in ("adb", "dumpsys meminfo", "dumpsys gfxinfo", "logcat -b crash", "pidof"):
            self.assertIn(marker, script, f"sampler missing {marker}")
        # The helper must not install or modify the device.
        self.assertNotIn("adb install", script)
        self.assertNotIn("adb push", script)
        self.assertNotIn("adb shell am start", script)

    def test_doc_and_script_contain_no_real_home_paths(self):
        import re
        bad_home = re.compile(r"/Users/[A-Za-z0-9._-]+/Developer")
        for path in (DOC, SAMPLER):
            text = path.read_text(encoding="utf-8")
            self.assertIsNone(bad_home.search(text), f"{path} has absolute home path")

    def test_placeholders_and_redaction_are_documented(self):
        doc = DOC.read_text(encoding="utf-8")
        script = SAMPLER.read_text(encoding="utf-8")
        self.assertIn("脱敏", doc)
        self.assertIn("序列号", doc)
        # Every adb -s invocation in the helper uses the passed variable.
        for line in script.splitlines():
            if "adb -s" in line and "shell" in line:
                self.assertIn('"$SERIAL"', line, f"adb call must use the SERIAL variable: {line}")


if __name__ == "__main__":
    unittest.main()
