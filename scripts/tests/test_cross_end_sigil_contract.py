"""Cross-end pairing sigil pool parity guard for A-T16 and D-T17.

The 16-symbol pool (ids, glyphs, order and stable per-id colors) is the frozen
wire contract shared by:
  * Go daemon  : daemon/internal/handshake/handshake.go SigilPalette/SigilNames
                 (pinned by the Appendix A golden vector "◆ ⌘ △ ⬡"),
  * Web        : web/src/PairingSymbols.tsx PAIRING_SYMBOLS (T17 inline SVG),
  * Android    : android/.../ui/PairingSymbolTiles.kt registry plus the
                 android/app/src/main/res/drawable/gd_sigil_<id>.xml vectors (T16).

The zone suites already assert each end against its own wire constants; this
integration test fails if the three ends drift apart after a merge. It is a
static parity guard; the per-code visual comparison on a real headset/browser
session remains part of the T12 device acceptance campaign.
"""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

EXPECTED_IDS = [
    "diamond", "hex", "triangle", "command", "hollow_diamond", "circle",
    "target", "up_tri", "down_tri", "solid_diamond", "dot", "star4",
    "sparkle", "star5", "lozenge", "prism",
]
EXPECTED_GLYPHS = [
    "◈", "⬡", "△", "⌘", "◇", "○", "◎", "▲", "▽", "◆", "●", "✦",
    "✧", "★", "❖", "⟐",
]
EXPECTED_COLORS = {
    "diamond": "#2f6db3", "hex": "#0e8a86", "triangle": "#9a6b14",
    "command": "#7350c2", "hollow_diamond": "#c2542e", "circle": "#2e8b57",
    "target": "#c0392b", "up_tri": "#1f6f8b", "down_tri": "#a05a2c",
    "solid_diamond": "#33414f", "dot": "#d43f8d", "star4": "#d99a06",
    "sparkle": "#4f7fe0", "star5": "#d35400", "lozenge": "#12967c",
    "prism": "#6d4c41",
}
GOLDEN_ID_ORDER = ["solid_diamond", "command", "triangle", "hex"]
GOLDEN_GLYPHS = ["◆", "⌘", "△", "⬡"]


def extract_go_array(source: str, name: str) -> list[str]:
    match = re.search(rf"var\s+{name}\s*=\s*\[\d+\]string\s*\{{(.*?)\}}", source, re.S)
    assert match, f"Go {name} array not found"
    return re.findall(r'"([^"]*)"', match.group(1))


def parse_web_pool(source: str) -> list[dict[str, str]]:
    entries = []
    for line in source.splitlines():
        if "id:" not in line or "glyph:" not in line:
            continue
        id_match = re.search(r"id:\s*'([^']+)'", line)
        glyph_match = re.search(r"glyph:\s*'([^']+)'", line)
        color_match = re.search(r"color:\s*'(#[0-9a-fA-F]{6})'", line)
        if id_match and glyph_match and color_match:
            entries.append({
                "id": id_match.group(1),
                "glyph": glyph_match.group(1),
                "color": color_match.group(1).lower(),
            })
    return entries


def parse_android_registry(source: str) -> list[dict[str, str]]:
    entries = []
    pattern = re.compile(
        r'tile\(\s*"([^"]+)"\s*,\s*"([^"]+)"\s*,\s*"(#[0-9A-Fa-f]{6})"\s*,\s*R\.drawable\.gd_sigil_([a-z0-9_]+)\s*\)'
    )
    for match in pattern.finditer(source):
        entries.append({
            "id": match.group(1),
            "glyph": match.group(2),
            "color": match.group(3).lower(),
            "res": match.group(4),
        })
    return entries


class CrossEndSigilContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        go_source = (ROOT / "daemon/internal/handshake/handshake.go").read_text(encoding="utf-8")
        cls.go_glyphs = extract_go_array(go_source, "SigilPalette")
        cls.go_ids = extract_go_array(go_source, "SigilNames")

        web_source = (ROOT / "web/src/PairingSymbols.tsx").read_text(encoding="utf-8")
        cls.web = parse_web_pool(web_source)

        android_source = (ROOT / "android/app/src/main/kotlin/dev/gazedrop/xr/ui/PairingSymbolTiles.kt").read_text(encoding="utf-8")
        cls.android = parse_android_registry(android_source)

    def test_go_pool_matches_frozen_16_entry_contract(self):
        self.assertEqual(EXPECTED_IDS, self.go_ids)
        self.assertEqual(EXPECTED_GLYPHS, self.go_glyphs)
        self.assertEqual(16, len(self.go_ids))
        self.assertEqual(len(self.go_ids), len(set(self.go_ids)))
        self.assertEqual(len(self.go_glyphs), len(set(self.go_glyphs)))

    def test_web_pool_matches_go_ids_glyphs_and_colors(self):
        self.assertEqual(16, len(self.web), "PairingSymbols.tsx should define 16 tiles")
        self.assertEqual(EXPECTED_IDS, [e["id"] for e in self.web])
        self.assertEqual(EXPECTED_GLYPHS, [e["glyph"] for e in self.web])
        for entry in self.web:
            self.assertEqual(EXPECTED_COLORS[entry["id"]], entry["color"],
                             f"Web color drift for {entry['id']}")

    def test_android_registry_matches_go_ids_glyphs_and_web_colors(self):
        self.assertEqual(16, len(self.android), "PairingSymbolTiles registry should list 16 tiles")
        self.assertEqual(EXPECTED_IDS, [e["id"] for e in self.android])
        self.assertEqual(EXPECTED_GLYPHS, [e["glyph"] for e in self.android])
        web_by_id = {e["id"]: e for e in self.web}
        for entry in self.android:
            self.assertEqual(EXPECTED_COLORS[entry["id"]], entry["color"],
                             f"Android color drift for {entry['id']}")
            self.assertEqual(web_by_id[entry["id"]]["color"], entry["color"],
                             f"Android/Web color mismatch for {entry['id']}")
            self.assertEqual(entry["res"], entry["id"])

    def test_every_android_vector_drawable_exists_and_uses_contract_color(self):
        drawable_dir = ROOT / "android/app/src/main/res/drawable"
        for entry in self.android:
            xml_path = drawable_dir / f"gd_sigil_{entry['res']}.xml"
            self.assertTrue(xml_path.is_file(), f"missing vector drawable {xml_path.name}")
            xml = xml_path.read_text(encoding="utf-8")
            self.assertIn("<vector", xml, f"{xml_path.name} is not a VectorDrawable")
            self.assertIn(entry["color"].upper(), xml.upper(),
                          f"{xml_path.name} does not use contract color {entry['color']}")

    def test_appendix_a_golden_vector_is_stable_on_all_ends(self):
        go_by_id = dict(zip(self.go_ids, self.go_glyphs))
        web_by_id = {e["id"]: e["glyph"] for e in self.web}
        android_by_id = {e["id"]: e["glyph"] for e in self.android}
        for by_id in (go_by_id, web_by_id, android_by_id):
            self.assertEqual(GOLDEN_GLYPHS, [by_id[sid] for sid in GOLDEN_ID_ORDER])


if __name__ == "__main__":
    unittest.main()
