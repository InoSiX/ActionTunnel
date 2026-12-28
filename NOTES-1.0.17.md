# Action Tunnel 1.0.17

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
