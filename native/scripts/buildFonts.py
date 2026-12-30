"""Cuts the phone's text fonts, assets/fonts/Inter-*.ttf and JetBrains-Mono-*.ttf, from the published ones. From native/:

  npm pack @expo-google-fonts/inter@0.4.2 @expo-google-fonts/jetbrains-mono@0.4.1 --pack-destination /tmp
  mkdir -p /tmp/fonts && for f in /tmp/expo-google-fonts-*.tgz; do tar xzf "$f" -C /tmp/fonts; done
  uv run --with fonttools python scripts/buildFonts.py /tmp/fonts/package
An installed app keeps the fonts it was built with, so a changed font needs a new `version` in app.config.ts.
"""

import sys
from pathlib import Path as File

from fontTools.ttLib import TTFont

FONTS = File(__file__).resolve().parent.parent / "assets/fonts"
JOINED = ("calt", "liga", "clig", "dlig")
# Android measures the sign it cuts a line with in its own font, 0.669 em wide; a wider one loses its last dot.
ELLIPSIS_EM = 0.66


def narrow_ellipsis(font):
    name = font.getBestCmap()[0x2026]
    glyph = font["glyf"][name]
    points, _, _ = glyph.getCoordinates(font["glyf"])
    em = font["head"].unitsPerEm
    if glyph.isComposite():
        for i, dot in enumerate(glyph.components):
            dot.x = round(em * ELLIPSIS_EM / 3 * i + (em * ELLIPSIS_EM / 3 - font["hmtx"][dot.glyphName][0]) / 2)
    if not glyph.isComposite():
        start = 0
        for i, end in enumerate(glyph.endPtsOfContours):
            xs = [points[p][0] for p in range(start, end + 1)]
            shift = round(em * ELLIPSIS_EM / 3 * (i + 0.5) - (min(xs) + max(xs)) / 2)
            for p in range(start, end + 1):
                glyph.coordinates[p] = (glyph.coordinates[p][0] + shift, glyph.coordinates[p][1])
            start = end + 1
    glyph.recalcBounds(font["glyf"])
    font["hmtx"][name] = (round(em * ELLIPSIS_EM), glyph.xMin)


# === in a sentence reads as three signs and not one long one.
def drop_ligatures(font):
    table = font["GSUB"].table
    dropped = {i for i, record in enumerate(table.FeatureList.FeatureRecord) if record.FeatureTag in JOINED}
    for script in table.ScriptList.ScriptRecord:
        for lang in [script.Script.DefaultLangSys, *(record.LangSys for record in script.Script.LangSysRecord)]:
            if lang:
                lang.FeatureIndex = [i for i in lang.FeatureIndex if i not in dropped]
                lang.FeatureCount = len(lang.FeatureIndex)


def cut(source, name, change):
    font = TTFont(source, recalcTimestamp=False)
    change(font)
    font.save(FONTS / name)
    print(name, (FONTS / name).stat().st_size)


def main(package):
    root = File(package)
    for weight, name in (("400Regular", "Regular"), ("500Medium", "Medium"), ("600SemiBold", "SemiBold")):
        cut(root / weight / f"Inter_{weight}.ttf", f"Inter-{name}.ttf", narrow_ellipsis)
    for weight, name in (("400Regular", "Regular"), ("500Medium", "Medium")):
        cut(root / weight / f"JetBrainsMono_{weight}.ttf", f"JetBrains-Mono-{name}.ttf", drop_ligatures)


main(sys.argv[1])
