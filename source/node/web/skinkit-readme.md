# Action Tunnel skin kit: brief for an AI

You are designing a skin for Action Tunnel, a remote PC control app.

Your job: change how the existing interface LOOKS and how its existing elements are ARRANGED.
You must not add, remove or change any function.

## What is in this kit

- `SPEC.md`: the skin API. The section "Skin author reference" is the exact format; follow it.
- `skin-manifest.json`: every token, region, element id, view, component variant and icon name
  this app version has. Treat it as the complete and only vocabulary. If something is not in it,
  it does not exist. `directives.notYet` lists directives this version refuses.
- `examples/`: two finished skins. `bevel-95` changes colours and components and puts the nav at
  the top. `mesh-glass` uses skin API 1.1: a board of panes, title bar islands and a dock.
- `atskin-check.py`: the same static checks the app runs on import.
  Run `python3 atskin-check.py <your skin folder>` and fix every problem before handing it back.

## Output

A folder that zips into a `.atskin` file (zip the folder's contents, not the folder):
`skin.json`, `tokens.json`, and any of `components.json`, `layout.json`, `web/skin.css`, `assets/`.
The person imports it with the round skin button at the bottom right of Action Tunnel, or in
Settings › Theme and units › Skin.

## Hard rules (the app refuses the skin if any is broken)

1. Reference only ids, tokens, variants and icon names from the manifest.
2. No scripts, HTML, event handlers, external URLs, imports or fonts from outside the package.
3. Never hide, delete, cover or shrink an element. Never touch protected elements' visibility,
   size or position.
4. Never write your own text for an element. Use its label or shortLabel.
5. Never change which action an element triggers.
6. Keep contrast at least 4.5:1 for text (3:1 for large text and icons), targets at least
   24 by 24 px, and visible focus outlines.
7. Skins apply to the web interface (browser, Windows, Linux and DSM apps). Android is not skinned yet.

If the request asks for something the rules forbid (a new button, a hidden warning, a feature,
numbers the screen does not show), do not fake it with styling. Say which part you could not do
and why, in `skin.json` `"notes"`.

If the person's design needs something the manifest cannot express, say so plainly in your answer
and in `notes`; do not invent ids or directives.

## Design request

<the person's words go here>
