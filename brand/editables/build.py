"""Kit de marca NODO PLAY (Pantallin). Genera SVG; los PNG/ICO salen de export.js.
Todo es geometria (sin fuentes): el wordmark y la palabra PLAY estan dibujados con trazos."""
import os

OUT = os.path.join(os.path.dirname(__file__), '..', 'public', 'nodo', 'brand', 'svg')
os.makedirs(OUT, exist_ok=True)

G, K, L, W = '#2b2d33', '#0b0c0f', '#b8ff3d', '#ffffff'    # cuerpo, pantalla, ojos/boca, nodo
TILE = '#14161b'                                            # cuadro oscuro del ícono (sin verde de fondo)
RIM = '#6a6f7d'                                             # contorno claro (fondos oscuros)
G_HI, G_LO = '#4a4d57', '#17181c'


def svg(w, h, body, vb=None, defs=''):
    vb = vb or f'0 0 {w} {h}'
    return (f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="{vb}">'
            f'<defs>{defs}</defs>{body}</svg>')


def inner(s):
    """Contenido de un svg (sin la etiqueta raiz) y su bloque defs por separado."""
    body = s[s.index('>', s.index('<svg')) + 1: s.rindex('</svg>')]
    d = ''
    if '<defs>' in body:
        d = body[body.index('<defs>') + 6: body.index('</defs>')]
        body = body[:body.index('<defs>')] + body[body.index('</defs>') + 7:]
    return body, d


def save(name, content):
    with open(os.path.join(OUT, name + '.svg'), 'w', encoding='utf8') as f:
        f.write(content)


# ------------------------------------------------------------------ cabeza (viewBox 120)
def head(rim=False, antenna=True):
    a = RIM if rim else G
    r = f' stroke="{RIM}" stroke-width="2"' if rim else ''
    s = ''
    if antenna:
        s += (f'<path d="M45 30L35 15M75 30L85 15" stroke="{a}" stroke-width="5.5" stroke-linecap="round"/>'
              f'<circle cx="34" cy="13" r="6.5" fill="{W}" stroke="{a}" stroke-width="2.5"/><circle cx="86" cy="13" r="6.5" fill="{W}" stroke="{a}" stroke-width="2.5"/>')
    s += (f'<rect x="14" y="30" width="92" height="66" rx="21" fill="{G}"{r}/><rect x="23" y="39" width="74" height="48" rx="13" fill="{K}"/>'
          f'<rect x="41" y="50" width="9" height="15" rx="4.5" fill="{L}"/><rect x="70" y="50" width="9" height="15" rx="4.5" fill="{L}"/>'
          f'<path d="M51 74Q60 82 69 74" fill="none" stroke="{L}" stroke-width="4" stroke-linecap="round"/><circle cx="87" cy="48" r="3.2" fill="{W}"/>')
    return s


def screen_panel(micro=False):
    """Pantalla del panel: mapa de nodos (un nodo blanco central conectado a cuatro nodos lima)."""
    if micro:
        cx, cy, dx, dy, rl, rc, lw = 60, 60, 24, 15, 6.5, 9, 3.6
    else:
        cx, cy, dx, dy, rl, rc, lw = 60, 63, 24, 12, 5, 7.5, 2.5
    pts = [(cx - dx, cy - dy), (cx + dx, cy - dy), (cx - dx, cy + dy), (cx + dx, cy + dy)]
    out = ''.join(f'<line x1="{cx}" y1="{cy}" x2="{x}" y2="{y}" stroke="{L}" stroke-width="{lw}" stroke-linecap="round"/>' for x, y in pts)
    out += ''.join(f'<circle cx="{x}" cy="{y}" r="{rl}" fill="{L}"/>' for x, y in pts)
    return out + f'<circle cx="{cx}" cy="{cy}" r="{rc}" fill="{W}"/>'


