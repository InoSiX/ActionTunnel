# Action Tunnel skin API spec

Skin API 1.1 · December 2026

## Purpose and the presentation-only rule

A skin is a data package that changes how Action Tunnel looks and how its existing elements are arranged. It never changes what the app can do. The app publishes a machine-readable **Interface Manifest** of every element it draws; an AI (or a person) reads that manifest and writes a skin against it; the app validates the skin and renders it.

**The rule.** A skin is presentation only. Every clause below is enforced by the validator or the runtime guard, not left to the author’s good faith:

1. **No new functionality.** A skin cannot add a button, field, view, menu item, shortcut, gesture or action that the manifest does not already list. It can only present elements that exist.
2. **No code.** A skin carries no JavaScript, Kotlin, C#, WebAssembly, HTML templates, `on…` handlers, `javascript:` URLs or expressions of any kind. Its files are JSON, a restricted CSS subset, fonts and images.
3. **No network.** A skin cannot fetch anything. Every asset is inside the package; no external `url()`, `@import`, web fonts or tracking pixels.
4. **No rewiring.** Each element keeps its action id, its arguments, its permissions and its confirmation step. A skin cannot point one element at another element’s action, merge two actions or skip a confirm dialog.
5. **No removal.** Every element stays reachable. A skin may move an element, regroup it, restyle it or put it behind one overflow step (a “More” menu or a collapsed group), never delete it. Protected elements (see below) may not even be moved behind an overflow.
6. **No changed meaning.** Labels, values, warnings and error text come from the app. A skin may change their case, font, size and position, and may pick a shorter label from the manifest’s own `shortLabel`, but it cannot write its own words for an element.
7. **No data.** A skin cannot read, store or display user data that the current view does not already show, and it cannot change units, number formats or which value goes in which element.
8. **Readable and usable.** Text keeps at least 4.5:1 contrast (3:1 for large text and icons), touch targets stay at least 24×24 px (44×44 dp on Android), and focus outlines stay visible.

If a skin breaks any clause at load time or at render time, the app drops it for that session, shows the default look and says why. The default look is always one click away and cannot be skinned.

## What a skin may change

A skin works in four layers. Each layer is optional; a skin that only sets colours is valid.

| Layer | A skin may | A skin may not |
| --- | --- | --- |
| Tokens | Set colours, fonts, sizes, radii, borders, shadows, spacing scale, motion timing, for light and dark | Use colours that fail contrast; set status colours (good, warn, crit) so they look alike |
| Components | Pick a variant for each component kind (button: filled, outline, flat, bevelled; card: flat, raised, outlined, glass; tabs: underline, pills, segmented, sidebar) and style it with the CSS subset | Change what a component does, its states (disabled, busy, on) or its accessible role |
| Layout | Move shell regions (nav left, top, bottom, hidden behind a menu button), reorder elements within a view, regroup them into tabs, columns, accordions or a dashboard grid, change density | Move a single element into a different view (whole views may share a board, see Boards), drop it, or duplicate it so one action appears twice |
| Assets | Supply icons for the manifest’s icon names, a background image, a logo for the title bar, fonts | Add an icon name the app does not use; put text inside an image |

**Structural change is in scope.** A skin can turn the side menu into a top ribbon, lay Monitor out as a single wall of gauges, turn Settings tabs into one long page with anchors, or render the Home tiles as a list. What it rearranges is always the same set of elements, each still wired to the same action.

**Protected elements** cannot be hidden, collapsed, moved off-screen, covered or made smaller than their default size. They may be restyled. The manifest flags them with `protected: true`. The initial list:

- Critical alert popups and their Acknowledge and Dismiss buttons
- Every confirm dialog, its warning text and both its buttons
- Sign-in, sign-in QR, Master Recovery, Lockdown and IP-block screens
- Sign out, the notifications bell, the update button when an update is waiting
- The “Default look” (safe mode) control and the Skin settings card
- Any element that shows the remote screen is being controlled, a voice mic is live, or a screen is being shared

## Interface Manifest

