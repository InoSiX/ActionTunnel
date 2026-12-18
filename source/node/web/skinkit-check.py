#!/usr/bin/env python3
"""atskin-check: the static gates (1 and 2) of the Action Tunnel skin API, for skin authors.

Usage:  python3 atskin-check.py <skin folder or .atskin file> [skin-manifest.json]

It reads skin-manifest.json from the Skin Kit (the copy beside this script by default), so it
checks against the app version the kit came from. The app runs the same rules when it imports a
skin, then also renders it and watches the protected elements while it runs. Exit code 0 = passed.
"""
import colorsys, json, os, re, sys, zipfile

FILE_RE = re.compile(r"^(skin|tokens|components|layout|android)\.json$|^web/skin\.css$|^assets/(icons/[\w-]+\.svg|fonts/[\w-]+\.woff2|bg/[\w-]+\.(webp|png|jpg)|logo\.svg)$|^preview/[\w.-]+\.(png|webp|jpg)$|^notes\.md$")
PROP_RE = re.compile(r"^(color|background(-color|-image|-size|-position|-repeat|-blend-mode)?|border(-(top|right|bottom|left))?(-(color|width|style|radius))?|border-(top|bottom)-(left|right)-radius|border-radius|box-shadow|text-shadow|text-transform|font(-(family|size|weight|style))?|letter-spacing|line-height|padding(-(top|right|bottom|left))?|margin(-(top|right|bottom|left))?|gap|row-gap|column-gap|(min|max)-(width|height)|grid(-[a-z]+)*|flex(-[a-z]+)?|order|align-[a-z]+|justify-[a-z]+|transform(-origin)?|transition(-[a-z]+)?|animation(-[a-z]+)?|filter|backdrop-filter|opacity|outline|outline-offset|outline-color|outline-style|outline-width|text-align|text-decoration)$")
DECO_RE = re.compile(r"^(content|display|position|inset|top|right|bottom|left|width|height|z-index)$")
SEL_TOK = re.compile(r"\s*(\[data-(ui|kind|state|mode)(~?=)(\"[\w.-]+\"|'[\w.-]+'|[\w.-]+)\]|::?(hover|focus-visible|active|before|after)|[>+~]|\s+)")
SVG_TAGS = {"svg", "g", "path", "circle", "ellipse", "rect", "line", "polyline", "polygon", "defs", "linearGradient", "radialGradient", "stop", "title", "clipPath", "mask", "use"}


def load(path):
    if os.path.isdir(path):
        out = {}
        for d, _, fs in os.walk(path):
            for f in fs:
                full = os.path.join(d, f)
                if os.path.islink(full):
                    out[os.path.relpath(full, path).replace(os.sep, "/")] = None
                else:
                    out[os.path.relpath(full, path).replace(os.sep, "/")] = open(full, "rb").read()
        return out
    with zipfile.ZipFile(path) as z:
        return {i.filename: z.read(i) for i in z.infolist() if not i.is_dir()}


def lum(c):
    m = re.fullmatch(r"#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})", c or "")
    if not m:
        return None
    h = m.group(1)
    if len(h) == 3:
        h = "".join(x * 2 for x in h)
    v = [int(h[i:i + 2], 16) / 255 for i in (0, 2, 4)]
    v = [x / 12.92 if x <= 0.03928 else ((x + 0.055) / 1.055) ** 2.4 for x in v]
    return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]


def contrast(a, b):
    x, y = lum(a), lum(b)
    if x is None or y is None:
        return None
    return (max(x, y) + 0.05) / (min(x, y) + 0.05)


def hue(c):
    m = re.fullmatch(r"#([0-9a-fA-F]{6})", c or "")
    if not m:
        return None
    r, g, b = (int(m.group(1)[i:i + 2], 16) / 255 for i in (0, 2, 4))
    return colorsys.rgb_to_hsv(r, g, b)[0] * 360


