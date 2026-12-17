# Action Tunnel 0.9.5 (not released yet)

## Fixes
- **Windows app: windows lay out correctly after un-maximising.** Double-clicking the title bar of a maximised Watch Together room or pop-out (or Win+Down, or dragging it off the top) left the page at its maximised size inside the smaller window, so it looked cut off and shifted until the window was resized. The app now asks Windows whether the window is really maximised while it is being restored, recalculates the page area once the change is done, and the maximise button uses the same check. A window maximised on a second monitor also fills that monitor's work area.
