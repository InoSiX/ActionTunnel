# Action Tunnel 0.9.2 (not released yet)

## Fixes
- **File transfer window: a shared folder that is not available is now obvious.** When a published folder's place on its device is gone (a removed drive, a deleted or renamed folder, a disconnected network share), the window marks it in red in the sidebar and on its tile ("Not available"), and a pane that shows it has a large red banner explaining why and a "Check again" button instead of a small error line. The window checks every shared folder when it opens and once a minute. Dragging onto such a folder shows a red "Not available" label, and a drop is refused with an explanation instead of failing with an error.