def screen_studio(micro=False):
    """Pantalla de Studio: emisión en vivo (nodo blanco en un núcleo lima y ondas que se desvanecen), sirve para TV y radio."""
    cx, cy = 60, 63 if not micro else 60
    core, nuc, radii, sw = (9, 4, (15, 22, 29), 3.2) if not micro else (11, 4.6, (20, 29), 4.4)
    ops = (1, .7, .4) if not micro else (1, .65)
    out = f'<circle cx="{cx}" cy="{cy}" r="{core}" fill="{L}"/><circle cx="{cx}" cy="{cy}" r="{nuc}" fill="{W}"/>'
    for rad, op in zip(radii, ops):
        dx, dy = rad * 0.7071, rad * 0.7071
        out += (f'<path d="M{cx + dx:.2f} {cy - dy:.2f}A{rad} {rad} 0 0 1 {cx + dx:.2f} {cy + dy:.2f}" fill="none" stroke="{L}" stroke-width="{sw}" stroke-linecap="round" opacity="{op}"/>'
                f'<path d="M{cx - dx:.2f} {cy - dy:.2f}A{rad} {rad} 0 0 0 {cx - dx:.2f} {cy + dy:.2f}" fill="none" stroke="{L}" stroke-width="{sw}" stroke-linecap="round" opacity="{op}"/>')
    return out


def head_panel(rim=False, micro=False, kind='panel'):
    a = RIM if rim else G
    r = f' stroke="{RIM}" stroke-width="2"' if rim else ''
    if micro:
        return (f'<rect x="12" y="24" width="96" height="72" rx="22" fill="{G}"{r}/><rect x="21" y="33" width="78" height="54" rx="15" fill="{K}"/>' + (screen_studio if kind == 'studio' else screen_panel)(True))
    return (f'<path d="M45 30L35 15M75 30L85 15" stroke="{a}" stroke-width="5.5" stroke-linecap="round"/>'
            f'<circle cx="34" cy="13" r="6.5" fill="{W}" stroke="{a}" stroke-width="2.5"/><circle cx="86" cy="13" r="6.5" fill="{W}" stroke="{a}" stroke-width="2.5"/>'
            f'<rect x="14" y="30" width="92" height="66" rx="21" fill="{G}"{r}/><rect x="23" y="39" width="74" height="48" rx="13" fill="{K}"/>' + (screen_studio if kind == 'studio' else screen_panel)())


def head_micro(rim=False, stroke_color=None):
    r = f' stroke="{RIM}" stroke-width="2.5"' if rim else ''
    return (f'<rect x="12" y="24" width="96" height="72" rx="22" fill="{G}"{r}/><rect x="21" y="33" width="78" height="54" rx="15" fill="{K}"/>'
            f'<rect x="38" y="48" width="12" height="20" rx="6" fill="{L}"/><rect x="70" y="48" width="12" height="20" rx="6" fill="{L}"/>'
            f'<path d="M52 77Q60 84 68 77" fill="none" stroke="{L}" stroke-width="4.5" stroke-linecap="round"/>')


