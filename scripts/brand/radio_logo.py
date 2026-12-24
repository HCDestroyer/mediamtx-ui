#!/usr/bin/env python3
"""Generates the Nodo Radio logo set (SVG sources) under brand/nodo-radio/svg.

Usage: python3 scripts/brand/radio_logo.py <font.woff2>
Needs fontTools and brotli. The wordmark text is converted to outlines, so the SVGs need no font installed.
PNG and ICO renders come from scripts/brand/render-radio-logo.cjs.
"""
import os
import sys

from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

LIME, INK, BODY, SCREEN = "#b8ff3d", "#0b0c0f", "#2b2d33", "#0b0c0f"
LIME_ON_LIGHT = "#4f8000"
OUT = os.path.join(os.path.dirname(__file__), "..", "..", "brand", "nodo-radio", "svg")

# The radio, drawn on a 120x120 board with its centre at (60, 62).
def radio(body, screen, face, antenna, dial, dots, tick):
    return (
        f'<path d="M82 38 98 14" fill="none" stroke="{antenna}" stroke-width="5" stroke-linecap="round"/>'
        f'<circle cx="99" cy="13" r="5.5" fill="{antenna}"/>'
        f'<rect x="10" y="38" width="100" height="62" rx="20" fill="{body}"/>'
        f'<rect x="18" y="46" width="58" height="46" rx="14" fill="{screen}"/>'
        f'<rect x="31" y="58" width="10" height="17" rx="5" fill="{face}"/>'
        f'<rect x="53" y="58" width="10" height="17" rx="5" fill="{face}"/>'
        f'<path d="M38 82Q47 89 56 82" fill="none" stroke="{face}" stroke-width="4" stroke-linecap="round"/>'
        f'<circle cx="93" cy="62" r="9" fill="{dial}"/>'
        f'<path d="M93 62 98 56" stroke="{tick}" stroke-width="3" stroke-linecap="round"/>'
        f'<g fill="{dots}"><circle cx="86" cy="80" r="2.6"/><circle cx="94" cy="80" r="2.6"/><circle cx="102" cy="80" r="2.6"/>'
        f'<circle cx="90" cy="87" r="2.6"/><circle cx="98" cy="87" r="2.6"/></g>'
    )

def place(inner, scale, cx, cy):
    return f'<g transform="translate({cx} {cy}) scale({scale}) translate(-60 -62)">{inner}</g>'

ON_LIME = radio(BODY, SCREEN, LIME, BODY, SCREEN, LIME, LIME)       # the app icon's radio
ON_DARK = radio(LIME, SCREEN, LIME, LIME, SCREEN, SCREEN, LIME)     # lime radio for dark backgrounds
ON_LIGHT = radio(INK, "#ffffff", INK, INK, "#ffffff", "#ffffff", INK)

def svg(w, h, body, extra=""):
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">{extra}{body}</svg>\n'

def mono(color):
    """One colour with the screen, dial and dots knocked out, for stamps and one-ink printing."""
    holes = (
        '<rect x="18" y="46" width="58" height="46" rx="14" fill="#000"/>'
        '<circle cx="93" cy="62" r="9" fill="#000"/>'
        '<g fill="#000"><circle cx="86" cy="80" r="2.6"/><circle cx="94" cy="80" r="2.6"/><circle cx="102" cy="80" r="2.6"/><circle cx="90" cy="87" r="2.6"/><circle cx="98" cy="87" r="2.6"/></g>'
    )
    face = (
        '<rect x="31" y="58" width="10" height="17" rx="5" fill="#fff"/><rect x="53" y="58" width="10" height="17" rx="5" fill="#fff"/>'
        '<path d="M38 82Q47 89 56 82" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round"/><path d="M93 62 98 56" stroke="#fff" stroke-width="3" stroke-linecap="round"/>'
    )
    mask = f'<mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="120" height="120"><rect width="120" height="120" fill="#fff"/>{holes}{face}</mask>'
    shape = (
        f'<g mask="url(#m)" fill="{color}"><rect x="10" y="38" width="100" height="62" rx="20"/></g>'
        f'<path d="M82 38 98 14" fill="none" stroke="{color}" stroke-width="5" stroke-linecap="round"/><circle cx="99" cy="13" r="5.5" fill="{color}"/>'
    )
    # The face lives inside the knocked-out screen, so it is drawn back in the ink colour.
    inner = (
        f'<rect x="31" y="58" width="10" height="17" rx="5" fill="{color}"/><rect x="53" y="58" width="10" height="17" rx="5" fill="{color}"/>'
        f'<path d="M38 82Q47 89 56 82" fill="none" stroke="{color}" stroke-width="4" stroke-linecap="round"/><path d="M93 62 98 56" stroke="{color}" stroke-width="3" stroke-linecap="round"/>'
    )
    return svg(120, 120, shape + inner, f"<defs>{mask}</defs>")

