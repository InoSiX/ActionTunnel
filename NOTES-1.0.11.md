# Action Tunnel 1.0.11

## A remote screen that shows nothing recovers by itself
- If no picture leaves the viewed PC within 4 seconds, its screen capture is started again. If there is still none, H.265 changes to H.264 and every other codec to JPEG pictures, and the viewer says why. H.265 used to wait for the screen to change, sometimes for half a minute.
- If H.265 cannot get through the video channel (Windows and Android apps), H.264 is used instead after 6 seconds.
- The viewed PC's log now records a timeline for every screen session: when the viewer and the capture connected, each step up to the first picture and how long it took, and when the viewer first showed it (or showed nothing for 12 seconds).

## Shortcuts to remote screens
- Save a PC's screen as a shortcut: under the gear in the screen's window (Save as shortcut), or on the new Shortcuts page. It keeps the PC, screen, codec, frame rate, quality, picture size, path, sound, full screen and game mode.
- Shortcuts follow your account. They are listed on the Shortcuts page and under each PC on Remote Desktop, where they can be opened, edited, renamed or deleted.
- In the Windows and Linux apps, Put on desktop makes an icon that opens just that screen, starting the app if needed. It can wake a sleeping PC first.
