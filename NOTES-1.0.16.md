# Action Tunnel 1.0.16

## Voice guest page
- Dragging the volume slider no longer makes the buttons under the chat jump between rows.
- Those buttons sit in one row where they fit, and in two full rows where they do not.

## Play Together room window
- The Join voice and Voice settings buttons work: they were redrawn many times a second, which lost the click. A voice connection that fails now says why.
- Voice settings are the same as on the Voice screen.
- Video and sound options sit under the screen and window picker, rolled up, with the current choice in small text.
- The screen and window previews show in full, and the window grows and shrinks with its contents. Too tall for the screen, it becomes two columns.
- Unassigned controllers sit between "Players" and Edit.

## Files and media player
- Right-click a video: Watch Together.
- Rename has a box for the name and one for the extension, so Ctrl+A leaves the extension alone (web, desktop and Android).
- Create Send Link: the tick box sits beside its label.
- Media players remember volume and mute.
- Favorites roll up. Right-click a favorite to give it a name of its own; its tooltip shows the device and folder path.
- Media viewer: the control bar is one level row again, and the bookmarks button is no longer faint.
- Android player: Previous and Next buttons at the left and right edges while the controls are up.
- Android picture viewer: swipe to the next or previous picture in the folder.
- Filtering with * finds names that end that way (*room finds Backroom), also in type-to-find and the title search.

## Voice chat over WebRTC
- In the Windows app, the web page and guest links, voices now come straight from the voice server over WebRTC, each person as a sound stream of their own. The browser evens out network delays and fills in lost bits, as it does in Play Together.
- The voice server opens one UDP port on the router (47300-47309, UPnP) while anyone is connected this way.
- The Android app does the same. Per-person volume, mute, call or media audio and ducking work as before.
- A screen shared from the phone goes to the voice server over WebRTC too, and viewers get it from there as video over WebRTC (H.264; H.265 and the shared sound take the previous route).
- If WebRTC cannot connect, voice and sharing work as before, and everyone can talk with everyone.
- "Share clipboard" is now ticked by default on remote screens, VNC, shortcuts (saved ones too) and the Android app. Unticking it is remembered. So what is on your clipboard goes to the PC when you connect, and a browser may ask once for permission to read it.

## Remote screen on a locked PC
- A locked or signed-out PC shows its lock and sign-in screens instead of black, and you can type the password.

## Voice audio
- The older voice route holds more audio in reserve when pieces arrive late, and less again when they arrive steadily.
- The latency figure no longer jumps on one slow answer, and bad spells are written to the log.
- The Diagnostics button on guest pages includes the voice details.

## Files
- When video thumbnails fail, the warning names the files and what is wrong, and a button shows them.
