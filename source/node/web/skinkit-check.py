#!/usr/bin/env python3
"""atskin-check: every check Action Tunnel runs when it imports a skin, for skin authors.

Usage:  python3 atskin-check.py <skin folder or .atskin file> [skin-manifest.json]
        python3 atskin-check.py <skin folder> --pack MySkin.atskin   (check, then zip it the right way)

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


LITERAL_BAD = re.compile(r"var\(|calc\(|url\(|expression|[;{}<>\\]|!important", re.I)
COLOUR_RE = re.compile(r"^(#[0-9a-f]{3}|#[0-9a-f]{6}|rgba?\([\d\s.,%]+\)|hsla?\([\d\s.,%deg]+\))$", re.I)


def literal(k, v, shape_only=False):
    if not isinstance(v, str) or len(v) > 200 or LITERAL_BAD.search(v):
        return False
    return shape_only or not k.startswith("color.") or bool(COLOUR_RE.match(v.strip()))


def ver_cmp(a, b):
    x, y = str(a).split("."), str(b).split(".")
    for i in range(3):
        xi = x[i] if i < len(x) else "0"
        yi = y[i] if i < len(y) else "0"
        if xi == "*" or yi == "*":
            return 0
        d = (int(xi) if xi.isdigit() else 0) - (int(yi) if yi.isdigit() else 0)
        if d:
            return d
    return 0


def check(files, man):
    """The same rules as the app's skinCheck() in skins.js. Returns a list of problems."""
    E = []
    tokens = man["tokens"]
    variants = man["variants"]
    ids = {e["id"] for e in man["elements"]} | set(man["regions"])
    views = {v["id"]: v for v in man["views"]}
    tb = (man["directives"].get("islands") or {}).get("children") or [e["id"] for e in man["elements"] if e.get("parent") == "shell.titlebar" and ".island." not in e["id"]]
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
            v = json.loads(files[p].decode("utf-8"))
            if not isinstance(v, dict):
                E.append(f"{p}: must be a JSON object")
                return {}
            return v
        except Exception as e:
            E.append(f"{p}: not valid JSON ({e})")
            return {}

    sj, tj = J("skin.json"), J("tokens.json")
    cj = J("components.json") if "components.json" in files else {}
    lj = J("layout.json") if "layout.json" in files else {"directives": []}
    # skin.json
    keys = ["skinApi", "name", "author", "version", "minApp", "maxApp", "platforms", "modes", "description", "notes"]
    for k in keys[:9]:
        if sj.get(k) is None:
            E.append(f"skin.json: {k} is missing")
    for k in sj:
        if k not in keys:
            E.append(f"skin.json: unknown key {k}")
    if sj.get("skinApi") not in ("1.0", "1.1"):
        E.append(f"skin.json: skinApi {sj.get('skinApi')} is not supported (this app supports 1.0, 1.1)")
    if not (isinstance(sj.get("name"), str) and sj["name"].strip() and len(sj["name"]) <= 40):
        E.append("skin.json: name must be 1 to 40 characters")
    if not (isinstance(sj.get("description"), str) and len(sj["description"]) <= 120):
        E.append("skin.json: description must be at most 120 characters")
    if not re.fullmatch(r"\d+\.\d+\.\d+", str(sj.get("version") or "")):
        E.append("skin.json: version must be like 1.0.0")
    if not re.fullmatch(r"\d+\.\d+\.\d+", str(sj.get("minApp") or "")) or not re.fullmatch(r"\d+\.\d+\.(\d+|\*)", str(sj.get("maxApp") or "")):
        E.append("skin.json: minApp and maxApp must be like 0.9.9 and 0.9.*")
    app = str(man.get("app") or "")
    if app[:1].isdigit() and sj.get("minApp") and sj.get("maxApp") and (ver_cmp(app, sj["minApp"]) < 0 or ver_cmp(app, sj["maxApp"]) > 0):
        E.append(f"skin.json: made for Action Tunnel {sj['minApp']} to {sj['maxApp']}; this is {app}")
    pl = sj.get("platforms")
    if not isinstance(pl, list) or any(x not in ("web", "windows", "linux", "dsm", "android") for x in pl):
        E.append("skin.json: platforms may hold web, windows, linux, dsm, android")
    modes = sj.get("modes")
    if not isinstance(modes, list) or not modes or any(m not in ("dark", "light") for m in modes):
        E.append("skin.json: modes must hold dark, light or both")
        modes = [m for m in (modes if isinstance(modes, list) else []) if m in ("dark", "light")]
    if sj.get("notes") is not None and not (isinstance(sj["notes"], list) and all(isinstance(x, str) for x in sj["notes"])):
        E.append("skin.json: notes must be a list of strings")
    # tokens
    tok = {}
    for m, t in tj.items():
        if m not in ("dark", "light"):
            E.append(f"tokens.json: unknown key {m}")
            continue
        if not isinstance(t, dict):
            E.append(f"tokens.json: {m} must be an object")
            continue
        tok[m] = {}
        for k, v in t.items():
            if k not in tokens:
                E.append(f"tokens.json: unknown token {k}")
            elif not literal(k, v, True):
                E.append(f"tokens.json: {k} must be a literal value")
            else:
                if not literal(k, v):
                    E.append(f"tokens.json: {k} must be a colour")
                tok[m][k] = v.strip()
    for m in modes:
        t = tok.get(m, {})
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
                            E.append(f"{m}: status colours must be at least 30° of hue apart")
    # components
    for k, v in cj.items():
        if k not in variants:
            E.append(f"components.json: unknown kind {k}")
            continue
        if not isinstance(v, dict) or v.get("variant") not in variants[k]:
            E.append(f"components.json: {k} variant must be one of {', '.join(variants[k])}")
            continue
        for tk, tv in (v.get("tokens") or {}).items():
            if tk not in tokens:
                E.append(f"components.json: {k} has unknown token {tk}")
            elif not literal(tk, tv):
                E.append(f"components.json: {k} token {tk} must be a literal value" + (" (a colour)" if tk.startswith("color.") else ""))
        for kk in v:
            if kk not in ("variant", "tokens"):
                E.append(f"components.json: {k} has unknown key {kk}")
    # layout
    for k in lj:
        if k != "directives":
            E.append(f"layout.json: unknown key {k}")
    dirs = lj.get("directives")
    if not isinstance(dirs, list):
        E.append("layout.json: needs a directives list")
        dirs = []
    v11 = sj.get("skinApi") == "1.1"
    not_yet = man["directives"].get("notYet", [])
    place, pin, board = None, False, False
    for d in dirs:
        if not isinstance(d, dict):
            E.append(f"layout.json: unknown directive {json.dumps(d)[:80]}")
            continue
        kind = next((k for k in ("place", "order", "move", "group", "collapse", "variant", "density", "grid", "pin", "islands", "board") if k in d), None)
        bad = lambda m: E.append(f"layout.json {kind}: {m}")
        if not kind:
            E.append(f"layout.json ?: unknown directive {json.dumps(d)[:80]}")
            continue
        if kind in not_yet:
            bad("not available yet: views are not tagged element by element in this app version")
        elif kind == "place":
            if d["place"] != "shell.nav":
                bad("only shell.nav can be placed in this version")
            elif d.get("at") not in ("left", "top", "bottom", "menu"):
                bad("at must be left, top, bottom or menu")
            elif d.get("style") and d["style"] not in ("bar", "rail", "dock"):
                bad("style must be bar, rail or dock")
            elif d.get("style") and d["style"] != "bar" and not v11:
                bad("style needs skinApi 1.1")
            else:
                place = d.get("style") or "bar"
        elif kind == "pin":
            ids_ = d.get("ids")
            if not v11:
                bad("needs skinApi 1.1")
            elif d["pin"] != "shell.nav" or not isinstance(ids_, list) or len(ids_) > 8:
                bad("pin takes shell.nav and up to 8 nav ids")
            else:
                b1 = [i for i in ids_ if not str(i).startswith("shell.nav.") or i not in ids or re.fullmatch(r"shell\.nav\.(group\.\d+|sites|me|more)", i)]
                if b1:
                    bad("not nav tabs: " + ", ".join(map(str, b1)))
                else:
                    pin = True
        elif kind == "islands":
            g = d.get("groups")
            if not v11:
                bad("needs skinApi 1.1")
            elif d["islands"] != "shell.titlebar" or not isinstance(g, list):
                bad("islands takes shell.titlebar and a groups list")
            elif not g or len(g) > 4 or not all(isinstance(x, list) and x for x in g):
                bad("groups must be 1 to 4 non-empty lists")
            else:
                flat = [i for x in g for i in x]
                extra = [i for i in flat if i not in tb]
                dup = sorted({i for i in flat if flat.count(i) > 1})
                if extra or dup:
                    bad("title bar children are " + ", ".join(tb) + ("; unknown " + ", ".join(map(str, extra)) if extra else "") + ("; twice " + ", ".join(dup) if dup else ""))
        elif kind == "board":
            if not v11:
                bad("needs skinApi 1.1")
                continue
            if board:
                bad("one board per skin")
                continue
            host = d["board"]
            if host not in views:
                bad(f"unknown host view {host}")
                continue
            cols = d.get("cols") or 12
            if not (isinstance(cols, int) and 1 <= cols <= 12):
                bad("cols must be 1 to 12")
            panes = d.get("panes") if isinstance(d.get("panes"), list) else []
            if not 1 <= len(panes) <= 6:
                bad("1 to 6 panes")
                continue
            seen, ok = [], True
            for p in panes:
                p = p if isinstance(p, dict) else {}
                vs = p.get("tabs") or [p.get("view")]
                if p.get("tabs") and not (isinstance(p["tabs"], list) and 2 <= len(p["tabs"]) <= 4):
                    bad("a tabs pane holds 2 to 4 views"); ok = False
                for v in vs:
                    if v not in views:
                        bad(f"unknown view {v}"); ok = False
                    elif not views[v].get("pane"):
                        bad(f"{v} cannot be a pane" + (" or host a board" if v == host else "")); ok = False
                    seen.append(v)
                for ax in ("col", "row"):
                    r = p.get(ax)
                    lim = (cols if isinstance(cols, int) else 12) + 1 if ax == "col" else 13
                    if not (isinstance(r, list) and len(r) == 2 and all(isinstance(x, int) for x in r) and 1 <= r[0] < r[1] <= lim):
                        bad(f"pane {ax} must be [start, end] grid lines"); ok = False
                for kk in p:
                    if kk not in ("view", "tabs", "col", "row"):
                        bad(f"unknown pane key {kk}"); ok = False
                if p.get("tabs") and p.get("view"):
                    bad("a pane has view or tabs, not both"); ok = False
            if host not in seen:
                bad("the host view must be one of the panes"); ok = False
            if len(set(map(str, seen))) != len(seen):
                bad("a view can appear once on a board"); ok = False
            board = ok
        elif kind == "density":
            if d["density"] not in ("compact", "normal", "comfortable"):
                bad("density must be compact, normal or comfortable")
            elif d.get("view") and d["view"] not in views:
                bad(f"unknown view {d['view']}")
        elif kind == "variant":
            t = d["variant"]
            k = t if t in variants else next((e["kind"] for e in man["elements"] if e["id"] == t), None)
            if k not in variants:
                bad(f"unknown kind or element {t}")
            elif d.get("use") not in variants[k]:
                bad(f"{t} variant must be one of {', '.join(variants[k])}")
        elif kind == "order":
            if d["order"] != "shell.nav" or not isinstance(d.get("ids"), list):
                bad("only shell.nav can be ordered in this version")
            else:
                b2 = [i for i in d["ids"] if i not in ids or not str(i).startswith("shell.nav.")]
                if b2:
                    bad("unknown ids " + ", ".join(map(str, b2)))
    if pin and place != "dock":
        E.append("layout.json pin: needs place shell.nav with style dock")
    # assets
    imgs = set()
    for p, data in files.items():
        m = re.match(r"^assets/icons/([\w-]+)\.svg$", p)
        if m and m.group(1) not in man["icons"]:
            E.append(f"{p}: {m.group(1)} is not an icon the app uses")
            continue
        if (m or p == "assets/logo.svg") and data is not None:
            err = svg_problem(data.decode("utf-8", "replace"))
            if err:
                E.append(f"{p}: {err}")
        if p.startswith("assets/fonts/") and data is not None and data[:4] != b"wOF2":
            E.append(f"{p}: not a WOFF2 font")
        mb = re.match(r"^assets/bg/[\w-]+\.(webp|png|jpg)$", p)
        if mb and data is not None:
            ext = mb.group(1)
            ok = data[:2] == b"\x89P" if ext == "png" else data[:2] == b"\xff\xd8" if ext == "jpg" else data[8:12] == b"WEBP"
            if not ok:
                E.append(f"{p}: the file is not a real {ext}")
            else:
                imgs.add(p)
    # css
    if "web/skin.css" in files:
        E.extend(css_problems(files["web/skin.css"].decode("utf-8", "replace"), ids, imgs))
    return E