def check(files, man):
    E = []
    tokens = man["tokens"]
    variants = man["variants"]
    ids = {e["id"] for e in man["elements"]} | set(man["regions"])
    views = {v["id"]: v for v in man["views"]}
    tb = [e["id"] for e in man["elements"] if e.get("parent") == "shell.titlebar"]
    for p, data in files.items():
        if data is None:
            E.append(f"{p}: links are not allowed")
        elif not FILE_RE.match(p):
            E.append(f"{p}: file not allowed in a skin")
        elif len(data) > 2 << 20:
            E.append(f"{p}: over 2 MB")
    if sum(len(d or b"") for d in files.values()) > 8 << 20:
        E.append("the skin is over 8 MB")
    for need in ("skin.json", "tokens.json"):
        if need not in files:
            E.append(f"{need} is missing")
    if E:
        return E

    def J(p):
        try:
            return json.loads(files[p].decode("utf-8"))
        except Exception as e:
            E.append(f"{p}: not valid JSON ({e})")
            return {}

    sj, tj = J("skin.json"), J("tokens.json")
    cj = J("components.json") if "components.json" in files else {}
    lj = J("layout.json") if "layout.json" in files else {"directives": []}
    keys = ["skinApi", "name", "author", "version", "minApp", "maxApp", "platforms", "modes", "description", "notes"]
    for k in keys[:9]:
        if k not in sj:
            E.append(f"skin.json: {k} is missing")
    for k in sj:
        if k not in keys:
            E.append(f"skin.json: unknown key {k}")
    if sj.get("skinApi") not in ("1.0", "1.1"):
        E.append("skin.json: skinApi must be 1.0 or 1.1")
    if not (isinstance(sj.get("name"), str) and 0 < len(sj["name"].strip()) <= 40):
        E.append("skin.json: name must be 1 to 40 characters")
    if not (isinstance(sj.get("description"), str) and len(sj["description"]) <= 120):
        E.append("skin.json: description must be at most 120 characters")
    if not re.fullmatch(r"\d+\.\d+\.\d+", str(sj.get("version", ""))):
        E.append("skin.json: version must be like 1.0.0")
    if not re.fullmatch(r"\d+\.\d+\.\d+", str(sj.get("minApp", ""))) or not re.fullmatch(r"\d+\.\d+\.(\d+|\*)", str(sj.get("maxApp", ""))):
        E.append("skin.json: minApp and maxApp must be like 0.9.8 and 0.9.*")
    modes = sj.get("modes") or []
    if not modes or any(m not in ("dark", "light") for m in modes):
        E.append("skin.json: modes must hold dark, light or both")
    if "notes" in sj and not (isinstance(sj["notes"], list) and all(isinstance(x, str) for x in sj["notes"])):
        E.append("skin.json: notes must be a list of strings")
    # tokens
    for m, t in tj.items():
        if m not in ("dark", "light"):
            E.append(f"tokens.json: unknown key {m}")
            continue
        for k, v in t.items():
            if k not in tokens:
                E.append(f"tokens.json: unknown token {k}")
            elif not isinstance(v, str) or re.search(r"var\(|calc\(|url\(|expression|[;{}<>\\]|!important", v, re.I):
                E.append(f"tokens.json: {k} must be a literal value")
    for m in modes:
        t = tj.get(m, {})
        val = lambda k: t.get(k) or tokens.get(k, {}).get(m)
        for a, b, n in [("color.text", "color.bg", 4.5), ("color.text", "color.surface", 4.5), ("color.muted", "color.surface", 3), ("color.on", "color.accent", 4.5),
                        ("color.good", "color.surface", 3), ("color.warn", "color.surface", 3), ("color.crit", "color.surface", 3)]:
            if a not in t and b not in t:
                continue
            r = contrast(val(a), val(b))
            if r is None:
                if a in t and b in t:
                    E.append(f"{m}: {a} on {b} must be hex colours to be checked")
            elif r < n:
                E.append(f"{m}: {a} on {b} is {r:.1f}:1, needs {n}:1")
        if any(k in t for k in ("color.good", "color.warn", "color.crit")):
            hs = [hue(val(k)) for k in ("color.good", "color.warn", "color.crit")]
            if None not in hs:
                for i in range(3):
                    for j in range(i + 1, 3):
                        d = abs(hs[i] - hs[j])
                        if min(d, 360 - d) < 30:
                            E.append(f"{m}: status colours must be at least 30 degrees of hue apart")
    # components
    for k, v in cj.items():
        if k not in variants:
            E.append(f"components.json: unknown kind {k}")
        elif not isinstance(v, dict) or v.get("variant") not in variants[k]:
            E.append(f"components.json: {k} variant must be one of {', '.join(variants[k])}")
        else:
            for tk in v.get("tokens", {}):
                if tk not in tokens:
                    E.append(f"components.json: {k} has unknown token {tk}")
    # layout
    v11 = sj.get("skinApi") == "1.1"
    not_yet = man["directives"].get("notYet", [])
    dock = any(d.get("style") == "dock" for d in lj.get("directives", []) if "place" in d)
    for d in lj.get("directives", []):
        kind = next((k for k in ("place", "order", "move", "group", "collapse", "variant", "density", "grid", "pin", "islands", "board") if k in d), None)
        if not kind:
            E.append(f"layout.json: unknown directive {json.dumps(d)[:80]}")
            continue
        if kind in not_yet:
            E.append(f"layout.json {kind}: not available yet in this app version")
        elif kind == "place":
            if d["place"] != "shell.nav" or d.get("at") not in ("left", "top", "bottom", "menu") or d.get("style", "bar") not in ("bar", "rail", "dock"):
                E.append("layout.json place: only shell.nav; at left/top/bottom/menu; style bar/rail/dock")
            elif d.get("style", "bar") != "bar" and not v11:
                E.append("layout.json place: style needs skinApi 1.1")
        elif kind == "pin":
            if not v11 or not dock:
                E.append("layout.json pin: needs skinApi 1.1 and a dock")
            bad = [i for i in d.get("ids", []) if i not in ids or not i.startswith("shell.nav.") or re.fullmatch(r"shell\.nav\.(group\.\d+|sites|me|more)", i)]
            if bad or len(d.get("ids", [])) > 8:
                E.append(f"layout.json pin: up to 8 nav tabs; not tabs: {', '.join(bad)}")
        elif kind == "islands":
            flat = [i for g in d.get("groups", []) for i in g]
            if not v11 or d.get("islands") != "shell.titlebar" or sorted(flat) != sorted(tb):
                E.append("layout.json islands: needs skinApi 1.1 and every title bar child in exactly one group: " + ", ".join(tb))
        elif kind == "board":
            if not v11:
                E.append("layout.json board: needs skinApi 1.1")
                continue
            host, panes, cols = d.get("board"), d.get("panes", []), d.get("cols", 12)
            seen = []
            if host not in views:
                E.append(f"layout.json board: unknown host view {host}")
            if not 1 <= len(panes) <= 6:
                E.append("layout.json board: 1 to 6 panes")
            for p in panes:
                vs = p.get("tabs") or [p.get("view")]
                if "tabs" in p and not 2 <= len(p["tabs"]) <= 4:
                    E.append("layout.json board: a tabs pane holds 2 to 4 views")
                for v in vs:
                    seen.append(v)
                    if v not in views:
                        E.append(f"layout.json board: unknown view {v}")
                    elif v != host and not views[v].get("pane"):
                        E.append(f"layout.json board: {v} cannot be a pane")
                for ax in ("col", "row"):
                    r = p.get(ax)
                    lim = cols + 1 if ax == "col" else 13
                    if not (isinstance(r, list) and len(r) == 2 and 1 <= r[0] < r[1] <= lim):
                        E.append(f"layout.json board: pane {ax} must be [start, end] grid lines")
            if host not in seen:
                E.append("layout.json board: the host view must be one of the panes")
            if len(set(seen)) != len(seen):
                E.append("layout.json board: a view can appear once on a board")
        elif kind == "density":
            if d["density"] not in ("compact", "normal", "comfortable") or ("view" in d and d["view"] not in views):
                E.append("layout.json density: compact/normal/comfortable, and a known view")
        elif kind == "variant":
            k = d["variant"] if d["variant"] in variants else next((e["kind"] for e in man["elements"] if e["id"] == d["variant"]), None)
            if k not in variants or d.get("use") not in variants[k]:
                E.append(f"layout.json variant: unknown kind/element or variant for {d['variant']}")
        elif kind == "order":
            if d["order"] != "shell.nav" or any(i not in ids for i in d.get("ids", [])):
                E.append("layout.json order: only shell.nav, with known ids")
    # css
    if "web/skin.css" in files:
        css = re.sub(r"/\*.*?\*/", "", files["web/skin.css"].decode("utf-8"), flags=re.S)
        if re.search(r"@(?!keyframes\b)", css):
            E.append("skin.css: only @keyframes is allowed among at-rules")
        css = re.sub(r"@keyframes\s+[\w-]+\s*\{(?:[^{}]*\{[^{}]*\})*\s*\}", "", css)
        for sels, body in re.findall(r"([^{}]+)\{([^{}]*)\}", css):
            deco = True
            for sel in sels.split(","):
                sel = sel.strip()
                m = re.match(r"^\[data-mode=\"?(dark|light)\"?\]", sel)
                rest = sel[m.end():] if m else sel
                if m and rest and not rest[0].isspace():
                    E.append(f'skin.css "{sel}": [data-mode] must stand alone before a space')
                i = 0
                while i < len(rest):
                    t = SEL_TOK.match(rest, i)
                    if not t or not t.group(0):
                        E.append(f'skin.css "{sel}": "{rest[i:i + 20]}" is not allowed in a selector')
                        break
                    if t.group(2) == "ui" and t.group(4).strip("\"'") not in ids:
                        E.append(f'skin.css "{sel}": unknown id {t.group(4)}')
                    if t.group(2) == "mode":
                        E.append(f'skin.css "{sel}": [data-mode] may only start a selector')
                    i = t.end()
                deco = deco and bool(re.search(r"::(before|after)", rest))
            for decl in filter(None, (x.strip() for x in body.split(";"))):
                if ":" not in decl:
                    E.append(f'skin.css: cannot read "{decl[:40]}"')
                    continue
                p, v = (x.strip() for x in decl.split(":", 1))
                p = p.lower()
                where = sels.strip()[:40]
                if not (PROP_RE.match(p) or (deco and DECO_RE.match(p))):
                    E.append(f"skin.css {where}: property {p} is not allowed" + (" outside ::before/::after" if DECO_RE.match(p) else ""))
                elif re.search(r"url\(", v, re.I) and not re.search(r"url\(\s*['\"]?assets/bg/[\w-]+\.(webp|png|jpg)", v):
                    E.append(f"skin.css {where}: url() must name an image in assets/bg/")
                elif p == "content" and v not in ('""', "''"):
                    E.append(f'skin.css {where}: content may only be ""')
                elif p == "position" and v not in ("absolute", "relative"):
                    E.append(f"skin.css {where}: position must be absolute or relative")
                elif p == "opacity" and not deco and float(re.sub(r"[^\d.]", "", v) or 1) < 0.6:
                    E.append(f"skin.css {where}: opacity below 0.6")
                elif p in ("display", "visibility", "pointer-events") and re.search(r"none|hidden", v) and not deco:
                    E.append(f"skin.css {where}: {p}: {v} is refused")
                elif re.search(r"expression|javascript:|behavior|-moz-binding", v, re.I):
                    E.append(f"skin.css {where}: {p} value refused")
    # assets
    for p, data in files.items():
        m = re.match(r"^assets/icons/([\w-]+)\.svg$", p)
        if m and m.group(1) not in man["icons"]:
            E.append(f"{p}: {m.group(1)} is not an icon the app uses")
        if p.endswith(".svg") and data:
            s = data.decode("utf-8", "replace")
            if "viewBox" not in s:
                E.append(f"{p}: needs a viewBox")
            for tag in re.findall(r"<([a-zA-Z][\w:-]*)", s):
                if tag not in SVG_TAGS:
                    E.append(f"{p}: <{tag}> is not allowed")
            if re.search(r"\son\w+\s*=|\sstyle\s*=|href\s*=\s*\"(?!#)|javascript:|data:", s):
                E.append(f"{p}: scripts, styles and outside links are not allowed")
        if p.endswith(".woff2") and data[:4] != b"wOF2":
            E.append(f"{p}: not a WOFF2 font")
    return E


def main():
    if len(sys.argv) < 2:
        print(__doc__)
        return 2
    here = os.path.dirname(os.path.abspath(__file__))
    man = json.load(open(sys.argv[2] if len(sys.argv) > 2 else os.path.join(here, "skin-manifest.json"), encoding="utf-8"))
    errs = check(load(sys.argv[1]), man)
    if errs:
        print(f"FAILED: {len(errs)} problem(s)")
        for e in errs:
            print(" -", e)
        return 1
    print("PASSED the static checks (gates 1 and 2). The app also renders the skin and watches protected elements.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
