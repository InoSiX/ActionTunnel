# Next release

- Fixed: times and dates showed as "[object Observable]" (guest link expiry and many other places), or broke the page in Firefox and Safari.
- New: "Share clipboard" tick on remote screens and VNC. While connected, text copied on either side can be pasted on the other, without the universal clipboard. The tick is remembered, and a shortcut keeps its own. In the screen's gear menu (also its Clipboard button and full screen drawer), the VNC title bar, the shortcut form and the Android app. The PC needs this version to send its copies back. Firefox and Safari send your clipboard when you press Ctrl+V.

## Raspberry Pi and Linux PCs (test build)
- Remote Desktop has a WebRTC button for a Raspberry Pi or Linux PC with a desktop and ffmpeg.
  H.264 video with mouse and keyboard; the Pi 4 uses its encoder chip, the Pi 5 its CPU. No sound,
  clipboard, controllers or file drop yet. VNC is unchanged.

## Website backups
- A saved video now sits where the site's player was, instead of one player height lower with the
  rest of the page pushed down. Copies you already have are put right too.
- The note about red ✕ marks under a saved page is gone.
