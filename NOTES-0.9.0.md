# Action Tunnel 0.9.0 (not released yet)

## Security
Fixes from a full review of the code (first drafts by Gemini, reviewed and tested before merging).

- **Windows app: only Action Tunnel's own page can use the app's Windows features.** The window that shows the web interface passes requests such as "open this file with a program", "move to the Recycle Bin" or "read the clipboard" to Windows. It now does that only for the Action Tunnel page on this PC (HTTPS, this PC's own port), and never for other pages such as a NAS's DSM window, which no longer gets the clipboard or these features at all.
- **Windows app: links that open outside the app are only web addresses.** A page could ask the app to open `file:`, network-share or search links; now only `http` and `https` links go to your browser (the same on Pi/Linux).
- **Windows and Pi/Linux apps: "Open in an app on this PC" starts only a video player.** Only players the app found itself or that you chose with Browse in its own file picker are started. A player you picked before this version needs to be chosen with Browse once more. The local addresses the player reads from expire after 6 hours unused, and are cleared when you sign out or quit.
- **Windows app: the PawnIO sensor-driver installer is checked before it starts.** It must come from PawnIO's GitHub releases and carry a valid digital signature; it is downloaded to a new private temporary folder each time.
- **Windows app: stricter certificate checks for this PC's own service.** The pinned certificate is accepted only for this PC's Action Tunnel port, not for other local ports.
- **Pi/Linux app: VNC and Remote Desktop open only local tunnel addresses** (127.0.0.1 and a port), so a crafted address cannot pass options to the viewer program.

## Fixes
- **Updating or removing Action Tunnel on Windows closes the app gently first.** The installer used to end the tray app at once, which skips the app's orderly browser shutdown (the cause of a rare bluescreen, VIDEO_SCHEDULER_INTERNAL_ERROR). Now it asks the app to close, waits up to 10 seconds, and only then ends it. (From 0.9.0 on; an older app that does not understand the request is ended after the wait.)
- **Uninstalling only removes Action Tunnel's own folder**: it checks the folder really holds Action Tunnel before deleting it.
- **Media players can read the end of MP4 and MKV files** ("bytes=-N" ranges), so VLC and mpv open them faster and seek properly from "Open in an app on this PC".
- **Programs in folders with spaces** (such as C:\Program Files\…) start with the right arguments from the app, and Windows script errors with non-English characters show correctly.