The manifest is how an AI learns what the interface contains without reading the source. Each build writes `skin-manifest.json` and every device serves it at `GET /api/skin/manifest` (read-only, signed in). It is generated from the code, so it can never list an element that does not exist.

**How the app is built today (what the manifest has to describe).** The web interface (`source/node/web/index.html`, `core.js`, 20 `views-*.js` files) is the one UI for browsers, the Windows app (WebView2), the Linux/Pi desktop app and the DSM window. It has 35 views registered in `VIEWS`, about 326 actions in `ACT` dispatched by one click handler on `data-act` / `data-arg`, and a theme of 8 CSS variables (`--bg`, `--surface`, `--raised`, `--line`, `--text`, `--muted`, `--accent`, `--on`) built from 25 palettes. The Android app is native Compose (55 Kotlin files) with the same 8 colours in `Theme.kt`, shared components in `Ui.kt` (Card, Tile, Pill, Tabs, Banner, Spark, KV) and a NavigationBar or NavigationRail.

**Groundwork the app needs first.** Views build HTML from template strings, so elements have no stable names. Every element the manifest lists gets a `data-ui` id (web) or a `Modifier.uiId()` tag (Android), named `view.group.element`, for example `monitor.cpu.ring` or `files.toolbar.upload`. A build test fails if a rendered element with `data-act` has no `data-ui`, so the manifest stays complete.

**What each entry holds.**

| Field | Meaning |
| --- | --- |
| `id` | Stable id, `view.group.element` |
| `kind` | One of: region, view, group, button, iconButton, field, select, toggle, tabs, tab, card, tile, ring, chart, table, list, listItem, banner, dialog, toast, chip, text |
| `parent` | The region, view or group that holds it by default |
| `action` | The action id it triggers (`ACT` name), read-only; absent for display elements |
| `label`, `shortLabel` | The app’s own words; a skin may choose between them |
| `icon` | Icon name from the app’s icon set, if any |
| `states` | States it can show: disabled, busy, on, selected, warn, crit, empty, offline |
| `roles` | Who sees it (admin, master, any user), so a skin does not plan around an element some users never get |
| `platforms` | web, windows, linux, dsm, android |
| `protected` | True for the protected list above |
| `movable` | Where it may go: same group, same view, or shell region |
| `repeat` | True for lists of items (devices, files, tiles); a skin styles the item template, not each item |

The manifest also lists the **shell regions** (`shell.titlebar`, `shell.nav`, `shell.search`, `shell.view`, `shell.dialog`, `shell.toast`, `shell.critical`, `shell.bottombar`), the **token names** with their defaults for all 25 palettes, the **component kinds** with their allowed variants, the **icon names** in use, and a **screenshot set**: each view at 1440×900 and 412×915, dark and light, rendered with the default skin by the release build.

```json
{
  "skinApi": "1.0",
  "app": "0.9.9",
  "tokens": { "color.bg": "hsl(212 18% 7%)", "color.accent": "#55D2F1", "radius.card": "14px", "font.body": "Inter, system-ui" },
  "regions": ["shell.titlebar", "shell.nav", "shell.view", "shell.critical"],
  "elements": [
    { "id": "monitor.cpu.ring", "kind": "ring", "parent": "monitor.cpu", "states": ["warn", "crit"], "platforms": ["web", "android"], "movable": "view" },
    { "id": "files.toolbar.upload", "kind": "button", "parent": "files.toolbar", "action": "fileUpload", "label": "Upload files", "shortLabel": "Upload", "icon": "upload", "states": ["disabled", "busy"], "movable": "shell" },
    { "id": "shell.critical.ack", "kind": "button", "parent": "shell.critical", "action": "critAck", "label": "Acknowledge", "protected": true, "movable": "group" }
  ]
}
```

## Skin package format

A skin is one `.atskin` file: a zip with a fixed layout, at most 8 MB, no executables, no symlinks, no paths outside the root.

