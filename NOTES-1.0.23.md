# Action Tunnel 1.0.23

## Remote desktop links
- Remote Desktop › the link button on a Windows PC makes a link for someone without an account. They open it in a browser and type a one-time password (12 characters: digits with two of !@#$%*), then see and control that PC over WebRTC.
- A link lasts 1 hour by default and 24 hours at most. When it expires or is ended (from the list, or "Stop screen sharing" on the PC) the connection closes at once. Optional zero-account tunnel. Restarting Action Tunnel on the PC ends its links.
- The guest cannot use Action Tunnel: its windows are left out of their picture, and clicks and keys on them (and on browser windows showing Action Tunnel) are dropped. They have no administrator rights, so no UAC prompts.
- Guest tools: Ping screen (rings around a spot on the PC), screen picker, key shortcuts, clipboard, sound, full screen.
- The PC needs this version's desktop app.

## Play Together
- A guest who connects to voice shows under the name they typed, not a string of random characters (the PC's id was being passed to voice as the name). This also lets their seat show "In voice" and "Talking".
- A guest's controller is no longer player 1, or "You (P1)", when the PC has no controller of its own. An idle controller holds the first place, and the room window counts only the PC's own controllers as yours. Turn your own controller on before a guest takes a seat.
- New Quality choice in the room window: Automatic (the default), Best, Normal, Low data, Lowest data. Automatic is judged for each guest, and only lasting loss or delay lowers it.

## Portable Remote Desktop tool
- New `ActionTunnelRemote.exe` (Windows, runs without installing; also from the Portable tool button on the Remote Desktop page). It opens an Action Tunnel's remote screens (WebRTC) and VNC viewer from any computer.
- Signing in from it needs an account with two-factor sign-in, and asks for the code every time. Such a sign-in reaches remote screens only, never stays signed in and lasts 12 hours at most.
- It keeps a list of recent connections (address and user name only), with Delete, and a choice not to remember one. It also opens remote desktop links made in Action Tunnel.

## Fixes
- Remote screen: H.265 attaches reliably, a stalled or dropped connection reconnects by itself, and the logs say more (PR 339).
- Android: alerts fall back to another cluster device when the gateway cannot be reached (PR 340), and connecting is quicker, including on IPv6 home networks (PR 344).
- The Primary and Secondary Cluster Master keep their own outside ports (PR 341).
- A PC announces itself to Windows network discovery when nothing else does it (PR 342).
- Ctrl+Alt+Left switches a remote screen to the previous monitor (PR 345).

## File transfers
- A scientist now carries the files to a filing cabinet beside every transfer's progress bar: web, Windows, Linux, DSM and Android, and the File Drop guest page. He walks, or runs on fast transfers, and shuts the drawer as the transfer reaches 100 %.

## Cluster Master
- Only the devices chosen as Cluster Masters can take the role (an option lets another step in after all of them have been away 5 minutes). A dropped clipboard wait, a planned restart or a wake from sleep no longer causes a handover (PR 353).

## Play Together picture
- The room window has video quality controls: codec (H.264, H.265, and AV1 where the graphics card encodes it), encoder detail, H.264 profile, rate control and keyframe interval, with a wider bitrate range (PRs 356 to 362).

## Media, files and remote screen
- Media player, bookmarks and file browser improvements, an external app's playback is remembered, and an idle remote screen disconnects after 2 hours (PR 363).
