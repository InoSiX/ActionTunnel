# Action Tunnel 1.0.13

## H.265 starts without the wait
- A PC whose screen is asleep or completely still gives the fast capture no first picture, so H.265 gave up after about 12 seconds and the session stayed on H.264. After 1 second without one, H.265 now starts with a picture from the older Windows capture and hands over to the fast capture as soon as it delivers.
- Connecting to a remote screen turns its display on.

## Desktop applet for Windows guests
- Linux, Raspberry Pi and Synology masters now carry ActionTunnelApplet.exe, so guests can download it from them.
- The guest voice page shows the applet only on Windows, explains what it is for, and lets a guest who has already joined move over to it.

## Also
- Fixed: times and dates showed as "[object Observable]" (guest link expiry and many other places), or broke the page in Firefox and Safari.
- New: "Share clipboard" tick on remote screens and VNC. While connected, text copied on either side can be pasted on the other, without the universal clipboard. The tick is remembered, and a shortcut keeps its own. In the screen's gear menu (also its Clipboard button and full screen drawer), the VNC title bar, the shortcut form and the Android app. The PC needs this version to send its copies back. Firefox and Safari send your clipboard when you press Ctrl+V.

## Raspberry Pi and Linux PCs (test build)
- Remote Desktop has a WebRTC button for a Raspberry Pi or Linux PC with a desktop and ffmpeg.
  H.264 video with mouse and keyboard; the Pi 4 uses its encoder chip, the Pi 5 its CPU. No sound,
  clipboard, controllers or file drop yet. VNC is unchanged. Not yet run on a real Pi.

## Website backups
- A saved video now sits where the site's player was, instead of one player height lower with the
  rest of the page pushed down. Copies you already have are put right too.
- The note about red ✕ marks under a saved page is gone.
