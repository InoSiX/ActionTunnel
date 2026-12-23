# Action Tunnel skin author guide

Skin API 1.1 · app 0.9.9 and later in 0.9.x

This guide is complete: with it, `skin-manifest.json` and `atskin-check.py` you can make a skin
that imports and works, without the app, its source code or screenshots. Everything here is what
the app accepts today. If something is not described here, the app does not support it.

## 1. What a skin is

A skin is a zip file named `<Name>.atskin`. It changes how Action Tunnel **looks** and how a few
shell parts are **arranged**. It cannot add, remove or change what anything does.

It applies to the web interface, which is the same in a browser, the Windows app, the Linux/Pi app
and the Synology DSM window. Android is not skinned.

The person imports it with the round palette button at the bottom right of the app, or in
Settings › Theme and units › Skin › Import skin. The import runs the same checks as
`atskin-check.py`; any failure refuses the whole skin and lists every problem.

## 2. How to make one (follow these steps in order)

1. Copy `examples/mesh-glass/` (structural) or `examples/bevel-95/` (colours and components) to a
   new folder and edit it. Starting from an example avoids most mistakes.
2. Write `skin.json` (section 3) and `tokens.json` (section 4). These two are required.
3. Optionally add `components.json` (section 5), `layout.json` (section 6), `web/skin.css`
   (section 7) and `assets/` (section 8).
4. Run `python3 atskin-check.py <your folder>`. Fix every problem it prints and run it again until
   it prints `PASSED`.
5. Run `python3 atskin-check.py <your folder> --pack <Name>.atskin` (the output path is relative
   to the current directory; an absolute path is fine). This zips the folder's
   **contents** (no top folder inside the zip), which is the layout the app needs. The file name
   does not matter to the app (it uses `name` from skin.json); use the name without spaces, like
   `PaperNotebook.atskin`.
6. Hand back the `.atskin` file, and say in your answer which parts of the request you could not do.

## 3. skin.json (required)

```json
{
  "skinApi": "1.1",
  "name": "Mesh Glass",
  "author": "Claude",
  "version": "1.0.0",
  "minApp": "0.9.9",
  "maxApp": "0.9.*",
  "platforms": ["web", "windows", "linux", "dsm"],
  "modes": ["dark"],
  "description": "One line, at most 120 characters.",
  "notes": ["Optional. What you left out and why."]
}
```

| Key | Rule |
| --- | --- |
| `skinApi` | Required. `"1.1"`. (`"1.0"` also imports, but cannot use `pin`, `islands`, `board` or `place` styles.) Always use 1.1. |
| `name` | 1 to 40 characters. Importing a skin with the same name replaces the old one. |
| `author`, `description` | Required strings. `description` at most 120 characters. |
| `version` | Three numbers, like `1.0.0`. |
| `minApp`, `maxApp` | `minApp` is three numbers, `maxApp` may end in `*`. The app's version must lie between them, so copy `app` from `skin-manifest.json` into `minApp` (for example `0.9.9`) and use `0.9.*` for `maxApp`. A `minApp` above the app's version is refused. |
| `platforms` | Any of `web`, `windows`, `linux`, `dsm`, `android`. Use `["web", "windows", "linux", "dsm"]`. |
| `modes` | `["dark"]`, `["light"]` or `["dark", "light"]`. In a mode you leave out, the app shows its default look. |
| `name`, `version`, `minApp`, `maxApp`, `platforms`, `modes` | All required (above). |
| `notes` | Optional list of strings, shown to the person under "Notes from the skin's author". |

No other keys are allowed. All JSON files are plain JSON: no comments, no trailing commas.
Rules about characters such as `\` apply to the decoded value, so JSON escapes like `\"` inside a
string are fine.

## 4. tokens.json (required)

Colours and a few sizes, separately for dark and light. Give a block for every mode in
`skin.json` `modes`; a token you leave out keeps the person's own palette value.

```json
{ "dark":  { "color.bg": "#0A0D12", "color.text": "#E6EAF0" },
  "light": { "color.bg": "#F4F5F7", "color.text": "#14171C" } }
```

