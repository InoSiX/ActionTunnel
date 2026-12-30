# Action Tunnel 1.0.21

## Play Together: H.265 in the Windows applet and in Edge
- The Windows applet and Edge now get H.265 where the guest's graphics card decodes it. Both always got H.264 before, and with "Use one video codec for everyone" on that put the whole room on H.264.
- Neither takes H.265 over a live video connection (the applet's browser part crashes on it). The PC sends it on the usual connection under another label and the page decodes it, so it travels as H.264 does, with no added waiting.
- A guest who cannot decode it still gets H.264. The hosting PC needs this version; the applet itself is unchanged.

## Splash card while a shortcut's remote screen opens (Windows)
- Opening a remote screen shortcut in the Windows app shows a small card on the desktop until the picture is there. A man carries the screen from this PC (left) to the PC being reached (right), with the current step between their names. The remote screen's window appears when the picture has arrived.
- He walks when opening is slow and runs when it is fast. When the bar stops for 100 ms he stands still, and after 1.1 seconds he drops the monitor.
- The bar goes by how long each step took on earlier openings of that shortcut, so it stops only when a step takes longer than usual.
- Anything to read or answer (the PC is not online, sign in, an error) shows the window at once. Esc or the X on the card cancels.
- `SplashCard.cs` is the window (a thread of its own, so it keeps moving while the browser starts), `SplashArt.cs` the drawing. The pictures and the font (Saira, SIL Open Font License) are in `source/windows/ActionTunnel.Desktop/splash`.
