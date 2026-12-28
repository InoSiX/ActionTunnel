# Action Tunnel 1.0.17

## New: warnings when a system limit holds Action Tunnel back
- A device whose system limits slow or break something now says so: an alert, and a banner on Home (web, Windows, Linux, DSM and Android) with "How to fix". A Synology NAS gets DSM steps.
- It watches the network buffer size, the Synology helper task having stopped, the watched-folder limit and the open file limit. A buffer Action Tunnel may raise itself is raised without asking.

## Windows guest applet: real full screen
- F11, or "Full screen" in the title bar's right-click menu, hides the title bar and the taskbar. F11 or Esc leaves it.
- The title bar ends with "(F11 - Fullscreen)".
- A short note on screen says so when the applet opens and when full screen is turned on or off.
- The full screen buttons in Play Together, Watch Together and Voice now fill the monitor, not just the applet window.
