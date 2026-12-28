# Action Tunnel 1.0.17

## New: warnings when a system limit holds Action Tunnel back
- A device whose system limits slow or break something now says so: an alert, and a banner on Home (web, Windows, Linux, DSM and Android) with "How to fix". A Synology NAS gets DSM steps.
- It watches the network buffer size, the Synology helper task having stopped, the watched-folder limit and the open file limit. A buffer Action Tunnel may raise itself is raised without asking.

## Windows guest applet: real full screen
- F11, or "Full screen" in the title bar's right-click menu, hides the title bar and the taskbar. F11 or Esc leaves it.
- The title bar ends with "(F11 - Fullscreen)".
- A short note on screen says so when the applet opens and when full screen is turned on or off.
- The full screen buttons in Play Together, Watch Together and Voice now fill the monitor, not just the applet window.

## Fixed: Android voice sharing
- The sound of a screen shared from the phone is heard again.
- The phone's webcam shows again in voice.
- The picture of a phone screen share no longer drops out when the network loses data or falls behind.
- On a slow upload (mobile data) the share now lowers its quality to fit instead of freezing every few seconds.
- Screen sharing goes on after the phone switches between Wi-Fi and mobile data: it pauses while voice reconnects, then continues in the same channel.
- After a dropped connection the phone goes back to the voice channel it was in, signs in again at once if refused, and has a Stop sharing button while it waits.
- If your upload stays far below what the share needs, the phone now tells you (a pop-up, the share panel and the share notification).

## Fixed: watching a shared screen
- Full screen stays open while a shared screen drops and comes back.
- Voice no longer disconnects you for inactivity while you watch or hear a shared screen.
- A picture that arrives over WebRTC fills its tile and full screen, centred, instead of sitting at the left and being cut off.

## Changed: Windows app video decoding
- The graphics card now decodes video by default, in the main window too, so H.265 can play in voice chat. If you turned it off, it stays off. If the app shows a black or frozen picture, turn off "Graphics card decodes video" and restart it.

## Play Together
- Guests on H.264 see the picture sooner: the sound has its own stream, so the browser no longer holds the picture back to match it (about 125 ms in testing). Sound may trail the picture a little.
- More router ports: 21 (UDP 47300-47320, was 10). Voice chat, voice screen share, controllers and each room take one of their own.
- When a connection drops or fails, the sharing PC's log says which activity, which router port, the path, the round trip and the loss the viewer reported. A guest's page reports what it saw (no path, lost packets, a picture that stopped) to the same log.

## Sharing a screen
- The sharing PC's display stays on while its screen is shared. If it goes off anyway, Play Together guests and Remote Desktop viewers in a browser are told.

## Voice
- A saved microphone that is not connected is replaced by the default one, and you are told. Other microphone errors give a reason.
- A guest's name no longer says "guest" twice, leaving Play Together no longer says you were removed from voice, and the room window no longer shows two "Open mic" buttons.

## Changed: scanning the wrong QR code
- Sign-in, pairing, join and recovery card scans now say what was scanned, which code is needed and where to find it. On computers the scanner stays open so the right code can be scanned straight away.

## Share sound list
- In a Voice screen share and in the Play Together room, each program in the sound list now reads: program name - "title only", with names such as Google Chrome instead of chrome.

## Changed: Play Together guest page
- The people in the game sit in seats under the picture. Your own seat has your controller, its delay and your voice delay, the talk buttons and a settings wheel. Without a seat it waits beside the picture.
- In full screen a dock at the bottom holds the controls. It is faint until you point at it, and can be docked away as a small tab.
- The picture now fills the space there is, so it is no longer resized by dragging.
