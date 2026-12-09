# Action Tunnel 0.8.9 (not released yet)

## Fixes
- **MKV and AVI videos keep playing in the Pi/Linux app**, after a seek and without one. The player stopped with "This file cannot be played here: The object is in an invalid state." a few seconds in (or right after seeking) because WebKitGTK reports the video buffer free a moment before it says it has finished the last piece, and the player sent the next piece in between. It now waits until the buffer is really free. Sound in DTS (common in Blu-ray rips) is turned into AAC as before; tested with H.264 + DTS MKV and seeks forwards and back.
