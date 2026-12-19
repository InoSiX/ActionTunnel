# Action Tunnel skin kit: brief for an AI

You are designing a skin for Action Tunnel, a remote PC control app. A skin changes how the
existing interface LOOKS and how a few of its existing parts are ARRANGED. It cannot add, remove
or change any function.

## What is in this kit

| File | Use |
| --- | --- |
| `SPEC.md` | The skin author guide. It is complete and exact: read all of it before you start. |
| `skin-manifest.json` | Every id, token, kind, variant, view and icon name this app version has, made by the app itself. If something is not in it, it does not exist. Its `app` field is the app version. |
| `examples/bevel-95/` | A finished colours-and-components skin (1990s bevels, nav at the top). |
| `examples/mesh-glass/` | A finished structural skin (board of panes, title bar islands, dock). |
| `atskin-check.py` | The same checks the app runs on import (Python 3, no extra packages). |

You do not need the app, its source code or screenshots.

## How to work

1. Read `SPEC.md` from start to end.
2. Copy the example closest to the request into a new folder and change it.
3. Run `python3 atskin-check.py <folder>` and fix every problem until it prints PASSED. Fix its
   `advice:` lines too (contrast pairs the import does not refuse).
4. Run `python3 atskin-check.py <folder> --pack <Name>.atskin` to make the file. Do not zip it by
   hand: the files must sit at the top of the zip, not inside a folder.
5. Hand back the `.atskin` file and say what you could not do.

The person imports it with the round palette button at the bottom right of Action Tunnel, or in
Settings › Theme and units › Skin.

## Hard rules (the app refuses or switches off a skin that breaks one)

1. Use only ids, tokens, kinds, variants, views and icon names from `SPEC.md` and the manifest.
   Never invent an id from a description.
2. No scripts, HTML, event handlers, external URLs, imports or outside fonts.
3. Never hide, delete or cover an element, or make it hard to see or reach. The protected parts
   (SPEC.md section 9) are watched while the skin runs, and the skin is switched off if one is
   hidden, covered, faded or shrunk.
4. Never write your own text for an element.
5. Never change what a control does.
6. Keep contrast at least 4.5:1 for text (the import checks the main pairs; SPEC.md section 4
   lists the others to check yourself), targets at least 24 by 24 px, and the focus outlines the
   app draws.
7. Android is not skinned; the skin covers the browser, Windows, Linux and DSM apps.

If the request asks for something the rules forbid (a new button, a hidden warning, a feature,
numbers the screen does not show), do not fake it with styling. Leave it out and say which part
and why in `skin.json` `"notes"` and in your answer. If the design needs something SPEC.md cannot
express, say so plainly; do not invent ids or directives.

## Design request

<the person's words go here>