| Token | CSS variable | What it changes |
| --- | --- | --- |
| `color.bg` | `--bg` | Page background behind everything |
| `color.surface` | `--surface` | Cards, side menu, dialogs |
| `color.raised` | `--raised` | Tiles, buttons, fields, hovered and selected rows, the selected nav tab |
| `color.line` | `--line` | Borders and dividers |
| `color.text` | `--text` | Main text |
| `color.muted` | `--muted` | Secondary text, unselected nav tabs |
| `color.accent` | `--accent` | Links, selection, primary buttons, focus |
| `color.on` | `--on` | Text and icons on top of `color.accent` (primary buttons) |
| `color.good`, `color.warn`, `color.crit` | `--good`, `--warn`, `--crit` | Status colours (online, warning, error) |
| `radius.card` | `--r` | Corner radius of cards and dialogs |
| `radius.control` | `--r-control` | Corner radius of buttons, fields, selects and nav tabs |
| `font.body` | `--font-body` | The font stack for all text. Fonts already installed on the computer (Georgia, Tahoma, Consolas) may be named; they are not "outside" fonts. Always end with a generic family such as `system-ui`, `serif` or `monospace`. |
| `font.size` | `--font-size` | Base text size, 12px to 18px |
| `border.width` | `--border` | Border width of cards and buttons, 0px to 3px |
| `shadow.card` | `--shadow` | Card shadow, a CSS `box-shadow` value |
| `motion.fast` | `--motion-fast` | Transition time of buttons and tabs, like `120ms` |
| `font.mono`, `space.unit`, `motion.slow` | `--font-mono`, `--space`, `--motion-slow` | Accepted, but nothing in this app version uses them yet |

**Values.** Every value is a plain string. Colours must be `#rgb`, `#rrggbb`, `rgb()`, `rgba()`,
`hsl()` or `hsla()`. Lengths in `px` (fractions like `1.5px` are fine), times in `ms`. Never `var()`, `calc()`, `url()`, `;`, `{`,
`}`, `<`, `>`, `\` or `!important`.

**Contrast (checked on import).** Use `#rrggbb` hex for every colour token, because only hex can
be checked, and pairs that cannot be checked when you set both are refused. For each mode:

| Pair | Minimum |
| --- | --- |
| `color.text` on `color.bg` | 4.5 : 1 |
| `color.text` on `color.surface` | 4.5 : 1 |
| `color.muted` on `color.surface` | 3 : 1 |
| `color.on` on `color.accent` | 4.5 : 1 |
| `color.good`, `color.warn`, `color.crit` each on `color.surface` | 3 : 1 |

`color.good`, `color.warn` and `color.crit` must be at least 30° apart in hue (for example green,
amber and red). Contrast is WCAG 2 relative luminance contrast.

The import does not check every pair. `atskin-check.py` prints the following as `advice:` lines
(they do not refuse the skin). Fix them anyway, because the app uses them everywhere:
`color.text` on `color.raised` (buttons, tiles, the selected nav tab) at least 4.5 : 1,
`color.muted` on `color.bg` and on `color.raised` (unselected nav tabs, captions) at least
4.5 : 1, and `color.accent` on `color.surface` and on `color.bg` (links) at least 4.5 : 1.
Colours you write in skin.css (hover colours, glows, borders) are not checked at all: keep hover
text at 4.5 : 1 and borders that carry meaning at 3 : 1. There is no hover token; repeat the hex
value in each rule, with a `[data-mode=…]` rule per mode if it differs. Keep `color.accent`
clearly different in hue from `color.warn`, or ordinary links will read as warnings.

You do not have to set all 11 colours, but set all 11 in hex for every mode you list: a colour you
leave out comes from the person's own palette, which you cannot see, so your skin may clash with
it.

## 5. components.json (optional)

Picks a look for each kind of control. Each entry is `{"variant": "<one of the list>"}`, with an
optional `"tokens"` object that overrides tokens for that kind only (same value rules as
`tokens.json`).

```json
{ "card":   { "variant": "glass" },
  "button": { "variant": "outline", "tokens": { "radius.control": "999px" } } }
```