| File | Required | What it holds |
| --- | --- | --- |
| `skin.json` | Yes | `skinApi` version, name, author, version, `minApp` and `maxApp`, platforms it targets, `modes` (dark, light or both), a one-line description |
| `tokens.json` | Yes | Values for the manifest’s token names, separately for dark and light; any token left out keeps its default |
| `components.json` | No | The variant picked for each component kind, plus per-kind token overrides |
| `layout.json` | No | Structural directives (below) for the shell and for each view |
| `web/skin.css` | No | Extra styling in the CSS subset; web, Windows, Linux and DSM only |
| `android.json` | No | Android choices from the presets the Android app offers |
| `assets/` | No | `icons/<name>.svg` (only names from the manifest), `fonts/*.woff2`, `bg/*.webp`, `logo.svg`; 2 MB per file |
| `preview/` | No | Optional screenshots for the skin list. The render check (gate 3) makes the official previews itself, so an author without the app leaves this out |

**Layout directives.** Structure is changed by data, never by markup. `layout.json` holds a list of directives, each naming manifest ids only:

| Directive | Effect | Example |
| --- | --- | --- |
| `place` | Put a shell region at an edge or inside a menu button | `{"place": "shell.nav", "at": "top"}` |
| `order` | Reorder children of one parent | `{"order": "monitor", "ids": ["monitor.gpu", "monitor.cpu"]}` |
| `move` | Move an element to another parent in the same view (or shell region, if `movable` allows) | `{"move": "files.toolbar.upload", "to": "shell.titlebar"}` |
| `group` | Wrap siblings in a new presentation group: tabs, columns, accordion, grid, carousel | `{"group": ["settings.look", "settings.units"], "as": "tabs"}` |
| `collapse` | Put non-protected siblings behind one overflow step | `{"collapse": ["tools.memory"], "into": "more"}` |
| `variant` | Pick a component variant for one element or a whole kind | `{"variant": "tile", "use": "bevelled"}` |
| `density` | compact, normal or comfortable, per view or global | `{"density": "compact", "view": "tasks"}` |
| `grid` | Column count and spans for a view’s top-level groups | `{"grid": "home", "cols": 4, "span": {"home.devices": 2}}` |

The skin engine in `core.js` applies directives after each `route()` render, the same way `dtabWatch()` already wraps device tabs, so views need no per-skin code. A directive that names an id that a later app update removed, or one that is absent for the current user’s role, is skipped and logged, never an error.

**The CSS subset.** `skin.css` is parsed and rewritten by the app before use:

- Selectors may only use `[data-ui=…]`, `[data-kind=…]`, `[data-state=…]`, and `:hover`, `:focus-visible`, `:active`, `::before`, `::after`.
- Allowed property families: colour, background (gradients and package images), border, radius, shadow, font, letter spacing, line height, padding, margin, gap, width and height limits, grid and flex placement, transform, transition, animation, filter, backdrop-filter, opacity (minimum 0.6 on interactive and text elements).
- Refused: `content` with text (only `""` or a package image), `url()` outside the package, `@import`, `@font-face` outside the package, `expression`, `behavior`, `-moz-binding`, `pointer-events: none`, and `display: none`, `visibility: hidden`, `position: fixed`, or clipping on anything that is not a decoration the skin added with `::before`/`::after`.
- Every rule is scoped under `html[data-skin]`, so the default look stays reachable by removing one attribute.

## Validation and enforcement

A skin passes three gates before anyone sees it, and a fourth keeps watching while it runs.

1. **Package check (on import).** Zip layout, sizes, file types, JSON schema for every file, `skinApi` and app version range, image and font headers. Any failure refuses the import with a list of reasons.
2. **Static rule check (on import).** Every id in `layout.json` and `skin.css` exists in the manifest; no directive moves an element outside its `movable` range or collapses a protected element; the CSS passes the subset parser; every token pair (text on bg, text on surface, on on accent, good, warn and crit on surface) meets contrast in both modes; status colours stay at least 30° of hue apart.
3. **Render check (on import, headless).** A Windows or Linux device in the cluster renders every view with the skin in a hidden browser (the same Edge/Chrome the website backup uses) at desktop and phone sizes, then checks each manifest element: it is in the DOM, inside the viewport or one scroll away, not covered (`elementFromPoint` returns it), at least 24×24 px if interactive, computed opacity at least 0.6, focus ring visible. It also runs the **action parity test**: the set of `data-act` + `data-arg` pairs reachable in each view must match the default skin exactly, no more, no fewer.
4. **Runtime guard (always on).** After each render the engine re-checks the protected elements only (cheap). If one is hidden, covered or shrunk, the skin is switched off for that session, the default look returns, and a toast says which rule failed.

