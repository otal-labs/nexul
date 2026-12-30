"""Builds the phone's icon font, assets/fonts/Nexul-Glyphs.ttf, and the exports in src/components/ui/glyphs.tsx.

To add an icon, put its lucide name in LUCIDE below, then from native/:
  npm pack lucide-static@1.96.0 --pack-destination /tmp && tar xzf /tmp/lucide-static-1.96.0.tgz -C /tmp
  uv run --with fonttools --with skia-pathops python scripts/buildGlyphs.py /tmp/package/font/lucide.ttf
An installed app keeps the font it was built with, so a changed font needs a new `version` in app.config.ts.
"""

import json
import math
import sys
from functools import reduce
from pathlib import Path as File

import pathops
from fontTools import subset
from fontTools.misc.transform import Transform
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.svgLib.path import parse_path
from fontTools.ttLib import TTFont

NATIVE = File(__file__).resolve().parent.parent
FONT = NATIVE / "assets/fonts/Nexul-Glyphs.ttf"
MODULE = NATIVE / "src/components/ui/glyphs.tsx"
MARKER = "// Written by scripts/buildGlyphs.py: everything below this line is replaced on the next run.\n"

LUCIDE = """
activity app-window arrow-down arrow-left arrow-right-left arrow-up at-sign bell bell-off bell-ring book-open bookmark
bot box brain bug building-complex calendar-clock calendar-days calendar-plus calendar-x check check-check chevron-down chevron-left
chevron-right chevron-up chevrons-up chevrons-up-down circle circle-alert circle-check circle-check-big circle-dashed
circle-dot circle-minus circle-pause circle-play circle-question-mark circle-user circle-x clipboard-check clock cloud-upload
code copy corner-down-right database-backup ellipsis equal external-link eye file-archive file-pen file-pen-line
file-plus file-search file-text flag flask-conical folder folder-lock gauge git-branch git-merge git-pull-request
git-pull-request-arrow git-pull-request-closed globe hand hash headphones history image-off import inbox key-round
laptop layers layout-grid lightbulb link-2 list-checks list-filter list-ordered list-todo list-tree loader lock
lock-keyhole lock-keyhole-open log-out mail mail-clock mail-x message-circle-question-mark message-square
message-square-reply messages-square mic mic-off milestone minus monitor monitor-smartphone moon moon-star notebook-pen
octagon-pause package package-check palette paperclip pin play plug plus qr-code reply rocket rss scroll-text search
send server settings shapes share-2 shield-alert shield-check shield-question-mark siren skull sliders-horizontal
smartphone smile sparkles square-kanban square-terminal star sun sun-moon ticket timer trash-2 triangle-alert
user-check user-plus user-round-check users webhook wifi-off workflow wrench x zap
""".split()

# Our own marks start past every codepoint lucide uses.
OWN_START = 0xF500


# Shapes are drawn on lucide's 24 grid, y down.
def shape(d):
    path = pathops.Path()
    parse_path(d, path.getPen())
    return path


def stroke(d, width=2.0, cap=pathops.LineCap.ROUND_CAP, dash=None):
    path = shape(d)
    path.stroke(width, cap, pathops.LineJoin.ROUND_JOIN, 4, dash)
    path.convertConicsToQuads(0.01)
    return path


def union(*paths):
    return reduce(lambda a, b: pathops.op(a, b, pathops.PathOp.UNION), paths)


def cut(path, *holes):
    return reduce(lambda a, b: pathops.op(a, b, pathops.PathOp.DIFFERENCE), holes, path)


def disc(r, cx=12, cy=12):
    return shape(f"M{cx - r} {cy}a{r} {r} 0 1 1 {2 * r} 0a{r} {r} 0 1 1 {-2 * r} 0z")


def box(x, y, w, h, r):
    return shape(
        f"M{x + r} {y}h{w - 2 * r}a{r} {r} 0 0 1 {r} {r}v{h - 2 * r}a{r} {r} 0 0 1 {-r} {r}"
        f"h{2 * r - w}a{r} {r} 0 0 1 {-r} {-r}v{2 * r - h}a{r} {r} 0 0 1 {r} {-r}z"
    )


def dashed_ring(count, r=10, fill=0.56):
    step = 2 * math.pi / count
    arcs = []
    for i in range(count):
        start = i * step - step * fill / 2 - math.pi / 2
        end = start + step * fill
        arcs.append(
            f"M{12 + r * math.cos(start):.3f} {12 + r * math.sin(start):.3f}"
            f"A{r} {r} 0 0 1 {12 + r * math.cos(end):.3f} {12 + r * math.sin(end):.3f}"
        )
    return union(*(stroke(arc, cap=pathops.LineCap.BUTT_CAP) for arc in arcs))


# The ring's inner edge is at 9, so a pie of 7 leaves a gap of 2.
def pie(end_x, end_y, large):
    return shape(f"M12 12V5A7 7 0 {large} 1 {end_x} {end_y}z")


