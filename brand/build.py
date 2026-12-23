#!/usr/bin/env python3
"""Build the Control 8 mark and lockups.

The mark is one square, sheared. The top edge slides right by three
tenths of the side. Top and bottom stay level.

The wordmark is "Control 8" in IBM Plex Sans Medium. The 8 is the
font's figure. Wordmark outlines come from that font (OFL). The font
file is not committed. Pass it as the first argument, or leave it at
/tmp/c8-brand-fonts/IBMPlexSans-Medium.ttf. Regular is the preview
sentence.

  python3 brand/build.py [Medium.ttf] [Regular.ttf]
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

from fontTools.misc.transform import Transform
from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont
from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parent
PNG = ROOT / "png"

HEX = {"rack": "#141A21", "record": "#F4F1EA", "chassis": "#5E6A76"}

Points = list[tuple[float, float]]
Box = tuple[float, float, float, float]
Colour = tuple[int, int, int, int]

RACK, RECORD, CHASSIS = ((*bytes.fromhex(color[1:]), 255) for color in HEX.values())

# One square. The top edge slides right by three tenths of the side.
SIDE = 100.0
SHEAR = 30.0
# The mark shares the cap box: top on the cap line, bottom on the baseline.
MARK_OVER_CAP = 1.0
GAP_OVER_CAP = 0.42
# Long side of the mark, as a fraction of the icon.
ICON_MARK = 0.54
ICON_RADIUS = 0.22


def unit() -> Points:
    s, sh = SIDE, SHEAR
    return [(sh, 0.0), (s + sh, 0.0), (s, s), (0.0, s)]


def aspect() -> float:
    x0, y0, x1, y1 = bounds(unit())
    return (x1 - x0) / (y1 - y0)


def bounds(poly: Points) -> Box:
    xs = [p[0] for p in poly]
    ys = [p[1] for p in poly]
    return min(xs), min(ys), max(xs), max(ys)


def fit(poly: Points, height: float, left: float, mid_y: float) -> Points:
    """Scale so the mark is `height` tall, sit its left edge at `left`, and center it on `mid_y`."""
    x0, y0, x1, y1 = bounds(poly)
    scale = height / (y1 - y0)
    top = mid_y - height / 2
    return [(left + (x - x0) * scale, top + (y - y0) * scale) for x, y in poly]


def fit_box(poly: Points, box: float, cx: float, cy: float) -> Points:
    """Scale uniformly so the longer side is `box`, and center on `cx, cy`."""
    x0, y0, x1, y1 = bounds(poly)
    scale = box / max(x1 - x0, y1 - y0)
    w, h = (x1 - x0) * scale, (y1 - y0) * scale
    left, top = cx - w / 2, cy - h / 2
    return [(left + (x - x0) * scale, top + (y - y0) * scale) for x, y in poly]


def path_of(poly: Points) -> str:
    x, y = poly[0]
    cmds = [f"M{x:.2f} {y:.2f}"]
    cmds += [f"L{px:.2f} {py:.2f}" for px, py in poly[1:]]
    cmds.append("Z")
    return " ".join(cmds)


def round_path(d: str) -> str:
    def r(match: re.Match[str]) -> str:
        s = f"{float(match.group()):.2f}".rstrip("0").rstrip(".")
        return "0" if s in ("", "-0") else s

    return re.sub(r"-?\d+\.\d+", r, d)


def svg(body: str, w: float, h: float, title: str) -> str:
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" '
        f'viewBox="0 0 {w:.2f} {h:.2f}" role="img" aria-labelledby="title">\n'
        f'  <title id="title">{title}</title>\n'
        f"{body}\n</svg>\n"
    )


class Face:
    def __init__(self, path: Path):
        self.font = TTFont(str(path))
        self.cmap = self.font.getBestCmap()
        self.gs = self.font.getGlyphSet()
        self.upem = self.font["head"].unitsPerEm
        self.cap = self.font["OS/2"].sCapHeight
        self._kern = self._load_kern()

    def _load_kern(self) -> dict[tuple[str, str], int]:
        pairs: dict[tuple[str, str], int] = {}
        gpos = self.font["GPOS"].table
        for lookup in gpos.LookupList.Lookup:
            for sub in lookup.SubTable:
                st = getattr(sub, "ExtSubTable", sub)
                if type(st).__name__ != "PairPos":
                    continue
                glyphs = list(st.Coverage.glyphs)
                if st.Format == 1:
                    for i, name in enumerate(glyphs):
                        for pv in st.PairSet[i].PairValueRecord:
                            x = int(getattr(pv.Value1, "XAdvance", 0) or 0)
                            if x:
                                pairs[(name, pv.SecondGlyph)] = pairs.get((name, pv.SecondGlyph), 0) + x
                elif st.Format == 2:
                    c1 = st.ClassDef1.classDefs
                    for left in glyphs:
                        row = st.Class1Record[c1.get(left, 0)].Class2Record
                        for right, b in st.ClassDef2.classDefs.items():
                            x = int(getattr(row[b].Value1, "XAdvance", 0) or 0)
                            if x:
                                pairs[(left, right)] = pairs.get((left, right), 0) + x
        return pairs

    def kern(self, left: str, right: str) -> int:
        return self._kern.get((left, right), 0)

    def glyph(self, ch: str) -> str:
        name = self.cmap.get(ord(ch))
        if not name:
            raise SystemExit(f"font has no {ch!r}")
        return name

    def advance(self, ch: str) -> int:
        return self.gs[self.glyph(ch)].width

    def layout(self, text: str, cap_px: float) -> tuple[str, float, Box]:
        """SVG path and advance. Baseline is y=0, y grows down, capitals occupy y=-cap_px."""
        scale = cap_px / self.cap
        pen = SVGPathPen(self.gs)
        box = BoundsPen(self.gs)
        x = 0.0
        prev = None
        for ch in text:
            name = self.glyph(ch)
            if prev:
                x += self.kern(prev, name) * scale
            matrix = Transform(scale, 0, 0, -scale, x, 0)
            self.gs[name].draw(TransformPen(pen, matrix))
            self.gs[name].draw(TransformPen(box, matrix))
            x += self.advance(ch) * scale
            prev = name
        return round_path(pen.getCommands()), x, box.bounds


def write(name: str, text: str) -> None:
    (ROOT / name).write_text(text)
    print(f"wrote {name}")


def paint(poly: Points, fg: Colour, bg: Colour, scale: float) -> Image.Image:
    x0, y0, x1, y1 = bounds(poly)
    ss = 4
    w, h = max(1, round((x1 - x0) * scale)), max(1, round((y1 - y0) * scale))
    im = Image.new("RGBA", (w * ss, h * ss), bg)
    d = ImageDraw.Draw(im)
    pts = [((x - x0) * scale * ss, (y - y0) * scale * ss) for x, y in poly]
    d.polygon(pts, fill=fg)
    return im.resize((w, h), Image.Resampling.LANCZOS)


def icon_image(size: int, shape: str) -> Image.Image:
    ss = 4
    canvas = size * ss
    im = Image.new("RGBA", (canvas, canvas), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    if shape == "roundrect":
        d.rounded_rectangle((0, 0, canvas - 1, canvas - 1), radius=int(size * ICON_RADIUS * ss), fill=RACK)
    else:
        d.ellipse((0, 0, canvas - 1, canvas - 1), fill=RACK)
    poly = fit_box(unit(), size * ICON_MARK, size / 2, size / 2)
    d.polygon([(x * ss, y * ss) for x, y in poly], fill=RECORD)
    return im.resize((size, size), Image.Resampling.LANCZOS)


def icon_svg(shape: str) -> str:
    size = 64.0
    poly = fit_box(unit(), size * ICON_MARK, size / 2, size / 2)
    if shape == "roundrect":
        field = f'  <rect width="64" height="64" rx="{64 * ICON_RADIUS:.2f}" fill="{HEX["rack"]}"/>'
    else:
        field = f'  <circle cx="32" cy="32" r="32" fill="{HEX["rack"]}"/>'
    body = f'{field}\n  <path fill="{HEX["record"]}" d="{path_of(poly)}"/>'
    return svg(body, 64, 64, "Control 8")


def main() -> None:
    """Writes the mark, the lockup, the stacked lockup (the name centered under the mark), the icons and their previews."""
    medium_path = Path(sys.argv[1]) if len(sys.argv) > 1 else Path("/tmp/c8-brand-fonts/IBMPlexSans-Medium.ttf")
    regular_path = Path(sys.argv[2]) if len(sys.argv) > 2 else Path("/tmp/c8-brand-fonts/IBMPlexSans-Regular.ttf")
    if not medium_path.exists():
        raise SystemExit(f"missing {medium_path}")
    face = Face(medium_path)
    name = "Control 8"

    raw = unit()
    x0, y0, x1, y1 = bounds(raw)
    shifted = [(x - x0, y - y0) for x, y in raw]
    write("mark.svg", svg(f'  <path fill="currentColor" d="{path_of(shifted)}"/>', x1 - x0, y1 - y0, name))

    def lockup(cap: float) -> tuple[str, Points, Box, float]:
        """The mark and then the name, both in the cap box y=-cap..0."""
        text, _width, tb = face.layout(name, cap)
        height = cap * MARK_OVER_CAP
        gap = cap * GAP_OVER_CAP
        poly = fit(unit(), height, 0, -cap / 2)
        shift = max(p[0] for p in poly) + gap
        return text, poly, tb, shift

    cap = 120.0
    text, poly, tb, shift = lockup(cap)
    xs = [p[0] for p in poly] + [tb[0] + shift, tb[2] + shift]
    ys = [p[1] for p in poly] + [tb[1], tb[3]]
    vx, vy = min(xs), min(ys)
    vw, vh = max(xs) - vx, max(ys) - vy
    body = (
        f'  <g transform="translate({-vx:.2f} {-vy:.2f})">\n'
        f'    <path fill="currentColor" d="{path_of(poly)}"/>\n'
        f'    <path fill="currentColor" transform="translate({shift:.2f} 0)" d="{text}"/>\n'
        f"  </g>"
    )
    write("lockup.svg", svg(body, vw, vh, name))

    name_cap = 64.0
    word, word_w, nb = face.layout(name, name_cap)
    mark_w = word_w * 0.52
    mark_h = mark_w / aspect()
    gap = name_cap * 0.55
    stack_w = max(mark_w, word_w)
    poly = fit(unit(), mark_h, (stack_w - mark_w) / 2, mark_h / 2)
    baseline = mark_h + gap + name_cap
    desc = max(0.0, nb[3] if nb else 0)
    pad = name_cap * 0.45
    stack_body = (
        f'  <g transform="translate({pad:.2f} {pad:.2f})">\n'
        f'    <path fill="currentColor" d="{path_of(poly)}"/>\n'
        f'    <path fill="currentColor" transform="translate({(stack_w - word_w) / 2:.2f} {baseline:.2f})" d="{word}"/>\n'
        f"  </g>"
    )
    write(
        "lockup-stacked.svg",
        svg(stack_body, stack_w + pad * 2, baseline + desc + pad * 2, name),
    )

    write("app-icon.svg", icon_svg("roundrect"))
    write("avatar.svg", icon_svg("circle"))

    PNG.mkdir(exist_ok=True)
    bw, bh = bounds(shifted)[2], bounds(shifted)[3]
    long = max(bw, bh)
    paint(shifted, RACK, (0, 0, 0, 0), 1024 / long).save(PNG / "mark.png")
    paint(shifted, RECORD, (0, 0, 0, 0), 1024 / long).save(PNG / "mark-reverse.png")
    for px in (16, 24, 32, 48, 64):
        paint(shifted, RACK, RECORD, px / bh).save(PNG / f"mark-{px}.png")
    icon_image(1024, "roundrect").save(PNG / "app-icon.png")
    icon_image(512, "roundrect").save(PNG / "app-icon-512.png")
    icon_image(180, "roundrect").save(PNG / "apple-touch-icon.png")
    icon_image(32, "roundrect").save(PNG / "favicon-32.png")
    icon_image(1024, "circle").save(PNG / "avatar.png")

    W, H, SS = 1440, 820, 2
    board = Image.new("RGBA", (W * SS, H * SS), RECORD)
    draw = ImageDraw.Draw(board)
    reg_path = regular_path if regular_path.exists() else medium_path
    sentence = ImageFont.truetype(str(reg_path), 22 * SS)
    label = ImageFont.truetype(str(reg_path), 15 * SS)

    def draw_lockup(cap_px: float, x: float, baseline: float, color: Colour) -> float:
        em = cap_px * face.upem / face.cap
        font = ImageFont.truetype(str(medium_path), em)
        height = cap_px * MARK_OVER_CAP
        poly = fit(unit(), height, x, baseline - cap_px / 2)
        draw.polygon(poly, fill=color)
        right = max(p[0] for p in poly)
        draw.text((right + cap_px * GAP_OVER_CAP, baseline), name, font=font, fill=color, anchor="ls")
        return right + cap_px * GAP_OVER_CAP + draw.textlength(name, font=font)

    cap_px = 108 * SS
    baseline = 300 * SS
    draw_lockup(cap_px, 88 * SS, baseline, RACK)
    icon_h = 168 * SS
    icon = icon_image(icon_h, "roundrect")
    board.paste(icon, ((W - 88 - 168) * SS, int(baseline - cap_px / 2 - icon_h / 2)), icon)

    draw.text((88 * SS, baseline + 78 * SS), "The only door onto the cluster.", font=sentence, fill=CHASSIS)

    row_y = baseline + 150 * SS
    cursor = 88 * SS
    for px in (64, 32, 16):
        sprite = paint(shifted, RACK, (0, 0, 0, 0), (px * SS) / bh)
        board.paste(sprite, (int(cursor), int(row_y + (64 * SS - sprite.height) / 2)), sprite)
        cursor += sprite.width + 28 * SS

    bar_top = 560 * SS
    draw.rounded_rectangle((88 * SS, bar_top, (W - 88) * SS, bar_top + 148 * SS), radius=14 * SS, fill=RACK)
    rev_cap = 52 * SS
    rev_em = rev_cap * face.upem / face.cap
    rev_font = ImageFont.truetype(str(medium_path), rev_em)
    rev_text = draw.textlength(name, font=rev_font)
    rev_mark = rev_cap * MARK_OVER_CAP * aspect()
    group = rev_mark + rev_cap * GAP_OVER_CAP + rev_text
    draw_lockup(rev_cap, 88 * SS + ((W - 176) * SS - group) / 2, bar_top + 74 * SS + rev_cap / 2, RECORD)

    chips = [("Rack", RACK, True), ("Record", RECORD, False), ("Chassis", CHASSIS, True)]
    cx = 88 * SS
    for chip_name, color, on_paper in chips:
        y = bar_top + 180 * SS
        draw.rounded_rectangle(
            (cx, y, cx + 22 * SS, y + 22 * SS),
            radius=3 * SS,
            fill=color,
            outline=RACK if not on_paper else None,
        )
        draw.text((cx + 32 * SS, y + 2 * SS), chip_name, font=label, fill=CHASSIS)
        cx += 150 * SS

    board.resize((W, H), Image.Resampling.LANCZOS).save(PNG / "preview.png")
    print("wrote png/")


if __name__ == "__main__":
    main()
