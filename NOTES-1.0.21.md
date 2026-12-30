# Action Tunnel 1.0.21

## Play Together: H.265 in the Windows applet and in Edge
- The Windows applet and Edge now get H.265 where the guest's graphics card decodes it. Both always got H.264 before, and with "Use one video codec for everyone" on that put the whole room on H.264.
- Neither takes H.265 over a live video connection (the applet's browser part crashes on it). The PC sends it on the usual connection under another label and the page decodes it, so it travels as H.264 does, with no added waiting.
- A guest who cannot decode it still gets H.264. The hosting PC needs this version; the applet itself is unchanged.

## Splash card while a remote screen connects (Windows)
- Opening a remote screen in the Windows app (a PC's or a phone's screen, a shortcut, or the built-in VNC screen) shows a small card on the desktop until the picture is there. A man carries the screen from this PC (left) to the PC being reached (right), with the current step between their names. The remote screen's window appears when the picture has arrived.
- He walks when opening is slow and runs when it is fast. When the bar stops for 100 ms he stands still, and after 1.1 seconds he drops the monitor.
- The card stays above other windows until the picture is there.
- The bar goes by how long each step took on earlier openings of that screen, so it stops only when a step takes longer than usual.
- A shortcut's window and its card open on the monitor the shortcut was opened from, at the same part of the screen as last time. Other remote screens keep coming back where they were.
- VNC opens inside a window that is there already, so the card lies over it. The same goes for picking another computer in a screen window's title.
- Anything to read or answer (the PC is not online, sign in, an error) shows the window at once. Esc or the X on the card cancels.
- `SplashCard.cs` is the window (a thread of its own, so it keeps moving while the browser starts), `SplashArt.cs` the drawing. The pictures and the font (Saira, SIL Open Font License) are in `source/windows/ActionTunnel.Desktop/splash`.

## Play Together: smoother video sending
- The hosting PC sends video from a thread of its own, so a large picture no longer holds up the sound and rumble behind it (a few milliseconds).
- A full picture is sent every 10 s instead of every 2 s (guests still ask for one after a loss), so there are fewer bursts on the network.
- Guests whose browser takes it get H.264 Main instead of Baseline: a somewhat better picture at the same data rate.
- Moving a stick redraws the room window at most about 15 times a second. The game gets every input, as before.

## Play Together: room window
- The window stays put when switching between Windows and Screens.
- The pictures of screens and windows are in one row, scrolling sideways.
- The voice lobby shows four places whether or not you have joined: who is in it, and outlines for those who are not.
- On a screen with little height (1080p, or a large Windows text scale) everything is smaller and the four players sit side by side.

## Phone alerts connection
- When the phone's notification says "Not connected - Retrying", expanding it now says what failed: which step, which address and the error. It is in the app's diagnostics log too.
- The alerts connection no longer replaces the phone's saved list of devices with just the one that sends alerts.

## New Home page
- Home is now a cluster hub: a jump box (Ctrl+K), shortcuts, a map of the devices with transfers on the links, a panel of actions for the chosen device, what is happening now, and a list of all devices. "Classic tiles" switches back to the old page; each browser remembers the choice.

## Remote Desktop
- The page has a filter box and an online/offline choice, monitor buttons with their numbers, and an "all screens" button.
- In full screen the controls tab can be dragged to any edge, and a second tab switches to another computer (remote screen and VNC).

## Files, backups and sync
- File Drop pages fit phones better (smaller upload pieces, the screen stays awake, pause per file, folders can be dropped); the File Drop tab shows free space and has a table view of jobs.
- Phone Backup keeps its message and call index on the Cluster Master's disk, so large histories open faster.
- Folder sync looks through all places at once, counts errors, and keeps the old file until the new one is in place.

## Skins
- Skins can style the app shell, the shortcuts bar, Guest links and the title bar's history and tunnel buttons.
