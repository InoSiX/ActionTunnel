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

- Identify screens: wherever a screen is picked (voice screen sharing, Play Together, remote screen,
  VNC, the Remote Desktop page, shortcuts, Android), a button shows each screen's number on the PC
  for a few seconds.
- Remote screen (VNC): clipboard text sent to a PC or Pi through Action Tunnel VNC now lands on its
  clipboard. It was silently dropped before.
- File Drop Send: the "I'm Done" button is gone from the recipient page. Your job tiles say Sent,
  Received, Saved or Assumed received, and show the recipient's own progress. When their browser
  cannot confirm the save, the link closes 15 minutes after the last byte.
- File Drop Send: a resumed or partial download no longer counts as finished just because it
  fetched the end of the file.

## File Drop, Send files
- Video thumbnails show in the file picker again. They were missing because pictures were asked for before the folder listing had said it could make them for videos.
- Android, Watch Together: the folder list is a short, narrower list that scrolls.
- Android, ASUS router page: the menu is readable again, on a dark background.
- Android, Voice: a portrait camera or screen stays in its own box, also in full screen.
- Remote screen: "The screen sharing ended" and similar messages sit on a solid panel (Android,
  web and desktop apps).

## Website backups
- Saved pages look like the live ones. Parts of a page no longer jump to the wrong place (YouTube's
  video at the left with the title and comments beside it), style sheets and web fonts are no longer
  dropped (some pages showed as plain text), and the red ✕ marks are gone. Links that were not saved
  still do nothing when clicked.
- Copies you already have get their styles back. Download a page again to fix its layout.

## Pop-out windows open at a size that fits them

- Windows app: starting sizes now follow the display scaling, so at 125% or 150% a window is no longer smaller than designed. A window still at the old starting size is enlarged once; a size you chose is kept.
- Play Together room: two columns, opened just tall enough for everything, with no scroll bar.


## Windows app
- Opening Action Tunnel while a pop-up (remote screen, video player) is open now brings the main window to the front, or opens it. This includes clicking the pinned taskbar icon, so pop-ups now have taskbar buttons of their own.
- Each kind of pop-up (Chat, Voice, Monitor, Files, the viewer and the rest) has its own icon and taskbar button, in the style of the Remote Desktop icon.

## Screen numbers
- An Identify screens button beside every screen picker shows each screen's number on that PC for a few seconds.

## Play Together
- Controllers lag less: one player's stick movement can no longer push out another player's button press.
- A replugged controller works again straight away, and a guest whose connection drops reconnects by itself.
- Optional Windows app for guests (ActionTunnelApplet.exe, offered on the guest page): reads the controller directly, also while another window has the keyboard. The guest page has a new wide layout.

## Voice
- Lower delay: voice goes over UDP when the network allows it, and no longer waits behind screen sharing.
- Voice and Watch Together guests on Windows can use the same optional app.
