#!/usr/bin/env python3
"""Render a `tmux capture-pane -e -p` dump (ANSI) to a PNG with a window frame.

usage: ansi2png.py input.ansi output.png [cols rows]
"""
import re
import sys

from PIL import Image, ImageDraw, ImageFont

FONT_DIRS = [
    "/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-{}.ttf",
    "/usr/share/fonts/TTF/DejaVuSansMono{}.ttf",
]
FALLBACK = ["/usr/share/fonts/TTF/DejaVuSansMono.ttf", "/usr/share/fonts/noto/NotoSansSymbols2-Regular.ttf",
            "/usr/share/fonts/noto/NotoSansSymbols-Regular.ttf"]
SIZE = 15
BG = (24, 25, 33)
FG = (220, 223, 228)

BASE16 = [(40, 42, 54), (255, 85, 85), (80, 250, 123), (241, 250, 140), (98, 114, 164), (255, 121, 198),
          (139, 233, 253), (220, 223, 228), (98, 114, 164), (255, 110, 110), (105, 255, 148), (255, 255, 165),
          (125, 145, 215), (255, 146, 223), (164, 255, 255), (255, 255, 255)]


def xterm256(n):
    if n < 16:
        return BASE16[n]
    if n < 232:
        n -= 16
        steps = [0, 95, 135, 175, 215, 255]
        return steps[n // 36], steps[(n // 6) % 6], steps[n % 6]
    v = 8 + (n - 232) * 10
    return v, v, v


def load(style):
    for pat in FONT_DIRS:
        for name in ([style] if style else ["Regular", ""]):
            try:
                return ImageFont.truetype(pat.format(name if name else ""), SIZE)
            except OSError:
                pass
    return ImageFont.load_default()


REG, BOLD = load("Regular"), load("Bold")
FALL = []
for p in FALLBACK:
    try:
        FALL.append(ImageFont.truetype(p, SIZE))
    except OSError:
        pass


_NOTDEF = {}


def has_glyph(font, ch):
    """True if font really has ch (not the .notdef box)."""
    if ch.isspace():
        return True
    key = id(font)
    if key not in _NOTDEF:
        m = font.getmask("\U0010FFFF")
        _NOTDEF[key] = (m.size, bytes(m))
    try:
        m = font.getmask(ch)
    except Exception:
        return False
    return m.getbbox() is not None and (m.size, bytes(m)) != _NOTDEF[key]


def parse(text, cols, rows):
    grid = [[(" ", FG, BG, False, False) for _ in range(cols)] for _ in range(rows)]
    for y, line in enumerate(text.split("\n")[:rows]):
        fg, bg, bold, rev, ul = FG, BG, False, False, False
        x = 0
        for tok in re.split(r"(\x1b\[[0-9;:]*m)", line):
            if tok.startswith("\x1b["):
                ps = [int(p) if p.isdigit() else 0 for p in re.split("[;:]", tok[2:-1] or "0")]
                i = 0
                while i < len(ps):
                    p = ps[i]
                    if p == 0:
                        fg, bg, bold, rev, ul = FG, BG, False, False, False
                    elif p == 1:
                        bold = True
                    elif p == 22:
                        bold = False
                    elif p == 4:
                        ul = True
                    elif p == 24:
                        ul = False
                    elif p == 7:
                        rev = True
                    elif p == 27:
                        rev = False
                    elif 30 <= p <= 37:
                        fg = BASE16[p - 30]
                    elif 90 <= p <= 97:
                        fg = BASE16[p - 90 + 8]
                    elif p == 39:
                        fg = FG
                    elif 40 <= p <= 47:
                        bg = BASE16[p - 40]
                    elif 100 <= p <= 107:
                        bg = BASE16[p - 100 + 8]
                    elif p == 49:
                        bg = BG
                    elif p in (38, 48) and i + 1 < len(ps):
                        if ps[i + 1] == 5 and i + 2 < len(ps):
                            c = xterm256(ps[i + 2]); i += 2
                        elif ps[i + 1] == 2 and i + 4 < len(ps):
                            c = tuple(ps[i + 2:i + 5]); i += 4
                        else:
                            c = FG if p == 38 else BG
                        if p == 38:
                            fg = c
                        else:
                            bg = c
                    i += 1
                continue
            for ch in tok:
                if x >= cols:
                    break
                f, b = (bg, fg) if rev else (fg, bg)
                grid[y][x] = (ch, f, b, bold, ul)
                x += 1
    return grid


def render(grid, out):
    cw = int(round(REG.getlength("M")))
    ch = int(SIZE * 1.35)
    rows, cols = len(grid), len(grid[0])
    pad, bar = 14, 30
    W, H = cols * cw + pad * 2, rows * ch + pad * 2 + bar
    img = Image.new("RGB", (W, H), BG)
    d = ImageDraw.Draw(img)
    d.rectangle([0, 0, W, bar], fill=(40, 42, 54))
    for i, c in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
        d.ellipse([14 + i * 22, 9, 26 + i * 22, 21], fill=c)
    for y, row in enumerate(grid):
        for x, (c, fg, bg, bold, ul) in enumerate(row):
            px, py = pad + x * cw, bar + pad + y * ch
            if bg != BG:
                d.rectangle([px, py, px + cw, py + ch], fill=bg)
            if c == " ":
                continue
            # box drawing: draw lines so they connect without gaps
            if c in "│┃":
                w = 2 if c == "┃" else 1
                d.rectangle([px + cw // 2 - w // 2, py, px + cw // 2 + (w - 1) // 2 + (1 if w == 2 else 0), py + ch], fill=fg)
                continue
            font = BOLD if bold else REG
            if not has_glyph(font, c):
                font = next((f for f in FALL if has_glyph(f, c)), font)
            d.text((px, py + (ch - SIZE) // 2 - 1), c, font=font, fill=fg)
            if ul:
                d.line([px, py + ch - 2, px + cw, py + ch - 2], fill=fg)
    img.save(out)


if __name__ == "__main__":
    src, dst = sys.argv[1], sys.argv[2]
    cols = int(sys.argv[3]) if len(sys.argv) > 3 else 120
    rows = int(sys.argv[4]) if len(sys.argv) > 4 else 32
    render(parse(open(src, encoding="utf-8").read(), cols, rows), dst)