# ------------------------------------------------------------------ mascota completa (viewBox 120x132)
def mascot(mode='flat', rim=True):
    d3 = mode == '3d'
    body = 'url(#gb)' if d3 else G
    scr = 'url(#gs)' if d3 else K
    nodeL = 'url(#gw)' if d3 else W
    nst = '' if (rim or d3) else f' stroke="{G}" stroke-width="2.2"'
    nodeR = nodeL
    rs = f' stroke="{G_LO if d3 else RIM}" stroke-width="2"' if rim else ''
    defs = ''
    if d3:
        defs = (f'<linearGradient id="gb" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{G_HI}"/><stop offset="1" stop-color="{G_LO}"/></linearGradient>'
                f'<linearGradient id="gs" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#20232b"/><stop offset="1" stop-color="#030304"/></linearGradient>'
                f'<radialGradient id="gw" cx=".35" cy=".3" r=".8"><stop offset="0" stop-color="#fff"/><stop offset="1" stop-color="#9aa0ad"/></radialGradient>'
                f'<radialGradient id="gl" cx=".35" cy=".3" r=".8"><stop offset="0" stop-color="#e4ff94"/><stop offset="1" stop-color="#7fc200"/></radialGradient>'
                f'<filter id="glow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="2.2"/></filter>')
    p = []
    if d3:
        p.append('<ellipse cx="60" cy="128" rx="30" ry="3.6" fill="#000" opacity=".35"/>')
    p.append(f'<path d="M34 16Q60 -4 86 16" fill="none" stroke="{L}" stroke-width="2.5" stroke-dasharray="2 4.5" stroke-linecap="round"/>')
    p.append(f'<path d="M48 36L34 17M72 36L86 17" stroke="{RIM}" stroke-width="4.5" stroke-linecap="round"/>')
    p.append(f'<circle cx="34" cy="15" r="6.5" fill="{nodeL}"{nst}/><circle cx="86" cy="15" r="6.5" fill="{nodeR}"{nst}/>')
    if d3:
        p.append('<circle cx="32" cy="13" r="2" fill="#fff" opacity=".8"/><circle cx="84" cy="13" r="2" fill="#fff" opacity=".7"/>')
    for pathd in ('M42 108Q26 110 21 122', 'M78 108Q108 110 113 90'):
        if rim:
            p.append(f'<path d="{pathd}" fill="none" stroke="{RIM}" stroke-width="10" stroke-linecap="round"/>')
        p.append(f'<path d="{pathd}" fill="none" stroke="{body}" stroke-width="6.5" stroke-linecap="round"/>')
    p.append(f'<circle cx="21" cy="123" r="5" fill="{nodeL}"{nst}/><circle cx="113" cy="88" r="5.5" fill="{nodeL}"{nst}/>')
    p.append(f'<rect x="46" y="118" width="9" height="11" rx="4.5" fill="{body}"{rs}/><rect x="65" y="118" width="9" height="11" rx="4.5" fill="{body}"{rs}/>')
    p.append(f'<rect x="40" y="98" width="40" height="23" rx="11" fill="{body}"{rs}/>')
    p.append(f'<path d="M57 104L57 114L66 109Z" fill="{L}" stroke="{L}" stroke-width="2.2" stroke-linejoin="round"/>')
    p.append(f'<rect x="14" y="34" width="92" height="66" rx="21" fill="{body}"{rs}/>')
    if d3:
        p.append('<path d="M22 46Q22 38 33 38L78 38Q54 44 28 60Z" fill="#fff" opacity=".2"/>')
    p.append(f'<rect x="23" y="43" width="74" height="48" rx="13" fill="{scr}"/>')
    ey = (f'<rect x="41" y="54" width="9" height="15" rx="4.5" fill="{L}"/><rect x="70" y="54" width="9" height="15" rx="4.5" fill="{L}"/>'
          f'<path d="M51 78Q60 86 69 78" fill="none" stroke="{L}" stroke-width="4" stroke-linecap="round"/>')
    if d3:
        p.append(f'<g filter="url(#glow)" opacity=".6">{ey}</g>')
    p.append(ey)
    p.append(f'<circle cx="87" cy="52" r="3.4" fill="{W}"/>')
    if d3:
        p.append('<path d="M28 48L52 48L38 84L34 84Q28 84 28 78Z" fill="#fff" opacity=".07"/>')
    return svg(120, 132, ''.join(p), defs=defs)


# ------------------------------------------------------------------ iconos (viewBox 120)
def icon(tile='lime', variant='full', radius=26, circle=False, kind='play'):
    bg = {'lime': L, 'dark': TILE, 'white': W}[tile]
    edge = f' stroke="#3a3d47" stroke-width="3"' if tile == 'dark' else ''
    shape = (f'<circle cx="60" cy="60" r="58.5" fill="{bg}"{edge}/>' if circle else f'<rect x="1.5" y="1.5" width="117" height="117" rx="{radius}" fill="{bg}"{edge}/>')
    if variant == 'micro':
        hm = (lambda rim: head_panel(rim, True, kind)) if kind in ('panel', 'studio') else (lambda rim: head_micro(rim=rim))
        g = f'<g transform="translate(60 60) scale(.9) translate(-60 -60)">{hm(tile == "dark")}</g>'
    else:
        h = head_panel((tile == 'dark'), False, kind) if kind in ('panel', 'studio') else head(rim=(tile == 'dark'))
        g = f'<g transform="translate(60 64) scale(.82) translate(-60 -60)">{h}</g>'
    return svg(120, 120, shape + g)


