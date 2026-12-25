# Action Tunnel 1.0.11

## A remote screen that shows nothing recovers by itself
- If no picture leaves the viewed PC within 4 seconds, its screen capture is started again. If there is still none, H.265 changes to H.264 and every other codec to JPEG pictures, and the viewer says why. H.265 used to wait for the screen to change, sometimes for half a minute.
- If H.265 cannot get through the video channel (Windows and Android apps), H.264 is used instead after 6 seconds.
- The viewed PC's log now records a timeline for every screen session: when the viewer and the capture connected, each step up to the first picture and how long it took, and when the viewer first showed it (or showed nothing for 12 seconds).
- Remote screen and VNC: the screen buttons sit in the middle of the title bar and no longer move as things load; sound, pop out, settings and full screen are in the same order in the remote screen, VNC and video players.
- VNC full screen hides the title bar and has the remote screen's drop-down (screens, clipboard, Ctrl+Alt+Del, USB). Ctrl+Alt+Right switches screen there too, and both drop-downs say so.
