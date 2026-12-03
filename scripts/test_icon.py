# /// script
# requires-python = ">=3.11"
# dependencies = ["Pillow==13.0.0"]
# ///
"""Check the pixels shipped in the PICO, Android and PWA launchers."""

import json
from pathlib import Path
import unittest
from urllib.parse import urlsplit

from PIL import Image, ImageChops


ROOT = Path(__file__).resolve().parents[1]
RES = ROOT / "android/app/src/main/res"
PUBLIC = ROOT / "web/public"


class LauncherImages(unittest.TestCase):
    def load(self, path, edge):
        with Image.open(path) as image:
            self.assertEqual(image.size, (edge, edge), str(path))
            self.assertEqual(image.format, "PNG", str(path))
            return image.convert("RGBA")

    def test_pico_contours_distance_fields_and_compatibility_launcher(self):
        layers = []
        for index in range(3):
            image = self.load(RES / f"drawable/icon_3d_layer_{index}.png", 1024)
            alpha = image.getchannel("A")
            sdf = self.load(RES / f"drawable/icon_3d_sdf_{index}.png", 1024)
            channels = sdf.split()
            for channel in channels[:3]:
                self.assertIsNone(ImageChops.difference(channel, channels[3]).getbbox())
            distance = channels[3]
            if index == 0:
                self.assertEqual(alpha.getextrema(), (255, 255))
                self.assertEqual(distance.getextrema(), (255, 255))
            else:
                self.assertEqual({v for n, v in alpha.getcolors()}, {0, 255})
                self.assertEqual(distance.getextrema(), (0, 255))
                self.assertGreater(len(distance.getcolors()), 16)
                self.assertIsNone(ImageChops.subtract(distance, alpha).getbbox())
            layers.append(image)
        flat = Image.alpha_composite(Image.alpha_composite(layers[0], layers[1]), layers[2])
        for name in ("ic_launcher", "ic_spatial_launcher"):
            launcher = self.load(RES / f"mipmap-xxxhdpi/{name}.png", 1024)
            self.assertEqual(flat.tobytes(), launcher.tobytes())

    def test_android_foreground_fits_the_safe_circle(self):
        size = 432
        image = self.load(RES / "drawable-xxxhdpi/gazedrop_launcher_foreground.png", size)
        alpha = image.getchannel("A")
        self.assertEqual(alpha.getextrema(), (0, 255))
        left, top, right, bottom = alpha.getbbox()
        for y in range(top, bottom):
            for x in range(left, right):
                if alpha.getpixel((x, y)) >= 128:
                    self.assertLessEqual((x + .5 - size / 2) ** 2 + (y + .5 - size / 2) ** 2, 132 ** 2)

    def test_maskable_web_icons_have_opaque_pixels_and_reserved_margins(self):
        manifest = json.loads((PUBLIC / "app.webmanifest").read_text())
        self.assertEqual({r["sizes"] for r in manifest["icons"]}, {"192x192", "512x512"})
        for entry in manifest["icons"]:
            self.assertEqual(set(entry["purpose"].split()), {"any", "maskable"})
            size = int(entry["sizes"].split("x")[0])
            icon = self.load(PUBLIC / urlsplit(entry["src"]).path.lstrip("/"), size)
            self.assertEqual(icon.getchannel("A").getextrema(), (255, 255))
            # Every inked part of this blue mark is darker than the pale tile.
            for y in range(size):
                for x in range(size):
                    if icon.getpixel((x, y))[0] < 185:
                        self.assertLessEqual((x + .5 - size / 2) ** 2 + (y + .5 - size / 2) ** 2, (.4 * size) ** 2)


if __name__ == "__main__":
    unittest.main()