def svg_problem(s):
    m = re.search(r"<svg\b([^>]*)>", s)
    if not m:
        return "not a valid SVG"
    if "viewBox" not in m.group(1):
        return "needs a viewBox"
    for tag in re.findall(r"<([a-zA-Z][\w:-]*)", s):
        if tag not in SVG_TAGS:
            return f"<{tag}> is not allowed"
    for name, v in re.findall(r"\s([\w:-]+)\s*=\s*(?:\"([^\"]*)\"|'[^']*')", s):
        if name.lower().startswith("on") or name == "style":
            return f"attribute {name} is not allowed"
        if name.lower().endswith("href") and not re.fullmatch(r"#[\w-]+", v):
            return "links other than #local are not allowed"
        if re.search(r"url\(\s*['\"]?(?!#)", v, re.I) or re.search(r"javascript:|data:", v, re.I):
            return "external references are not allowed"
    return None


def css_problems(src, ids, imgs):
    E = []
    src = re.sub(r"/\*[\s\S]*?\*/", "", src)
    if re.search(r"@(?!keyframes\b)", src):
        E.append("skin.css: only @keyframes is allowed among at-rules")
    if re.search(r"<|\\", src):
        E.append("skin.css: < and \\ are not allowed")

    def decl(body, deco, where):
        for d in (x.strip() for x in body.split(";")):
            if not d:
                continue
            i = d.find(":")
            if i < 1:
                E.append(f'skin.css {where}: cannot read "{d[:40]}"')
                continue
            p = d[:i].strip().lower()
            v = re.sub(r"!important", "", d[i + 1:], flags=re.I).strip()
            if not (PROP_RE.match(p) or (deco and DECO_RE.match(p)) or p == "position"):
                E.append(f"skin.css {where}: property {p} is not allowed" + (" outside ::before/::after" if DECO_RE.match(p) else ""))
                continue
            if re.search(r"expression|javascript:|behavior|-moz-binding|@import", v, re.I):
                E.append(f"skin.css {where}: {p} value refused")
                continue
            if re.search(r"url\(", v, re.I):
                us = re.findall(r"url\(\s*['\"]?([^'\")]+)['\"]?\s*\)", v, re.I)
                if not us or any(u not in imgs for u in us):
                    E.append(f"skin.css {where}: url() must name an image in assets/bg/")
                    continue
            if p == "content" and v not in ('""', "''") and not re.match(r"^url\(", v):
                E.append(f'skin.css {where}: content may only be "" or a package image')
                continue
            if p == "position" and (v not in ("absolute", "relative") if deco else v != "relative"):
                E.append(f"skin.css {where}: position must be " + ("absolute or relative" if deco else "relative (absolute only on ::before/::after)"))
                continue
            if p == "opacity" and not deco:
                try:
                    if float(re.match(r"[\d.]+", v).group(0)) < 0.6:
                        E.append(f"skin.css {where}: opacity below 0.6")
                        continue
                except Exception:
                    pass
            if p in ("outline", "outline-style", "outline-width") and (re.search(r"\bnone\b|\bhidden\b", v) or re.match(r"^0(px)?(\s|$)", v)) and not deco:
                E.append(f"skin.css {where}: outlines must stay visible")
                continue
            if p in ("display", "visibility", "pointer-events") and re.search(r"none|hidden", v) and not deco:
                E.append(f"skin.css {where}: {p}: {v} is refused")
                continue
            if re.search(r"[{}]", v):
                E.append(f"skin.css {where}: bad value")

    def scope(sel):
        sel = sel.strip()
        rest = sel
        m = re.match(r"^\[data-mode=(\"?)(dark|light)\1\]", sel)
        if m:
            rest = sel[m.end():]
            if rest and not rest[0].isspace():
                return "[data-mode] must stand alone before a space", False
        if "[data-mode" in rest:
            return "[data-mode] may only start a selector", False
        i = 0
        while i < len(rest):
            t = SEL_TOK.match(rest, i)
            if not t or not t.group(0):
                return f'"{rest[i:i + 20]}" is not allowed in a selector', False
            if t.group(2) == "ui" and t.group(4).strip("\"'") not in ids:
                return f"unknown id {t.group(4).strip(chr(34) + chr(39))}", False
            i = t.end()
        if not rest.strip():
            return "empty selector", False
        return None, bool(re.search(r"::(before|after)", rest))

    def kf(m):
        for k, b in re.findall(r"([\w%,\s.]+)\{([^{}]*)\}", m.group(2)):
            decl(b, False, "@keyframes " + m.group(1))
        return ""
    src = re.sub(r"@keyframes\s+([\w-]+)\s*\{((?:[^{}]*\{[^{}]*\})*)\s*\}", kf, src)
    for sels, body in re.findall(r"([^{}]+)\{([^{}]*)\}", src):
        deco, ok = True, True
        for s in sels.split(","):
            err, dc = scope(s)
            if err:
                E.append(f'skin.css "{s.strip()[:60]}": {err}')
                ok = False
                break
            deco = deco and dc
        if ok:
            decl(body, deco, sels.strip()[:40])
    if re.search(r"[{}]", re.sub(r"([^{}]+)\{([^{}]*)\}", "", src)):
        E.append("skin.css: unbalanced braces")
    return E