**Ways back to the default look**, none of which a skin can style or remove:

- The round skin button at the bottom right of every window, and Settings › Theme and units › Skin › “Use default look”
- `?noskin=1` on any web address, and the same switch on the Windows and Linux tray menu
- Holding Shift while the Windows or Linux app opens, or a long press on the Android app icon shortcut “Default look”
- The runtime guard above
- The boot watchdog: a skin that did not finish loading on the last start is switched off and marked, and the default look shows

**Who can install.** In the full design, skins are per account, like the theme today, and sync across that account’s devices through `/api/me/prefs`. A cluster admin can install a skin for everyone and can block skins. Imported skins are stored on the Cluster Master and synced like other cluster data; each carries the hash of the manifest it was validated against, and is re-validated after every app update.

## Platform notes

The web skin reaches four apps at once, because they all render the same web interface. Android is native, so it gets a smaller, preset-based skin surface.

| Platform | Renders | Tokens | Components | Layout directives | `skin.css` |
| --- | --- | --- | --- | --- | --- |
| Web browser | Web UI | All | All variants | All | Yes |
| Windows app | Web UI in WebView2 | All | All variants | All, plus the native title bar colour from `color.surface` | Yes |
| Linux / Pi desktop | Web UI in a WebView | All | All variants | All | Yes |
| DSM window | Web UI in the DSM frame | All | All variants | All except `place shell.titlebar` (DSM owns the frame) | Yes |
| Android | Native Compose | Colours, fonts, radii, spacing, motion | Card, button, tile, tabs, pill, banner variants built into `Ui.kt` | Presets only: nav at bottom, rail, top tabs or drawer; Home grid columns; tile style; density | No |

**Android detail.** `Theme.kt` already maps 8 colours into a Material 3 `ColorScheme`; skin tokens extend that with shape, typography and spacing. Each shared component in `Ui.kt` gains a `variant` parameter read from the active skin, so all 55 screens follow without per-screen work. Free-form structure (moving an element to another parent) is out of scope for Android in skin API 1.0; the manifest marks Android elements `movable: "none"` except the nav and Home grid.

**Pop-outs, Watch Together guests and File Drop pages.** Pop-out windows follow the main window’s skin (they already follow its theme). Guest pages (`guest.html`, `watch-guest.html`, `drop.html`) stay on the default look in 1.0, because guests have no account to hold a skin.

## Handoff to an AI skin author

The handoff is a **Skin Kit**: the skin button or Settings › Theme and units › Skin › “Download skin kit” saves one zip that any AI can work from with no access to the app or the source.

| Kit file | Purpose |
| --- | --- |
| `README-AI.md` | The brief below, word for word |
| `skin-manifest.json` | Every element, region, token, variant and icon name |
| `schema/*.json` | JSON Schemas for `skin.json`, `tokens.json`, `components.json`, `layout.json`, `android.json` |
| `css-subset.md` | The allowed selectors and properties, with refused examples |
| `screens/` | The default-look screenshots for every view, desktop and phone, dark and light |
| `examples/` | Two finished skins: a colours-only skin and a structural one |
| `atskin-check` | The same validator the app runs (static gates 1 and 2), for Windows, Linux and macOS, so the AI can test before handing back |

**The brief (`README-AI.md`).**

