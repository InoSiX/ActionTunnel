# Next release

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