def bars(solid):
    columns = [(3.5, 7), (10, 12), (16.5, 17)]
    return union(*(box(x, 20.5 - h, 4, h, 1) for x, h in ((x, h if i < solid else 2.5) for i, (x, h) in enumerate(columns))))


RING = cut(disc(11), disc(9))
INBOX = "M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"
CHAT = "M22 17a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 21.286V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2z"
ROCKET = [
    "M12 15v5s3.03-.55 4-2c1.08-1.62 0-5 0-5z",
    "M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09z",
    "M9 12a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.4 22.4 0 0 1-4 2z",
    "M9 12H4s.55-3.03 2-4c1.62-1.08 5 .05 5 .05z",
]

GEAR = (
    "M9.671 4.136a2.34 2.34 0 0 1 4.659 0 2.34 2.34 0 0 0 3.319 1.915 2.34 2.34 0 0 1 2.33 4.033 2.34 2.34 0 0 0 0 3.831 2.34 2.34 0 0 1-2.33 4.033 "
    "2.34 2.34 0 0 0-3.319 1.915 2.34 2.34 0 0 1-4.659 0 2.34 2.34 0 0 0-3.32-1.915 2.34 2.34 0 0 1-2.33-4.033 2.34 2.34 0 0 0 0-3.831"
    "A2.34 2.34 0 0 1 6.35 6.051a2.34 2.34 0 0 0 3.319-1.915z"
)
PAGE = "M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"
BOLT = (
    "M15.914 4a1.5 1.5 0 0 0-2.474-1.561l-9 9A1.5 1.5 0 0 0 5.5 14h4.002a.5.5 0 0 1 .471.666L8.086 20a1.5 1.5 0 0 0 2.475 1.56l9-9"
    "A1.5 1.5 0 0 0 18.5 10h-3.997a.5.5 0 0 1-.472-.667z"
)
LAPTOP = (
    "M18 5a2 2 0 0 1 2 2v8.526a2 2 0 0 0 .212.897l1.068 2.127a1 1 0 0 1-.9 1.45H3.62a1 1 0 0 1-.9-1.45l1.068-2.127A2 2 0 0 0 4 15.526V7a2 2 0 0 1 2-2z"
)


def filled(*outlines):
    return union(*(p for d in outlines for p in (shape(d), stroke(d))))


# Append only: a mark's place in this list is its codepoint.
OWN = {
    "status-backlog": dashed_ring(10),
    "status-todo": RING,
    "status-progress": union(RING, pie(12, 19, 0)),
    "status-review": union(RING, pie(5, 12, 1)),
    "status-testing": union(RING, disc(4)),
    "status-done": cut(disc(11), stroke("M16.75 8.5l-6.25 7L7.25 12.25", 2.25)),
    "status-cancelled": cut(disc(11), stroke("M15.5 8.5l-7 7M8.5 8.5l7 7", 2.25)),
    "priority-none": union(*(box(x, 10.9, 4.5, 2.2, 1.1) for x in (3, 9.75, 16.5))),
    "priority-low": bars(1),
    "priority-medium": bars(2),
    "priority-high": bars(3),
    "priority-urgent": cut(box(2.5, 2.5, 19, 19, 4.5), stroke("M12 7.25v5.5", 2.5), disc(1.5, cy=16.75)),
    "inbox-filled": cut(filled(INBOX), stroke("M23.5 12H16l-2 3h-4l-2-3H.5")),
    "chat-filled": filled(CHAT),
    "board-filled": cut(box(2, 2, 20, 20, 3), stroke("M8 7v7M12 7v4M16 7v9")),
    "deploys-filled": cut(filled(*ROCKET), disc(1.75, 15.5, 8.5)),
    # Lucide's own check and minus go thin inside a 12 to 14px box.
    "check-bold": stroke("M20 6 9 17l-5-5", 3.5),
    "minus-bold": stroke("M5 12h14", 3.5),
    "settings-filled": cut(filled(GEAR), disc(3)),
    "docs-filled": cut(filled(PAGE), stroke("M16 13H8"), stroke("M16 17H8"), stroke("M10 9H8")),
    "calendar-filled": cut(union(box(2, 2, 20, 20, 3), stroke("M8 2v2M16 2v2")), stroke("M6.5 9h11"), disc(1.25, 8, 15), disc(1.25, 12, 15), disc(1.25, 16, 15)),
    "plays-filled": filled(BOLT),
    "automations-filled": union(box(2, 2, 10, 10, 3), box(12, 12, 10, 10, 3), stroke("M7 11v4a2 2 0 0 0 2 2h4")),
    "memories-filled": cut(union(disc(4, 9, 5), disc(4, 15, 5), disc(5, 6.5, 8.5), disc(5, 17.5, 8.5), disc(5, 6, 13), disc(5, 18, 13), disc(5, 8, 18), disc(5, 16, 18), box(5, 5, 14, 14, 2)), stroke("M12 19V5", 1.75), stroke("M12 8.5a4 4 0 0 1-3.5 3.5M12 8.5a4 4 0 0 0 3.5 3.5M4.5 13.5a4 4 0 0 1 3 1.5M19.5 13.5a4 4 0 0 0-3 1.5", 1.5)),
    "computers-filled": cut(filled(LAPTOP), stroke("M5.5 16h13")),
    "runners-filled": cut(union(box(1, 1, 22, 10, 3), box(1, 13, 22, 10, 3)), disc(1.25, 6, 6), disc(1.25, 6, 18)),
    "all-filled": union(*(box(x, y, 9, 9, 2) for x in (2, 13) for y in (2, 13))),
    # The bar's own cut: heavier than lucide's 2, and a rocket without the small parts that go weak at 23px.
    "inbox-bar": stroke("M22 12h-6l-2 3h-4l-2-3H2" + INBOX, 2.35),
    "chat-bar": stroke(CHAT, 2.35),
    "board-bar": union(stroke("M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z", 2.35), stroke("M8 7.5v6M12 7.5v3M16 7.5v8", 2.35)),
    "deploys-bar": stroke(ROCKET[2] + "M9 12H4s.55-3.03 2-4c1.62-1.08 5 .05 5 .05M12 15v5s3.03-.55 4-2c1.08-1.62 0-5 0-5M3.5 20.5 6.5 17.5", 2.35),
}