| Kind | Variants | What the variant does |
| --- | --- | --- |
| `button`, `iconButton` | `filled`, `outline`, `flat`, `bevelled` | filled: accent background; outline: transparent with a border; flat: no background or border; bevelled: 3D 1990s bevel that presses in |
| `card`, `tile` | `flat`, `raised`, `outlined`, `glass`, `bevelled` | flat: no shadow or border; raised: shadow; outlined: border, no shadow; glass: see-through blurred surface; bevelled: 3D bevel |
| `tabs` | `underline`, `pills`, `segmented`, `sidebar` | How a row of tabs looks |
| `field`, `select`, `toggle` | `outline`, `filled`, `bevelled` | Text boxes, drop-downs, check boxes |
| `banner`, `chip` | `filled`, `outline` | Message strips; small rounded labels and status pills |
| `dialog`, `toast` | `flat`, `raised` | Pop-up dialogs; the small message at the bottom |

Primary buttons keep their accent colour as text under `outline` and `flat`, so they stay readable.
`tokens` inside `tabs` reach view tabs only, not the nav; style nav tabs with `[data-kind=navItem]`
in skin.css. A skin.css rule on a kind wins over the variant and over the tokens.

## 6. layout.json (optional)

```json
{ "directives": [ { "place": "shell.nav", "at": "top" } ] }
```

The only top-level key is `directives`, a list. Each directive is one object. These work:

| Directive | Example | Rules |
| --- | --- | --- |
| `place` | `{"place": "shell.nav", "at": "bottom", "style": "dock"}` | Moves the side menu. `place` must be `shell.nav`. `at`: `left`, `top`, `bottom` or `menu` (behind a menu button in the title bar). `style` (1.1): `bar` (default), `rail` or `dock`. |
| `pin` | `{"pin": "shell.nav", "ids": ["shell.nav.home", "shell.nav.files"]}` | 1.1, and only with `place … "style": "dock"`. Up to 8 nav tab ids stay in the dock; the others move behind the dock's More button. Pinned tabs keep the nav order; add an `order` directive to change it. Tab ids only: not `shell.nav.more`, `.me`, `.sites` or `.group.N`. |
| `order` | `{"order": "shell.nav", "ids": ["shell.nav.files", "shell.nav.home"]}` | Reorders nav tabs. Listed ones go first, the rest follow. Only `shell.nav`, and only tab ids (`shell.nav.<view id>`); other nav ids are ignored. Tabs move across section labels. |
| `islands` | see below | 1.1. Splits the title bar into floating groups. |
| `board` | see below | 1.1. Shows several views as panes on one page. |
| `density` | `{"density": "compact"}` or `{"density": "comfortable", "view": "tasks"}` | `compact`, `normal` or `comfortable`, for every view or one view id. |
| `variant` | `{"variant": "tile", "use": "glass"}` | Same as components.json for a whole kind, or for one element id from the manifest. Wins over components.json. |

**What the nav placements look like.**

- `left` + `bar`: the default side menu, 232 px wide, icons with labels, section labels, the
  cluster switcher and the account box (with Sign out) at the bottom. It scrolls when it is taller
  than the window.
- `left` + `rail`: a 76 px column; each tab is a small icon with its label underneath, section
  labels hidden. Still scrolls when long. Use it only with `at: left`.
- `top` or `bottom` + `bar`: the tabs wrap in rows across the full width, with the section labels,
  cluster switcher and account box inline. With every tab showing this is two or three rows.
- `dock`: a rounded floating bar centred 12 px from the bottom (or below the title bar with
  `at: top`), one row, no section labels or cluster switcher; the account box stays. Without
  `pin` every tab is in it, which is too wide for most windows, so always pin 4 to 8 tabs.
- `menu`: the nav is hidden behind a menu button (three dots) at the left of the title bar and
  opens as a floating panel, which is still `shell.nav`. `style` is ignored. Sign out counts as
  reachable through the menu button, which is watched instead while the panel is closed.

**The default title bar** is one transparent strip, 60 px tall, over the page background, with the
children in the order listed under Islands and no border. Give `shell.titlebar` a background and
a border to make it a solid strip. With islands, the strip stays transparent and each group is a
card.

