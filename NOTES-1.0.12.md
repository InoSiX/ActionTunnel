# Action Tunnel 1.0.12

## H.265 in New shortcut
- New shortcut and Edit no longer show H.265 as "unsupported here" for a PC that can send it. The codec list now shows what the PC can send.
- A shortcut set to H.265 keeps it when edited, and opens as H.264 on a computer that cannot play H.265.

## Shortcut feedback and icon
- Pressing Open shows "Opening the screen…" at once, and a new Windows screen window says "Opening…" while its browser starts.
- Desktop icons for shortcuts are a monitor with the app icon in the bottom right. Icons already on the desktop change when the app next starts (Windows) or the Shortcuts page is opened (Linux).
- On Windows each shortcut window has its own taskbar button with the monitor icon, and can be pinned by itself.
- If Action Tunnel or one of its shortcut windows is pinned to the Windows taskbar, unpin it and pin it again after updating. An old pin shows the old icon, or the open window shows as a second button.

## Remote screens from the Raspberry Pi and Linux app
- Opening a WebRTC remote screen, from the app or a desktop icon, now opens it in the computer's web browser. The app's own engine there has no WebRTC, so the screen never appeared. Sign in to Action Tunnel in the browser the first time.

## Pick a computer from the title bar
- The title of a remote screen window is a drop-down of the computers you may see. Picking one shows its screen in the same window. A shortcut's window becomes an ordinary screen window when you do.
- In a shortcut's window, Ctrl+Alt+Right now changes screens, with the same screen tabs as other screen windows.
- The next screen key (Ctrl+Alt+Right) keeps working after you use a screen window's title bar, and the window takes the keyboard when you switch to it.
- Ctrl+Alt+Right keeps stepping through the screens while you hold Ctrl+Alt.
- Ctrl and Alt no longer stay pressed in Windows after you change screens in full screen, and leaving full screen after a screen change leaves it for good.

## Shortcut bar
- The addon buttons in the right-hand shortcut bar (qBittorrent, DSM and so on) open their addon again. Since 1.0.11 they opened a window saying "This shortcut was deleted".

## Raspberry Pi desktop app
- The app no longer stops on "Looking for the Action Tunnel service…" and turns white. On a Raspberry Pi's Wayland desktop it now draws through X11 (XWayland).