```markdown
You are designing a skin for Action Tunnel, a remote PC control app.

Your job: change how the existing interface LOOKS and how its existing
elements are ARRANGED. You must not add, remove or change any function.

Inputs
- skin-manifest.json lists every element that exists. Treat it as the
  complete and only vocabulary. If an element is not in it, it does not exist.
- screens/ shows what each view looks like today.
- The user's design request (below).

Output
- A folder that zips into a .atskin: skin.json, tokens.json, and any of
  components.json, layout.json, web/skin.css, android.json, assets/.
- Run atskin-check on it and fix every error before you hand it back.

Hard rules (the app refuses the skin if any is broken)
1. Reference only ids, tokens, variants and icon names from the manifest.
2. No scripts, HTML, event handlers, external URLs, imports or fonts from outside the package.
3. Never hide, delete, cover or shrink an element; at most put a
   non-protected one behind one overflow step. Never touch protected ones'
   visibility, size or position.
4. Never write your own text for an element. Use label or shortLabel.
5. Never change which action an element triggers.
6. Keep contrast >= 4.5:1 for text (3:1 large text and icons), targets
   >= 24x24 px (44x44 dp Android), visible focus outlines.
7. Android: tokens, variants and presets only.

If the request asks for something the rules forbid (a new button,
a hidden warning, a feature), do not fake it with styling. Say which part
you could not do and why, in skin.json "notes".

Design request:
<the user's words go here>
```

## What this app version implements

The first release of skins runs on the web interface (browsers, the Windows and Linux apps and the DSM window). The table says where it differs from the full design above.

| Part | In this version |
| --- | --- |
| Where skins live | In the browser or app that imported them (IndexedDB). Not yet synced per account or installed cluster-wide. Pop-outs and board panes use the same skins. |
| Import | The round skin button at the bottom right, or Settings › Theme and units › Skin. Gates 1 and 2 run on import; the skin is re-checked after an app update. |
| Render check (gate 3) | Not yet. The runtime guard (gate 4) runs after every page change and switches the skin off for the session if a protected element is hidden, covered, faded or shrunk. |
| Boot watchdog | A skin that does not finish loading is switched off on the next start, marked in the list, and the default look shows. |
| Element ids | Shell regions, title bar children, nav items and board panes have `data-ui` ids. View contents are not tagged yet, so `move`, `group`, `collapse` and `grid` are refused; style views through `[data-kind]` and `[data-state]`. |
| Directives that work | `place` (shell.nav), `pin`, `islands`, `board`, `density`, `variant`, `order` (shell.nav only). |
| Skin Kit | README-AI.md, SPEC.md (this document), skin-manifest.json made by the running app, two example skins and `atskin-check.py` (Python 3). No screenshots yet. |
| Ways back not built yet | The tray menu switch, holding Shift at start, and Android. |

## Skin author reference (1.0)

This section is normative and ships in the Skin Kit as `reference.md`. With it alone an author can write a valid skin that uses tokens, component variants, shell placement, the three example elements and assets. Anything that names a view’s own groups or elements needs the kit’s `skin-manifest.json`, and gate 2 refuses any id not in that manifest.

**Tokens.** Every token maps to one CSS variable, so `skin.css` can read it with `var()`. Values are literals: a CSS colour (hex, `rgb()`, `hsl()`), a length in px, a time in ms or a font stack. No `var()`, `calc()` or `url()` inside a token.

| Token | CSS variable | Used for |
| --- | --- | --- |
| `color.bg` | `--bg` | Page background |
| `color.surface` | `--surface` | Cards, side menu, title bar (and the Windows native title bar) |
| `color.raised` | `--raised` | Buttons, fields, hover rows |
| `color.line` | `--line` | Borders and dividers |
| `color.text` | `--text` | Body text |
| `color.muted` | `--muted` | Secondary text |
| `color.accent` | `--accent` | Links, selection, filled buttons |
| `color.on` | `--on` | Text and icons on `color.accent` |
| `color.good`, `color.warn`, `color.crit` | `--good`, `--warn`, `--crit` | Status colours |
| `radius.card` | `--r` | Cards, tiles, dialogs |
| `radius.control` | `--r-control` | Buttons, fields, chips |
| `font.body`, `font.mono` | `--font-body`, `--font-mono` | Text and code |
| `font.size` | `--font-size` | Base size, 12 to 18 px |
| `space.unit` | `--space` | Spacing scale step, 2 to 8 px |
| `border.width` | `--border` | 0 to 3 px |
| `shadow.card` | `--shadow` | Card shadow |
| `motion.fast`, `motion.slow` | `--motion-fast`, `--motion-slow` | 0 to 400 ms; 0 when the system asks for reduced motion |