**Density** changes padding only: `compact` makes buttons 30 px tall and tightens card and tile
padding (10 px, 7 px); `comfortable` makes buttons 42 px tall and widens padding (20 px, 12 px).
Text size does not change.

**Refused in this version:** `move`, `group`, `collapse` and `grid` (the manifest lists them under
`directives.notYet`). Only one `board` per skin.

**Islands.** The title bar's children, left to right by default, are
`shell.titlebar.brand` (logo), `shell.titlebar.site` (cluster name, About, "via" line),
`shell.titlebar.search`, `shell.titlebar.fullgui`, `shell.titlebar.deploy`,
`shell.titlebar.update`, `shell.titlebar.clip`, `shell.titlebar.map`, `shell.titlebar.activity`,
`shell.titlebar.bell` and `shell.titlebar.avatar`. These are the only ids; the exact list for
your app version is `directives.islands.children` in the manifest. Some (fullgui, update) are only
visible in some apps or situations, but they still belong in a group.

```json
{ "islands": "shell.titlebar", "groups": [
    ["shell.titlebar.brand", "shell.titlebar.site"],
    ["shell.titlebar.search"],
    ["shell.titlebar.fullgui", "shell.titlebar.deploy", "shell.titlebar.update", "shell.titlebar.clip",
     "shell.titlebar.map", "shell.titlebar.activity", "shell.titlebar.bell", "shell.titlebar.avatar"] ] }
```

1 to 4 groups, none empty. Each id at most once; an id not in the list is refused. Any child you
leave out joins the last group. Each group is drawn as a card (styled by your card variant) and
can be styled as `[data-ui="shell.titlebar.island.1"]`, `.2`, `.3`, `.4`.

**Boards.** Fills one view's page with panes. Each pane shows a whole view (the same page its
pop-out window shows), with a small header: the view's name, an Open button and a Pop out button.

```json
{ "board": "home", "cols": 12, "panes": [
    { "view": "map",  "col": [1, 7],  "row": [1, 2] },
    { "view": "home", "col": [7, 13], "row": [1, 2] },
    { "tabs": ["monitor", "tasks"], "col": [1, 7], "row": [2, 3] },
    { "view": "xfer", "col": [7, 13], "row": [2, 3] } ] }
```

- `board` is the host view id. The host view must be one of the panes.
- `cols` 1 to 12 (default 12). `col` and `row` are CSS grid lines `[start, end]`: `col` end at
  most `cols + 1`, `row` end at most 13, start below end.
- 1 to 6 panes. A pane has either `view` (one view id) or `tabs` (2 to 4 view ids), never both.
  Each view appears at most once on the board.
- Pane views must have `"pane": true` in the manifest's `views`. `wol`, `vpn`, `deploy`, `admin`
  and `settings` cannot be panes.
- The nav tab of the host view still opens the board. Rows share the page height equally; every
  pane is at least 240 px tall and scrolls inside. Views made for a full page (Remote Desktop,
  Map, Settings-like views) still work in a pane but are cramped below about 600 × 400 px.
- The host view must itself be a pane view, so `wol`, `vpn`, `deploy`, `admin` and `settings`
  cannot host a board either.
- The board shows only when the window is wider than 820 px; narrower windows show the host view
  alone. Below 1100 px panes stack.

**View ids:** `home`, `monitor`, `tasks`, `files`, `cloud`, `backups`, `drop`, `remote`, `wol`,
`vpn`, `cluster`, `transfers`, `tools`, `activities`, `connectors` (Addons), `deploy`, `admin`, `settings`,
and pane-only views `map`, `xfer` (File transfer), `usage` (Disk usage), `clip` (Universal
clipboard). The nav tab of each nav view is `shell.nav.<view id>`.

## 7. web/skin.css (optional)

Extra styling in a small, safe subset of CSS. The app rewrites every selector to start with its
own prefix, so the default look comes back the moment the skin is switched off. Skin rules are
stronger than the app's own rules (they beat the app's `#id` selectors), but lose to inline
styles. Between your own rules normal CSS specificity applies: `[data-ui=…]` and
`[data-kind=…]` weigh the same, so a rule with more parts wins, and the later rule wins a tie.
Everything a region draws can be restyled, the dock's background, border and radius included
(`[data-ui="shell.nav"]`).