def android_layers(kind='studio'):
    """Ícono adaptativo de Android (lienzo 108): fondo, primer plano y monocromo (íconos temáticos, Android 13+).
    El dibujo ocupa ~56 dp, dentro de la zona segura de 66 dp."""
    h = head(rim=True) if kind == 'play' else head_panel(True, False, kind)
    fg = f'<g transform="translate(54 55) scale(.6) translate(-60 -51)">{h}</g>'
    back = f'<rect width="108" height="108" fill="{TILE}"/>'
    # monocromo: silueta de la cabeza con pantalla y ondas recortadas (solo importa la forma/alfa)
    if kind == 'play':
        scr = ('<rect x="41" y="50" width="9" height="15" rx="4.5" fill="#fff"/><rect x="70" y="50" width="9" height="15" rx="4.5" fill="#fff"/>'
               '<path d="M51 74Q60 82 69 74" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round"/>')
    else:
        scr = screen_studio().replace(L, '#fff').replace(W, '#fff')
    mono_defs = (f'<mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="120" height="120">'
                 f'<rect x="14" y="30" width="92" height="66" rx="21" fill="#fff"/><rect x="23" y="39" width="74" height="48" rx="13" fill="#000"/>{scr}</mask>')
    ant = (f'<path d="M45 30L35 15M75 30L85 15" stroke="#fff" stroke-width="5.5" stroke-linecap="round"/>'
           f'<circle cx="34" cy="13" r="6.5" fill="#fff"/><circle cx="86" cy="13" r="6.5" fill="#fff"/>')
    mono_g = f'<g transform="translate(54 55) scale(.6) translate(-60 -51)">{ant}<rect width="120" height="120" fill="#fff" mask="url(#m)"/></g>'
    return (svg(108, 108, fg), svg(108, 108, back), svg(108, 108, mono_g, defs=mono_defs))


def icon_square(kind='studio'):
    """Cuadro completo sin esquinas redondeadas ni borde (Google Play lo redondea solo)."""
    h = head(rim=True) if kind == 'play' else head_panel(True, False, kind)
    return svg(120, 120, f'<rect width="120" height="120" fill="{TILE}"/><g transform="translate(60 64) scale(.82) translate(-60 -60)">{h}</g>')


def mono(color, variant='full'):
    if variant == 'full':
        head_w = '<rect x="14" y="30" width="92" height="66" rx="21" fill="#fff"/>'
        cut = '<rect x="23" y="39" width="74" height="48" rx="13" fill="#000"/>'
        feats = ('<rect x="41" y="50" width="9" height="15" rx="4.5" fill="#fff"/><rect x="70" y="50" width="9" height="15" rx="4.5" fill="#fff"/>'
                 '<path d="M51 74Q60 82 69 74" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round"/>')
        ant = (f'<path d="M45 30L35 15M75 30L85 15" stroke="{color}" stroke-width="5.5" stroke-linecap="round"/>'
               f'<circle cx="34" cy="13" r="6.5" fill="{color}"/><circle cx="86" cy="13" r="6.5" fill="{color}"/>')
    else:
        head_w = '<rect x="12" y="24" width="96" height="72" rx="22" fill="#fff"/>'
        cut = '<rect x="21" y="33" width="78" height="54" rx="15" fill="#000"/>'
        feats = ('<rect x="38" y="48" width="12" height="20" rx="6" fill="#fff"/><rect x="70" y="48" width="12" height="20" rx="6" fill="#fff"/>'
                 '<path d="M52 77Q60 84 68 77" fill="none" stroke="#fff" stroke-width="4.5" stroke-linecap="round"/>')
        ant = ''
    defs = f'<mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="120" height="120">{head_w}{cut}{feats}</mask>'
    return svg(120, 120, f'{ant}<rect width="120" height="120" fill="{color}" mask="url(#m)"/>', defs=defs)


# ------------------------------------------------------------------ wordmark y PLAY (trazos)
def wordmark(color, dot=None, last_o=True):
    s = (f'<g fill="none" stroke="{color}" stroke-width="9" stroke-linecap="round" stroke-linejoin="round">'
         f'<path d="M5 40V4M5 22C5 9 14 4 24 4S40 10 40 24V40"/><circle cx="75" cy="22" r="17"/>'
         f'<circle cx="124" cy="22" r="17"/><path d="M141 -10V40"/>' + ('<circle cx="177" cy="22" r="17"/>' if last_o else '') + '</g>')
    if dot:
        s += f'<circle cx="210" cy="38" r="5.5" fill="{dot}"/>'
    return s