def pascal(name):
    return "".join(part.capitalize() for part in name.split("-"))


def draw(path, em):
    pen = TTGlyphPen(None)
    scale = em / 24
    path.draw(TransformPen(Cu2QuPen(pen, 0.5, reverse_direction=False), Transform(scale, 0, 0, -scale, 0, em)))
    return pen.glyph()


# Lucide's build leaves a one-point contour at the origin, which stretches every glyph's bounds.
def drop_strays(glyph):
    start, coords, ends, flags = 0, [], [], []
    for end in glyph.endPtsOfContours:
        if end - start >= 2:
            coords += glyph.coordinates[start : end + 1]
            flags += glyph.flags[start : end + 1]
            ends.append(len(coords) - 1)
        start = end + 1
    glyph.coordinates = type(glyph.coordinates)(coords)
    glyph.flags = type(glyph.flags)(flags)
    glyph.endPtsOfContours = ends
    glyph.numberOfContours = len(ends)


def main(source):
    font = TTFont(source, recalcTimestamp=False)
    # Its ligature table is malformed and fails to parse; the app draws by codepoint.
    del font["GSUB"]
    # Read by codepoint: a renamed icon keeps its old glyph name in the font.
    codepoints = json.loads(File(source).with_name("codepoints.json").read_text())
    codes = {name: codepoints[name] for name in LUCIDE}
    options = subset.Options(layout_features=[], hinting=False, notdef_outline=False, name_IDs=[1, 2, 4, 6])
    subsetter = subset.Subsetter(options)
    subsetter.populate(unicodes=codes.values())
    subsetter.subset(font)

    em = font["head"].unitsPerEm
    glyf, metrics = font["glyf"], font["hmtx"]
    cmaps = [table for table in font["cmap"].tables if table.isUnicode()]
    for name in font.getBestCmap().values():
        drop_strays(glyf[name])
    order = font.getGlyphOrder()
    for i, (name, path) in enumerate(OWN.items()):
        codes[name] = OWN_START + i
        glyf[name] = draw(path, em)
        order.append(name)
        for table in cmaps:
            table.cmap[codes[name]] = name
    font.setGlyphOrder(list(dict.fromkeys(order)))
    for name in font.getBestCmap().values():
        glyf[name].recalcBounds(glyf)
        metrics[name] = (em, glyf[name].xMin)

    # The glyphs fill the em from the baseline up, so ascent + descent = em centres them in a line of their own size.
    font["hhea"].ascent = font["OS/2"].sTypoAscender = font["OS/2"].usWinAscent = em
    font["hhea"].descent = font["OS/2"].sTypoDescender = font["OS/2"].usWinDescent = 0
    font["hhea"].lineGap = font["OS/2"].sTypoLineGap = 0
    names = font["name"]
    names.names = []
    for name_id, value in {1: "Nexul Glyphs", 2: "Regular", 4: "Nexul Glyphs", 6: "NexulGlyphs-Regular"}.items():
        names.setName(value, name_id, 3, 1, 0x409)
    font.save(FONT)

    hand = MODULE.read_text().split(MARKER)[0]
    exports = "".join(f'export const {pascal(n)} = glyph("\\u{c:04x}");\n' for n, c in sorted(codes.items()))
    MODULE.write_text(hand + MARKER + exports)
    print(f"{len(codes)} glyphs, {FONT.stat().st_size} bytes")


main(sys.argv[1])