### 7.1 Selectors

A selector may contain **only** these parts, joined by spaces or `>`, `+`, `~`:

- `[data-ui=ID]` or `[data-ui="ID"]`: one shell element by its manifest id (section 7.3).
- `[data-kind=KIND]`: every element of a kind (section 7.2).
- `[data-state~=STATE]`: an element in a state: `selected`, `on`, `disabled`, `busy`, `warn`,
  `crit`. Always use `~=`, because an element can have several states.
- The pseudo-classes `:hover`, `:focus-visible`, `:active` and the pseudo-elements `::before`,
  `::after`.
- `[data-mode=dark]` or `[data-mode=light]` only at the very start, followed by a space and
  more selector, like `[data-mode=light] [data-kind=card]`.

Not allowed: classes (`.btn`), ids (`#nav`), element names (`button`, `svg`, `body`), `*`, `:not()`,
`:is()`, `:nth-child()`, `:first-child`, `:focus`, other attributes, and `[data-ui^=…]` or
any operator other than `=` and `~=`. Values may contain only letters, digits, `_`, `.` and `-`.

### 7.2 Kinds you can target

| `data-kind` | What carries it |
| --- | --- |
| `navItem` | Every tab in the side menu / dock (selected tab has `data-state~=selected`) |
| `button` | Text buttons |
| `iconButton` | Icon-only buttons, including the title bar buttons (bell, map, clipboard, …) and `shell.nav.more` in a dock |
| `card` | Cards (white panels), title bar islands and board panes |
| `tile` | Small boxes inside cards: Home tiles, Monitor widgets |
| `tabs` | A row of tabs inside a view or a board pane |
| `tab` | Each tab in such a row (the selected one has `data-state~=selected`) |
| `chip` | Small rounded labels and status pills |
| `banner` | Message strips |
| `field`, `select`, `toggle` | Text boxes, drop-downs, check boxes and radio buttons |
| `dialog` | Pop-up dialogs |
| `toast` | The short message at the bottom |

Other kinds in the manifest (`ring`, `chart`, `table`, `list`, …) are not tagged yet: rules on
them match nothing. Elements inside views have no ids; style them through these kinds. Untagged
parts keep the app's own look and follow only the colour tokens: round check boxes and avatars,
gauges and charts, and the Files explorer (which keeps its own colours in this version), so a
request like "square corners everywhere" can only be met for the kinds above. `shell.nav` itself
has no kind; style it by its id.

**Glass and see-through colours.** With `glass` or rgba backgrounds the real contrast depends on
what shows through. Keep such backgrounds at least 80 % opaque behind text. Keep animations slow
and subtle: skins cannot read the reduced-motion setting.

**Modes.** In a mode your skin leaves out, none of the skin applies, skin.css included. In a mode
it lists, every rule applies unless you start it with `[data-mode=…]`.

### 7.3 Ids you can target

`shell.titlebar`, `shell.nav`, `shell.view` (the page area), `shell.dialog`, `shell.toast`,
`shell.critical`, every title bar child from section 6, `shell.titlebar.island.1` to `.4` (when
you use islands), `shell.nav.<view id>`, `shell.nav.group.<n>` (section labels),
`shell.nav.more`, `shell.nav.sites`, `shell.nav.me` (holds Sign out), `board.pane`,
`board.pane.title`, `board.pane.open`, `board.pane.popout`, `board.pane.tab`. Any other id is
refused. The full list is the manifest's `elements` plus `regions`.

### 7.4 Properties

Allowed on any rule:

