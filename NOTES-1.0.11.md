# Action Tunnel 1.0.11

## A remote screen that shows nothing recovers by itself
- If no picture leaves the viewed PC within 4 seconds, its screen capture is started again. If there is still none, H.265 changes to H.264 and every other codec to JPEG pictures, and the viewer says why. H.265 used to wait for the screen to change, sometimes for half a minute.
- If H.265 cannot get through the video channel (Windows and Android apps), H.264 is used instead after 6 seconds.
- The viewed PC's log now records a timeline for every screen session: when the viewer and the capture connected, each step up to the first picture and how long it took, and when the viewer first showed it (or showed nothing for 12 seconds).

## Logs are kept by day
- The service log is now one file a day, in the data folder under **logs**. Days older than 30 are deleted; change it on the device's **This device** settings, **Keep logs (days)**. Whatever the setting, the oldest days also go if the log passes 500 MB.
- **Download logs** holds the newest days, up to 8 MB.

## New full screen, exit full screen and pop out icons
- The new icons are used on the web page and the Windows, Linux and DSM windows, the Voice and Watch Together pages, and Android. Android's "open web interface / in browser / in another app" buttons use the new pop out icon too.
- Buttons that popped out with a window icon (remote screen, USB over IP) now use the pop out icon, and the remote screen's Full screen button, which showed the pop out icon, now shows full screen.

- Remote screen and VNC: the screen buttons sit in the middle of the title bar and no longer move as things load; sound, pop out, settings and full screen are in the same order in the remote screen, VNC and video players.
- VNC full screen hides the title bar and has the remote screen's drop-down (screens, clipboard, Ctrl+Alt+Del, USB). Ctrl+Alt+Right switches screen there too, and both drop-downs say so.

## No second title bar on pop-ups
- In the Windows app the viewer (pictures, videos, PDFs), saved website and Play Together pop-outs showed a thin second title bar above their own. Every pop-out window is now frameless.

## Shortcuts to remote screens
- Save a PC's screen as a shortcut: under the gear in the screen's window (Save as shortcut), or on the new Shortcuts page. It keeps the PC, screen, codec, frame rate, quality, picture size, path, sound, full screen and game mode.
- Shortcuts follow your account. They are listed on the Shortcuts page and under each PC on Remote Desktop, where they can be opened, edited, renamed or deleted.
- In the Windows and Linux apps, Put on desktop makes an icon that opens just that screen, starting the app if needed. It can wake a sleeping PC first.
