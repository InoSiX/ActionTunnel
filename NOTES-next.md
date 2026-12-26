# Next release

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