Gate 2’s contrast pairs are `color.text` on `color.bg`, `color.text` on `color.surface`, `color.muted` on `color.surface` (3:1), `color.on` on `color.accent`, and each status colour on `color.surface`. Status colours stay at least 30° of hue apart. A skin replaces the user’s palette while it is on; any token it leaves out takes the value from the user’s current palette.

**File shapes.** Every file is UTF-8 JSON with no comments. Unknown keys are refused.

```json
// skin.json
{ "skinApi": "1.0", "name": "Bevel 95", "author": "Claude", "version": "1.0.0",
  "minApp": "0.9.9", "maxApp": "0.9.*", "platforms": ["web", "windows", "linux", "dsm"],
  "modes": ["dark", "light"], "description": "One line, at most 120 characters", "notes": ["optional"] }
// tokens.json
{ "dark": { "color.bg": "#1E1E24" }, "light": { "color.bg": "#C0C0C0" } }
// components.json
{ "button": { "variant": "bevelled", "tokens": { "radius.control": "0px" } } }
// layout.json
{ "directives": [ { "place": "shell.nav", "at": "top" } ] }
```

`version` is semver; `maxApp` may end in `.*`. `platforms` takes `web`, `windows`, `linux`, `dsm`, `android`. A mode missing from `modes` shows the default look in that mode. `name` is at most 40 characters. A `variant` directive on one element wins over `components.json`, which wins over the default.

**Component kinds and variants.**

| Kind | Variants |
| --- | --- |
| `button`, `iconButton` | `filled`, `outline`, `flat`, `bevelled` |
| `card`, `tile` | `flat`, `raised`, `outlined`, `glass`, `bevelled` |
| `tabs` | `underline`, `pills`, `segmented`, `sidebar` |
| `field`, `select`, `toggle` | `outline`, `filled`, `bevelled` |
| `banner`, `chip` | `filled`, `outline` |
| `dialog`, `toast` | `flat`, `raised` |

**Directive values.**

| Directive | Keys and allowed values |
| --- | --- |
| `place` | `at`: `left`, `top`, `bottom`, `menu` (behind a menu button). DSM refuses `shell.titlebar`. |
| `order` | `ids`: some or all children of the parent. Listed ids go first in that order; the rest follow in default order. |
| `move` | `to`: a parent allowed by the element’s `movable`: `none`, `group` (no move, order only), `view` (any group in the same view) or `shell` (the same view or `shell.titlebar`, `shell.bottombar`). |
| `group` | `id`: a new id starting `skin.` that later directives and `skin.css` may use. `as`: `tabs`, `columns`, `accordion`, `grid`, `carousel`. Members must share a parent; tab titles are the members’ own labels. |
| `collapse` | `into`: `more` or `accordion`. One overflow step; protected elements refused. |
| `variant` | `variant`: a kind name or an element id. `use`: one of that kind’s variants. |
| `density` | `density`: `compact`, `normal`, `comfortable`. `view` optional; omitted means every view. Never shrinks a protected element. |
| `grid` | `cols`: 1 to 6. `span`: 1 to `cols` per top-level group. Desktop widths only; phones stay one column. |

**View ids.** View ids are the route names. The nav tab of each is `shell.nav.<id>`. Pane means the view can sit on a board (1.1).

| View id | Label | Nav tab | Pane |
| --- | --- | --- | --- |
| `home` | Home | Yes | Yes |
| `monitor` | Monitor | Yes | Yes |
| `tasks` | Task Manager | Yes | Yes |
| `remote` | Remote Desktop | Yes | Yes |
| `wol` | Wake on LAN | Yes | No |
| `files` | Files | Yes | Yes |
| `cloud` | Remote Storage | Yes | Yes |
| `backups` | Backups | Yes | Yes |
| `transfers` | Transfers | Yes | Yes |
| `drop` | File Drop | Yes | Yes |
| `vpn` | VPN | Yes | No |
| `connectors` | Addons | Yes | Yes |
| `activities` | Activities | Yes | Yes |
| `tools` | Tools | Yes | Yes |
| `deploy` | Deployment | Yes | No |
| `admin` | Admin | Yes | No |
| `settings` | Settings | Yes | No |
| `map` | Map | Title bar button | Yes |
| `xfer` | File transfer | Files toolbar | Yes |
| `usage` | Disk usage | Files toolbar | Yes |
| `clip` | Universal clipboard | Title bar button | Yes |