def pack(folder, out):
    """Zips a skin folder's contents (not the folder itself) into a .atskin file."""
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
        for d, _, fs in os.walk(folder):
            for f in sorted(fs):
                full = os.path.join(d, f)
                rel = os.path.relpath(full, folder).replace(os.sep, "/")
                if FILE_RE.match(rel):
                    z.write(full, rel)


def advice(files, man):
    """Contrast of pairs the import does not refuse but the app uses everywhere (advice only)."""
    out = []
    try:
        sj = json.loads(files["skin.json"].decode("utf-8"))
        tj = json.loads(files["tokens.json"].decode("utf-8"))
    except Exception:
        return out
    for m in sj.get("modes") or []:
        t = tj.get(m) if isinstance(tj.get(m), dict) else {}
        val = lambda k: t.get(k) or man["tokens"].get(k, {}).get(m)
        for a, b in (("color.text", "color.raised"), ("color.muted", "color.bg"), ("color.muted", "color.raised"), ("color.accent", "color.surface"), ("color.accent", "color.bg")):
            r = contrast(val(a), val(b))
            if r is None:
                out.append(f"{m}: {a} on {b} not measured (use hex colours)")
            elif r < 4.5:
                out.append(f"{m}: {a} on {b} is {r:.1f}:1; aim for 4.5:1")
    return out


def main():
    args = sys.argv[1:]
    out = None
    if "--pack" in args:
        i = args.index("--pack")
        if i + 1 >= len(args):
            print("--pack needs an output file name, like MySkin.atskin")
            return 2
        out = args[i + 1]
        del args[i:i + 2]
    if not args or args[0] in ("-h", "--help"):
        print(__doc__)
        return 2
    here = os.path.dirname(os.path.abspath(__file__))
    man = json.load(open(args[1] if len(args) > 1 else os.path.join(here, "skin-manifest.json"), encoding="utf-8"))
    files = load(args[0])
    errs = check(files, man)
    if errs:
        print(f"FAILED: {len(errs)} problem(s)")
        for e in errs:
            print(" -", e)
        return 1
    print("PASSED every check the app runs on import, for app " + str(man.get("app") or "?") + ".")
    adv = advice(files, man)
    for line in adv:
        print(" advice:", line)
    if not adv:
        print(" advice: none (the extra contrast pairs all reach 4.5:1)")
    if out:
        if not os.path.isdir(args[0]):
            print("--pack needs a skin folder, not a file")
            return 2
        pack(args[0], out)
        print("Packed " + out + ". Import it with the round skin button at the bottom right of Action Tunnel.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