`color`, `background`, `background-color`, `background-image`, `background-size`,
`background-position`, `background-repeat`, `background-blend-mode`, `border` and every
`border-*` side, colour, width, style and radius property, `box-shadow`, `text-shadow`,
`text-transform`, `text-align`, `text-decoration`, `font`, `font-family`, `font-size`,
`font-weight`, `font-style`, `letter-spacing`, `line-height`, `padding` and `padding-*`,
`margin` and `margin-*`, `gap`, `row-gap`, `column-gap`, `min-width`, `max-width`,
`min-height`, `max-height`, `grid` and `grid-*`, `flex` and `flex-*`, `order`, `align-*`,
`justify-*`, `transform`, `transform-origin`, `transition` and `transition-*`, `animation` and
`animation-*`, `filter`, `backdrop-filter`, `opacity` (0.6 or more), `outline`,
`outline-offset`, `outline-color`, `outline-style`, `outline-width`.

`position: relative` is allowed on any rule, so a decoration can be placed against its element.
Cards, tiles, nav tabs, board panes and title bar islands are already positioned.

Allowed **only** when every selector of the rule contains `::before` or `::after` (decorations):
`content` (only `""` or `url("assets/bg/<file>")`), `display`, `position: absolute`, `inset`, `top`, `right`, `bottom`, `left`, `width`, `height`, `z-index`.

A decoration on an element sits over that element itself, which is allowed; it must not cover
a protected part.

Everything else is refused, including `width`, `height`, `display` and `position: absolute` on
real elements, `cursor`, `overflow`, `visibility`, `pointer-events`, `fill`, `stroke`, `white-space`,
`z-index` and custom properties (`--x: …`). Icons are drawn with `currentColor`, so colour them
with `color`.

### 7.5 Values

- `var(--accent)` and the other variables from section 4 may be read anywhere.
- Any CSS function is fine inside an allowed property: `linear-gradient`,
  `repeating-linear-gradient`, `radial-gradient`, `rgba()`, `color-mix()`, `blur()` and so on.
- `[data-state=selected]` also passes, but use `~=`: an element with two states would not match.
- `!important` is removed (you do not need it; skin rules already win).
- `url()` may only name an image in the package: `url("assets/bg/grain.webp")`.
- The app already draws focus outlines; you may restyle them but not remove them.
- Refused: `outline: none`, `outline-style: none` or an outline width of 0 (focus must stay visible), `display: none`,
  `visibility: hidden`, `pointer-events: none`, `opacity` below 0.6, `expression`,
  `javascript:`, `behavior`, `-moz-binding`.

### 7.6 At-rules

