# Action Tunnel 1.0.13

## H.265 starts without the wait
- A PC whose screen is asleep or completely still gives the fast capture no first picture, so H.265 gave up after about 12 seconds and the session stayed on H.264. After 1 second without one, H.265 now starts with a picture from the older Windows capture and hands over to the fast capture as soon as it delivers.
- Connecting to a remote screen turns its display on.

## Desktop applet for Windows guests
- Linux, Raspberry Pi and Synology masters now carry ActionTunnelApplet.exe, so guests can download it from them.
- The guest voice page shows the applet only on Windows, explains what it is for, and lets a guest who has already joined move over to it.