GLYPHS = {  # letras de 10 px de ancho por 14 de alto, dibujadas con trazos
    'P': ('M0 14V0H5.5a3.8 3.8 0 0 1 0 7.6H0', 10), 'L': ('M0 0V14H8', 8), 'A': ('M0 14L5 0L10 14M2 9.3H8', 10),
    'Y': ('M0 0L5 7.2L10 0M5 7.2V14', 10), 'N': ('M0 14V0L10 14V0', 10), 'E': ('M8 0H0V14H8M0 7H6', 8),
    'S': ('M9 3C7 .2 1 .6 1 3.8S4 6.8 5 7.2 9 9.3 9 11 3 14.4 0 11.4', 10), 'T': ('M0 0H10M5 0V14', 10),
    'U': ('M0 0V9a5 5 0 0 0 10 0V0', 10), 'D': ('M0 0V14H3.5a5.5 7 0 0 0 0-14H0', 10), 'I': ('M2 0V14', 4),
    'O': ('M5 0A5 7 0 1 1 4.99 0Z', 10), 'V': ('M0 0L5 14L10 0', 10), 'G': ('M10 3A5.5 7 0 1 0 10 11V7.5H5.5', 10),
}


def pill_width(word):
    return 30 + sum(GLYPHS[c][1] for c in word) + 5 * (len(word) - 1) + 8


def pill(bg, fg, x=0, y=0, word='PLAY'):
    """Pastilla con punto 'en vivo' y una palabra (apellido del producto). Letras con trazos."""
    w = pill_width(word)
    parts, lx = '', 27
    for c in word:
        d, cw = GLYPHS[c]
        parts += f'<path transform="translate({lx} 5)" d="{d}" fill="none" stroke="{fg}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>'
        lx += cw + 5
    return (f'<g transform="translate({x} {y})"><rect width="{w}" height="24" rx="12" fill="{bg}"/><circle cx="13" cy="12" r="3.8" fill="{fg}"/>{parts}</g>')


# ------------------------------------------------------------------ lockups
THEMES = {
    'dark':  dict(bg=K, word=W, pill_bg=L, pill_fg=K, tile='dark', rim=True),
    'light': dict(bg=W, word=K, pill_bg=K, pill_fg=L, tile='dark', rim=True),
    'lime':  dict(bg=L, word=K, pill_bg=K, pill_fg=L, tile='dark', rim=True),
}


def tile_group(tile, x, y, size, kind='play'):
    s = icon(tile, kind=kind)
    body, _ = inner(s)
    return f'<g transform="translate({x} {y}) scale({size / 120})">{body}</g>'


def lockup_h(theme='dark', apellido=True, transparent=False, word='PLAY'):
    t = THEMES[theme]
    bg = '' if transparent else f'<rect width="380" height="132" fill="{t["bg"]}"/>'
    tl = tile_group(t['tile'], 0, 16, 100, {'PANEL': 'panel', 'STUDIO': 'studio'}.get(word, 'play'))
    # con apellido: wordmark arriba y pastilla abajo; sin apellido: wordmark centrado
    if apellido:
        wm = f'<g transform="translate(124 34) scale(1.1)">{wordmark(t["word"])}</g>{pill(t["pill_bg"], t["pill_fg"], 126, 92, word)}'
    else:
        wm = f'<g transform="translate(124 52) scale(1.1)">{wordmark(t["word"])}</g>'
    return svg(380, 132, bg + tl + wm)


def lockup_v(theme='dark', apellido=True, transparent=False, word='PLAY'):
    t = THEMES[theme]
    m = mascot('flat', rim=t['rim'])
    mb, _ = inner(m)
    bg = '' if transparent else f'<rect width="260" height="316" fill="{t["bg"]}"/>'
    body = (f'<g transform="translate(46 8) scale(1.4)">{mb}</g>'
            f'<g transform="translate(34 224) scale(.9)">{wordmark(t["word"])}</g>')
    if apellido:
        body += pill(t['pill_bg'], t['pill_fg'], (260 - pill_width(word)) / 2, 274, word)
    return svg(260, 316, bg + body)


def lockup_inline(theme='dark', transparent=False):
    """'nod' + carita de Pantallin como la ultima o (para marca de agua y logo corto)."""
    t = THEMES[theme]
    rim = t['rim']
    bg = '' if transparent else f'<rect x="-20" y="-30" width="250" height="100" fill="{t["bg"]}"/>'
    face = f'<g transform="translate(144 -11) scale(.55)">{head_micro(rim=rim)}</g>'
    return svg(500, 200, bg + f'<g transform="translate(0 6)">{wordmark(t["word"], last_o=False)}{face}</g>', vb='-20 -30 250 100')