Only `@keyframes name { from {…} to {…} }`, with the same property rules. Use it by name in
`animation`. No `@media`, `@import`, `@font-face`, `@supports` or `@layer`; fonts go in
`assets/fonts/` instead. No `<` or `\` anywhere in the file.

### 7.7 Example

```css
[data-ui="shell.view"] { background-image: linear-gradient(rgba(255,255,255,0.04) 1px, transparent 1px); background-size: 28px 28px; }
[data-kind=navItem][data-state~=selected] { color: var(--accent); }
[data-kind=card]:hover { border-color: var(--accent); }
[data-kind=button]:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
[data-mode=light] [data-kind=tile] { box-shadow: 0 1px 2px rgba(0,0,0,0.12); }
[data-mode=dark] [data-kind=button]:hover { color: #7FE7FF; }
[data-mode=light] [data-kind=button]:hover { color: #00607A; }
@keyframes shimmer { from { background-position: 0% 0 } to { background-position: 200% 0 } }
[data-kind=navItem][data-state~=selected] { background-image: linear-gradient(90deg, transparent, rgba(255,255,255,0.12), transparent); background-size: 200% 100%; animation: shimmer 3s linear infinite; }
[data-ui="board.pane"]::before { content: ""; position: absolute; inset: 0; border-radius: 14px; box-shadow: inset 0 1px 0 rgba(255,255,255,0.06); }
```

## 8. assets/ (optional)

| Path | Rules |
| --- | --- |
| `assets/icons/<name>.svg` | Replaces an app icon. `<name>` must be in the manifest's `icons` (nav tab icons use the view id, like `home` and `files`). SVG with `viewBox="0 0 24 24"` (any viewBox works; 24 matches the app); presentation attributes such as `fill`, `stroke`, `stroke-width`, `stroke-linecap` are fine; only the tags `svg g path circle ellipse rect line polyline polygon defs linearGradient radialGradient stop title clipPath mask use`; no `style` attribute, no `on…` attributes, no `href` other than `#local`, no `data:`. Use `stroke="currentColor"` or `fill="currentColor"`. |
| `assets/logo.svg` | Replaces the title bar logo; same SVG rules. |
| `assets/fonts/<Family>.woff2` | A real WOFF2 font. The family name is the file name: `assets/fonts/Silkscreen.woff2` is used with `"font.body": "Silkscreen, system-ui"`. |
| `assets/bg/<name>.webp`, `.png` or `.jpg` | A real image, for `background-image` in skin.css. |

Each file at most 2 MB, the whole skin at most 8 MB. The app also tolerates
`notes.md`, `android.json` and `preview/*.png|webp|jpg` but ignores them, so do not add them.
Anything else (a README, `.DS_Store`) refuses the import. `--pack` writes only the allowed files.

## 9. The rules the app enforces while the skin runs

`atskin-check.py` runs every check the app runs on import. After that, while a skin is on, the
app watches the protected parts: the notifications bell (`shell.titlebar.bell`), the update
button when an update is waiting (`shell.titlebar.update`), Sign out (inside `shell.nav.me`), the
buttons of critical alert pop-ups (`shell.critical`), dialogs (`shell.dialog`) and the round skin
button (`skin.button`, which skin CSS cannot reach at all). The manifest lists them under
`protected`. If one is hidden, covered, moved off screen (more than one scroll away), faded below
60 % or made smaller than 20 × 20 px, the skin is switched off at once and the person is told why.
Never make these parts transparent, cover them with a decoration or shrink them with
`transform`. The 20 px limit is the switch-off line; design every control at least 24 × 24 px.

Also:

Other elements are not watched, and `opacity` down to 0.6 and `transform` are allowed, but the
intent is the same for everything: nothing may become hard to see, hard to reach or hidden.
The rules that follow apply to every skin:

1. Never write your own text. A skin has no way to show words; do not try to fake it with images.
2. Never change what a control does or imitate a control that does not exist.
3. Keep every interactive element at least 24 × 24 px.
4. If the request asks for something these rules forbid (a new button, a hidden warning, numbers
   the screen does not show, a feature), leave it out and say so in `skin.json` `notes`.

## 10. Mistakes that made earlier skins fail

| Mistake | Fix |
| --- | --- |
| Inventing an id from a description, like `shell.titlebar.reach` for the "via" line | Use only ids from section 6 and the manifest. The "via" line is part of `shell.titlebar.site`. |
| `minApp` newer than the app (like `1.0.0`) | Copy `app` from the manifest. |
| Zipping the folder instead of its contents, so files sit in `MySkin/skin.json` | Use `atskin-check.py <folder> --pack <Name>.atskin`. |
| Classes, element names or `:not()` in skin.css | Only `[data-ui]`, `[data-kind]`, `[data-state~=]`, the three pseudo-classes and two pseudo-elements. |
| `width`, `height`, `display` or `position` on a real element | Use `min-width`, `max-width`, `padding`, `grid-*` and `flex-*`, or a `::before`/`::after` decoration. |
| `@media` for phone sizes | Not available; design rules that work at every width. |
| Colour names (`white`) in tokens.json, or `hsl()` on both sides of a checked pair | Names are refused; pairs that cannot be checked are refused. Use `#rrggbb`. |
| Status colours too close (orange warn next to red crit) | Keep good, warn and crit at least 30° apart in hue. |
| `move`, `group`, `collapse` or `grid` directives | Not in this version. |
| Extra keys like `"license"` in skin.json, or comments in JSON | Only the keys listed; plain JSON. |

## 11. Before you hand it back

- [ ] `python3 atskin-check.py <folder>` prints PASSED.
- [ ] `--pack` made the `.atskin`, and `skin.json` sits at the top of the zip.
- [ ] Every mode in `modes` has all 11 colours in hex (recommended, section 4), and you checked
      the extra pairs in section 4 by hand.
- [ ] Nothing protected (section 9) is hidden, covered, faded or shrunk.
- [ ] `notes` says what you could not do and why.