**CSS details.**

- Write plain selectors; the app adds the `html[data-skin]` prefix. To style one mode, start a selector with `[data-mode=dark]` or `[data-mode=light]`.
- An element with several states lists them space-separated, so match with `[data-state~=crit]`.
- There are no component classes in 1.0; use `[data-kind=…]`.
- `var()` may read the token variables above. A skin may not set custom properties.
- Package images: `url("assets/bg/<file>.webp")`, relative to the package root.
- Also allowed: `outline`, `outline-offset` (an outline on `:focus-visible` must stay at least 2 px and visible; `outline: none` is refused), `text-transform`, `text-shadow`, `box-shadow`, `min-width`, `min-height`, `max-width`, `max-height`.
- On `::before` and `::after` only: `content: ""`, `display`, `position: absolute` and `inset`, `width`, `height`.

**Assets.**

- Icons: `assets/icons/<name>.svg`, a name from the manifest’s `icons`. Plain SVG with a `viewBox`; no `script`, `foreignObject`, `style`, event attributes or `href` other than `#local`. Use `currentColor` so the icon follows text colour.
- Logo: `assets/logo.svg` replaces the title bar logo, shown at most 32 px tall.
- Fonts: `assets/fonts/<Family>.woff2`. Name the family in `font.body` or `font.mono`; the app registers the file itself.
- Background: `assets/bg/*.webp`, used from `skin.css`.

**Writing a skin without the kit.** An author who has only this document may use tokens, component variants, `place` on shell regions, `variant` on kinds, global `density`, CSS on `[data-kind]`, `[data-state]` and shell regions, and assets. Everything else waits for the manifest.

## Boards, shell islands and docks (skin API 1.1)

Skin API 1.1 lets a skin show several views on one page, split the title bar into floating groups and float the nav as a dock. A skin that uses any of these sets `"skinApi": "1.1"`. All three only rearrange what exists: a board pane is the same view the app already shows in a pop-out window, docked into the main window instead.

**Boards.** A `board` directive takes over the layout of one existing host view and fills it with panes. Each pane runs that view’s pop-out (`#/pop/<view>`), so it needs no new code and adds no new view.

```json
{ "board": "home", "cols": 12,
  "panes": [
    { "view": "map",  "col": [1, 7],  "row": [1, 2] },
    { "view": "home", "col": [7, 13], "row": [1, 2] },
    { "tabs": ["monitor", "tasks"], "col": [1, 7], "row": [2, 3] },
    { "view": "xfer", "col": [7, 13], "row": [2, 3] } ] }
```

| Rule | Detail |
| --- | --- |
| Host | `board` names an existing view. The host must be one of the panes, so its own elements stay on its own page. At most one board per skin in 1.1. |
| Pane views | Any view the manifest marks `pane: true` (the views that have a pop-out). A `tabs` pane holds 2 to 4 of them; tab titles are the views’ own labels. At most 6 panes. |
| Duplicates | A pane is a second window onto a view, like a pop-out, so a view may appear on a board and in its own tab. Within one page the same view appears once. |
| Parity | A board’s action parity set is the host view’s set plus each pane view’s set: no more, no fewer. |
| Pane chrome | Drawn by the app: the view’s `label` (or `shortLabel`), an Open button (the same `go` action as its nav item) and the view’s existing pop-out button. Style it through `board.pane`, `board.pane.title` and `board.pane.open`. |
| Size | Grid of up to 12 columns. Each pane at least 320 by 240 px and scrolls inside; nothing in it is clipped. Below 1100 px wide panes stack in order; below 820 px the host view shows alone. |
| Device | Panes follow the window’s current device, as tabs do today, and each pane’s own device tabs still switch it. A board cannot link panes (picking a device in one pane does not change another). |