def wordmark_svg(color, dot=True):
    return svg(468, 124, f'<g transform="translate(0 18)">{wordmark(color, L if dot else None)}</g>', vb='-6 0 234 62')


def watermark(color):
    """Marca de agua: icono mono + nombre, sin pastilla (se usa a baja opacidad sobre video)."""
    m = mono(color, 'micro')
    mb, md = inner(m)
    return svg(320, 100, f'<g transform="translate(0 6) scale(.78)"><defs>{md}</defs>{mb}</g><g transform="translate(110 30) scale(.95)">{wordmark(color)}</g>', vb='0 0 320 100')


def write_all():
    save('pantallin-plano', mascot('flat'))
    save('pantallin-plano-sobre-claro', mascot('flat', rim=False))
    save('pantallin-3d', mascot('3d'))
    save('icono-app', icon('dark'))
    save('icono-app-claro', icon('white'))
    save('icono-micro', icon('dark', 'micro', 28))
    save('icono-panel', icon('dark', kind='panel'))
    save('icono-panel-claro', icon('white', kind='panel'))
    save('icono-panel-micro', icon('dark', 'micro', 28, kind='panel'))
    save('icono-studio', icon('dark', kind='studio'))
    save('icono-studio-claro', icon('white', kind='studio'))
    save('icono-studio-micro', icon('dark', 'micro', 28, kind='studio'))
    for kd in ('studio', 'play'):
        fg, bgl, mn = android_layers(kd)
        save(f'{kd}-android-primer-plano', fg); save(f'{kd}-android-fondo', bgl); save(f'{kd}-android-monocromo', mn)
        save(f'{kd}-cuadrado', icon_square(kd))
    save('avatar-circulo', icon('dark', 'full', circle=True))
    save('mono-negro', mono(K))
    save('mono-blanco', mono(W))
    save('mono-negro-micro', mono(K, 'micro'))
    save('mono-blanco-micro', mono(W, 'micro'))
    save('wordmark-blanco', wordmark_svg(W))
    save('wordmark-negro', wordmark_svg(K))
    for th in ('dark', 'light', 'lime'):
        save(f'horizontal-{th}', lockup_h(th))
        save(f'horizontal-{th}-sin-apellido', lockup_h(th, apellido=False))
        save(f'vertical-{th}', lockup_v(th))
    save('horizontal-transparente-blanco', lockup_h('dark', transparent=True))
    save('horizontal-transparente-negro', lockup_h('light', transparent=True))
    save('vertical-transparente-blanco', lockup_v('dark', transparent=True))
    save('vertical-transparente-negro', lockup_v('light', transparent=True))
    save('inline-oscuro', lockup_inline('dark'))
    save('inline-claro', lockup_inline('light'))
    for wd in ('PLAY', 'PANEL', 'VIVO', 'GO', 'STUDIO'):
        wl = pill_width(wd)
        save(f'pastilla-{wd.lower()}-lima', svg(wl, 24, pill(L, K, 0, 0, wd)))
        save(f'pastilla-{wd.lower()}-oscura', svg(wl, 24, pill(K, L, 0, 0, wd)))
    for th in ('dark', 'light', 'lime'):
        save(f'horizontal-{th}-panel', lockup_h(th, word='PANEL'))
        save(f'vertical-{th}-panel', lockup_v(th, word='PANEL'))
    save('horizontal-transparente-blanco-panel', lockup_h('dark', transparent=True, word='PANEL'))
    save('horizontal-transparente-negro-panel', lockup_h('light', transparent=True, word='PANEL'))
    for th in ('dark', 'light', 'lime'):
        save(f'horizontal-{th}-studio', lockup_h(th, word='STUDIO'))
        save(f'vertical-{th}-studio', lockup_v(th, word='STUDIO'))
    save('horizontal-transparente-blanco-studio', lockup_h('dark', transparent=True, word='STUDIO'))
    save('horizontal-transparente-negro-studio', lockup_h('light', transparent=True, word='STUDIO'))
    save('marca-de-agua-blanca', watermark(W))
    save('marca-de-agua-negra', watermark(K))


if __name__ == '__main__':
    write_all()
    print(len(os.listdir(OUT)), 'svg')
