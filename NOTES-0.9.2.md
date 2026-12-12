# Action Tunnel 0.9.2 (not released yet)

## Fixes
- **No more sign-in loop and "Cannot read properties of null (reading 'theme')" after a Master Recovery.** When another device refused this one (it was revoked, or its account changed there first), the refusal was passed on as "signed out", so the page dropped its session, showed old data again and crashed while starting. Another device's refusal is now shown as an error naming that device, only this device's own sign-out signs you out, the old page is hidden at once, and startup no longer crashes if a sign-out lands while it loads.
- **File transfer window: a shared folder that is not available is now obvious.** When a published folder's place on its device is gone (a removed drive, a deleted or renamed folder, a disconnected network share), the window marks it in red in the sidebar and on its tile ("Not available"), and a pane that shows it has a large red banner explaining why and a "Check again" button instead of a small error line. The window checks every shared folder when it opens and once a minute. Dragging onto such a folder shows a red "Not available" label, and a drop is refused with an explanation instead of failing with an error.

## Front door
- **The list of names already set up is rolled up.** In Settings › Connection › Front door, Action Tunnel's own names and the ports outside the front door now sit under one "Names already set up" line showing how many there are; click it to expand. Opening it is remembered.

## Files
- **The Files tab now opens in the explorer view** (the look of the file transfer window) right inside the app. The list button in its toolbar switches back to the classic two-list view, and "Explorer view" in the classic view switches again; the choice is kept. The pop-out button still opens it in a window of its own.
- **Drop targets are easy to see.** While something is dragged (items, or files from the computer), every folder you can drop into has a mild gradient in the theme's colour, the empty space of each pane has a softer one with a label saying a drop there adds to the open folder, and the place under the pointer lights up.
- **Right-click items** for Open or Play, Open in the other pane, Extract, Copy or Move to the other pane's folder, Download, Add to Favorites, Rename, Delete and Properties. Right-click empty space for New folder, Upload files here, Refresh, Favorites and Select all. The Delete key deletes (after asking) and F2 renames.