def load_font(path):
    f = TTFont(path)
    return instancer.instantiateVariableFont(f, {"wght": 800})

def outline(font, text, size, x, y, fill):
    """Text as a single path: the advance widths and no kerning, enough for two short words."""
    gs, cmap, upm = font.getGlyphSet(), font.getBestCmap(), font["head"].unitsPerEm
    k = size / upm
    pen_d, cx = [], x
    for ch in text:
        name = cmap[ord(ch)]
        pen = SVGPathPen(gs)
        gs[name].draw(TransformPen(pen, (k, 0, 0, -k, cx, y)))
        pen_d.append(pen.getCommands())
        cx += font["hmtx"][name][0] * k
    return f'<path d="{"".join(pen_d)}" fill="{fill}"/>', cx - x

def tile(inner_lime=True):
    return f'<rect width="120" height="120" rx="28" fill="{LIME}"/>' + place(ON_LIME, 0.9, 60, 62)

def write(name, content):
    os.makedirs(OUT, exist_ok=True)
    with open(os.path.join(OUT, name), "w") as fh:
        fh.write(content)

def horizontal(font, dark):
    nodo_c, radio_c = (("#ffffff", LIME) if dark else (INK, LIME_ON_LIGHT))
    size = 56
    a, wa = outline(font, "Nodo", size, 146, 74, nodo_c)
    b, wb = outline(font, " Radio", size, 146 + wa, 74, radio_c)
    w = int(146 + wa + wb + 20)
    bg = f'<rect width="{w}" height="120" fill="{INK}"/>' if dark else ""
    return svg(w, 120, bg + tile() + a + b)

def vertical(font, dark):
    nodo_c, radio_c = (("#ffffff", LIME) if dark else (INK, LIME_ON_LIGHT))
    size = 38
    probe, wa = outline(font, "Nodo", size, 0, 0, "")
    probe, wb = outline(font, " Radio", size, 0, 0, "")
    total = wa + wb
    w = 260
    x0 = (w - total) / 2
    a, _ = outline(font, "Nodo", size, x0, 186, nodo_c)
    b, _ = outline(font, " Radio", size, x0 + wa, 186, radio_c)
    bg = f'<rect width="{w}" height="220" fill="{INK}"/>' if dark else ""
    return svg(w, 220, bg + f'<g transform="translate({(w - 120) / 2} 14) scale(1)">{tile()}</g>' + a + b)

def main():
    font = load_font(sys.argv[1])
    write("nodo-radio-mark.svg", svg(120, 120, tile()))
    write("nodo-radio-glyph-on-dark.svg", svg(120, 120, place(ON_DARK, 1, 60, 62)))
    write("nodo-radio-glyph-on-light.svg", svg(120, 120, place(ON_LIGHT, 1, 60, 62)))
    write("nodo-radio-mono-black.svg", mono("#000000"))
    write("nodo-radio-mono-white.svg", mono("#ffffff"))
    write("nodo-radio-logo-horizontal-dark.svg", horizontal(font, True))
    write("nodo-radio-logo-horizontal-light.svg", horizontal(font, False))
    write("nodo-radio-logo-vertical-dark.svg", vertical(font, True))
    write("nodo-radio-logo-vertical-light.svg", vertical(font, False))
    # Launcher pieces: the full-bleed lime square with the radio inside the safe zone (maskable) and the adaptive foreground.
    write("nodo-radio-maskable.svg", svg(120, 120, f'<rect width="120" height="120" fill="{LIME}"/>' + place(ON_LIME, 0.72, 60, 62)))
    write("nodo-radio-adaptive-foreground.svg", svg(120, 120, place(ON_LIME, 0.62, 60, 62)))
    write("nodo-radio-adaptive-background.svg", svg(120, 120, f'<rect width="120" height="120" fill="{LIME}"/>'))

if __name__ == "__main__":
    main()
