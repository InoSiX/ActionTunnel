# Action Tunnel 1.0.21

## Play Together: H.265 in the Windows applet and in Edge
- The Windows applet and Edge now get H.265 where the guest's graphics card decodes it. Both always got H.264 before, and with "Use one video codec for everyone" on that put the whole room on H.264.
- Neither takes H.265 over a live video connection (the applet's browser part crashes on it). The PC sends it on the usual connection under another label and the page decodes it, so it travels as H.264 does, with no added waiting.
- A guest who cannot decode it still gets H.264. The hosting PC needs this version; the applet itself is unchanged.

## Phone alerts connection
- When the phone's notification says "Not connected - Retrying", expanding it now says what failed: which step, which address and the error. It is in the app's diagnostics log too.
- The alerts connection no longer replaces the phone's saved list of devices with just the one that sends alerts.
