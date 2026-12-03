# /// script
# requires-python = ">=3.11"
# dependencies = ["Pillow==13.0.0", "resvg-py==0.5.0"]
# ///
"""Derive the launchers and spatial distance maps from the editable SVG."""

import argparse
import copy
import io
import os
from pathlib import Path
import subprocess
import xml.etree.ElementTree as ET

from PIL import Image
import resvg_py


ROOT = Path(__file__).resolve().parents[1]
RES = Path("android/app/src/main/res")
PUBLIC = Path("web/public")
SVG = "{http://www.w3.org/2000/svg}"
ANDROID = "http://schemas.android.com/apk/res/android"
LAYERS = ("base", "middle", "front")
ET.register_namespace("", SVG[1:-1])
ET.register_namespace("xlink", "http://www.w3.org/1999/xlink")


def svg_parts(master, names=LAYERS, scale=1, round_tile=False):
    """Keep the original group order and full-canvas coordinates for every export."""
    root = copy.deepcopy(master)
    for child in list(root):
        if child.tag == SVG + "g" and child.get("id") not in names:
            root.remove(child)
    if round_tile or scale != 1:
        defs = root.find(SVG + "defs")
        if round_tile:
            clip = ET.SubElement(defs, SVG + "clipPath", id="browser-tile")
            ET.SubElement(clip, SVG + "rect", x="0", y="0", width="256", height="256", rx="55")
        group = ET.SubElement(root, SVG + "g")
        if round_tile:
            group.set("clip-path", "url(#browser-tile)")
        for layer in list(root):
            if layer is group or layer.tag != SVG + "g":
                continue
            root.remove(layer)
            if scale != 1 and layer.get("id") != "base":
                layer.set("transform", f"translate(128 128) scale({scale}) translate(-128 -128)")
            group.append(layer)
    return ET.tostring(root, encoding="unicode")


def render(source, edge):
    data = resvg_py.svg_to_bytes(svg_string=source, width=edge, height=edge, skip_system_fonts=True)
    return Image.open(io.BytesIO(data)).convert("RGBA")


def monochrome(master):
    # The receiving aperture and dog-ear are negative space in Android's single-color mode.
    paths = list(master.iter(SVG + "path"))
    outlines = [p.get("d") for p in paths if p.get("data-mono") == "positive"]
    apertures = [p.get("d") for p in paths if p.get("data-mono") == "cut"]
    assert len(outlines) == len(apertures) == 2
    # A layer-list mask is unnecessary here. In the vector's even-odd foreground
    # each cut belongs to a single silhouette. Clip each source outline before filling.
    lines = [
        '<?xml version="1.0" encoding="utf-8"?>',
        f'<vector xmlns:android="{ANDROID}" android:width="108dp" android:height="108dp"',
        '    android:viewportWidth="256" android:viewportHeight="256">',
        '    <group android:pivotX="128" android:pivotY="128" android:scaleX="0.68" android:scaleY="0.68">',
    ]
    for outline in outlines:
        lines.extend([
            '        <group>',
            f'            <clip-path android:pathData="{outline}" />',
            '            <path android:fillColor="#FFFFFFFF" android:fillType="evenOdd"',
            f'                android:pathData="M0 0H256V256H0Z {" ".join(apertures)}" />',
            '        </group>',
        ])
    return "\n".join(lines + ['    </group>', '</vector>', ''])


def derive(master, out, spatial_plugin, kotlin_stdlib):
    def write(path, data):
        target = out / path
        target.parent.mkdir(parents=True, exist_ok=True)
        if isinstance(data, Image.Image):
            data.save(target, format="PNG", compress_level=9)
        else:
            target.write_text(data, encoding="utf-8")

    layers = [render(svg_parts(master, [name]), 1024) for name in LAYERS]
    for index, layer in enumerate(layers):
        if index:
            layer.putalpha(layer.getchannel("A").point(lambda value: 255 if value >= 128 else 0))
        write(RES / "drawable" / f"icon_3d_layer_{index}.png", layer)
    java_home = os.environ.get("JAVA_HOME")
    java = Path(java_home, "bin", "java") if java_home else "java"
    subprocess.run([
        java, "-Djava.awt.headless=true", "-XX:ActiveProcessorCount=2", "-Xmx384m",
        "--class-path", os.pathsep.join(map(str, (spatial_plugin, kotlin_stdlib))),
        ROOT / "scripts/SpatialIconDistance.java", out / RES / "drawable",
    ], check=True)

    flat = layers[0].copy()
    for layer in layers[1:]:
        flat.alpha_composite(layer)
    for name in ("ic_launcher", "ic_spatial_launcher"):
        write(RES / "mipmap-xxxhdpi" / f"{name}.png", flat)
    # Center the installation artwork within the PWA's 80%-diameter maskable zone.
    install_icon = render(svg_parts(master, scale=.89), 1024)
    for edge in (192, 512):
        write(PUBLIC / f"gazedrop-{edge}.png", install_icon.resize((edge, edge), Image.Resampling.LANCZOS).convert("RGB"))

    write(RES / "drawable-xxxhdpi/gazedrop_launcher_background.png", render(svg_parts(master, ["base"]), 432).convert("RGB"))
    adaptive = svg_parts(master, ["middle", "front"], scale=.68)
    write(RES / "drawable-xxxhdpi/gazedrop_launcher_foreground.png", render(adaptive, 432))
    write(RES / "drawable/gazedrop_launcher_monochrome.xml", monochrome(master))
    write(PUBLIC / "favicon.svg", svg_parts(master, round_tile=True) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT, help="Write project-relative paths under this directory")
    parser.add_argument("--spatial-plugin", required=True, type=Path, help="PICO Spatial (Global) 6.3.0 plugin JAR")
    parser.add_argument("--kotlin-stdlib", required=True, type=Path, help="Kotlin standard library JAR")
    arguments = parser.parse_args()
    for jar in (arguments.spatial_plugin, arguments.kotlin_stdlib):
        if not jar.is_file():
            parser.error(f"JAR does not exist: {jar}")
    derive(ET.parse(ROOT / "brand/gazedrop.svg").getroot(), arguments.output, arguments.spatial_plugin, arguments.kotlin_stdlib)