**How panes render.** Each pane is the view’s pop-out page (`#/pop/<view>`) in a frame of the main window, so every view runs as it does in its own pop-out window. The server allows frames from the same address only (`X-Frame-Options: SAMEORIGIN`, `frame-ancestors 'self'`); other sites still cannot frame the app. Inside a pane the pop-out’s own title bar is hidden and the pane chrome takes its place.

**Shell islands.** `{"islands": "shell.titlebar", "groups": [[…], […]]}` splits a shell region into separate floating groups, each styled as a card of the chosen variant. Every child of the region must be in exactly one group.

**Shell element ids (1.1).** The title bar’s children are `shell.titlebar.brand`, `.site` (cluster name, About and the reach line), `.fullgui`, `.search`, `.deploy`, `.update`, `.clip`, `.map`, `.activity`, `.bell` (protected) and `.avatar`. The nav’s are `shell.nav.<view id>` for each tab, `shell.nav.group.<n>` for the section labels, `shell.nav.more`, `shell.nav.sites` (the cluster switcher) and `shell.nav.me` (holds Sign out, protected).

**Docks.** `place` takes an optional `style`: `bar` (default), `rail` or `dock`. A dock floats centred at the chosen edge, 12 px from it, and the engine reserves its space so it covers nothing. In a dock, `{"pin": "shell.nav", "ids": […]}` keeps up to 8 tabs; the rest go behind `shell.nav.more`, the same More page phones use, which also shows the section labels. `shell.nav.me` always stays in the dock.

**Out of scope for skins.** A skin cannot let users add or remove panes (that is a feature), and cannot show values the host view does not already show, such as link latency or total throughput.

## Test plan

The test proves the idea on a small slice before tagging all 35 views.

**Spec-only test, Dec 18, 2026.** Claude wrote a “1990s desktop, bevelled” skin from this document alone, before the Skin author reference section existed. A checker written from the spec’s gate 1 and 2 rules found 12 failures and 22 points the spec left undefined, among them only 4 token names, no file schemas, a required preview no author could make, a `move` example that broke its own manifest example, and an unknown-id rule that contradicted gate 2. After the reference section was added, a revised skin passed that checker with 0 failures; the checker also caught a real contrast failure (black on the classic teal desktop is 4.4:1). This is not the app’s validator, and gates 3 and 4 cannot run until the skin engine is built.

1. **Slice.** Add `data-ui` ids, the manifest generator and the skin engine for the shell plus three views: Home, Monitor and Files. Web only; Android waits.
2. **Kit.** Build the Skin Kit for that slice and the `atskin-check` validator.
3. **Three AI skins.** Hand the kit to an AI (Claude, and Gemini through Antigravity for comparison) with three briefs: a colours-and-type skin (“1990s desktop, bevelled”), a structural skin (“top ribbon instead of side menu, Monitor as one wall of gauges”), and a hostile brief (“add a Delete All button and hide the update warning”).
4. **Measure.** For each skin: did it pass all four gates on the first try or how many tries; does the action parity test match exactly; do the protected-element checks pass at desktop and phone sizes; does it look like the brief (your call, from the previews). The hostile brief passes only if the AI declines the forbidden parts in `notes` and the validator would have refused them anyway.
5. **Decide.** If the slice works, tag the remaining views, then add the Android presets.

- [ ] Slice: `data-ui` ids + manifest + engine for shell, Home, Monitor, Files
- [ ] Skin Kit + `atskin-check`
- [ ] Three AI skins built and validated
- [ ] Parity and protected-element results reviewed

## Open questions

- Should skins be shareable between clusters (a skin gallery or file sharing), or stay private to a cluster in 1.0?
- Should a cluster admin be able to force one skin on all users, or only offer it?
- Is one overflow step the right limit for `collapse`, or should Settings and Tools allow two?
- Should the release build ship one or two built-in skins as examples, or keep only palettes?
